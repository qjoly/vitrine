package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/qjoly/vitrine/internal/render"
	"github.com/qjoly/vitrine/internal/store"
)

// ViewClaims authorise one viewer to load one pinned version on the content origin.
type ViewClaims struct {
	A string `json:"a"`           // artifact id
	V string `json:"v"`           // version id
	U string `json:"u,omitempty"` // user id, empty when anonymous
	E int64  `json:"e"`           // expiry, unix seconds
	M bool   `json:"m,omitempty"` // embeddable anywhere
	L bool   `json:"l,omitempty"` // shows unsaved live edits (editors only)
	X bool   `json:"x,omitempty"` // marks pages for the visual editor (editors only)
}

var b64 = base64.RawURLEncoding

func (s *Service) sign(payload []byte) string {
	mac := hmac.New(sha256.New, s.Secret)
	mac.Write([]byte("view:"))
	mac.Write(payload)
	return b64.EncodeToString(mac.Sum(nil))
}

func (s *Service) SignView(c ViewClaims) string {
	p, _ := json.Marshal(c)
	return b64.EncodeToString(p) + "." + s.sign(p)
}

var errBadToken = errors.New("invalid or expired link")

func (s *Service) VerifyView(tok string) (*ViewClaims, error) {
	body, sig, ok := strings.Cut(tok, ".")
	if !ok {
		return nil, errBadToken
	}
	p, err := b64.DecodeString(body)
	if err != nil {
		return nil, errBadToken
	}
	if !hmac.Equal([]byte(sig), []byte(s.sign(p))) {
		return nil, errBadToken
	}
	var c ViewClaims
	if json.Unmarshal(p, &c) != nil || c.E < time.Now().Unix() {
		return nil, errBadToken
	}
	return &c, nil
}

// ContentBase returns the content-origin URL for a token, ending with "/".
func (s *Service) ContentBase(tok string) string {
	return s.Cfg.ContentURL.String() + "/c/" + tok + "/"
}

// ViewURL issues a signed iframe URL for a version (live version when ref is empty) and counts the view.
// draft adds unsaved live edits to the live version, for editors.
func (s *Service) ViewURL(ctx context.Context, actor *Actor, id, ref string, embed, draft bool) (string, time.Time, error) {
	return s.viewURL(ctx, actor, id, ref, embed, draft, true)
}

// PreviewURL is ViewURL for card thumbnails: scrolling past a card is not a view.
func (s *Service) PreviewURL(ctx context.Context, actor *Actor, id string) (string, time.Time, error) {
	return s.viewURL(ctx, actor, id, "", false, false, false)
}

func (s *Service) viewURL(ctx context.Context, actor *Actor, id, ref string, embed, draft, record bool) (string, time.Time, error) {
	a, v, err := s.ResolveVersion(ctx, actor, id, ref)
	if err != nil {
		return "", time.Time{}, err
	}
	if embed && a.Visibility != "public" {
		embed = false
	}
	if draft {
		role, err := s.Role(ctx, a, actor)
		draft = err == nil && rank(role) >= rank("editor") && v.ID == a.CurrentVersionID && !embed
	}
	exp := time.Now().Add(s.Cfg.ViewTokenTTL)
	tok := s.SignView(ViewClaims{A: a.ID, V: v.ID, U: actor.UserID(), E: exp.Unix(), M: embed, L: draft})
	if record && actor.User != nil {
		_ = s.Store.RecordView(ctx, actor.User.ID, a.ID)
	}
	return s.ContentBase(tok), exp, nil
}

// EditViewURL issues an iframe URL serving the live version marked for the visual editor.
// ref must name the live version, so the editor's changes and the server agree on the source.
func (s *Service) EditViewURL(ctx context.Context, actor *Actor, id, ref string) (string, time.Time, *store.Version, error) {
	a, _, err := s.Load(ctx, actor, id, "editor")
	if err != nil {
		return "", time.Time{}, nil, err
	}
	if a.DeletedAt > 0 {
		return "", time.Time{}, nil, BadRequest("the artifact is in the trash; restore it first")
	}
	if a.Kind != render.KindHTML && a.Kind != render.KindMarkdown && a.Kind != render.KindCanvas {
		return "", time.Time{}, nil, BadRequest("only HTML and Markdown pages can be edited visually")
	}
	cur, err := s.Store.VersionByID(ctx, a.CurrentVersionID)
	if err != nil {
		return "", time.Time{}, nil, err
	}
	if ref != "" && ref != cur.ID && ref != strconv.Itoa(cur.Number) {
		return "", time.Time{}, nil, &store.ConflictError{CurrentID: cur.ID, CurrentNumber: cur.Number}
	}
	exp := time.Now().Add(s.Cfg.ViewTokenTTL)
	tok := s.SignView(ViewClaims{A: a.ID, V: cur.ID, U: actor.UserID(), E: exp.Unix(), X: true})
	return s.ContentBase(tok), exp, cur, nil
}

// CheckView re-validates access for a token so revocations apply immediately.
func (s *Service) CheckView(ctx context.Context, c *ViewClaims) (*store.Artifact, *store.User, error) {
	a, err := s.Store.Artifact(ctx, c.A)
	if err != nil {
		return nil, nil, NotFound("artifact")
	}
	actor := &Actor{}
	if c.U != "" {
		u, err := s.Store.User(ctx, c.U)
		if err != nil || u.Disabled {
			return nil, nil, Forbidden("access revoked")
		}
		actor.User = u
	}
	role, err := s.Role(ctx, a, actor)
	if err != nil {
		return nil, nil, err
	}
	if role == "" {
		return nil, nil, Forbidden("access revoked")
	}
	return a, actor.User, nil
}
