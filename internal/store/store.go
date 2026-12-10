// Package store is the data access layer. It holds no permission logic.
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"time"

	"github.com/qjoly/vitrine/internal/db"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrNoChanges = errors.New("no changes")
	ErrExists    = errors.New("already exists")
)

// ConflictError is returned when base_version is not the live version.
type ConflictError struct {
	CurrentID     string
	CurrentNumber int
}

func (e *ConflictError) Error() string { return "base_version is not the current version" }

type Store struct {
	DB *db.DB
}

func New(d *db.DB) *Store { return &Store{DB: d} }

func (s *Store) q() db.Q { return s.DB.Q() }

func Now() int64 { return time.Now().UnixMilli() }

const alphabet = "0123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

// NewID returns a random base58 identifier.
func NewID(n int) string {
	b := make([]byte, n)
	max := big.NewInt(int64(len(alphabet)))
	for i := range b {
		v, _ := rand.Int(rand.Reader, max)
		b[i] = alphabet[v.Int64()]
	}
	return string(b)
}

// RandomToken returns a high-entropy URL-safe secret.
func RandomToken(prefix string) string { return prefix + NewID(40) }

func Hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func jsonList(v []string) string {
	if v == nil {
		v = []string{}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func parseList(s string) []string {
	var v []string
	_ = json.Unmarshal([]byte(s), &v)
	if v == nil {
		v = []string{}
	}
	return v
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
