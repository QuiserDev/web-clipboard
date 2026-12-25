// Package storage initializes the clipboard database and its private uploads.
package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    email TEXT NOT NULL UNIQUE,
    password TEXT NOT NULL,
    name TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE sessions (
    token_hash BLOB PRIMARY KEY NOT NULL,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    client_type TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX sessions_user ON sessions(user_id);
CREATE INDEX sessions_expiry ON sessions(expires_at);
CREATE TABLE items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK(kind IN ('text','image','file')),
    legacy_id INTEGER,
    content TEXT,
    filename TEXT UNIQUE,
    original_name TEXT,
    size INTEGER,
    mime_type TEXT,
    created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX items_public_id ON items(kind, COALESCE(legacy_id, id));
CREATE INDEX items_timeline ON items(user_id, created_at DESC, id DESC);
CREATE INDEX items_by_kind ON items(user_id, kind, created_at DESC, id DESC);
PRAGMA user_version = 1;`

// Open initializes only an empty destination. An existing V1 store is independent
// of the legacy paths, which may have been moved offline after cutover.
func Open(dataDir, legacyDB, legacyUploads string) (*sql.DB, error) {
	if dataDir == "" || (legacyDB == "") != (legacyUploads == "") {
		return nil, errors.New("storage requires data_dir and either both legacy paths or neither")
	}
	dir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
		return nil, fmt.Errorf("data directory is not a real directory: %s", dir)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	path := filepath.Join(dir, "clipboard.db")
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := initialize(dir, legacyDB, legacyUploads); err != nil {
			return nil, fmt.Errorf("initialize %s: %w", dir, err)
		}
	case err != nil:
		return nil, err
	case !info.Mode().IsRegular() || info.Size() == 0:
		return nil, fmt.Errorf("invalid database: %s", path)
	}
	uploads := filepath.Join(dir, "uploads")
	if err := checkUploads(uploads); err != nil {
		return nil, fmt.Errorf("uploads unavailable: %w", err)
	}
	db, err := connect(path, "rw") // Never create a file on reconnect.
	if err != nil {
		return nil, err
	}
	if err := checkCurrent(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return db, nil
}

func connect(path, mode string) (*sql.DB, error) {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // SQLite file URI for Windows drive letters.
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=" + mode + "&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"}
	db, err := sql.Open("sqlite", u.String())
	if err == nil {
		db.SetMaxOpenConns(4)
		db.SetMaxIdleConns(4)
	}
	return db, err
}

func checkCurrent(db *sql.DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version != 1 {
		return fmt.Errorf("unsupported database version %d; import Node data into a separate empty directory", version)
	}
	// A version marker without its corresponding tables is not a usable store.
	if _, err := db.Exec(`SELECT u.id,u.email,u.password,u.name,u.created_at,
        s.token_hash,s.user_id,s.client_type,s.created_at,s.expires_at,
        i.id,i.user_id,i.kind,i.legacy_id,i.content,i.filename,i.original_name,i.size,i.mime_type,i.created_at
        FROM users u, sessions s, items i LIMIT 0`); err != nil {
		return err
	}
	var journal string
	if err := db.QueryRow(`PRAGMA journal_mode=WAL`).Scan(&journal); err != nil {
		return err
	}
	if journal != "wal" {
		return fmt.Errorf("cannot enable WAL (journal_mode=%s)", journal)
	}
	// SQLite can fall back to a read-only handle even when opened with mode=rw.
	// Require a writable transaction without changing any sessions.
	_, err := db.Exec(`DELETE FROM sessions WHERE 0`)
	return err
}

func checkUploads(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("not a real directory: %s", dir)
	}
	f, err := os.CreateTemp(dir, ".write-test-*")
	if err != nil {
		return err
	}
	return errors.Join(f.Close(), os.Remove(f.Name()))
}

func initialize(dir, legacyDB, legacyUploads string) error {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(entries) != 0 {
		return errors.New("missing clipboard.db in nonempty data directory; check for lost data or interrupted initialization")
	}
	if legacyDB != "" {
		if err := checkSource(dir, legacyDB, legacyUploads); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	// The exclusive staging directory also prevents two initializers racing.
	// Publish the database last: an interruption before that point leaves a
	// nonempty directory without a database, never a partially imported store.
	stage := filepath.Join(dir, ".initializing")
	if err := os.Mkdir(stage, 0700); err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	entries, err = os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 1 {
		return errors.New("data directory changed during initialization")
	}
	if err := os.Mkdir(filepath.Join(stage, "uploads"), 0700); err != nil {
		return err
	}
	if err := buildDatabase(stage, legacyDB, legacyUploads); err != nil {
		return err
	}
	if err := os.Chmod(filepath.Join(stage, "clipboard.db"), 0600); err != nil {
		return err
	}
	for _, name := range []string{"uploads", "clipboard.db"} {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

func buildDatabase(stage, legacyDB, legacyUploads string) (err error) {
	db, err := connect(filepath.Join(stage, "clipboard.db"), "rwc")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if _, err := db.Exec(schema); err != nil {
		return err
	}
	if legacyDB != "" {
		if err := migrate(db, stage, legacyDB, legacyUploads); err != nil {
			return fmt.Errorf("migrate %s and %s: %w", legacyDB, legacyUploads, err)
		}
	}
	return nil
}
