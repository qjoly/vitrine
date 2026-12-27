package store

import (
	"context"
	"errors"

	"github.com/qjoly/vitrine/internal/db"
)

// ErrLastManager refuses a change that would leave a space without a manager.
var ErrLastManager = errors.New("a space needs at least one manager")

type Space struct {
	ID          string
	Name        string
	Description string
	Icon        string
	CreatedBy   string
	CreatedAt   int64
	UpdatedAt   int64
}

type SpaceMember struct {
	SpaceID       string
	PrincipalType string // user | group
	Principal     string // user id or group name
	Role          string // viewer | editor | manager
	CreatedAt     int64
}

const spaceCols = `id, name, description, icon, created_by, created_at, updated_at`

func scanSpace(r scanner) (*Space, error) {
	var sp Space
	if err := r.Scan(&sp.ID, &sp.Name, &sp.Description, &sp.Icon, &sp.CreatedBy, &sp.CreatedAt, &sp.UpdatedAt); err != nil {
		return nil, notFound(err)
	}
	return &sp, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// principalCond matches a user or any of their groups on columns prefixed by p.
func principalCond(p, userID string, groups []string) (string, []any) {
	cond := `(` + p + `principal_type = 'user' AND ` + p + `principal = ?)`
	args := []any{userID}
	if len(groups) > 0 {
		cond += ` OR (` + p + `principal_type = 'group' AND ` + p + `principal IN (` + db.Placeholders(len(groups)) + `))`
		for _, g := range groups {
			args = append(args, g)
		}
	}
	return `(` + cond + `)`, args
}

func spaceRank(role string) int {
	switch role {
	case "manager":
		return 3
	case "editor":
		return 2
	case "viewer":
		return 1
	}
	return 0
}

// CreateSpace inserts the space with its creator as manager.
func (s *Store) CreateSpace(ctx context.Context, sp *Space) error {
	now := Now()
	sp.ID, sp.CreatedAt, sp.UpdatedAt = NewID(10), now, now
	return s.DB.InTx(ctx, func(q db.Q) error {
		if _, err := q.Exec(ctx, `INSERT INTO spaces (`+spaceCols+`) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			sp.ID, sp.Name, sp.Description, sp.Icon, sp.CreatedBy, sp.CreatedAt, sp.UpdatedAt); err != nil {
			return err
		}
		_, err := q.Exec(ctx, `INSERT INTO space_members (space_id, principal_type, principal, role, created_at) VALUES (?, 'user', ?, 'manager', ?)`,
			sp.ID, sp.CreatedBy, now)
		return err
	})
}

func (s *Store) Space(ctx context.Context, id string) (*Space, error) {
	return scanSpace(s.q().Row(ctx, `SELECT `+spaceCols+` FROM spaces WHERE id = ?`, id))
}

func (s *Store) UpdateSpace(ctx context.Context, sp *Space) error {
	sp.UpdatedAt = Now()
	_, err := s.q().Exec(ctx, `UPDATE spaces SET name = ?, description = ?, icon = ?, updated_at = ? WHERE id = ?`,
		sp.Name, sp.Description, sp.Icon, sp.UpdatedAt, sp.ID)
	return err
}

// DeleteSpace removes a space; its artifacts stay with their owners, outside any space.
func (s *Store) DeleteSpace(ctx context.Context, id string) error {
	return s.DB.InTx(ctx, func(q db.Q) error {
		for _, stmt := range []string{
			`UPDATE artifacts SET space_id = NULL WHERE space_id = ?`,
			`DELETE FROM space_members WHERE space_id = ?`,
			`DELETE FROM space_webhooks WHERE space_id = ?`,
			`DELETE FROM spaces WHERE id = ?`,
		} {
			if _, err := q.Exec(ctx, stmt, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// Spaces lists every space when all is set, else those the user or their groups belong to.
func (s *Store) Spaces(ctx context.Context, userID string, groups []string, all bool) ([]*Space, error) {
	query := `SELECT ` + spaceCols + ` FROM spaces ORDER BY LOWER(name)`
	var args []any
	if !all {
		cond, cargs := principalCond("m.", userID, groups)
		query = `SELECT ` + spaceCols + ` FROM spaces WHERE id IN (SELECT m.space_id FROM space_members m WHERE ` + cond + `) ORDER BY LOWER(name)`
		args = cargs
	}
	rows, err := s.q().Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Space
	for rows.Next() {
		sp, err := scanSpace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

func (s *Store) SpacesByIDs(ctx context.Context, ids []string) (map[string]*Space, error) {
	out := map[string]*Space{}
	ids = uniq(ids)
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.q().Query(ctx, `SELECT `+spaceCols+` FROM spaces WHERE id IN (`+db.Placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		sp, err := scanSpace(rows)
		if err != nil {
			return nil, err
		}
		out[sp.ID] = sp
	}
	return out, rows.Err()
}

// SpaceRoles returns the user's best membership role per space.
func (s *Store) SpaceRoles(ctx context.Context, spaceIDs []string, userID string, groups []string) (map[string]string, error) {
	out := map[string]string{}
	spaceIDs = uniq(spaceIDs)
	if len(spaceIDs) == 0 || userID == "" {
		return out, nil
	}
	var args []any
	for _, id := range spaceIDs {
		args = append(args, id)
	}
	cond, cargs := principalCond("", userID, groups)
	rows, err := s.q().Query(ctx, `SELECT space_id, role FROM space_members WHERE space_id IN (`+db.Placeholders(len(spaceIDs))+`) AND `+cond,
		append(args, cargs...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, role string
		if err := rows.Scan(&id, &role); err != nil {
			return nil, err
		}
		if spaceRank(role) > spaceRank(out[id]) {
			out[id] = role
		}
	}
	return out, rows.Err()
}

func (s *Store) SpaceMembers(ctx context.Context, spaceID string) ([]*SpaceMember, error) {
	rows, err := s.q().Query(ctx, `SELECT space_id, principal_type, principal, role, created_at FROM space_members WHERE space_id = ? ORDER BY created_at`, spaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*SpaceMember
	for rows.Next() {
		var m SpaceMember
		if err := rows.Scan(&m.SpaceID, &m.PrincipalType, &m.Principal, &m.Role, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}

// lastManager reports whether the principal is the space's only manager.
func lastManager(ctx context.Context, q db.Q, spaceID, typ, principal string) (bool, error) {
	var self, others int
	err := q.Row(ctx, `SELECT
		COUNT(CASE WHEN principal_type = ? AND principal = ? THEN 1 END),
		COUNT(CASE WHEN NOT (principal_type = ? AND principal = ?) THEN 1 END)
		FROM space_members WHERE space_id = ? AND role = 'manager'`,
		typ, principal, typ, principal, spaceID).Scan(&self, &others)
	return self > 0 && others == 0, err
}

// PutSpaceMember upserts a member; demoting the last manager returns ErrLastManager.
func (s *Store) PutSpaceMember(ctx context.Context, m *SpaceMember) error {
	m.CreatedAt = Now()
	return s.DB.InTx(ctx, func(q db.Q) error {
		if m.Role != "manager" {
			last, err := lastManager(ctx, q, m.SpaceID, m.PrincipalType, m.Principal)
			if err != nil {
				return err
			}
			if last {
				return ErrLastManager
			}
		}
		_, err := q.Exec(ctx, `INSERT INTO space_members (space_id, principal_type, principal, role, created_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (space_id, principal_type, principal) DO UPDATE SET role = excluded.role`,
			m.SpaceID, m.PrincipalType, m.Principal, m.Role, m.CreatedAt)
		return err
	})
}

// DeleteSpaceMember removes a member; removing the last manager returns ErrLastManager.
func (s *Store) DeleteSpaceMember(ctx context.Context, spaceID, typ, principal string) error {
	return s.DB.InTx(ctx, func(q db.Q) error {
		last, err := lastManager(ctx, q, spaceID, typ, principal)
		if err != nil {
			return err
		}
		if last {
			return ErrLastManager
		}
		res, err := q.Exec(ctx, `DELETE FROM space_members WHERE space_id = ? AND principal_type = ? AND principal = ?`, spaceID, typ, principal)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Store) SetArtifactSpace(ctx context.Context, artifactID, spaceID string) error {
	_, err := s.q().Exec(ctx, `UPDATE artifacts SET space_id = ? WHERE id = ?`, nullable(spaceID), artifactID)
	return err
}

// ArtifactSpaceRoles returns, per artifact, the user's best role on the space it is in.
func (s *Store) ArtifactSpaceRoles(ctx context.Context, ids []string, userID string, groups []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 || userID == "" {
		return out, nil
	}
	var args []any
	for _, id := range ids {
		args = append(args, id)
	}
	cond, cargs := principalCond("m.", userID, groups)
	rows, err := s.q().Query(ctx, `SELECT a.id, m.role FROM artifacts a JOIN space_members m ON m.space_id = a.space_id
		WHERE a.id IN (`+db.Placeholders(len(ids))+`) AND `+cond, append(args, cargs...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, role string
		if err := rows.Scan(&id, &role); err != nil {
			return nil, err
		}
		if spaceRank(role) > spaceRank(out[id]) {
			out[id] = role
		}
	}
	return out, rows.Err()
}

// SpaceWebhook is where a space's events go.
type SpaceWebhook struct {
	URL    string
	Format string
	Secret string
	Status string // last delivery, e.g. "200 OK"
	At     int64
}

// SpaceWebhook returns the space's webhook, or ErrNotFound.
func (s *Store) SpaceWebhook(ctx context.Context, spaceID string) (*SpaceWebhook, error) {
	var h SpaceWebhook
	err := s.q().Row(ctx, `SELECT url, format, secret, status, at FROM space_webhooks WHERE space_id = ?`, spaceID).
		Scan(&h.URL, &h.Format, &h.Secret, &h.Status, &h.At)
	if err != nil {
		return nil, notFound(err)
	}
	return &h, nil
}

func (s *Store) SaveSpaceWebhook(ctx context.Context, spaceID string, h *SpaceWebhook) error {
	_, err := s.q().Exec(ctx, `INSERT INTO space_webhooks (space_id, url, format, secret, status, at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (space_id) DO UPDATE SET url = excluded.url, format = excluded.format, secret = excluded.secret,
		status = excluded.status, at = excluded.at`, spaceID, h.URL, h.Format, h.Secret, h.Status, h.At)
	return err
}

func (s *Store) DeleteSpaceWebhook(ctx context.Context, spaceID string) error {
	_, err := s.q().Exec(ctx, `DELETE FROM space_webhooks WHERE space_id = ?`, spaceID)
	return err
}

// SetSpaceWebhookStatus records the last delivery result.
func (s *Store) SetSpaceWebhookStatus(ctx context.Context, spaceID, status string) error {
	_, err := s.q().Exec(ctx, `UPDATE space_webhooks SET status = ?, at = ? WHERE space_id = ?`, truncate(status, 300), Now(), spaceID)
	return err
}
