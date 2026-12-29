package store

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/qjoly/vitrine/internal/db"
)

type Artifact struct {
	ID               string
	OwnerID          string
	Title            string
	Description      string
	Icon             string
	Tags             []string
	Visibility       string
	IsTemplate       bool
	Kind             string
	CurrentVersionID string
	VersionCount     int
	ForkedFrom       string
	SpaceID          string // "" when personal
	CreatedAt        int64
	UpdatedAt        int64
	DeletedAt        int64
}

const artifactCols = `a.id, a.owner_id, a.title, a.description, a.icon, a.tags_json, a.visibility, a.is_template, a.kind,
	a.current_version_id, a.version_count, a.forked_from, COALESCE(a.space_id, ''), a.created_at, a.updated_at, a.deleted_at`

func scanArtifact(r scanner) (*Artifact, error) {
	var a Artifact
	var tags string
	var tpl int
	err := r.Scan(&a.ID, &a.OwnerID, &a.Title, &a.Description, &a.Icon, &tags, &a.Visibility, &tpl, &a.Kind,
		&a.CurrentVersionID, &a.VersionCount, &a.ForkedFrom, &a.SpaceID, &a.CreatedAt, &a.UpdatedAt, &a.DeletedAt)
	if err != nil {
		return nil, notFound(err)
	}
	a.Tags = parseList(tags)
	a.IsTemplate = tpl == 1
	return &a, nil
}

