package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/qjoly/vitrine/internal/db"
	"github.com/qjoly/vitrine/internal/render"
)

type Version struct {
	ID         string
	ArtifactID string
	Number     int
	Label      string
	Message    string
	AuthorID   string
	Via        string
	Client     string
	Size       int64
	FileCount  int
	Entry      string
	Kind       string
	CreatedAt  int64
	DBRules    *string // JSON rules of the page database; nil when the version declares none
}

type File struct {
	Path        string
	SHA         string
	Size        int64
	ContentType string
}

// NewVersion describes a publish. Files are applied on top of the base version
// unless Replace is set.
type NewVersion struct {
	ArtifactID  string
	BaseVersion string // id or number; required once the artifact has a version
	Files       map[string][]byte
	Remove      []string
	Replace     bool
	CopyFrom    string  // version id whose manifest is copied (restore/fork)
	DBRules     *string // nil carries the rules of CopyFrom, else of the live version
	AuthorID    string
	Via         string
	Client      string
	Message     string
	Label       string
	MaxFile     int64
	MaxTotal    int64
}

// LimitError reports a size or count violation.
type LimitError struct{ Msg string }

func (e *LimitError) Error() string { return e.Msg }

// PathError reports an invalid file path.
type PathError struct{ Path, Msg string }

func (e *PathError) Error() string { return fmt.Sprintf("invalid path %q: %s", e.Path, e.Msg) }

// CleanPath normalises a relative artifact path.
func CleanPath(p string) (string, error) {
	orig := p
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	p = strings.TrimLeft(p, "/")
	c := path.Clean(p)
	switch {
	case c == "." || c == "":
		return "", &PathError{orig, "empty"}
	case c == ".." || strings.HasPrefix(c, "../"):
		return "", &PathError{orig, "escapes the artifact"}
	case len(c) > 255:
		return "", &PathError{orig, "too long"}
	case strings.HasPrefix(c, "_api/") || c == "_api" || strings.HasPrefix(c, "_blob/") || c == "_blob" || strings.HasPrefix(c, "__vitrine"):
		return "", &PathError{orig, "reserved"}
	}
	for _, r := range c {
		if unicode.IsControl(r) {
			return "", &PathError{orig, "control character"}
		}
	}
	return c, nil
}

const versionCols = `id, artifact_id, number, label, message, author_id, via, client, size, file_count, entry, kind, created_at, db_rules`

func scanVersion(r scanner) (*Version, error) {
	var v Version
	var rules sql.NullString
	err := r.Scan(&v.ID, &v.ArtifactID, &v.Number, &v.Label, &v.Message, &v.AuthorID, &v.Via, &v.Client, &v.Size, &v.FileCount, &v.Entry, &v.Kind, &v.CreatedAt, &rules)
	if err != nil {
		return nil, notFound(err)
	}
	if rules.Valid {
		v.DBRules = &rules.String
	}
	return &v, nil
}

