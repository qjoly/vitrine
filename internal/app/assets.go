package app

import (
	"context"
	"fmt"
	"mime"
	"path"
	"strings"
	"unicode"

	"github.com/qjoly/vitrine/internal/store"
)

// Files pages upload at run time (vitrine.assets), outside versions.
const (
	MaxAssetSize       = 32 << 20
	maxSVGSize         = 2 << 20
	maxArtifactAssets  = 1000
	maxAssetStorage    = 200 << 20 // per artifact
	maxViewerAssetData = 50 << 20  // per uploader without edit rights, per artifact
)

// assetTypes lists what pages may upload; true means edit rights are needed (code).
var assetTypes = map[string]bool{
	"image/png": false, "image/jpeg": false, "image/gif": false, "image/webp": false, "image/avif": false, "image/svg+xml": false,
	"video/mp4": false, "video/webm": false, "video/quicktime": false,
	"audio/mpeg": false, "audio/ogg": false, "audio/wav": false, "audio/webm": false, "audio/mp4": false,
	"application/pdf": false,
	"font/woff":       false, "font/woff2": false, "font/ttf": false, "font/otf": false,
	"text/plain": false, "text/csv": false, "text/markdown": false, "application/json": false,
	"text/css": true, "text/javascript": true,
}

var typeAliases = map[string]string{
	"image/jpg": "image/jpeg", "text/x-markdown": "text/markdown", "application/javascript": "text/javascript",
	"application/x-javascript": "text/javascript", "audio/mp3": "audio/mpeg", "audio/x-wav": "audio/wav",
	"audio/wave": "audio/wav", "application/font-woff": "font/woff", "application/x-font-ttf": "font/ttf",
	"application/x-font-otf": "font/otf", "text/x-csv": "text/csv", "application/csv": "text/csv",
}

var extTypes = map[string]string{
	".md": "text/markdown", ".markdown": "text/markdown", ".csv": "text/csv", ".txt": "text/plain", ".json": "application/json",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".svg": "image/svg+xml", ".mp4": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
	".mp3": "audio/mpeg", ".ogg": "audio/ogg", ".wav": "audio/wav", ".m4a": "audio/mp4", ".pdf": "application/pdf",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf", ".css": "text/css", ".js": "text/javascript",
}

// AssetType normalises a declared type, falling back to the file name when it says nothing.
func AssetType(declared, name string) string {
	t, _, _ := mime.ParseMediaType(declared)
	t = strings.ToLower(t)
	if a, ok := typeAliases[t]; ok {
		t = a
	}
	if t == "" || t == "application/octet-stream" {
		t = extTypes[strings.ToLower(path.Ext(name))]
	}
	return t
}

func cleanAssetName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	return clip(strings.TrimSpace(name), 200)
}

func canEdit(ctx context.Context, s *Service, a *store.Artifact, u *store.User) bool {
	role, _ := s.Role(ctx, a, &Actor{User: u})
	return rank(role) >= rank("editor")
}

// UploadAsset stores a file uploaded by a page. Viewers may upload too, within their own quota.
func (s *Service) UploadAsset(ctx context.Context, a *store.Artifact, u *store.User, name, contentType string, data []byte) (*store.Asset, error) {
	if u == nil {
		return nil, &Error{Status: 401, Code: "unauthorized", Message: "sign in to upload files"}
	}
	if err := s.DemoPublic(a, u); err != nil {
		return nil, err
	}
	name = cleanAssetName(name)
	t := AssetType(contentType, name)
	code, ok := assetTypes[t]
	editor := canEdit(ctx, s, a, u)
	switch {
	case !ok:
		return nil, &Error{Status: 415, Code: "unsupported_type", Message: fmt.Sprintf("%q files cannot be uploaded", t)}
	case code && !editor:
		return nil, &Error{Status: 415, Code: "unsupported_type", Message: "only editors can upload CSS or JavaScript"}
	case len(data) == 0:
		return nil, BadRequest("the file is empty")
	case len(data) > MaxAssetSize, t == "image/svg+xml" && len(data) > maxSVGSize:
		return nil, &Error{Status: 413, Code: "too_large", Message: "the file is too large"}
	}
	n, used, err := s.Store.AssetUsage(ctx, a.ID, "")
	if err != nil {
		return nil, err
	}
	if n >= maxArtifactAssets || used+int64(len(data)) > maxAssetStorage {
		return nil, &Error{Status: 413, Code: "too_large", Message: "this artifact's file storage is full"}
	}
	if !editor {
		if _, mine, err := s.Store.AssetUsage(ctx, a.ID, u.ID); err != nil {
			return nil, err
		} else if mine+int64(len(data)) > maxViewerAssetData {
			return nil, &Error{Status: 413, Code: "too_large", Message: "your file storage for this artifact is full"}
		}
	}
	asset := &store.Asset{ArtifactID: a.ID, OwnerID: u.ID, Name: name, ContentType: t}
	if err := s.Store.CreateAsset(ctx, asset, data); err != nil {
		return nil, err
	}
	s.Audit(ctx, &Actor{User: u}, "asset.upload", "artifact", a.ID, name, map[string]any{"asset": asset.ID, "size": asset.Size, "type": t})
	return asset, nil
}

