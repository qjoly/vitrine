package store

import (
	"context"

	"github.com/qjoly/vitrine/internal/db"
)

type Comment struct {
	ID         string
	ArtifactID string
	ParentID   string
	VersionID  string
	AuthorID   string
	Body       string
	AnchorJSON string
	ResolvedAt int64
	ResolvedBy string
	CreatedAt  int64
	UpdatedAt  int64
	Via        string // web | mcp | api | cli, empty before it was recorded
	Client     string // e.g. "Claude Code"
	Session    string // the agent session that posted it, when it said so
}

const commentCols = `id, artifact_id, parent_id, version_id, author_id, body, anchor_json, resolved_at, resolved_by, created_at, updated_at, via, client, session`

func scanComment(r scanner) (*Comment, error) {
	var c Comment
	err := r.Scan(&c.ID, &c.ArtifactID, &c.ParentID, &c.VersionID, &c.AuthorID, &c.Body, &c.AnchorJSON, &c.ResolvedAt, &c.ResolvedBy, &c.CreatedAt, &c.UpdatedAt, &c.Via, &c.Client, &c.Session)
	if err != nil {
		return nil, notFound(err)
	}
	return &c, nil
}

func (s *Store) CreateComment(ctx context.Context, c *Comment) error {
	c.ID = NewID(14)
	c.CreatedAt = Now()
	c.UpdatedAt = c.CreatedAt
	_, err := s.q().Exec(ctx, `INSERT INTO comments (`+commentCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.ArtifactID, c.ParentID, c.VersionID, c.AuthorID, c.Body, c.AnchorJSON, c.ResolvedAt, c.ResolvedBy, c.CreatedAt, c.UpdatedAt, c.Via, c.Client, c.Session)
	return err
}

func (s *Store) Comment(ctx context.Context, id string) (*Comment, error) {
	return scanComment(s.q().Row(ctx, `SELECT `+commentCols+` FROM comments WHERE id = ?`, id))
}

func (s *Store) Comments(ctx context.Context, artifactID string) ([]*Comment, error) {
	return s.CommentsSince(ctx, artifactID, 0)
}

// CommentsSince returns the comments created at or after since (ms), oldest first.
func (s *Store) CommentsSince(ctx context.Context, artifactID string, since int64) ([]*Comment, error) {
	rows, err := s.q().Query(ctx, `SELECT `+commentCols+` FROM comments WHERE artifact_id = ? AND created_at >= ? ORDER BY created_at, id`, artifactID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Comment
	for rows.Next() {
		c, err := scanComment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) UpdateComment(ctx context.Context, c *Comment) error {
	c.UpdatedAt = Now()
	_, err := s.q().Exec(ctx, `UPDATE comments SET body = ?, resolved_at = ?, resolved_by = ?, updated_at = ? WHERE id = ?`,
		c.Body, c.ResolvedAt, c.ResolvedBy, c.UpdatedAt, c.ID)
	return err
}

func (s *Store) DeleteComment(ctx context.Context, id string) error {
	_, err := s.q().Exec(ctx, `DELETE FROM comments WHERE id = ? OR parent_id = ?`, id, id)
	return err
}

// CommentActivity returns, per artifact with comments, when its comments last changed (ms).
func (s *Store) CommentActivity(ctx context.Context, ids []string) (map[string]int64, error) {
	out := map[string]int64{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.q().Query(ctx, `SELECT artifact_id, MAX(updated_at) FROM comments WHERE artifact_id IN (`+db.Placeholders(len(ids))+`) GROUP BY artifact_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var at int64
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		out[id] = at
	}
	return out, rows.Err()
}
