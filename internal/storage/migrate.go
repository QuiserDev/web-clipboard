package storage

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The stopped Node installation remains the rollback copy. Never open its
// database through SQLite (even a read-only connection can create sidecars).
func checkSource(dir, source, uploads string) error {
	info, err := os.Lstat(uploads)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("invalid legacy uploads directory: %s", uploads)
	}
	// Resolve the nearest existing ancestor before creating anything, including
	// when a symlink or a case-insensitive alias points back into old uploads.
	for _, path := range []string{dir, filepath.Dir(source)} {
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		for {
			resolved, err := filepath.EvalSymlinks(abs)
			if err == nil {
				abs = resolved
				parent, err := os.Stat(abs)
				if err != nil {
					return err
				}
				if os.SameFile(info, parent) {
					return errors.New("legacy uploads must not contain the data directory or database")
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if filepath.Dir(abs) == abs {
				break
			}
			abs = filepath.Dir(abs)
		}
	}
	return checkSidecars(source)
}

func checkSidecars(source string) error {
	for _, suffix := range []string{"-wal", "-journal"} {
		info, err := os.Lstat(source + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() != 0 {
			return fmt.Errorf("found %s%s; stop the old service and complete SQLite checkpoint/recovery before importing", source, suffix)
		}
	}
	return nil
}

// Keep SQLite's old API timestamp conversion. Assign global IDs in a fixed
// order: ties sort file, image, text, then descending legacy ID within kind.
const importSQL = `
CREATE TEMP VIEW source_items AS
    SELECT user_id, 'text' AS kind, id AS legacy_id, content,
           NULL AS filename, NULL AS original_name, NULL AS size, NULL AS mime_type,
           strftime('%Y-%m-%dT%H:%M:%fZ',created_at) AS created_at FROM legacy.text_items
    UNION ALL
    SELECT user_id, 'image', id, NULL, filename, original_name, size, mime_type,
           strftime('%Y-%m-%dT%H:%M:%fZ',created_at) FROM legacy.image_items
    UNION ALL
    SELECT user_id, 'file', id, NULL, filename, original_name, size, mime_type,
           strftime('%Y-%m-%dT%H:%M:%fZ',created_at) FROM legacy.file_items;
INSERT INTO main.users(id,email,password,name,created_at)
    SELECT id,email,password,name,created_at FROM legacy.users;
INSERT INTO main.items(user_id,kind,legacy_id,content,filename,original_name,size,mime_type,created_at)
    SELECT * FROM source_items
    ORDER BY CASE kind WHEN 'text' THEN 1 WHEN 'image' THEN 2 ELSE 3 END, legacy_id;
UPDATE main.sqlite_sequence SET seq=max(seq,coalesce((SELECT max(legacy_id) FROM main.items),0))
    WHERE name='items';`

// Equal counts and an exact set comparison (including owner, kind and old key)
// check every user's records, not just aggregate totals.
const verifySQL = `SELECT
    (SELECT count(*) FROM legacy.users) = (SELECT count(*) FROM main.users)
    AND NOT EXISTS (SELECT id,email,password,name,created_at FROM legacy.users
                    EXCEPT SELECT id,email,password,name,created_at FROM main.users)
    AND (SELECT count(*) FROM source_items) = (SELECT count(*) FROM main.items)
    AND NOT EXISTS (SELECT * FROM source_items
                    EXCEPT SELECT user_id,kind,legacy_id,content,filename,original_name,size,mime_type,created_at FROM main.items)`

func migrate(db *sql.DB, stage, source, uploads string) error {
	backup := filepath.Join(stage, "legacy.db")
	if err := copyVerified(source, backup, -1); err != nil {
		return err
	}
	if err := checkSidecars(source); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`ATTACH DATABASE ? AS legacy`, backup); err != nil {
		return err
	}
	var version, tables int
	if err := tx.QueryRow(`PRAGMA legacy.user_version`).Scan(&version); err != nil {
		return err
	}
	if err := tx.QueryRow(`SELECT count(*) FROM legacy.sqlite_schema WHERE type='table' AND name IN ('users','text_items','image_items','file_items')`).Scan(&tables); err != nil {
		return err
	}
	if version != 0 || tables != 4 {
		return fmt.Errorf("not a supported Node clipboard database (version %d)", version)
	}
	var integrity string
	if err := tx.QueryRow(`PRAGMA legacy.integrity_check`).Scan(&integrity); err != nil {
		return err
	}
	if integrity != "ok" {
		return errors.New("legacy database failed integrity check")
	}
	if _, err := tx.Exec(importSQL); err != nil {
		return err
	}
	// Preserve even deleted IDs when the original AUTOINCREMENT counters exist.
	var hasSequence bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM legacy.sqlite_schema WHERE name='sqlite_sequence')`).Scan(&hasSequence); err != nil {
		return err
	}
	if hasSequence {
		if _, err := tx.Exec(`UPDATE main.sqlite_sequence SET seq=max(seq,coalesce((
			SELECT max(old.seq) FROM legacy.sqlite_sequence old WHERE
			    (main.sqlite_sequence.name='users' AND old.name='users') OR
			    (main.sqlite_sequence.name='items' AND old.name IN ('text_items','image_items','file_items'))
		),0))`); err != nil {
			return err
		}
	}
	var valid bool
	if err := tx.QueryRow(verifySQL).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return errors.New("legacy users or item contents do not match the imported data")
	}
	if err := tx.QueryRow(`PRAGMA main.integrity_check`).Scan(&integrity); err != nil {
		return err
	}
	if integrity != "ok" {
		return errors.New("imported database failed integrity check")
	}
	if err := copyUploads(tx, uploads, filepath.Join(stage, "uploads")); err != nil {
		return err
	}
	return tx.Commit()
}

func copyUploads(tx *sql.Tx, source, target string) error {
	rows, err := tx.Query(`SELECT filename,size FROM main.items WHERE kind IN ('image','file')`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var size int64
		if err := rows.Scan(&name, &size); err != nil {
			return err
		}
		if !filepath.IsLocal(name) || name == "." || strings.ContainsAny(name, "/\\\x00") || size < 0 {
			return fmt.Errorf("invalid legacy file mapping: %q", name)
		}
		if err := copyVerified(filepath.Join(source, name), filepath.Join(target, name), size); err != nil {
			return fmt.Errorf("legacy upload %q: %w", name, err)
		}
	}
	return rows.Err()
}

// Copy bytes, not links. Reopen the result to verify it can be read back.
func copyVerified(source, target string, expected int64) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || (expected >= 0 && expected != info.Size()) {
		return fmt.Errorf("not a regular file or size mismatch: %s", source)
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	opened, err := in.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, opened) {
		return fmt.Errorf("source file changed: %s", source)
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	written, read := sha256.New(), sha256.New()
	n, err := io.Copy(io.MultiWriter(out, written), in)
	if err := errors.Join(err, out.Sync(), out.Close()); err != nil {
		return err
	}
	check, err := os.Open(target)
	if err != nil {
		return err
	}
	defer check.Close()
	if _, err := io.Copy(read, check); err != nil {
		return err
	}
	after, err := in.Stat()
	if err != nil {
		return err
	}
	if n != info.Size() || after.Size() != n || !after.ModTime().Equal(info.ModTime()) || !bytes.Equal(written.Sum(nil), read.Sum(nil)) {
		return fmt.Errorf("copy verification failed: %s", source)
	}
	return nil
}
