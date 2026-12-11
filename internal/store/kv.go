package store

import (
	"context"
	"strings"
)

type KV struct {
	ArtifactID string
	Scope      string // "shared" or "user:<id>"
	Key        string
	Value      string // JSON
	UpdatedAt  int64
	UpdatedBy  string
}

func (s *Store) KVGet(ctx context.Context, artifactID, scope, key string) (*KV, error) {
	kv := KV{ArtifactID: artifactID, Scope: scope, Key: key}
	err := s.q().Row(ctx, `SELECT value, updated_at, updated_by FROM kv WHERE artifact_id = ? AND scope = ? AND k = ?`, artifactID, scope, key).
		Scan(&kv.Value, &kv.UpdatedAt, &kv.UpdatedBy)
	if err != nil {
		return nil, notFound(err)
	}
	return &kv, nil
}

func (s *Store) KVSet(ctx context.Context, kv *KV) error {
	kv.UpdatedAt = Now()
	_, err := s.q().Exec(ctx, `INSERT INTO kv (artifact_id, scope, k, value, updated_at, updated_by) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (artifact_id, scope, k) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		kv.ArtifactID, kv.Scope, kv.Key, kv.Value, kv.UpdatedAt, kv.UpdatedBy)
	return err
}

func (s *Store) KVDelete(ctx context.Context, artifactID, scope, key string) error {
	_, err := s.q().Exec(ctx, `DELETE FROM kv WHERE artifact_id = ? AND scope = ? AND k = ?`, artifactID, scope, key)
	return err
}

// KVList lists entries; an empty scope means every scope.
func (s *Store) KVList(ctx context.Context, artifactID, scope, prefix string, limit int) ([]*KV, error) {
	q := `SELECT artifact_id, scope, k, value, updated_at, updated_by FROM kv WHERE artifact_id = ?`
	args := []any{artifactID}
	if scope != "" {
		q += ` AND scope = ?`
		args = append(args, scope)
	}
	if prefix != "" {
		// substr instead of LIKE so `%` and `_` in keys stay literal.
		q += ` AND substr(k, 1, ?) = ?`
		args = append(args, len([]rune(prefix)), prefix)
	}
	q += ` ORDER BY scope, k LIMIT ?`
	args = append(args, limit)
	rows, err := s.q().Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*KV
	for rows.Next() {
		var kv KV
		if err := rows.Scan(&kv.ArtifactID, &kv.Scope, &kv.Key, &kv.Value, &kv.UpdatedAt, &kv.UpdatedBy); err != nil {
			return nil, err
		}
		out = append(out, &kv)
	}
	return out, rows.Err()
}

// KVCount returns the number of keys and bytes stored; an empty scope means every scope.
func (s *Store) KVCount(ctx context.Context, artifactID, scope string) (int, int64, error) {
	var n int
	var size int64
	q, args := `SELECT COUNT(*), COALESCE(SUM(LENGTH(value)), 0) FROM kv WHERE artifact_id = ?`, []any{artifactID}
	if scope != "" {
		q, args = q+` AND scope = ?`, append(args, scope)
	}
	err := s.q().Row(ctx, q, args...).Scan(&n, &size)
	return n, size, err
}

// UserScope is the storage scope private to one viewer.
func UserScope(userID string) string { return "user:" + userID }

func ScopeUserID(scope string) string { return strings.TrimPrefix(scope, "user:") }