func loadFiles(ctx context.Context, q db.Q, versionID string) ([]*File, error) {
	rows, err := q.Query(ctx, `SELECT path, blob_sha, size, content_type FROM version_files WHERE version_id = ? ORDER BY path`, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*File
	for rows.Next() {
		var f File
		if err := rows.Scan(&f.Path, &f.SHA, &f.Size, &f.ContentType); err != nil {
			return nil, err
		}
		out = append(out, &f)
	}
	return out, rows.Err()
}

func (s *Store) CreateVersion(ctx context.Context, nv *NewVersion) (*Version, error) {
	var v *Version
	err := s.DB.InTx(ctx, func(q db.Q) error {
		var err error
		v, err = createVersion(ctx, q, nv)
		return err
	})
	return v, err
}

func createVersion(ctx context.Context, q db.Q, nv *NewVersion) (*Version, error) {
	lock := ""
	if q.Dialect() == db.Postgres {
		lock = " FOR UPDATE"
	}
	var currentID string
	var count int
	if err := q.Row(ctx, `SELECT current_version_id, version_count FROM artifacts WHERE id = ?`+lock, nv.ArtifactID).Scan(&currentID, &count); err != nil {
		return nil, notFound(err)
	}
	manifest := map[string]*File{}
	var cur *Version
	if currentID != "" {
		var err error
		if cur, err = scanVersion(q.Row(ctx, `SELECT `+versionCols+` FROM versions WHERE id = ?`, currentID)); err != nil {
			return nil, err
		}
		if nv.BaseVersion != cur.ID && nv.BaseVersion != strconv.Itoa(cur.Number) {
			return nil, &ConflictError{CurrentID: cur.ID, CurrentNumber: cur.Number}
		}
		if !nv.Replace && nv.CopyFrom == "" {
			files, err := loadFiles(ctx, q, currentID)
			if err != nil {
				return nil, err
			}
			for _, f := range files {
				manifest[f.Path] = f
			}
		}
	}
	rules := nv.DBRules
	if nv.CopyFrom != "" {
		files, err := loadFiles(ctx, q, nv.CopyFrom)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			manifest[f.Path] = f
		}
		if rules == nil {
			src, err := scanVersion(q.Row(ctx, `SELECT `+versionCols+` FROM versions WHERE id = ?`, nv.CopyFrom))
			if err != nil {
				return nil, err
			}
			rules = src.DBRules
		}
	}
	if rules == nil && cur != nil {
		rules = cur.DBRules
	}
	for _, p := range nv.Remove {
		cp, err := CleanPath(p)
		if err != nil {
			return nil, err
		}
		if manifest[cp] == nil {
			return nil, &PathError{p, "no such file to remove"}
		}
		delete(manifest, cp)
	}
	blobs := map[string][]byte{}
	for p, data := range nv.Files {
		cp, err := CleanPath(p)
		if err != nil {
			return nil, err
		}
		if nv.MaxFile > 0 && int64(len(data)) > nv.MaxFile {
			return nil, &LimitError{fmt.Sprintf("%s is larger than %d bytes", cp, nv.MaxFile)}
		}
		sum := sha256.Sum256(data)
		sha := hex.EncodeToString(sum[:])
		blobs[sha] = data
		manifest[cp] = &File{Path: cp, SHA: sha, Size: int64(len(data)), ContentType: render.ContentType(cp)}
	}
	if len(manifest) == 0 {
		return nil, &LimitError{"an artifact needs at least one file"}
	}
	if len(manifest) > 2000 {
		return nil, &LimitError{"too many files (max 2000)"}
	}
	var total int64
	paths := make([]string, 0, len(manifest))
	for p, f := range manifest {
		total += f.Size
		paths = append(paths, p)
	}
	if nv.MaxTotal > 0 && total > nv.MaxTotal {
		return nil, &LimitError{fmt.Sprintf("artifact is larger than %d bytes", nv.MaxTotal)}
	}
	if currentID != "" && nv.CopyFrom == "" {
		prev, err := loadFiles(ctx, q, currentID)
		if err != nil {
			return nil, err
		}
		if sameManifest(prev, manifest) && sameRules(cur.DBRules, rules) {
			return nil, ErrNoChanges
		}
	}
	for sha, data := range blobs {
		if _, err := q.Exec(ctx, `INSERT INTO blobs (sha, size, data) VALUES (?, ?, ?) ON CONFLICT (sha) DO NOTHING`, sha, len(data), data); err != nil {
			return nil, err
		}
	}
	sort.Strings(paths)
	entry, kind := render.DetectEntry(paths)
	v := &Version{
		ID: NewID(16), ArtifactID: nv.ArtifactID, Number: count + 1, Label: truncate(nv.Label, 80), Message: truncate(nv.Message, 1000),
		AuthorID: nv.AuthorID, Via: nv.Via, Client: truncate(nv.Client, 80), Size: total, FileCount: len(manifest),
		Entry: entry, Kind: kind, CreatedAt: Now(), DBRules: rules,
	}
	if v.Via == "" {
		v.Via = "web"
	}
	var dbRules any
	if rules != nil {
		dbRules = *rules
	}
	if _, err := q.Exec(ctx, `INSERT INTO versions (`+versionCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.ID, v.ArtifactID, v.Number, v.Label, v.Message, v.AuthorID, v.Via, v.Client, v.Size, v.FileCount, v.Entry, v.Kind, v.CreatedAt, dbRules); err != nil {
		return nil, err
	}
	for _, p := range paths {
		f := manifest[p]
		if _, err := q.Exec(ctx, `INSERT INTO version_files (version_id, path, blob_sha, size, content_type) VALUES (?, ?, ?, ?, ?)`,
			v.ID, f.Path, f.SHA, f.Size, f.ContentType); err != nil {
			return nil, err
		}
	}
	if _, err := q.Exec(ctx, `UPDATE artifacts SET current_version_id = ?, version_count = ?, kind = ?, updated_at = ? WHERE id = ?`,
		v.ID, v.Number, v.Kind, v.CreatedAt, v.ArtifactID); err != nil {
		return nil, err
	}
	return v, nil
}

