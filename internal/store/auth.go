package store

import (
	"context"
	"encoding/json"
)

type Session struct {
	ID        string
	UserID    string
	CreatedAt int64
	ExpiresAt int64
}

// CreateSession stores a session keyed by the hash of the cookie secret.
func (s *Store) CreateSession(ctx context.Context, secret, userID string, ttlMs int64, ua, ip string) error {
	now := Now()
	_, err := s.q().Exec(ctx, `INSERT INTO sessions (id, user_id, created_at, expires_at, user_agent, ip) VALUES (?, ?, ?, ?, ?, ?)`,
		Hash(secret), userID, now, now+ttlMs, truncate(ua, 255), ip)
	return err
}

func (s *Store) SessionUser(ctx context.Context, secret string) (*User, error) {
	return scanUser(s.q().Row(ctx, `SELECT `+prefixed("u.", userCols)+` FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = ? AND s.expires_at > ? AND u.disabled = 0`, Hash(secret), Now()))
}

func (s *Store) DeleteSession(ctx context.Context, secret string) error {
	_, err := s.q().Exec(ctx, `DELETE FROM sessions WHERE id = ?`, Hash(secret))
	return err
}

func (s *Store) DeleteUserSessions(ctx context.Context, userID string) error {
	_, err := s.q().Exec(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	return err
}

type Token struct {
	ID         string
	UserID     string
	Name       string
	Kind       string // pat | access | grant
	Prefix     string
	ClientID   string
	GrantID    string
	CreatedAt  int64
	LastUsedAt int64
	ExpiresAt  int64
}

const tokenCols = `id, user_id, name, kind, prefix, client_id, grant_id, created_at, last_used_at, expires_at`

func scanToken(r scanner) (*Token, error) {
	var t Token
	err := r.Scan(&t.ID, &t.UserID, &t.Name, &t.Kind, &t.Prefix, &t.ClientID, &t.GrantID, &t.CreatedAt, &t.LastUsedAt, &t.ExpiresAt)
	return &t, notFound(err)
}

func (s *Store) CreateToken(ctx context.Context, t *Token, secret string) error {
	if t.ID == "" {
		t.ID = NewID(16)
	}
	t.CreatedAt = Now()
	_, err := s.q().Exec(ctx, `INSERT INTO api_tokens (id, user_id, name, kind, token_hash, prefix, client_id, grant_id, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, t.ID, t.UserID, t.Name, t.Kind, Hash(secret), t.Prefix, t.ClientID, t.GrantID, t.CreatedAt, t.ExpiresAt)
	return err
}

// TokenBySecret resolves a bearer secret of the given kinds.
func (s *Store) TokenBySecret(ctx context.Context, secret string, kinds ...string) (*Token, *User, error) {
	t, err := scanToken(s.q().Row(ctx, `SELECT `+tokenCols+` FROM api_tokens WHERE token_hash = ?`, Hash(secret)))
	if err != nil {
		return nil, nil, err
	}
	ok := false
	for _, k := range kinds {
		ok = ok || t.Kind == k
	}
	if !ok || (t.ExpiresAt > 0 && t.ExpiresAt < Now()) {
		return nil, nil, ErrNotFound
	}
	u, err := s.User(ctx, t.UserID)
	if err != nil || u.Disabled {
		return nil, nil, ErrNotFound
	}
	if Now()-t.LastUsedAt > 60_000 {
		_, _ = s.q().Exec(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, Now(), t.ID)
		if t.GrantID != "" {
			_, _ = s.q().Exec(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, Now(), t.GrantID)
		}
	}
	return t, u, nil
}

// ListTokens returns personal tokens and OAuth grants (not short-lived access tokens).
func (s *Store) ListTokens(ctx context.Context, userID string) ([]*Token, error) {
	rows, err := s.q().Query(ctx, `SELECT `+tokenCols+` FROM api_tokens WHERE user_id = ? AND kind IN ('pat', 'grant') ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Token
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) Token(ctx context.Context, id string) (*Token, error) {
	return scanToken(s.q().Row(ctx, `SELECT `+tokenCols+` FROM api_tokens WHERE id = ?`, id))
}

// DeleteToken revokes a token and, for grants, every access token issued from it.
func (s *Store) DeleteToken(ctx context.Context, userID, id string) error {
	res, err := s.q().Exec(ctx, `DELETE FROM api_tokens WHERE user_id = ? AND (id = ? OR grant_id = ?)`, userID, id, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteUserTokens revokes every token of a user.
func (s *Store) DeleteUserTokens(ctx context.Context, userID string) error {
	_, err := s.q().Exec(ctx, `DELETE FROM api_tokens WHERE user_id = ?`, userID)
	return err
}

// RotateGrant replaces a grant's refresh secret, once: a concurrent rotation of the same secret gets ErrNotFound.
func (s *Store) RotateGrant(ctx context.Context, id, oldSecret, newSecret string, expiresAt int64) error {
	res, err := s.q().Exec(ctx, `UPDATE api_tokens SET token_hash = ?, expires_at = ? WHERE id = ? AND token_hash = ?`,
		Hash(newSecret), expiresAt, id, Hash(oldSecret))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

type OAuthClient struct {
	ID           string
	Name         string
	RedirectURIs []string
	CreatedAt    int64
}

func (s *Store) CreateOAuthClient(ctx context.Context, c *OAuthClient) error {
	c.ID = "vc_" + NewID(20)
	c.CreatedAt = Now()
	b, _ := json.Marshal(c.RedirectURIs)
	_, err := s.q().Exec(ctx, `INSERT INTO oauth_clients (id, name, redirect_uris, created_at) VALUES (?, ?, ?, ?)`, c.ID, c.Name, string(b), c.CreatedAt)
	return err
}

func (s *Store) OAuthClient(ctx context.Context, id string) (*OAuthClient, error) {
	var c OAuthClient
	var uris string
	err := s.q().Row(ctx, `SELECT id, name, redirect_uris, created_at FROM oauth_clients WHERE id = ?`, id).Scan(&c.ID, &c.Name, &uris, &c.CreatedAt)
	if err != nil {
		return nil, notFound(err)
	}
	_ = json.Unmarshal([]byte(uris), &c.RedirectURIs)
	return &c, nil
}

type OAuthCode struct {
	ClientID    string
	UserID      string
	RedirectURI string
	Challenge   string
	Scope       string
	ExpiresAt   int64
}

func (s *Store) CreateOAuthCode(ctx context.Context, code string, c *OAuthCode) error {
	_, err := s.q().Exec(ctx, `INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, challenge, scope, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		Hash(code), c.ClientID, c.UserID, c.RedirectURI, c.Challenge, c.Scope, c.ExpiresAt)
	return err
}

// ConsumeOAuthCode returns and deletes a code (single use).
func (s *Store) ConsumeOAuthCode(ctx context.Context, code string) (*OAuthCode, error) {
	var c OAuthCode
	err := s.q().Row(ctx, `SELECT client_id, user_id, redirect_uri, challenge, scope, expires_at FROM oauth_codes WHERE code_hash = ?`, Hash(code)).
		Scan(&c.ClientID, &c.UserID, &c.RedirectURI, &c.Challenge, &c.Scope, &c.ExpiresAt)
	if err != nil {
		return nil, notFound(err)
	}
	if _, err := s.q().Exec(ctx, `DELETE FROM oauth_codes WHERE code_hash = ?`, Hash(code)); err != nil {
		return nil, err
	}
	if c.ExpiresAt < Now() {
		return nil, ErrNotFound
	}
	return &c, nil
}

// Cleanup removes expired sessions, codes and tokens.
func (s *Store) Cleanup(ctx context.Context) error {
	now := Now()
	for _, q := range []string{
		`DELETE FROM sessions WHERE expires_at < ?`,
		`DELETE FROM oauth_codes WHERE expires_at < ?`,
		`DELETE FROM api_tokens WHERE expires_at > 0 AND expires_at < ?`,
	} {
		if _, err := s.q().Exec(ctx, q, now); err != nil {
			return err
		}
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func prefixed(p, cols string) string {
	var out []byte
	for i, c := range splitCols(cols) {
		if i > 0 {
			out = append(out, ", "...)
		}
		out = append(out, p+c...)
	}
	return string(out)
}

func splitCols(cols string) []string {
	var out []string
	cur := ""
	for _, r := range cols {
		switch r {
		case ',':
			out = append(out, cur)
			cur = ""
		case ' ', '\n', '\t':
		default:
			cur += string(r)
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}
