package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/store"
)

func (s *Server) assetJSON(tok string, a *store.Asset, u *store.User) map[string]any {
	return map[string]any{
		"id": a.ID, "url": s.svc.ContentBase(tok) + "_blob/" + a.ID, "name": a.Name, "content_type": a.ContentType,
		"size": a.Size, "created_at": time.UnixMilli(a.CreatedAt).UTC().Format(time.RFC3339), "mine": u != nil && a.OwnerID == u.ID,
	}
}

// runtimeAssets serves vitrine.assets: upload, list and delete.
func (s *Server) runtimeAssets(w http.ResponseWriter, r *http.Request, tok string, a *store.Artifact, u *store.User, segs []string) {
	ctx := r.Context()
	switch {
	case len(segs) == 1 && r.Method == http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, app.MaxAssetSize+1)
		data, err := io.ReadAll(r.Body)
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				err = &app.Error{Status: 413, Code: "too_large", Message: "the file is too large"}
			}
			writeErr(w, err)
			return
		}
		asset, err := s.svc.UploadAsset(ctx, a, u, r.URL.Query().Get("name"), r.Header.Get("Content-Type"), data)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 201, s.assetJSON(tok, asset, u))
	case len(segs) == 1 && r.Method == http.MethodGet:
		list, usage, err := s.svc.ListAssets(ctx, a, u)
		if err != nil {
			writeErr(w, err)
			return
		}
		out := make([]map[string]any, 0, len(list))
		for _, x := range list {
			out = append(out, s.assetJSON(tok, x, u))
		}
		writeJSON(w, 200, map[string]any{"assets": out, "usage": usage})
	case len(segs) == 2 && r.Method == http.MethodDelete:
		if err := s.svc.DeleteAsset(ctx, a, u, segs[1]); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		writeErr(w, app.NotFound("endpoint"))
	}
}

// serveAsset sends an uploaded file to anyone who may view the artifact.
// It runs nothing when opened directly: a strict sandbox CSP covers every type.
func (s *Server) serveAsset(w http.ResponseWriter, r *http.Request, a *store.Artifact, id string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	asset, data, err := s.store.AssetData(r.Context(), a.ID, id)
	if err != nil {
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	h := w.Header()
	co := s.cfg.ContentOrigin()
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src "+co+" data:; media-src "+co+"; style-src 'unsafe-inline'")
	h.Set("Referrer-Policy", "no-referrer")
	ct := asset.ContentType
	if strings.HasPrefix(ct, "text/") || ct == "application/json" {
		ct += "; charset=utf-8"
	}
	h.Set("Content-Type", ct)
	disposition := "inline"
	if asset.ContentType == "application/pdf" {
		// Browsers refuse to render PDFs under a sandbox: download them instead.
		disposition = "attachment"
	}
	if asset.Name != "" {
		disposition = mime.FormatMediaType(disposition, map[string]string{"filename": asset.Name})
	}
	h.Set("Content-Disposition", disposition)
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("ETag", `"`+asset.SHA+`"`)
	http.ServeContent(w, r, "", time.UnixMilli(asset.CreatedAt), bytes.NewReader(data))
}

func (s *Server) listAssets(w http.ResponseWriter, r *http.Request) error {
	list, usage, err := s.svc.ArtifactAssets(r.Context(), actorOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"assets": list, "usage": usage})
	return nil
}

func (s *Server) deleteAsset(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.RemoveAsset(r.Context(), actorOf(r), r.PathValue("id"), r.PathValue("asset")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) copyAssets(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		From  string   `json:"from"`
		IDs   []string `json:"ids"`
		Paths []string `json:"paths"`
	}
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	out, err := s.svc.CopyAssets(r.Context(), actorOf(r), r.PathValue("id"), in.From, in.IDs, in.Paths)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"assets": out})
	return nil
}

func (s *Server) copyFiles(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		BaseVersion json.RawMessage `json:"base_version"`
		From        string          `json:"from"`
		Files       []app.FileCopy  `json:"files"`
		Message     string          `json:"message"`
	}
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	a, v, err := s.svc.CopyFiles(r.Context(), actorOf(r), r.PathValue("id"), rawString(in.BaseVersion), in.From, in.Files, in.Message)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"artifact": a, "version": v})
	return nil
}
