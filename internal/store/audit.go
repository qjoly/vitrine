package store

import (
	"context"
	"encoding/json"
	"strings"
)

type AuditEntry struct {
	ID          int64
	At          int64
	ActorID     string
	Action      string
	TargetType  string
	TargetID    string
	TargetLabel string
	IP          string
	Details     map[string]any
}

func (s *Store) Audit(ctx context.Context, e *AuditEntry) error {
	if e.At == 0 {
		e.At = Now()
	}
	d, _ := json.Marshal(e.Details)
	if e.Details == nil {
		d = []byte("{}")
	}
	_, err := s.q().Exec(ctx, `INSERT INTO audit_log (at, actor_id, action, target_type, target_id, target_label, ip, details) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		e.At, e.ActorID, e.Action, e.TargetType, e.TargetID, truncate(e.TargetLabel, 200), e.IP, string(d))
	return err
}

type AuditQuery struct {
	Before int64 // id cursor
	Action string
	Actor  string
	Limit  int
}

func (s *Store) AuditLog(ctx context.Context, q AuditQuery) ([]*AuditEntry, error) {
	where := []string{"1 = 1"}
	var args []any
	if q.Before > 0 {
		where, args = append(where, "id < ?"), append(args, q.Before)
	}
	if q.Action != "" {
		where, args = append(where, "action LIKE ?"), append(args, q.Action+"%")
	}
	if q.Actor != "" {
		where, args = append(where, "actor_id = ?"), append(args, q.Actor)
	}
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 50
	}
	args = append(args, q.Limit)
	rows, err := s.q().Query(ctx, `SELECT id, at, actor_id, action, target_type, target_id, target_label, ip, details FROM audit_log
		WHERE `+strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*AuditEntry
	for rows.Next() {
		var e AuditEntry
		var d string
		if err := rows.Scan(&e.ID, &e.At, &e.ActorID, &e.Action, &e.TargetType, &e.TargetID, &e.TargetLabel, &e.IP, &d); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(d), &e.Details)
		out = append(out, &e)
	}
	return out, rows.Err()
}

func (s *Store) Setting(ctx context.Context, k string) (string, error) {
	var v string
	err := s.q().Row(ctx, `SELECT v FROM settings WHERE k = ?`, k).Scan(&v)
	return v, notFound(err)
}

func (s *Store) SetSetting(ctx context.Context, k, v string) error {
	_, err := s.q().Exec(ctx, `INSERT INTO settings (k, v) VALUES (?, ?) ON CONFLICT (k) DO UPDATE SET v = excluded.v`, k, v)
	return err
}

// ClaimSetting raises k to v when it holds a smaller value; only one caller wins each v,
// across processes too.
func (s *Store) ClaimSetting(ctx context.Context, k, v string) (bool, error) {
	if _, err := s.q().Exec(ctx, `INSERT INTO settings (k, v) VALUES (?, '') ON CONFLICT (k) DO NOTHING`, k); err != nil {
		return false, err
	}
	res, err := s.q().Exec(ctx, `UPDATE settings SET v = ? WHERE k = ? AND v < ?`, v, k, v)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
