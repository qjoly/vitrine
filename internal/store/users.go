package store

import (
	"context"
	"database/sql"
	"sort"
	"strings"

	"github.com/qjoly/vitrine/internal/db"
)

type User struct {
	ID           string
	Email        string
	Name         string
	AvatarURL    string
	PasswordHash string
	OIDCIssuer   string
	OIDCSubject  string
	Role         string
	Groups       []string
	Disabled     bool
	System       bool
	CreatedAt    int64
	LastLoginAt  int64
}

func (u *User) IsAdmin() bool { return u != nil && u.Role == "admin" }

// IsGuest reports an outside user: they only see what is shared with them.
func (u *User) IsGuest() bool { return u != nil && u.Role == "guest" }

const userCols = `id, email, name, avatar_url, password_hash, oidc_issuer, oidc_subject, role, groups_json, disabled, system, created_at, last_login_at`

type scanner interface{ Scan(dest ...any) error }

func scanUser(r scanner) (*User, error) {
	var u User
	var groups string
	var disabled, system int
	err := r.Scan(&u.ID, &u.Email, &u.Name, &u.AvatarURL, &u.PasswordHash, &u.OIDCIssuer, &u.OIDCSubject,
		&u.Role, &groups, &disabled, &system, &u.CreatedAt, &u.LastLoginAt)
	if err != nil {
		return nil, notFound(err)
	}
	u.Groups = parseList(groups)
	u.Disabled, u.System = disabled == 1, system == 1
	return &u, nil
}

func (s *Store) CreateUser(ctx context.Context, u *User) error {
	if u.ID == "" {
		u.ID = NewID(16)
	}
	if u.CreatedAt == 0 {
		u.CreatedAt = Now()
	}
	if u.Role == "" {
		u.Role = "member"
	}
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	if existing, _ := s.UserByEmail(ctx, u.Email); existing != nil {
		return ErrExists
	}
	_, err := s.q().Exec(ctx, `INSERT INTO users (`+userCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Email, u.Name, u.AvatarURL, u.PasswordHash, u.OIDCIssuer, u.OIDCSubject, u.Role,
		jsonList(u.Groups), boolInt(u.Disabled), boolInt(u.System), u.CreatedAt, u.LastLoginAt)
	return err
}

func (s *Store) UpdateUser(ctx context.Context, u *User) error {
	_, err := s.q().Exec(ctx, `UPDATE users SET email = ?, name = ?, avatar_url = ?, password_hash = ?, oidc_issuer = ?,
		oidc_subject = ?, role = ?, groups_json = ?, disabled = ?, last_login_at = ? WHERE id = ?`,
		strings.ToLower(u.Email), u.Name, u.AvatarURL, u.PasswordHash, u.OIDCIssuer, u.OIDCSubject, u.Role,
		jsonList(u.Groups), boolInt(u.Disabled), u.LastLoginAt, u.ID)
	return err
}

func (s *Store) User(ctx context.Context, id string) (*User, error) {
	return scanUser(s.q().Row(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func (s *Store) UserByEmail(ctx context.Context, email string) (*User, error) {
	return scanUser(s.q().Row(ctx, `SELECT `+userCols+` FROM users WHERE email = ?`, strings.ToLower(strings.TrimSpace(email))))
}

func (s *Store) UserByOIDC(ctx context.Context, issuer, subject string) (*User, error) {
	return scanUser(s.q().Row(ctx, `SELECT `+userCols+` FROM users WHERE oidc_issuer = ? AND oidc_subject = ?`, issuer, subject))
}

// SystemUser returns the hidden account that owns built-in templates.
func (s *Store) SystemUser(ctx context.Context) (*User, error) {
	u, err := scanUser(s.q().Row(ctx, `SELECT `+userCols+` FROM users WHERE system = 1`))
	if err == ErrNotFound {
		u = &User{Email: "templates@vitrine.invalid", Name: "Vitrine", Disabled: true, System: true}
		err = s.CreateUser(ctx, u)
	}
	return u, err
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.q().Row(ctx, `SELECT COUNT(*) FROM users WHERE system = 0`).Scan(&n)
	return n, err
}

func (s *Store) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.q().Row(ctx, `SELECT COUNT(*) FROM users WHERE system = 0 AND role = 'admin' AND disabled = 0`).Scan(&n)
	return n, err
}

func (s *Store) queryUsers(ctx context.Context, q string, args ...any) ([]*User, error) {
	rows, err := s.q().Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) ListUsers(ctx context.Context, query string, limit int) ([]*User, error) {
	like := "%" + strings.ToLower(query) + "%"
	return s.queryUsers(ctx, `SELECT `+userCols+` FROM users WHERE system = 0
		AND (LOWER(email) LIKE ? OR LOWER(name) LIKE ?) ORDER BY LOWER(name), email LIMIT ?`, like, like, limit)
}

func (s *Store) SearchUsers(ctx context.Context, query string, limit int) ([]*User, error) {
	like := "%" + strings.ToLower(query) + "%"
	return s.queryUsers(ctx, `SELECT `+userCols+` FROM users WHERE system = 0 AND disabled = 0
		AND (LOWER(email) LIKE ? OR LOWER(name) LIKE ?) ORDER BY LOWER(name) LIMIT ?`, like, like, limit)
}

func (s *Store) UsersByIDs(ctx context.Context, ids []string) (map[string]*User, error) {
	out := map[string]*User{}
	ids = uniq(ids)
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	users, err := s.queryUsers(ctx, `SELECT `+userCols+` FROM users WHERE id IN (`+db.Placeholders(len(ids))+`)`, args...)
	for _, u := range users {
		out[u.ID] = u
	}
	return out, err
}

// DeleteUser hands the user's artifacts over to newOwner before deleting.
func (s *Store) DeleteUser(ctx context.Context, id, newOwner string) error {
	return s.DB.InTx(ctx, func(q db.Q) error {
		if _, err := q.Exec(ctx, `UPDATE artifacts SET owner_id = ? WHERE owner_id = ?`, newOwner, id); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `UPDATE versions SET author_id = ? WHERE author_id = ?`, newOwner, id); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `DELETE FROM space_members WHERE principal_type = 'user' AND principal = ?`, id); err != nil {
			return err
		}
		_, err := q.Exec(ctx, `DELETE FROM users WHERE id = ?`, id)
		return err
	})
}

func (s *Store) ArtifactCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.q().Query(ctx, `SELECT owner_id, COUNT(*) FROM artifacts WHERE deleted_at = 0 GROUP BY owner_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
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

// Groups lists every group known from users and shares.
func (s *Store) Groups(ctx context.Context) ([]string, error) {
	set := map[string]bool{}
	rows, err := s.q().Query(ctx, `SELECT groups_json FROM users WHERE groups_json <> '[]'`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			rows.Close()
			return nil, err
		}
		for _, v := range parseList(g) {
			set[v] = true
		}
	}
	rows.Close()
	rows, err = s.q().Query(ctx, `SELECT DISTINCT principal FROM artifact_shares WHERE principal_type = 'group'
		UNION SELECT DISTINCT principal FROM space_members WHERE principal_type = 'group'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		set[g] = true
	}
	out := make([]string, 0, len(set))
	for g := range set {
		out = append(out, g)
	}
	sort.Strings(out)
	return out, rows.Err()
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range in {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

var _ = sql.ErrNoRows
