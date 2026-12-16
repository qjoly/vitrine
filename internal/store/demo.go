package store

import (
	"context"
	"fmt"

	"github.com/qjoly/vitrine/internal/db"
)

// backdated lists every timestamp column a seeded record can carry.
var backdated = [][2]string{
	{"users", "created_at"}, {"artifacts", "created_at"}, {"artifacts", "updated_at"}, {"versions", "created_at"},
	{"artifact_shares", "created_at"}, {"comments", "created_at"}, {"comments", "updated_at"}, {"comments", "resolved_at"},
	{"kv", "updated_at"}, {"db_docs", "updated_at"}, {"db_rules", "updated_at"}, {"favorites", "created_at"},
	{"artifact_views", "viewed_at"}, {"follows", "created_at"}, {"notifications", "created_at"}, {"audit_log", "at"},
	{"spaces", "created_at"}, {"spaces", "updated_at"}, {"space_members", "created_at"},
}

// Backdate moves every timestamp written since `since` to `at`, so a seeded history
// (the demo showcase) looks like it happened over past days. Seeding only: it runs before serving.
func (s *Store) Backdate(ctx context.Context, since, at int64) error {
	return s.DB.InTx(ctx, func(q db.Q) error {
		for _, c := range backdated {
			if _, err := q.Exec(ctx, fmt.Sprintf(`UPDATE %s SET %s = ? WHERE %s >= ?`, c[0], c[1], c[1]), at, since); err != nil {
				return err
			}
		}
		return nil
	})
}