func sameRules(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// SetLiveDBRules replaces the rules of an artifact's live version in place.
func (s *Store) SetLiveDBRules(ctx context.Context, artifactID, rules string) error {
	_, err := s.q().Exec(ctx, `UPDATE versions SET db_rules = ? WHERE id = (SELECT current_version_id FROM artifacts WHERE id = ?)`, rules, artifactID)
	return err
}

func sameManifest(prev []*File, next map[string]*File) bool {
	if len(prev) != len(next) {
		return false
	}
	for _, f := range prev {
		n := next[f.Path]
		if n == nil || n.SHA != f.SHA {
			return false
		}
	}
	return true
}

func (s *Store) Versions(ctx context.Context, artifactID string) ([]*Version, error) {
	rows, err := s.q().Query(ctx, `SELECT `+versionCols+` FROM versions WHERE artifact_id = ? ORDER BY number DESC`, artifactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Version
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Version resolves a version by id or number within an artifact.
func (s *Store) Version(ctx context.Context, artifactID, ref string) (*Version, error) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "v")
	if n, err := strconv.Atoi(ref); err == nil {
		return scanVersion(s.q().Row(ctx, `SELECT `+versionCols+` FROM versions WHERE artifact_id = ? AND number = ?`, artifactID, n))
	}
	return scanVersion(s.q().Row(ctx, `SELECT `+versionCols+` FROM versions WHERE artifact_id = ? AND id = ?`, artifactID, ref))
}

func (s *Store) VersionByID(ctx context.Context, id string) (*Version, error) {
	return scanVersion(s.q().Row(ctx, `SELECT `+versionCols+` FROM versions WHERE id = ?`, id))
}

func (s *Store) VersionsByIDs(ctx context.Context, ids []string) (map[string]*Version, error) {
	out := map[string]*Version{}
	ids = uniq(ids)
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.q().Query(ctx, `SELECT `+versionCols+` FROM versions WHERE id IN (`+db.Placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out[v.ID] = v
	}
	return out, rows.Err()
}

func (s *Store) Files(ctx context.Context, versionID string) ([]*File, error) {
	return loadFiles(ctx, s.q(), versionID)
}

// ReadFile returns a file's metadata and bytes.
func (s *Store) ReadFile(ctx context.Context, versionID, p string) (*File, []byte, error) {
	var f File
	var data []byte
	err := s.q().Row(ctx, `SELECT vf.path, vf.blob_sha, vf.size, vf.content_type, b.data FROM version_files vf
		JOIN blobs b ON b.sha = vf.blob_sha WHERE vf.version_id = ? AND vf.path = ?`, versionID, p).
		Scan(&f.Path, &f.SHA, &f.Size, &f.ContentType, &data)
	if err != nil {
		return nil, nil, notFound(err)
	}
	return &f, data, nil
}

// ReadAll loads every file of a version.
func (s *Store) ReadAll(ctx context.Context, versionID string) (map[string][]byte, error) {
	rows, err := s.q().Query(ctx, `SELECT vf.path, b.data FROM version_files vf JOIN blobs b ON b.sha = vf.blob_sha WHERE vf.version_id = ?`, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]byte{}
	for rows.Next() {
		var p string
		var data []byte
		if err := rows.Scan(&p, &data); err != nil {
			return nil, err
		}
		out[p] = data
	}
	return out, rows.Err()
}

// GCBlobs deletes blobs no version or asset references.
func (s *Store) GCBlobs(ctx context.Context) error {
	_, err := s.q().Exec(ctx, `DELETE FROM blobs WHERE NOT EXISTS (SELECT 1 FROM version_files vf WHERE vf.blob_sha = blobs.sha)
		AND NOT EXISTS (SELECT 1 FROM assets a WHERE a.blob_sha = blobs.sha)`)
	return err
}