func insertArtifact(ctx context.Context, q db.Q, a *Artifact) error {
	now := Now()
	if a.ID == "" {
		a.ID = NewID(10)
	}
	a.CreatedAt, a.UpdatedAt = now, now
	if a.Visibility == "" {
		a.Visibility = "private"
	}
	_, err := q.Exec(ctx, `INSERT INTO artifacts (id, owner_id, title, description, icon, tags_json, visibility, is_template, kind, forked_from, space_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.OwnerID, a.Title, a.Description, a.Icon, jsonList(a.Tags), a.Visibility, boolInt(a.IsTemplate), KindOrHTML(a.Kind), a.ForkedFrom, nullable(a.SpaceID), a.CreatedAt, a.UpdatedAt)
	return err
}

func KindOrHTML(k string) string {
	if k == "" {
		return "html"
	}
	return k
}

// CreateArtifact inserts the artifact and its first version atomically.
func (s *Store) CreateArtifact(ctx context.Context, a *Artifact, nv *NewVersion) (*Version, error) {
	var v *Version
	err := s.DB.InTx(ctx, func(q db.Q) error {
		if err := insertArtifact(ctx, q, a); err != nil {
			return err
		}
		nv.ArtifactID = a.ID
		var err error
		if v, err = createVersion(ctx, q, nv); err != nil {
			return err
		}
		if a.ForkedFrom != "" {
			// Uploaded files come along with their ids; the forker owns the copies.
			_, err = q.Exec(ctx, `INSERT INTO assets (`+assetCols+`)
				SELECT id, ?, ?, name, content_type, size, blob_sha, created_at FROM assets WHERE artifact_id = ?`, a.ID, a.OwnerID, a.ForkedFrom)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	a.CurrentVersionID, a.VersionCount, a.Kind = v.ID, 1, v.Kind
	return v, nil
}

func (s *Store) Artifact(ctx context.Context, id string) (*Artifact, error) {
	return scanArtifact(s.q().Row(ctx, `SELECT `+artifactCols+` FROM artifacts a WHERE a.id = ?`, id))
}

func (s *Store) UpdateArtifact(ctx context.Context, a *Artifact) error {
	a.UpdatedAt = Now()
	_, err := s.q().Exec(ctx, `UPDATE artifacts SET title = ?, description = ?, icon = ?, tags_json = ?, visibility = ?, is_template = ?, owner_id = ?, updated_at = ? WHERE id = ?`,
		a.Title, a.Description, a.Icon, jsonList(a.Tags), a.Visibility, boolInt(a.IsTemplate), a.OwnerID, a.UpdatedAt, a.ID)
	return err
}

func (s *Store) SetDeleted(ctx context.Context, id string, deleted bool) error {
	at := int64(0)
	if deleted {
		at = Now()
	}
	_, err := s.q().Exec(ctx, `UPDATE artifacts SET deleted_at = ? WHERE id = ?`, at, id)
	return err
}

// PurgeArtifact deletes an artifact for good; orphan blobs go with the next GC.
func (s *Store) PurgeArtifact(ctx context.Context, id string) error {
	return s.DB.InTx(ctx, func(q db.Q) error {
		for _, stmt := range []string{
			`DELETE FROM version_files WHERE version_id IN (SELECT id FROM versions WHERE artifact_id = ?)`,
			`DELETE FROM versions WHERE artifact_id = ?`,
			`DELETE FROM comments WHERE artifact_id = ?`,
			`DELETE FROM kv WHERE artifact_id = ?`,
			`DELETE FROM db_docs WHERE artifact_id = ?`,
			`DELETE FROM db_leases WHERE artifact_id = ?`,
			`DELETE FROM artifact_shares WHERE artifact_id = ?`,
			`DELETE FROM favorites WHERE artifact_id = ?`,
			`DELETE FROM artifact_views WHERE artifact_id = ?`,
			`DELETE FROM artifacts WHERE id = ?`,
		} {
			if _, err := q.Exec(ctx, stmt, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// PurgeTrash permanently removes artifacts trashed before the cutoff.
func (s *Store) PurgeTrash(ctx context.Context, before int64) error {
	rows, err := s.q().Query(ctx, `SELECT id FROM artifacts WHERE deleted_at > 0 AND deleted_at < ?`, before)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := s.PurgeArtifact(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

type ListParams struct {
	UserID string
	Groups []string
	Guest  bool
	Filter string // all | mine | shared | org | favorites | recent | templates | trash
	Query  string
	Tag    string
	Space  string // "" any, "none" personal only, or a space id
	Sort   string // updated | created | title
	Limit  int
	Offset int
}

func shareMatch(userID string, groups []string) (string, []any) {
	cond := `(s.principal_type = 'user' AND s.principal = ?)`
	args := []any{userID}
	if len(groups) > 0 {
		cond += ` OR (s.principal_type = 'group' AND s.principal IN (` + db.Placeholders(len(groups)) + `))`
		for _, g := range groups {
			args = append(args, g)
		}
	}
	return `EXISTS (SELECT 1 FROM artifact_shares s WHERE s.artifact_id = a.id AND (` + cond + `))`, args
}

// memberMatch is shareMatch or membership of the artifact's space.
func memberMatch(userID string, groups []string) (string, []any) {
	share, args := shareMatch(userID, groups)
	cond, cargs := principalCond("m.", userID, groups)
	return `(` + share + ` OR EXISTS (SELECT 1 FROM space_members m WHERE m.space_id = a.space_id AND ` + cond + `))`, append(args, cargs...)
}

// ListArtifacts returns one page plus whether more rows exist.
func (s *Store) ListArtifacts(ctx context.Context, p ListParams) ([]*Artifact, bool, error) {
	var where []string
	var args []any
	join := ""
	order := "a.updated_at DESC"
	switch p.Sort {
	case "created":
		order = "a.created_at DESC"
	case "title":
		order = "LOWER(a.title) ASC"
	}
	share, shareArgs := shareMatch(p.UserID, p.Groups)
	member, memberArgs := memberMatch(p.UserID, p.Groups)
	access := `(a.owner_id = ? OR a.visibility IN ('org', 'public') OR ` + member + `)`
	if p.Guest {
		access = `(a.owner_id = ? OR ` + member + `)`
	}
	accessArgs := append([]any{p.UserID}, memberArgs...)

	switch p.Filter {
	case "mine":
		where, args = append(where, "a.owner_id = ?"), append(args, p.UserID)
	case "shared":
		where = append(where, "a.owner_id <> ?", "a.is_template = 0", share)
		args = append(append(args, p.UserID), shareArgs...)
	case "org":
		// Includes the viewer's own: Explore lists everything published to the organization.
		where = append(where, "a.is_template = 0", "a.visibility IN ('org', 'public')")
		if p.Guest {
			where = append(where, "1 = 0")
		}
	case "favorites":
		join = "JOIN favorites f ON f.artifact_id = a.id AND f.user_id = ?"
		args = append(args, p.UserID)
		where, args = append(where, access), append(args, accessArgs...)
		order = "f.created_at DESC"
	case "recent":
		// Templates are started from, not returned to.
		join = "JOIN artifact_views v ON v.artifact_id = a.id AND v.user_id = ?"
		args = append(args, p.UserID)
		where, args = append(where, "a.is_template = 0", access), append(args, accessArgs...)
		order = "v.viewed_at DESC"
	case "templates":
		where, args = append(where, "a.is_template = 1", access), append(args, accessArgs...)
	case "trash":
		where, args = append(where, "a.owner_id = ?"), append(args, p.UserID)
	default:
		where, args = append(where, access), append(args, accessArgs...)
	}
	if p.Filter == "trash" {
		where = append(where, "a.deleted_at > 0")
		order = "a.deleted_at DESC"
	} else {
		where = append(where, "a.deleted_at = 0")
	}
	if q := strings.TrimSpace(strings.ToLower(p.Query)); q != "" {
		like := "%" + q + "%"
		where = append(where, "(LOWER(a.title) LIKE ? OR LOWER(a.description) LIKE ? OR LOWER(a.tags_json) LIKE ?)")
		args = append(args, like, like, like)
	}
	switch p.Space {
	case "":
	case "none":
		where = append(where, "a.space_id IS NULL")
	default:
		where, args = append(where, "a.space_id = ?"), append(args, p.Space)
	}
	if p.Tag != "" {
		b, _ := json.Marshal(strings.ToLower(p.Tag))
		where, args = append(where, "a.tags_json LIKE ?"), append(args, "%"+string(b)+"%")
	}
	if p.Limit <= 0 || p.Limit > 200 {
		p.Limit = 50
	}
	query := `SELECT ` + artifactCols + ` FROM artifacts a ` + join + ` WHERE ` + strings.Join(where, " AND ") +
		` ORDER BY ` + order + ` LIMIT ? OFFSET ?`
	args = append(args, p.Limit+1, p.Offset)
	rows, err := s.q().Query(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var out []*Artifact
	for rows.Next() {
		a, err := scanArtifact(rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, a)
	}
	more := len(out) > p.Limit
	if more {
		out = out[:p.Limit]
	}
	return out, more, rows.Err()
}

type Share struct {
	ArtifactID    string
	PrincipalType string // user | group
	Principal     string // user id or group name
	Role          string // viewer | editor
	CreatedAt     int64
}

func (s *Store) Shares(ctx context.Context, artifactID string) ([]*Share, error) {
	rows, err := s.q().Query(ctx, `SELECT artifact_id, principal_type, principal, role, created_at FROM artifact_shares WHERE artifact_id = ? ORDER BY created_at`, artifactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Share
	for rows.Next() {
		var sh Share
		if err := rows.Scan(&sh.ArtifactID, &sh.PrincipalType, &sh.Principal, &sh.Role, &sh.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &sh)
	}
	return out, rows.Err()
}

func (s *Store) PutShare(ctx context.Context, sh *Share) error {
	sh.CreatedAt = Now()
	_, err := s.q().Exec(ctx, `INSERT INTO artifact_shares (artifact_id, principal_type, principal, role, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (artifact_id, principal_type, principal) DO UPDATE SET role = excluded.role`,
		sh.ArtifactID, sh.PrincipalType, sh.Principal, sh.Role, sh.CreatedAt)
	return err
}

func (s *Store) DeleteShare(ctx context.Context, artifactID, typ, principal string) error {
	res, err := s.q().Exec(ctx, `DELETE FROM artifact_shares WHERE artifact_id = ? AND principal_type = ? AND principal = ?`, artifactID, typ, principal)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ShareRoles returns the best explicit role per artifact for a user and their groups.
func (s *Store) ShareRoles(ctx context.Context, ids []string, userID string, groups []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	cond := `(principal_type = 'user' AND principal = ?)`
	args := []any{}
	for _, id := range ids {
		args = append(args, id)
	}
	args = append(args, userID)
	if len(groups) > 0 {
		cond += ` OR (principal_type = 'group' AND principal IN (` + db.Placeholders(len(groups)) + `))`
		for _, g := range groups {
			args = append(args, g)
		}
	}
	rows, err := s.q().Query(ctx, `SELECT artifact_id, role FROM artifact_shares WHERE artifact_id IN (`+db.Placeholders(len(ids))+`) AND (`+cond+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, role string
		if err := rows.Scan(&id, &role); err != nil {
			return nil, err
		}
		if role == "editor" || out[id] == "" {
			out[id] = role
		}
	}
	return out, rows.Err()
}

func (s *Store) SetFavorite(ctx context.Context, userID, artifactID string, on bool) error {
	if !on {
		_, err := s.q().Exec(ctx, `DELETE FROM favorites WHERE user_id = ? AND artifact_id = ?`, userID, artifactID)
		return err
	}
	_, err := s.q().Exec(ctx, `INSERT INTO favorites (user_id, artifact_id, created_at) VALUES (?, ?, ?) ON CONFLICT (user_id, artifact_id) DO NOTHING`,
		userID, artifactID, Now())
	return err
}

func (s *Store) Favorites(ctx context.Context, userID string, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 || userID == "" {
		return out, nil
	}
	args := []any{userID}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.q().Query(ctx, `SELECT artifact_id FROM favorites WHERE user_id = ? AND artifact_id IN (`+db.Placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (s *Store) RecordView(ctx context.Context, userID, artifactID string) error {
	now := Now()
	_, err := s.q().Exec(ctx, `INSERT INTO artifact_views (user_id, artifact_id, viewed_at, first_viewed_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id, artifact_id) DO UPDATE SET viewed_at = excluded.viewed_at`, userID, artifactID, now, now)
	return err
}

// OpenCommentCounts counts unresolved top-level threads per artifact.
func (s *Store) OpenCommentCounts(ctx context.Context, ids []string) (map[string]int, error) {
	out := map[string]int{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.q().Query(ctx, `SELECT artifact_id, COUNT(*) FROM comments WHERE parent_id = '' AND resolved_at = 0
		AND artifact_id IN (`+db.Placeholders(len(ids))+`) GROUP BY artifact_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

func (s *Store) Tags(ctx context.Context, userID string, groups []string) (map[string]int, error) {
	member, memberArgs := memberMatch(userID, groups)
	args := append([]any{userID}, memberArgs...)
	rows, err := s.q().Query(ctx, `SELECT a.tags_json FROM artifacts a WHERE a.deleted_at = 0 AND a.tags_json <> '[]' AND a.is_template = 0
		AND (a.owner_id = ? OR `+member+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		for _, tag := range parseList(t) {
			out[tag]++
		}
	}
	return out, rows.Err()
}

type Stats struct {
	Users, Artifacts, Versions, Comments int
	StorageBytes                         int64
}

func (s *Store) Stats(ctx context.Context) (*Stats, error) {
	var st Stats
	err := s.q().Row(ctx, `SELECT
		(SELECT COUNT(*) FROM users WHERE system = 0),
		(SELECT COUNT(*) FROM artifacts WHERE deleted_at = 0),
		(SELECT COUNT(*) FROM versions),
		(SELECT COUNT(*) FROM comments),
		(SELECT COALESCE(SUM(size), 0) FROM blobs)`).Scan(&st.Users, &st.Artifacts, &st.Versions, &st.Comments, &st.StorageBytes)
	return &st, err
}
