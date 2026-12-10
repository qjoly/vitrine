// Package db opens SQLite or Postgres and runs migrations. Queries use `?`
// placeholders and are rebound for Postgres.
package db

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

type Dialect string

const (
	SQLite   Dialect = "sqlite"
	Postgres Dialect = "postgres"
)

type DB struct {
	*sql.DB
	Dialect Dialect
}

// Open accepts sqlite://path, sqlite::memory:, file paths, or postgres:// URLs.
func Open(url string) (*DB, error) {
	switch {
	case strings.HasPrefix(url, "postgres://"), strings.HasPrefix(url, "postgresql://"):
		d, err := sql.Open("pgx", url)
		if err != nil {
			return nil, err
		}
		d.SetMaxOpenConns(20)
		return &DB{DB: d, Dialect: Postgres}, d.Ping()
	default:
		path := strings.TrimPrefix(strings.TrimPrefix(url, "sqlite://"), "sqlite:")
		if path == "" {
			return nil, fmt.Errorf("empty sqlite path")
		}
		dsn := path
		if path == ":memory:" {
			// Shared cache keeps one in-memory database across pooled connections.
			dsn = "file::memory:?cache=shared"
		}
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		dsn += sep + "_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate"
		d, err := sql.Open("sqlite", dsn)
		if err != nil {
			return nil, err
		}
		d.SetMaxOpenConns(8)
		return &DB{DB: d, Dialect: SQLite}, d.Ping()
	}
}

// Rebind converts `?` placeholders to `$n` for Postgres.
func (d *DB) Rebind(q string) string {
	if d.Dialect != Postgres {
		return q
	}
	var b strings.Builder
	n := 0
	inStr := false
	for i := 0; i < len(q); i++ {
		c := q[i]
		if c == '\'' {
			inStr = !inStr
		}
		if c == '?' && !inStr {
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// Querier is satisfied by *sql.DB and *sql.Tx.
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Q wraps a Querier and rebinds every statement.
type Q struct {
	q Querier
	d *DB
}

func (d *DB) Q() Q            { return Q{q: d.DB, d: d} }
func (d *DB) Tx(tx *sql.Tx) Q { return Q{q: tx, d: d} }
func (q Q) Dialect() Dialect  { return q.d.Dialect }
func (q Q) Exec(ctx context.Context, s string, args ...any) (sql.Result, error) {
	return q.q.ExecContext(ctx, q.d.Rebind(s), args...)
}
func (q Q) Query(ctx context.Context, s string, args ...any) (*sql.Rows, error) {
	return q.q.QueryContext(ctx, q.d.Rebind(s), args...)
}
func (q Q) Row(ctx context.Context, s string, args ...any) *sql.Row {
	return q.q.QueryRowContext(ctx, q.d.Rebind(s), args...)
}

// InTx runs fn in a transaction.
func (d *DB) InTx(ctx context.Context, fn func(Q) error) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(d.Tx(tx)); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Placeholders returns "?, ?, ?" for n args.
func Placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}
