package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const pgStateTableSQL = `CREATE TABLE IF NOT EXISTS knotia_state (
	id smallint PRIMARY KEY CHECK (id = 1),
	data jsonb NOT NULL,
	updated_at timestamptz NOT NULL DEFAULT now()
)`

// EnsurePostgresSchema creates the state table when it does not exist.
func EnsurePostgresSchema(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, pgStateTableSQL); err != nil {
		return fmt.Errorf("store: ensure postgres schema: %w", err)
	}
	return nil
}

// LoadFromPostgres restores the latest snapshot from PostgreSQL. A missing
// row is not an error (fresh instance).
func (m *Memory) LoadFromPostgres(ctx context.Context, pool *pgxpool.Pool) error {
	if err := EnsurePostgresSchema(ctx, pool); err != nil {
		return err
	}
	var data []byte
	err := pool.QueryRow(ctx, `SELECT data FROM knotia_state WHERE id = 1`).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: load state from postgres: %w", err)
	}
	// Reuse the JSON snapshot codec; this is an interim persistence layer
	// (normalized PostgreSQL tables are planned).
	dir, err := os.MkdirTemp("", "knotia-snapshot-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	return m.LoadFromFile(path)
}

// SaveToPostgres writes the current state snapshot to PostgreSQL.
func (m *Memory) SaveToPostgres(ctx context.Context, pool *pgxpool.Pool) error {
	data, err := m.SnapshotJSON()
	if err != nil {
		return err
	}
	if err := EnsurePostgresSchema(ctx, pool); err != nil {
		return err
	}
	_, err = pool.Exec(ctx,
		`INSERT INTO knotia_state (id, data, updated_at) VALUES (1, $1::jsonb, now())
		 ON CONFLICT (id) DO UPDATE SET data = EXCLUDED.data, updated_at = now()`, data)
	if err != nil {
		return fmt.Errorf("store: save state to postgres: %w", err)
	}
	return nil
}

// SnapshotJSON returns the current state encoded as the same JSON document
// used by the file backend.
func (m *Memory) SnapshotJSON() ([]byte, error) {
	dir, err := os.MkdirTemp("", "knotia-snapshot-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "state.json")
	if err := m.SaveToFile(path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}
