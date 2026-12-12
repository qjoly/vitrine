package app

import (
	"context"
	"fmt"

	"github.com/qjoly/vitrine/internal/store"
)

const (
	maxCopyAssets = 10
	maxCopyFiles  = 6
)

// copySource loads an artifact to copy from. Guests may only copy from artifacts shared with them.
func (s *Service) copySource(ctx context.Context, actor *Actor, id string) (*store.Artifact, error) {
	a, role, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	if actor.User.IsGuest() && role == "viewer" && a.Visibility == "public" {
		roles, err := s.Store.ShareRoles(ctx, []string{a.ID}, actor.User.ID, actor.User.Groups)
		if err != nil {
			return nil, err
		}
		if roles[a.ID] == "" {
			return nil, NotFound("artifact")
		}
	}
	return a, nil
}

// copyTarget loads the artifact copied into: editors only, not in the trash.
func (s *Service) copyTarget(ctx context.Context, actor *Actor, id string) (*store.Artifact, error) {
	if actor.User == nil {
		return nil, Unauthorized()
	}
	a, _, err := s.Load(ctx, actor, id, "editor")
	if err != nil {
		return nil, err
	}
	if a.DeletedAt > 0 {
		return nil, BadRequest("the artifact is in the trash; restore it first")
	}
	return a, nil
}

// CopiedAsset is one asset copied into an artifact.
type CopiedAsset struct {
	ID          string `json:"id"`
	Path        string `json:"path"` // relative url to use in the page
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	FromID      string `json:"from_id,omitempty"`
	FromPath    string `json:"from_path,omitempty"`
	Existing    bool   `json:"existing"` // the destination already had this file
}

