package app

import (
	"context"
	"errors"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/qjoly/vitrine/internal/render"
	"github.com/qjoly/vitrine/internal/store"
	"github.com/qjoly/vitrine/internal/visual"
)

// VisualEdit applies the visual editor's changes to the live version, as one new version.
func (s *Service) VisualEdit(ctx context.Context, actor *Actor, id, base string, ops []visual.Op, message string) (*ArtifactDTO, *VersionDTO, error) {
	a, _, err := s.Load(ctx, actor, id, "editor")
	if err != nil {
		return nil, nil, err
	}
	if a.DeletedAt > 0 {
		return nil, nil, BadRequest("the artifact is in the trash; restore it first")
	}
	if len(ops) == 0 || len(ops) > visual.MaxOps {
		return nil, nil, BadRequest("send 1 to %d changes", visual.MaxOps)
	}
	done, err := s.liveHold(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	defer done()
	cur, err := s.Store.VersionByID(ctx, a.CurrentVersionID)
	if err != nil {
		return nil, nil, err
	}
	if base != cur.ID && base != strconv.Itoa(cur.Number) {
		return nil, nil, &store.ConflictError{CurrentID: cur.ID, CurrentNumber: cur.Number}
	}
	files := map[string][]byte{}
	for _, op := range ops {
		if _, ok := files[op.File]; ok {
			continue
		}
		if len(files) == visual.MaxFiles {
			return nil, nil, BadRequest("at most %d pages can change at once", visual.MaxFiles)
		}
		if !visual.Editable(op.File) {
			return nil, nil, BadRequest("%q is not an HTML or Markdown page", op.File)
		}
		f, data, err := s.Store.ReadFile(ctx, cur.ID, op.File)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil, BadRequest("%q is not a page of this version", op.File)
		}
		if err != nil {
			return nil, nil, err
		}
		if !render.IsText(f.ContentType) {
			return nil, nil, BadRequest("%q is not a text file", op.File)
		}
		files[op.File] = data
	}
	changed, err := visual.Apply(files, ops)
	if errors.Is(err, visual.ErrStale) {
		return nil, nil, &Error{Status: http.StatusConflict, Code: "conflict", Message: "the page changed since editing began; reload it",
			Extra: map[string]any{"current_version": map[string]any{"id": cur.ID, "number": cur.Number}}}
	}
	if err != nil {
		return nil, nil, BadRequest("%v", err)
	}
	if len(changed) == 0 {
		return nil, nil, BadRequest("no changes: the page would stay the same")
	}
	if message == "" {
		message = "Visual edits"
	}
	nv := s.newVersion(actor, changed)
	nv.ArtifactID, nv.BaseVersion, nv.Message = a.ID, cur.ID, clip(message, 500)
	v, err := s.Store.CreateVersion(ctx, nv)
	if err != nil {
		return nil, nil, err
	}
	return s.afterVersion(ctx, actor, a.ID, v)
}

// VisualPreview renders a Markdown block's new source for the editor, checked as a save would be.
func (s *Service) VisualPreview(ctx context.Context, c *ViewClaims, a *store.Artifact, u *store.User, file string, start, end int, markdown string) (string, error) {
	if !c.X || !s.CanVisualEdit(ctx, a, u) {
		return "", Forbidden("open the page in edit mode first")
	}
	if strings.ToLower(path.Ext(file)) != ".md" {
		return "", BadRequest("only Markdown blocks have a preview")
	}
	_, data, err := s.Store.ReadFile(ctx, c.V, file)
	if errors.Is(err, store.ErrNotFound) {
		return "", NotFound("file " + file)
	}
	if err != nil {
		return "", err
	}
	out, err := visual.PreviewMarkdown(data, start, end, markdown)
	if err != nil {
		return "", BadRequest("%v", err)
	}
	return out, nil
}

// CanVisualEdit reports whether a view token may serve the annotated page: editors only, still.
func (s *Service) CanVisualEdit(ctx context.Context, a *store.Artifact, u *store.User) bool {
	if u == nil {
		return false
	}
	role, err := s.Role(ctx, a, &Actor{User: u})
	return err == nil && rank(role) >= rank("editor") && s.DemoPublic(a, u) == nil
}
