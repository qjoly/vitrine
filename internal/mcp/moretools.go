package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/render"
)

const maxReadPaths = 32

// moreTools: files of a version, following, favorites and spaces.
func (s *Server) moreTools() []*tool {
	svc := s.svc
	return []*tool{
		{
			Name: "list_files", Title: "List artifact files",
			Description: "List the files of a version (default: the live one) with path, size, content_type and sha256, and which one is the entry document.",
			Schema:      obj(props{"id": str("Artifact id."), "version": str("Version number or id; defaults to the live version.")}, "id"),
			Annotations: readOnly,
			Handler: bind(func(ctx context.Context, a *app.Actor, in struct {
				ID      string          `json:"id"`
				Version json.RawMessage `json:"version"`
			}) (*result, error) {
				svc.LiveFlush(ctx, a, in.ID, rawString(in.Version))
				v, err := svc.Version(ctx, a, in.ID, rawString(in.Version))
				if err != nil {
					return nil, err
				}
				out := map[string]any{"version": map[string]any{"id": v.ID, "number": v.Number}, "entry": v.Entry, "files": v.Files}
				return jsonResult(out, fmt.Sprintf("%d files in v%d.", len(v.Files), v.Number)), nil
			}),
		},
		{
			Name: "read_file", Title: "Read artifact files",
			Description: "Read a file of a version by path: text comes back as text (offset/limit count lines), pictures as images, other files as a base64 resource up to max_bytes. " +
				"With paths instead, read 1 to 32 files whole, 4 MB in all, each as a resource. Use read_artifact to copy old_text for edit_artifact.",
			Schema: obj(props{
				"id":          str("Artifact id."),
				"path":        str("File path, from list_files."),
				"paths":       map[string]any{"type": "array", "minItems": 1, "maxItems": maxReadPaths, "items": map[string]any{"type": "string"}, "description": "Several paths, in place of path."},
				"version":     str("Version number or id; defaults to the live version."),
				"offset":      num("Text: first line to return (1-based)."),
				"limit":       num("Text: number of lines to return."),
				"max_bytes":   num("Other files: largest size to return, default 1 MB, at most 4 MB."),
				"byte_offset": num("Other files: read in base64 parts from this byte (0 first), then each answer's next_byte_offset."),
			}, "id"),
			Annotations: readOnly,
			Handler: bind(func(ctx context.Context, a *app.Actor, in struct {
				ID       string          `json:"id"`
				Path     string          `json:"path"`
				Paths    []string        `json:"paths"`
				Version  json.RawMessage `json:"version"`
				Offset   int             `json:"offset"`
				Limit    int             `json:"limit"`
				MaxBytes int64           `json:"max_bytes"`
				Offset64 *int64          `json:"byte_offset"`
			}) (*result, error) {
				ref := rawString(in.Version)
				svc.LiveFlush(ctx, a, in.ID, ref)
				if len(in.Paths) == 0 {
					f, data, v, err := svc.ReadFile(ctx, a, in.ID, ref, in.Path)
					if err != nil {
						return nil, err
					}
					if !render.IsText(f.ContentType) {
						return assetResult(in.ID+"/"+f.Path, f.Path, f.ContentType, f.SHA, data, in.Offset64, in.MaxBytes)
					}
					return textLines(f.Path, v.Number, v.ID, data, in.Offset, in.Limit), nil
				}
				if len(in.Paths) > maxReadPaths || in.Path != "" {
					return nil, app.BadRequest("give path, or 1 to %d paths", maxReadPaths)
				}
				var total int
				var media []map[string]any
				var listed []string
				for _, p := range in.Paths {
					f, data, v, err := svc.ReadFile(ctx, a, in.ID, ref, p)
					if err != nil {
						return nil, err
					}
					if total += len(data); total > maxAssetRead {
						return nil, app.BadRequest("these files are more than 4 MB together: read fewer at a time")
					}
					res := map[string]any{"uri": fmt.Sprintf("vitrine://artifact/%s/v%d/%s", in.ID, v.Number, f.Path), "mimeType": f.ContentType}
					if render.IsText(f.ContentType) {
						res["text"] = string(data)
					} else {
						res["blob"] = base64.StdEncoding.EncodeToString(data)
					}
					media = append(media, map[string]any{"type": "resource", "resource": res})
					listed = append(listed, fmt.Sprintf("%s (%s, %d bytes)", f.Path, f.ContentType, f.Size))
				}
				return &result{Text: fmt.Sprintf("%d files: %s", len(listed), strings.Join(listed, ", ")), Media: media}, nil
			}),
		},
		{
			Name: "follow_artifact", Title: "Follow an artifact",
			Description: "Follow an artifact to be notified of its new comments and versions (in Vitrine, and by email or webhook as the user set up). " +
				"following: false mutes it. Owners follow their artifacts until they unfollow. Only when the user asks.",
			Schema:      obj(props{"id": str("Artifact id."), "following": boolean("Default true; false unfollows.")}, "id"),
			Annotations: writes,
			Handler: bind(func(ctx context.Context, a *app.Actor, in struct {
				ID        string `json:"id"`
				Following *bool  `json:"following"`
			}) (*result, error) {
				on := in.Following == nil || *in.Following
				if err := svc.SetFollowing(ctx, a, in.ID, on); err != nil {
					return nil, err
				}
				return jsonResult(map[string]any{"following": on}, ""), nil
			}),
		},
		{
			Name: "favorite_artifact", Title: "Favorite an artifact",
			Description: "Add an artifact to the user's Favorites so they find it again; nobody else sees the list and nothing else changes. favorite: false removes it. Only when the user asks.",
			Schema:      obj(props{"id": str("Artifact id."), "favorite": boolean("Default true; false removes it.")}, "id"),
			Annotations: writes,
			Handler: bind(func(ctx context.Context, a *app.Actor, in struct {
				ID       string `json:"id"`
				Favorite *bool  `json:"favorite"`
			}) (*result, error) {
				on := in.Favorite == nil || *in.Favorite
				if err := svc.SetFavorite(ctx, a, in.ID, on); err != nil {
					return nil, err
				}
				return jsonResult(map[string]any{"favorite": on}, ""), nil
			}),
		},
		{
			Name: "list_spaces", Title: "List spaces",
			Description: "List the team spaces the user belongs to (admins see all), with their role in each. Members of a space get access to every artifact in it: viewer, editor, or manager (editor on artifacts, and manages members). " +
				"Use a space id with publish_artifact `space` or list_artifacts `space`.",
			Schema:      obj(props{}),
			Annotations: readOnly,
			Handler: bind(func(ctx context.Context, a *app.Actor, _ struct{}) (*result, error) {
				spaces, err := svc.Spaces(ctx, a)
				if err != nil {
					return nil, err
				}
				out := make([]map[string]any, 0, len(spaces))
				for _, sp := range spaces {
					m := map[string]any{"id": sp.ID, "name": sp.Name, "role": sp.Role}
					if sp.Description != "" {
						m["description"] = sp.Description
					}
					if sp.Icon != "" {
						m["icon"] = sp.Icon
					}
					out = append(out, m)
				}
				if len(out) == 0 {
					return &result{Text: "The user is in no space."}, nil
				}
				return jsonResult(out, ""), nil
			}),
		},
	}
}