// CopyAssets copies uploaded files (by id) or published files (by path) of one artifact into
// another's assets. Blobs are shared, nothing is duplicated on disk. All or nothing.
func (s *Service) CopyAssets(ctx context.Context, actor *Actor, id, from string, ids, paths []string) ([]*CopiedAsset, error) {
	dst, err := s.copyTarget(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	n := len(ids) + len(paths)
	switch {
	case len(ids) > 0 && len(paths) > 0:
		return nil, BadRequest("give ids or paths, not both")
	case n == 0 || n > maxCopyAssets:
		return nil, BadRequest("copy 1 to %d files at a time", maxCopyAssets)
	}
	src, err := s.copySource(ctx, actor, from)
	if err != nil {
		return nil, err
	}
	if src.ID == dst.ID {
		return nil, BadRequest("the source and the destination are the same artifact")
	}
	var picked []*store.Asset
	var origins []string
	seen := map[string]bool{}
	for _, x := range append(append([]string{}, ids...), paths...) {
		if seen[x] {
			return nil, BadRequest("%q is listed twice", x)
		}
		seen[x] = true
	}
	for _, aid := range ids {
		a, err := s.Store.Asset(ctx, src.ID, aid)
		if err == store.ErrNotFound {
			return nil, NotFound("file " + aid)
		}
		if err != nil {
			return nil, err
		}
		picked, origins = append(picked, a), append(origins, aid)
	}
	if len(paths) > 0 {
		files, err := s.Store.Files(ctx, src.CurrentVersionID)
		if err != nil {
			return nil, err
		}
		byPath := map[string]*store.File{}
		for _, f := range files {
			byPath[f.Path] = f
		}
		for _, p := range paths {
			clean, err := store.CleanPath(p)
			if err != nil {
				return nil, BadRequest("%v", err)
			}
			f := byPath[clean]
			if f == nil {
				return nil, NotFound("file " + p)
			}
			t := AssetType(f.ContentType, f.Path)
			if _, ok := assetTypes[t]; !ok {
				return nil, &Error{Status: 415, Code: "unsupported_type", Message: fmt.Sprintf("%s: %q files cannot be stored as assets", p, t)}
			}
			picked = append(picked, &store.Asset{Name: cleanAssetName(f.Path), ContentType: t, Size: f.Size, SHA: f.SHA})
			origins = append(origins, clean)
		}
	}

	have, err := s.Store.ListAssets(ctx, dst.ID, "")
	if err != nil {
		return nil, err
	}
	bySHA, byID := map[string]*store.Asset{}, map[string]bool{}
	for _, a := range have {
		bySHA[a.SHA] = a
		byID[a.ID] = true
	}
	out := make([]*CopiedAsset, 0, len(picked))
	var add []*store.Asset
	var bytes int64
	for i, a := range picked {
		c := &CopiedAsset{Name: a.Name, ContentType: a.ContentType, Size: a.Size}
		if len(ids) > 0 {
			c.FromID = origins[i]
		} else {
			c.FromPath = origins[i]
		}
		if a.Size > MaxAssetSize || a.ContentType == "image/svg+xml" && a.Size > maxSVGSize {
			return nil, &Error{Status: 413, Code: "too_large", Message: fmt.Sprintf("%s is too large to copy", origins[i])}
		}
		if old := bySHA[a.SHA]; old != nil {
			c.ID, c.Existing = old.ID, true
		} else {
			// Keep the source id when free, so links copied with the page still resolve.
			nid := ""
			if len(ids) > 0 && !byID[a.ID] {
				nid = a.ID
			}
			na := &store.Asset{ID: nid, ArtifactID: dst.ID, OwnerID: actor.User.ID, Name: a.Name, ContentType: a.ContentType, Size: a.Size, SHA: a.SHA}
			add, bytes = append(add, na), bytes+a.Size
			bySHA[a.SHA] = na
			if nid != "" {
				byID[nid] = true
			}
		}
		out = append(out, c)
	}
	n0, used, err := s.Store.AssetUsage(ctx, dst.ID, "")
	if err != nil {
		return nil, err
	}
	if n0+len(add) > maxArtifactAssets || used+bytes > maxAssetStorage {
		return nil, &Error{Status: 413, Code: "too_large", Message: "the destination's file storage is full"}
	}
	if err := s.Store.AddAssets(ctx, add); err != nil {
		return nil, err
	}
	for i, c := range out {
		if c.ID == "" {
			c.ID = bySHA[picked[i].SHA].ID
		}
		c.Path = "_blob/" + c.ID
	}
	s.Audit(ctx, actor, "asset.copy", "artifact", dst.ID, dst.Title, map[string]any{"source": src.ID, "count": len(out), "new": len(add)})
	return out, nil
}

// FileCopy names a published file to copy and where to put it.
type FileCopy struct {
	FromPath string `json:"from_path"`
	As       string `json:"as"`
}

// CopyFiles copies published files of another artifact into this one as a new version.
// Entry documents are neither copied nor overwritten: fork the whole artifact instead.
func (s *Service) CopyFiles(ctx context.Context, actor *Actor, id, base, from string, files []FileCopy, message string) (*ArtifactDTO, *VersionDTO, error) {
	dst, err := s.copyTarget(ctx, actor, id)
	if err != nil {
		return nil, nil, err
	}
	if len(files) == 0 || len(files) > maxCopyFiles {
		return nil, nil, BadRequest("copy 1 to %d files at a time", maxCopyFiles)
	}
	done, err := s.liveHold(ctx, dst)
	if err != nil {
		return nil, nil, err
	}
	defer done()
	cur, err := s.Store.VersionByID(ctx, dst.CurrentVersionID)
	if err != nil {
		return nil, nil, err
	}
	src, err := s.copySource(ctx, actor, from)
	if err != nil {
		return nil, nil, err
	}
	srcV, err := s.Store.VersionByID(ctx, src.CurrentVersionID)
	if err != nil {
		return nil, nil, err
	}
	out := map[string][]byte{}
	for i, f := range files {
		fp, err := store.CleanPath(f.FromPath)
		if err != nil {
			return nil, nil, BadRequest("files[%d]: %v", i, err)
		}
		as := f.As
		if as == "" {
			as = fp
		}
		if as, err = store.CleanPath(as); err != nil {
			return nil, nil, BadRequest("files[%d]: %v", i, err)
		}
		switch {
		case fp == srcV.Entry:
			return nil, nil, BadRequest("files[%d]: %s is the source's page; fork the artifact to copy it whole", i, fp)
		case as == cur.Entry:
			return nil, nil, BadRequest("files[%d]: a copy cannot replace this artifact's page (%s)", i, as)
		case out[as] != nil:
			return nil, nil, BadRequest("files[%d]: %s is written twice", i, as)
		}
		_, data, err := s.Store.ReadFile(ctx, srcV.ID, fp)
		if err == store.ErrNotFound {
			return nil, nil, NotFound(fmt.Sprintf("files[%d]: file %s", i, fp))
		}
		if err != nil {
			return nil, nil, err
		}
		out[as] = data
	}
	if message == "" {
		message = "Copied files from " + src.Title
	}
	nv := s.newVersion(actor, out)
	nv.ArtifactID, nv.BaseVersion, nv.Message = dst.ID, base, message
	v, err := s.Store.CreateVersion(ctx, nv)
	if err != nil {
		return nil, nil, err
	}
	s.Audit(ctx, actor, "artifact.copy_files", "artifact", dst.ID, dst.Title, map[string]any{"source": src.ID, "count": len(out)})
	return s.afterVersion(ctx, actor, dst.ID, v)
}