// AssetUsage is what a viewer's list covers.
type AssetUsage struct {
	Count    int   `json:"count"`
	Bytes    int64 `json:"bytes"`
	MaxBytes int64 `json:"max_bytes"`
}

// ListAssets returns every asset to editors and their own to others.
func (s *Service) ListAssets(ctx context.Context, a *store.Artifact, u *store.User) ([]*store.Asset, *AssetUsage, error) {
	if u == nil {
		return nil, nil, &Error{Status: 401, Code: "unauthorized", Message: "sign in to list files"}
	}
	owner, max := u.ID, int64(maxViewerAssetData)
	if canEdit(ctx, s, a, u) {
		owner, max = "", maxAssetStorage
	}
	list, err := s.Store.ListAssets(ctx, a.ID, owner)
	if err != nil {
		return nil, nil, err
	}
	n, used, err := s.Store.AssetUsage(ctx, a.ID, owner)
	return list, &AssetUsage{Count: n, Bytes: used, MaxBytes: max}, err
}

// DeleteAsset removes an asset for good: editors any, others their own.
func (s *Service) DeleteAsset(ctx context.Context, a *store.Artifact, u *store.User, id string) error {
	if u == nil {
		return &Error{Status: 401, Code: "unauthorized", Message: "sign in to delete files"}
	}
	if err := s.DemoPublic(a, u); err != nil {
		return err
	}
	asset, err := s.Store.Asset(ctx, a.ID, id)
	if err == store.ErrNotFound {
		return NotFound("file")
	}
	if err != nil {
		return err
	}
	if asset.OwnerID != u.ID && !canEdit(ctx, s, a, u) {
		return Forbidden("you can only delete your own files")
	}
	if err := s.Store.DeleteAsset(ctx, a.ID, id); err != nil {
		return err
	}
	s.Audit(ctx, &Actor{User: u}, "asset.delete", "artifact", a.ID, asset.Name, map[string]any{"asset": id})
	return nil
}

// AssetDTO is an uploaded file as the Vitrine UI lists it.
type AssetDTO struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	ContentType string   `json:"content_type"`
	Size        int64    `json:"size"`
	CreatedAt   string   `json:"created_at"`
	UploadedBy  *UserRef `json:"uploaded_by"`
}

// ArtifactAssets lists uploaded files for the artifact's data panel.
func (s *Service) ArtifactAssets(ctx context.Context, actor *Actor, id string) ([]*AssetDTO, *AssetUsage, error) {
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, nil, err
	}
	list, usage, err := s.ListAssets(ctx, a, actor.User)
	if err != nil {
		return nil, nil, err
	}
	var uids []string
	for _, x := range list {
		uids = append(uids, x.OwnerID)
	}
	users, err := s.Store.UsersByIDs(ctx, uids)
	if err != nil {
		return nil, nil, err
	}
	out := make([]*AssetDTO, 0, len(list))
	for _, x := range list {
		d := &AssetDTO{ID: x.ID, Name: x.Name, ContentType: x.ContentType, Size: x.Size, CreatedAt: ts(x.CreatedAt)}
		if u := users[x.OwnerID]; u != nil {
			r := refFor(actor, u)
			d.UploadedBy = &r
		}
		out = append(out, d)
	}
	return out, usage, nil
}

// RemoveAsset deletes an uploaded file from the Vitrine UI.
func (s *Service) RemoveAsset(ctx context.Context, actor *Actor, id, assetID string) error {
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return err
	}
	return s.DeleteAsset(ctx, a, actor.User, assetID)
}

// AddAssets uploads files to an artifact on behalf of an editor (MCP). It stops at the first refusal.
func (s *Service) AddAssets(ctx context.Context, actor *Actor, id string, files []NamedFile) ([]*store.Asset, error) {
	a, _, err := s.Load(ctx, actor, id, "editor")
	if err != nil {
		return nil, err
	}
	if a.DeletedAt > 0 {
		return nil, BadRequest("the artifact is in the trash; restore it first")
	}
	var out []*store.Asset
	for i, f := range files {
		asset, err := s.UploadAsset(ctx, a, actor.User, f.Name, "", f.Data)
		if err != nil {
			e := AsError(err)
			e.Message = fmt.Sprintf("files[%d] (%s): %s", i, f.Name, e.Message)
			if len(out) > 0 {
				e.Message += fmt.Sprintf("; the %d files before it were stored", len(out))
			}
			return out, e
		}
		out = append(out, asset)
	}
	return out, nil
}

type NamedFile struct {
	Name string
	Data []byte
}

// ReadAsset returns an uploaded file to anyone who may view the artifact, as its page would.
func (s *Service) ReadAsset(ctx context.Context, actor *Actor, id, assetID string) (*store.Asset, []byte, error) {
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, nil, err
	}
	asset, data, err := s.Store.AssetData(ctx, a.ID, assetID)
	if err == store.ErrNotFound {
		return nil, nil, NotFound("file")
	}
	return asset, data, err
}
