package store

import (
	"context"

	"github.com/qjoly/vitrine/internal/db"
)

// Viewer is a signed-in user's latest visit to an artifact.
type Viewer struct {
	UserID   string
	ViewedAt int64
}

// ViewerCounts counts distinct signed-in viewers per artifact, its owner excluded.
func (s *Store) ViewerCounts(ctx context.Context, ids []string) (map[string]int, error) {
	out := map[string]int{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.q().Query(ctx, `SELECT v.artifact_id, COUNT(*) FROM artifact_views v JOIN artifacts a ON a.id = v.artifact_id
		WHERE v.user_id <> a.owner_id AND v.artifact_id IN (`+db.Placeholders(len(ids))+`) GROUP BY v.artifact_id`, args...)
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

// Viewers lists an artifact's latest viewers, its owner excluded, most recent first.
func (s *Store) Viewers(ctx context.Context, a *Artifact, limit int) ([]Viewer, error) {
	rows, err := s.q().Query(ctx, `SELECT user_id, viewed_at FROM artifact_views WHERE artifact_id = ? AND user_id <> ?
		ORDER BY viewed_at DESC LIMIT ?`, a.ID, a.OwnerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Viewer
	for rows.Next() {
		var v Viewer
		if err := rows.Scan(&v.UserID, &v.ViewedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Activity is what others did on one artifact during a period.
type Activity struct {
	ArtifactID  string
	NewViewers  int // people who opened it for the first time
	NewComments int
}

// OwnerActivity reports new viewers and comments by others on a user's live artifacts, in [since, until).
func (s *Store) OwnerActivity(ctx context.Context, ownerID string, since, until int64) ([]Activity, error) {
	rows, err := s.q().Query(ctx, `SELECT a.id,
		(SELECT COUNT(*) FROM artifact_views v WHERE v.artifact_id = a.id AND v.user_id <> a.owner_id AND v.first_viewed_at >= ? AND v.first_viewed_at < ?),
		(SELECT COUNT(*) FROM comments c WHERE c.artifact_id = a.id AND c.author_id <> a.owner_id AND c.created_at >= ? AND c.created_at < ?)
		FROM artifacts a WHERE a.owner_id = ? AND a.deleted_at = 0`, since, until, since, until, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Activity
	for rows.Next() {
		var x Activity
		if err := rows.Scan(&x.ArtifactID, &x.NewViewers, &x.NewComments); err != nil {
			return nil, err
		}
		if x.NewViewers+x.NewComments > 0 {
			out = append(out, x)
		}
	}
	return out, rows.Err()
}
