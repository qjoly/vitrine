package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/qjoly/vitrine/internal/db"
)

// Asset is a file a page uploaded at run time; it lives outside versions.
type Asset struct {
	ID          string
	ArtifactID  string
	OwnerID     string // uploader, empty once unknown
	Name        string
	ContentType string
	Size        int64
	SHA         string
	CreatedAt   int64
}

const assetCols = `id, artifact_id, owner_id, name, content_type, size, blob_sha, created_at`

func scanAsset(r scanner) (*Asset, error) {
	var a Asset
	err := r.Scan(&a.ID, &a.ArtifactID, &a.OwnerID, &a.Name, &a.ContentType, &a.Size, &a.SHA, &a.CreatedAt)
	return &a, err
}

// CreateAsset stores the bytes (deduplicated) and the asset row.
func (s *Store) CreateAsset(ctx context.Context, a *Asset, data []byte) error {
	sum := sha256.Sum256(data)
	a.ID, a.SHA, a.Size, a.CreatedAt = NewID(24), hex.EncodeToString(sum[:]), int64(len(data)), Now()
	return s.DB.InTx(ctx, func(q db.Q) error {
		if _, err := q.Exec(ctx, `INSERT INTO blobs (sha, size, data) VALUES (?, ?, ?) ON CONFLICT (sha) DO NOTHING`, a.SHA, a.Size, data); err != nil {
			return err
		}
		_, err := q.Exec(ctx, `INSERT INTO assets (`+assetCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			a.ID, a.ArtifactID, a.OwnerID, a.Name, a.ContentType, a.Size, a.SHA, a.CreatedAt)
		return err
	})
}

func (s *Store) Asset(ctx context.Context, artifactID, id string) (*Asset, error) {
	a, err := scanAsset(s.q().Row(ctx, `SELECT `+assetCols+` FROM assets WHERE artifact_id = ? AND id = ?`, artifactID, id))
	if err != nil {
		return nil, notFound(err)
	}
	return a, nil
}

// AssetData returns an asset with its bytes.
func (s *Store) AssetData(ctx context.Context, artifactID, id string) (*Asset, []byte, error) {
	a, err := s.Asset(ctx, artifactID, id)
	if err != nil {
		return nil, nil, err
	}
	var data []byte
	if err := s.q().Row(ctx, `SELECT data FROM blobs WHERE sha = ?`, a.SHA).Scan(&data); err != nil {
		return nil, nil, notFound(err)
	}
	return a, data, nil
}

// ListAssets lists an artifact's assets, newest first; a non-empty owner keeps only theirs.
func (s *Store) ListAssets(ctx context.Context, artifactID, ownerID string) ([]*Asset, error) {
	q, args := `SELECT `+assetCols+` FROM assets WHERE artifact_id = ?`, []any{artifactID}
	if ownerID != "" {
		q, args = q+` AND owner_id = ?`, append(args, ownerID)
	}
	rows, err := s.q().Query(ctx, q+` ORDER BY created_at DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AssetUsage counts an artifact's assets and bytes; a non-empty owner counts only theirs.
func (s *Store) AssetUsage(ctx context.Context, artifactID, ownerID string) (int, int64, error) {
	q, args := `SELECT COUNT(*), COALESCE(SUM(size), 0) FROM assets WHERE artifact_id = ?`, []any{artifactID}
	if ownerID != "" {
		q, args = q+` AND owner_id = ?`, append(args, ownerID)
	}
	var n int
	var size int64
	err := s.q().Row(ctx, q, args...).Scan(&n, &size)
	return n, size, err
}

func (s *Store) DeleteAsset(ctx context.Context, artifactID, id string) error {
	res, err := s.q().Exec(ctx, `DELETE FROM assets WHERE artifact_id = ? AND id = ?`, artifactID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AddAssets inserts asset rows whose blobs already exist (copies between artifacts).
func (s *Store) AddAssets(ctx context.Context, list []*Asset) error {
	return s.DB.InTx(ctx, func(q db.Q) error {
		for _, a := range list {
			if a.ID == "" {
				a.ID = NewID(24)
			}
			a.CreatedAt = Now()
			if _, err := q.Exec(ctx, `INSERT INTO assets (`+assetCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				a.ID, a.ArtifactID, a.OwnerID, a.Name, a.ContentType, a.Size, a.SHA, a.CreatedAt); err != nil {
				return err
			}
		}
		return nil
	})
}
