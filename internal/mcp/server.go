// Package mcp implements a stateless MCP server (Streamable HTTP) exposing Vitrine to LLM clients.
// Responses are JSON, except events/stream. It speaks the 2026-07-28 revision, where every request
// describes itself in _meta, and the earlier ones that open with initialize.
package mcp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/qjoly/vitrine/internal/app"
)

//go:embed guides/*.md
var guides embed.FS

const instructions = `Vitrine hosts web pages ("artifacts") for this organization: dashboards, documents, design canvases, prototypes, small apps.
- Before your first publish in a session, call guide with topic "pages", then "design". Read "kit", "runtime", "react" or "markdown" when relevant.
- Several screens, design options or variants, a user flow, or one screen at several sizes: publish a canvas (index.canvas + one HTML file per screen; guide topic "canvas"), not one page with tabs or a grid of mockups.
- Create with publish_artifact (omit id). Iterate with edit_artifact (exact old_text) or publish_artifact (with id), always passing base_version from your last result. On a conflict, re-read and retry.
- New artifacts are private to the user. Change visibility or share only when the user asks.
- Always give the user the artifact URL from the result.
- Feedback lives in comments: read_comments, fix, then reply_comment and resolve_comment.
- Data collected by a page (forms, polls) is readable with data_list.`

type Server struct {
	svc     *app.Service
	version string
	tools   []*tool
	byName  map[string]*tool
}

func New(svc *app.Service, version string) *Server {
	s := &Server{svc: svc, version: version, byName: map[string]*tool{}}
	for _, t := range append(s.defineTools(), s.moreTools()...) {
		s.tools = append(s.tools, t)
		s.byName[t.Name] = t
	}
	return s
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

var dateVersion = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// ServeHTTP handles one POST carrying a JSON-RPC message or batch. reauth resolves the caller again, for
// the event streams that outlive their token.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request, actor *app.Actor, reauth func() (*app.Actor, error)) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "this server does not offer an SSE stream", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, s.svc.Cfg.MaxArtifactSize*4/3+4<<20))
	if err != nil {
		http.Error(w, "cannot read body", http.StatusBadRequest)
		return
	}
	if name := s.clientFromSession(r.Header.Get("Mcp-Session-Id")); name != "" {
		actor.Client = name
	}
	if actor.Client == "" {
		actor.Client = clientFromUA(r.UserAgent())
	}
	trimmed := bytes.TrimSpace(body)
	batch := len(trimmed) > 0 && trimmed[0] == '['
	var reqs []rpcRequest
	if batch {
		err = json.Unmarshal(trimmed, &reqs)
	} else {
		var one rpcRequest
		err = json.Unmarshal(trimmed, &one)
		reqs = []rpcRequest{one}
	}
	if err != nil {
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "parse error"}})
		return
	}
	if !batch && reqs[0].Method != "initialize" {
		var p struct {
			Meta map[string]json.RawMessage `json:"_meta"`
		}
		_ = json.Unmarshal(reqs[0].Params, &p)
		if p.Meta[metaVersion] != nil || r.Header.Get("Mcp-Protocol-Version") >= modernVersion {
			s.serveModern(w, r, actor, reauth, reqs[0], p.Meta)
			return
		}
	}
	var out []rpcResponse
	for _, req := range reqs {
		if req.Method == "" || len(req.ID) == 0 || string(req.ID) == "null" {
			continue // responses and notifications need no reply
		}
		resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
		if req.Method == "initialize" {
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
				ClientInfo      struct {
					Name  string `json:"name"`
					Title string `json:"title"`
				} `json:"clientInfo"`
			}
			_ = json.Unmarshal(req.Params, &p)
			name := clientName(p.ClientInfo.Title, p.ClientInfo.Name)
			w.Header().Set("Mcp-Session-Id", s.sessionID(name))
			version := "2025-06-18"
			if dateVersion.MatchString(p.ProtocolVersion) && p.ProtocolVersion >= "2024-11-05" {
				version = min(p.ProtocolVersion, "2025-11-25") // later revisions have no initialize
			}
			resp.Result = map[string]any{
				"protocolVersion": version,
				"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
				"serverInfo":      map[string]any{"name": "vitrine", "title": "Vitrine", "version": s.version},
				"instructions":    instructions,
			}
		} else {
			resp.Result, resp.Error = s.dispatch(r.Context(), actor, req)
		}
		out = append(out, resp)
	}
	if len(out) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if batch {
		writeRPC(w, out)
		return
	}
	writeRPC(w, out[0])
}

