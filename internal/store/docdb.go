package store

import (
	"context"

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

// DBRules returns an artifact's rules as JSON, "" when it has none.
func (s *Store) DBRules(ctx context.Context, artifactID string) (string, error) {
	var rules string
	err := notFound(s.q().Row(ctx, `SELECT rules FROM db_rules WHERE artifact_id = ?`, artifactID).Scan(&rules))
	if err == ErrNotFound {
		return "", nil
	}
	return rules, err
}

// SetDBRules stores rules; "" removes them.
func (s *Store) SetDBRules(ctx context.Context, artifactID, rules, by string) error {
	if rules == "" {
		_, err := s.q().Exec(ctx, `DELETE FROM db_rules WHERE artifact_id = ?`, artifactID)
		return err
	}
	_, err := s.q().Exec(ctx, `INSERT INTO db_rules (artifact_id, rules, updated_at, updated_by) VALUES (?, ?, ?, ?)
		ON CONFLICT (artifact_id) DO UPDATE SET rules = excluded.rules, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		artifactID, rules, Now(), by)
	return err
}
