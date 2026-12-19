package store

import (
	"context"
	"strings"
)

type Notification struct {
	ID         string
	UserID     string
	ArtifactID string // "" for space notifications
	SpaceID    string
	Kind       string // comment | reply | version | share | space
	ActorID    string
	Ref        string // comment id or version number
	Excerpt    string
	CreatedAt  int64
	ReadAt     int64
}

const notificationCols = `id, user_id, artifact_id, space_id, kind, actor_id, ref, excerpt, created_at, read_at`

// Follows returns the explicit follow choices on an artifact, by user.
func (s *Store) Follows(ctx context.Context, artifactID string) (map[string]bool, error) {
	rows, err := s.q().Query(ctx, `SELECT user_id, active FROM follows WHERE artifact_id = ?`, artifactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var u string
		var on int
		if err := rows.Scan(&u, &on); err != nil {
			return nil, err
		}
		out[u] = on == 1
	}
	return out, rows.Err()
}

// Follow returns a user's explicit choice on an artifact; set is false when they never chose.
func (s *Store) Follow(ctx context.Context, userID, artifactID string) (on, set bool, err error) {
	var v int
	err = s.q().Row(ctx, `SELECT active FROM follows WHERE user_id = ? AND artifact_id = ?`, userID, artifactID).Scan(&v)
	if err = notFound(err); err == ErrNotFound {
		return false, false, nil
	}
	return v == 1, err == nil, err
}

func (s *Store) SetFollow(ctx context.Context, userID, artifactID string, on bool) error {
	_, err := s.q().Exec(ctx, `INSERT INTO follows (user_id, artifact_id, active, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id, artifact_id) DO UPDATE SET active = excluded.active`, userID, artifactID, boolInt(on), Now())
	return err
}

// AddNotification stores a notification. With coalesce, an unread one of the same kind on the
// same artifact is refreshed instead; created reports a new row.
func (s *Store) AddNotification(ctx context.Context, n *Notification, coalesce bool) (created bool, err error) {
	n.CreatedAt = Now()
	if coalesce {
		res, err := s.q().Exec(ctx, `UPDATE notifications SET actor_id = ?, ref = ?, excerpt = ?, created_at = ?
			WHERE user_id = ? AND artifact_id = ? AND kind = ? AND read_at = 0`,
			n.ActorID, n.Ref, n.Excerpt, n.CreatedAt, n.UserID, n.ArtifactID, n.Kind)
		if err != nil {
			return false, err
		}
		if k, _ := res.RowsAffected(); k > 0 {
			return false, nil
		}
	}
	n.ID = NewID(16)
	_, err = s.q().Exec(ctx, `INSERT INTO notifications (`+notificationCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, n.UserID, nullable(n.ArtifactID), nullable(n.SpaceID), n.Kind, n.ActorID, n.Ref, n.Excerpt, n.CreatedAt, n.ReadAt)
	return err == nil, err
}

// Notifications lists a user's notifications, newest first; unread keeps only unread ones.
func (s *Store) Notifications(ctx context.Context, userID string, unread bool, limit int) ([]*Notification, error) {
	q := `SELECT id, user_id, COALESCE(artifact_id, ''), COALESCE(space_id, ''), kind, actor_id, ref, excerpt, created_at, read_at
		FROM notifications WHERE user_id = ?`
	if unread {
		q += ` AND read_at = 0`
	}
	rows, err := s.q().Query(ctx, q+` ORDER BY created_at DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Notification
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.UserID, &n.ArtifactID, &n.SpaceID, &n.Kind, &n.ActorID, &n.Ref, &n.Excerpt, &n.CreatedAt, &n.ReadAt); err != nil {
			return nil, err
		}
		out = append(out, &n)
	}
	return out, rows.Err()
}

// MarkNotificationsRead marks the given notifications read, or all of them when ids is empty.
func (s *Store) MarkNotificationsRead(ctx context.Context, userID string, ids []string) error {
	q, args := `UPDATE notifications SET read_at = ? WHERE user_id = ? AND read_at = 0`, []any{Now(), userID}
	if len(ids) > 0 {
		q += ` AND id IN (?` + strings.Repeat(", ?", len(ids)-1) + `)`
		for _, id := range ids {
			args = append(args, id)
		}
	}
	_, err := s.q().Exec(ctx, q, args...)
	return err
}

// DeleteNotifications removes what points at a deleted comment.
func (s *Store) DeleteNotifications(ctx context.Context, artifactID string, refs []string) error {
	if len(refs) == 0 {
		return nil
	}
	args := []any{artifactID}
	for _, r := range refs {
		args = append(args, r)
	}
	_, err := s.q().Exec(ctx, `DELETE FROM notifications WHERE artifact_id = ? AND kind IN ('comment', 'reply')
		AND ref IN (?`+strings.Repeat(", ?", len(refs)-1)+`)`, args...)
	return err
}

// PruneNotifications deletes notifications older than before (ms).
func (s *Store) PruneNotifications(ctx context.Context, before int64) error {
	_, err := s.q().Exec(ctx, `DELETE FROM notifications WHERE created_at < ?`, before)
	return err
}

// Prefs is how a user wants to hear about notifications.
type Prefs struct {
	Email         bool
	Digest        bool // weekly digest email
	WebhookURL    string
	WebhookFormat string
	WebhookSecret string
	WebhookStatus string // last delivery, e.g. "200 OK"
	WebhookAt     int64
}

// NotifyPrefs returns a user's preferences; email and the digest default on.
func (s *Store) NotifyPrefs(ctx context.Context, userID string) (*Prefs, error) {
	p := &Prefs{Email: true, Digest: true}
	var email, digest int
	err := s.q().Row(ctx, `SELECT email, digest, webhook_url, webhook_format, webhook_secret, webhook_status, webhook_at FROM notify_prefs WHERE user_id = ?`, userID).
		Scan(&email, &digest, &p.WebhookURL, &p.WebhookFormat, &p.WebhookSecret, &p.WebhookStatus, &p.WebhookAt)
	if notFound(err) == ErrNotFound {
		return p, nil
	}
	p.Email, p.Digest = email == 1, digest == 1
	return p, err
}

func (s *Store) SaveNotifyPrefs(ctx context.Context, userID string, p *Prefs) error {
	_, err := s.q().Exec(ctx, `INSERT INTO notify_prefs (user_id, email, digest, webhook_url, webhook_format, webhook_secret, webhook_status, webhook_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (user_id) DO UPDATE SET email = excluded.email, digest = excluded.digest, webhook_url = excluded.webhook_url,
		webhook_format = excluded.webhook_format, webhook_secret = excluded.webhook_secret, webhook_status = excluded.webhook_status,
		webhook_at = excluded.webhook_at`,
		userID, boolInt(p.Email), boolInt(p.Digest), p.WebhookURL, p.WebhookFormat, p.WebhookSecret, p.WebhookStatus, p.WebhookAt)
	return err
}

// SetWebhookStatus records the last delivery result.
func (s *Store) SetWebhookStatus(ctx context.Context, userID, status string) error {
	_, err := s.q().Exec(ctx, `UPDATE notify_prefs SET webhook_status = ?, webhook_at = ? WHERE user_id = ?`, truncate(status, 300), Now(), userID)
	return err
}