func writeRPC(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) dispatch(ctx context.Context, actor *app.Actor, req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		list := make([]map[string]any, 0, len(s.tools))
		for _, t := range s.tools {
			list = append(list, map[string]any{"name": t.Name, "title": t.Title, "description": t.Description,
				"inputSchema": t.Schema, "annotations": t.Annotations})
		}
		return map[string]any{"tools": list}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{Code: -32602, Message: "invalid params"}
		}
		t := s.byName[p.Name]
		if t == nil {
			return nil, &rpcError{Code: -32602, Message: "unknown tool: " + p.Name}
		}
		if len(p.Arguments) == 0 || string(p.Arguments) == "null" {
			p.Arguments = json.RawMessage("{}")
		}
		res, err := t.Handler(ctx, actor, p.Arguments)
		if err != nil {
			msg := err.Error()
			if e, ok := err.(*app.Error); ok && e.Status >= 500 {
				s.svc.Log.Error("mcp tool", "tool", p.Name, "err", err)
			} else if !ok {
				if e := app.AsError(err); e.Status < 500 {
					msg = e.Message
				} else {
					s.svc.Log.Error("mcp tool", "tool", p.Name, "err", err)
					msg = "internal error"
				}
			}
			return map[string]any{"content": []map[string]any{{"type": "text", "text": "Error: " + msg}}, "isError": true}, nil
		}
		out := map[string]any{"content": append([]map[string]any{{"type": "text", "text": res.Text}}, res.Media...)}
		if res.Structured != nil {
			out["structuredContent"] = res.Structured
		}
		return out, nil
	case "resources/list":
		return map[string]any{"resources": []any{}}, nil
	case "resources/templates/list":
		return map[string]any{"resourceTemplates": []any{}}, nil
	case "prompts/list":
		return map[string]any{"prompts": []any{}}, nil
	}
	return nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method}
}

// Session ids are self-contained (signed client name), so the server stays stateless.
func (s *Server) sessionID(client string) string {
	p := base64.RawURLEncoding.EncodeToString([]byte(client))
	return p + "." + s.mac(p)
}

func (s *Server) clientFromSession(id string) string {
	p, sig, ok := strings.Cut(id, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(s.mac(p))) {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return ""
	}
	return string(b)
}

func (s *Server) mac(p string) string {
	m := hmac.New(sha256.New, s.svc.Secret)
	m.Write([]byte("mcp-session:" + p))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))[:22]
}

var knownClients = map[string]string{
	"claude-code": "Claude Code", "claude-ai": "Claude", "claude": "Claude", "cursor": "Cursor", "vscode": "VS Code",
	"visual studio code": "VS Code", "windsurf": "Windsurf", "codex": "Codex", "zed": "Zed", "mcp-inspector": "MCP Inspector",
}

func clientName(title, name string) string {
	if title != "" {
		return clip(title, 60)
	}
	if n, ok := knownClients[strings.ToLower(name)]; ok {
		return n
	}
	return clip(name, 60)
}

func clientFromUA(ua string) string {
	l := strings.ToLower(ua)
	for _, k := range []string{"claude-code", "cursor", "codex", "windsurf", "zed"} {
		if strings.Contains(l, k) {
			return knownClients[k]
		}
	}
	return ""
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
