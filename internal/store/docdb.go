package store

import (
	"context"
	"errors"

	"github.com/qjoly/vitrine/internal/db"
)

// Doc is one JSON document of an artifact's page database.
type Doc struct {
	Path      string
	Parent    string // collection path
	Data      string // JSON object
	Version   int64
	UpdatedAt int64
	UpdatedBy string
}

const docCols = `path, parent, data, version, updated_at, updated_by`

func scanDoc(r scanner) (*Doc, error) {
	var d Doc
	if err := r.Scan(&d.Path, &d.Parent, &d.Data, &d.Version, &d.UpdatedAt, &d.UpdatedBy); err != nil {
		return nil, notFound(err)
	}
	return &d, nil
}

func (s *Store) Doc(ctx context.Context, artifactID, path string) (*Doc, error) {
	return docGet(ctx, s.q(), artifactID, path)
}

func docGet(ctx context.Context, q db.Q, artifactID, path string) (*Doc, error) {
	return scanDoc(q.Row(ctx, `SELECT `+docCols+` FROM db_docs WHERE artifact_id = ? AND path = ?`, artifactID, path))
}

// Docs lists documents by path after `after`; an empty parent lists every collection.
func (s *Store) Docs(ctx context.Context, artifactID, parent, after string, limit int) ([]*Doc, error) {
	q, args := `SELECT `+docCols+` FROM db_docs WHERE artifact_id = ?`, []any{artifactID}
	if parent != "" {
		q, args = q+` AND parent = ?`, append(args, parent)
	}
	if after != "" {
		q, args = q+` AND path > ?`, append(args, after)
	}
	rows, err := s.q().Query(ctx, q+` ORDER BY path LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Doc
	for rows.Next() {
		d, err := scanDoc(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DocUsage counts documents and bytes, under a path prefix when one is given.
func (s *Store) DocUsage(ctx context.Context, artifactID, prefix string) (int, int64, error) {
	return docUsage(ctx, s.q(), artifactID, prefix)
}

func docUsage(ctx context.Context, q db.Q, artifactID, prefix string) (int, int64, error) {
	stmt, args := `SELECT COUNT(*), COALESCE(SUM(LENGTH(data)), 0) FROM db_docs WHERE artifact_id = ?`, []any{artifactID}
	if prefix != "" {
		// substr instead of LIKE so `%` and `_` stay literal.
		stmt, args = stmt+` AND substr(path, 1, ?) = ?`, append(args, len([]rune(prefix)), prefix)
	}
	var n int
	var size int64
	err := q.Row(ctx, stmt, args...).Scan(&n, &size)
	return n, size, err
}

// DocTx reads and writes documents inside one transaction.
type DocTx struct {
	q   db.Q
	aid string
}

func (t DocTx) Get(ctx context.Context, path string) (*Doc, error) {
	return docGet(ctx, t.q, t.aid, path)
}

func (t DocTx) Usage(ctx context.Context, prefix string) (int, int64, error) {
	return docUsage(ctx, t.q, t.aid, prefix)
}

func (t DocTx) Put(ctx context.Context, d *Doc) error {
	_, err := t.q.Exec(ctx, `INSERT INTO db_docs (artifact_id, `+docCols+`) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (artifact_id, path) DO UPDATE SET data = excluded.data, version = excluded.version,
		updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		t.aid, d.Path, d.Parent, d.Data, d.Version, d.UpdatedAt, d.UpdatedBy)
	return err
}

func (t DocTx) Delete(ctx context.Context, path string) error {
	_, err := t.q.Exec(ctx, `DELETE FROM db_docs WHERE artifact_id = ? AND path = ?`, t.aid, path)
	return err
}

// WriteDocs runs fn in a transaction: every write commits or none does.
func (s *Store) WriteDocs(ctx context.Context, artifactID string, fn func(DocTx) error) error {
	return s.DB.InTx(ctx, func(q db.Q) error { return fn(DocTx{q: q, aid: artifactID}) })
}

// ErrLeaseLimit reports an artifact holding its maximum of active leases.
var ErrLeaseLimit = errors.New("too many active leases")

// Acquire leases path to holder until exp, unless another holder's lease runs past now.
// It reports whether the lease was granted and when the lease in force ends.
func (t DocTx) Acquire(ctx context.Context, path, holder string, now, exp int64, limit int) (bool, int64, error) {
	if _, err := t.q.Exec(ctx, `DELETE FROM db_leases WHERE artifact_id = ? AND expires_at <= ?`, t.aid, now); err != nil {
		return false, 0, err
	}
	// One conditional upsert, so concurrent callers cannot both win.
	res, err := t.q.Exec(ctx, `INSERT INTO db_leases (artifact_id, path, holder, expires_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (artifact_id, path) DO UPDATE SET holder = excluded.holder, expires_at = excluded.expires_at
		WHERE db_leases.holder = excluded.holder OR db_leases.expires_at <= ?`, t.aid, path, holder, exp, now)
	if err != nil {
		return false, 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, 0, err
	}
	if n == 0 {
		var cur int64
		err := t.q.Row(ctx, `SELECT expires_at FROM db_leases WHERE artifact_id = ? AND path = ?`, t.aid, path).Scan(&cur)
		return false, cur, err
	}
	var active int
	if err := t.q.Row(ctx, `SELECT COUNT(*) FROM db_leases WHERE artifact_id = ?`, t.aid).Scan(&active); err != nil {
		return false, 0, err
	}
	if active > limit {
		return false, 0, ErrLeaseLimit
	}
	return true, exp, nil
}
