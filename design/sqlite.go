package design

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/url"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"
)

// SQLiteStore persists documents and idempotency receipts in one transaction.
// Separate store handles use SQLite's write lock to serialize commits too.
type SQLiteStore struct{ db *sql.DB }

func OpenSQLiteStore(path string) (*SQLiteStore, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: absolute}
	query := url.Values{"_busy_timeout": {"5000"}, "_txlock": {"immediate"}, "_journal_mode": {"WAL"}, "_synchronous": {"FULL"}}
	uri.RawQuery = query.Encode()
	db, err := sql.Open("sqlite3", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS design_documents (
 target TEXT PRIMARY KEY, revision INTEGER NOT NULL, payload BLOB NOT NULL
 );
 CREATE TABLE IF NOT EXISTS design_receipts (
 target TEXT NOT NULL, key TEXT NOT NULL, base_revision INTEGER NOT NULL,
 revision INTEGER NOT NULL, payload BLOB NOT NULL, PRIMARY KEY(target, key)
 );`)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &SQLiteStore{db: db}, nil
}

func (s *SQLiteStore) Close() error { return s.db.Close() }

func (s *SQLiteStore) Read(ctx context.Context, target string) (Document, error) {
	if !validTarget(target) {
		return Document{}, ErrInvalid
	}
	d := Document{Target: target}
	err := s.db.QueryRowContext(ctx, "SELECT revision, payload FROM design_documents WHERE target = ?", target).Scan(&d.Revision, &d.Payload)
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, ErrNotFound
	}
	return d, err
}

func (s *SQLiteStore) Commit(ctx context.Context, w Writeback) (Document, error) {
	if err := validateWriteback(w); err != nil {
		return Document{}, err
	}
	w.Payload = compactJSON(w.Payload)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Document{}, err
	}
	defer tx.Rollback()
	d := Document{Target: w.Target}
	var base uint64
	err = tx.QueryRowContext(ctx, "SELECT base_revision, revision, payload FROM design_receipts WHERE target = ? AND key = ?", w.Target, w.Key).Scan(&base, &d.Revision, &d.Payload)
	if err == nil {
		if base != w.BaseRevision || !bytes.Equal(d.Payload, w.Payload) {
			return Document{}, ErrConflict
		}
		return d, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Document{}, err
	}
	var current uint64
	err = tx.QueryRowContext(ctx, "SELECT revision FROM design_documents WHERE target = ?", w.Target).Scan(&current)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Document{}, err
	}
	if current != w.BaseRevision {
		return Document{}, ErrConflict
	}
	d.Revision, d.Payload = current+1, w.Payload
	_, err = tx.ExecContext(ctx, `INSERT INTO design_documents(target, revision, payload) VALUES(?, ?, ?)
 ON CONFLICT(target) DO UPDATE SET revision = excluded.revision, payload = excluded.payload`, d.Target, d.Revision, []byte(d.Payload))
	if err != nil {
		return Document{}, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO design_receipts(target, key, base_revision, revision, payload) VALUES(?, ?, ?, ?, ?)", w.Target, w.Key, w.BaseRevision, d.Revision, []byte(d.Payload))
	if err != nil {
		return Document{}, err
	}
	if err := tx.Commit(); err != nil {
		return Document{}, err
	}
	return d, nil
}
