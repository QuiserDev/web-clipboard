package storage

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func openStore(t *testing.T, dir, source, files string) *sql.DB {
	t.Helper()
	db, err := Open(dir, source, files)
	must(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

func reject(t *testing.T, dir, source, files, reason string) {
	t.Helper()
	db, err := Open(dir, source, files)
	if err == nil {
		db.Close()
		t.Fatal("unexpectedly opened invalid storage")
	}
	if !strings.Contains(err.Error(), reason) {
		t.Fatalf("expected error containing %q, got %v", reason, err)
	}
}

func TestOpenFresh(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "新 #1 + 20%")
	db := openStore(t, dir, "", "")
	for range 4 {
		conn, err := db.Conn(t.Context())
		must(t, err)
		defer conn.Close()
		var fk, timeout int
		var mode string
		must(t, conn.QueryRowContext(t.Context(), `PRAGMA foreign_keys`).Scan(&fk))
		must(t, conn.QueryRowContext(t.Context(), `PRAGMA busy_timeout`).Scan(&timeout))
		must(t, conn.QueryRowContext(t.Context(), `PRAGMA journal_mode`).Scan(&mode))
		if fk != 1 || timeout != 5000 || mode != "wal" {
			t.Fatalf("unexpected connection settings: %d %d %s", fk, timeout, mode)
		}
	}
}

func TestReopen(t *testing.T) {
	dir := t.TempDir()
	db := openStore(t, dir, "", "")
	_, err := db.Exec(`INSERT INTO users(email,password,name) VALUES('me@example.org','hash','Me');
		INSERT INTO sessions VALUES(x'ff',1,'web',10,20);
		INSERT INTO sessions VALUES(x'00',1,'cli',10,30);`)
	must(t, err)
	must(t, db.Close())
	db = openStore(t, dir, "", "")
	var n int
	must(t, db.QueryRow(`SELECT count(*) FROM sessions WHERE user_id=1`).Scan(&n))
	if n != 2 {
		t.Fatalf("got %d sessions after restart", n)
	}
}

const oldSchema = `
CREATE TABLE users(id INTEGER PRIMARY KEY AUTOINCREMENT,email TEXT UNIQUE,password TEXT,name TEXT,created_at DATETIME DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE text_items(id INTEGER PRIMARY KEY AUTOINCREMENT,user_id INTEGER,content TEXT,created_at DATETIME DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE image_items(id INTEGER PRIMARY KEY AUTOINCREMENT,user_id INTEGER,filename TEXT,original_name TEXT,size INTEGER,mime_type TEXT,created_at DATETIME DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE file_items(id INTEGER PRIMARY KEY AUTOINCREMENT,user_id INTEGER,filename TEXT,original_name TEXT,size INTEGER,mime_type TEXT,created_at DATETIME DEFAULT CURRENT_TIMESTAMP);
INSERT INTO users VALUES(3,'alice@example.org','$2a$10$example','爱丽丝','2024-02-03 12:00:00'),(8,'bob@example.org','hash2','Bob','2025-01-01 00:00:00');
INSERT INTO text_items VALUES (72,3,?,'2026-01-01 00:00:00'),(73,8,'Bob','2026-01-01 01:02:03.456');
INSERT INTO image_items VALUES(72,3,'image.png','图.png',4,'image/png','2026-01-01 00:00:00');
INSERT INTO file_items VALUES(72,3,'file.txt','笔记.txt',6,'text/plain','2026-01-01 00:00:00');`

const text = "  行一\r\n\t行二 \x00 "

func legacyFixture(t *testing.T, change string) (dir, source, files string) {
	t.Helper()
	root := t.TempDir()
	dir = filepath.Join(root, "new store")
	source = filepath.Join(root, "db", "old.sqlite3")
	files = filepath.Join(root, "旧文件")
	must(t, os.Mkdir(filepath.Dir(source), 0700))
	must(t, os.Mkdir(files, 0700))
	must(t, os.WriteFile(filepath.Join(files, "image.png"), []byte{0, 255, 127, 1}, 0600))
	must(t, os.WriteFile(filepath.Join(files, "file.txt"), []byte("文件"), 0600))
	db, err := connect(source, "rwc")
	must(t, err)
	_, err = db.Exec(oldSchema, text)
	must(t, err)
	if change != "" {
		_, err = db.Exec(change)
		must(t, err)
	}
	must(t, db.Close())
	return dir, source, files
}

func readBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	must(t, err)
	return b
}

func TestMigrate(t *testing.T) {
	dir, source, files := legacyFixture(t, "")
	before := readBytes(t, source)
	db := openStore(t, dir, source, files)
	if !bytes.Equal(readBytes(t, source), before) {
		t.Fatal("legacy database changed")
	}
	for _, name := range []string{"image.png", "file.txt"} {
		oldPath, newPath := filepath.Join(files, name), filepath.Join(dir, "uploads", name)
		oldFile, err := os.Stat(oldPath)
		must(t, err)
		newFile, err := os.Stat(newPath)
		must(t, err)
		if os.SameFile(oldFile, newFile) || !bytes.Equal(readBytes(t, oldPath), readBytes(t, newPath)) {
			t.Fatalf("upload is not an independent copy: %s", name)
		}
	}
	var account, kinds, actualText, created, file string
	must(t, db.QueryRow(`SELECT email||password||name||created_at FROM users WHERE id=3`).Scan(&account))
	if account != "alice@example.org$2a$10$example爱丽丝2024-02-03 12:00:00" {
		t.Fatalf("user changed: %q", account)
	}
	must(t, db.QueryRow(`SELECT group_concat(kind) FROM
		(SELECT kind FROM items WHERE user_id=3 AND COALESCE(legacy_id,id)=72 AND created_at='2026-01-01T00:00:00.000Z' ORDER BY created_at DESC,id DESC)`).Scan(&kinds))
	must(t, db.QueryRow(`SELECT content FROM items WHERE user_id=3 AND kind='text'`).Scan(&actualText))
	must(t, db.QueryRow(`SELECT created_at FROM items WHERE user_id=8 AND legacy_id=73`).Scan(&created))
	must(t, db.QueryRow(`SELECT filename||original_name||size||mime_type FROM items WHERE user_id=3 AND kind='file'`).Scan(&file))
	if kinds != "file,image,text" || actualText != text || created != "2026-01-01T01:02:03.456Z" || file != "file.txt笔记.txt6text/plain" {
		t.Fatalf("bad item migration: %q %q %q %q", kinds, actualText, created, file)
	}
	var id int
	must(t, db.QueryRow(`INSERT INTO items(user_id,kind,content,created_at) VALUES(3,'text','new','2026-02-01T00:00:00.000Z') RETURNING id`).Scan(&id))
	if id <= 73 {
		t.Fatalf("new id %d overlaps old IDs", id)
	}
	must(t, db.Close())
	for _, paths := range [][2]string{{source, files}, {source + ".offline", files + ".offline"}, {"", ""}} {
		db = openStore(t, dir, paths[0], paths[1])
		var count int
		must(t, db.QueryRow(`SELECT count(*) FROM items`).Scan(&count))
		if count != 5 {
			t.Fatalf("got %d rows after reopening", count)
		}
		must(t, db.Close())
	}
}

func TestMigrationRejectsBadData(t *testing.T) {
	for _, tc := range []struct{ change, reason string }{
		{`PRAGMA user_version=2`, "not a supported"},
		{`DROP TABLE text_items`, "not a supported"},
		{`UPDATE file_items SET filename='../outside'`, "invalid legacy file"},
		{`UPDATE file_items SET filename='..\outside'`, "invalid legacy file"},
		{`UPDATE file_items SET filename='gone.txt'`, "gone.txt"},
		{`UPDATE file_items SET size=7`, "size mismatch"},
		{`UPDATE image_items SET user_id=99`, "FOREIGN KEY"},
		{`UPDATE text_items SET created_at='invalid'`, "NOT NULL"},
	} {
		t.Run(tc.change, func(t *testing.T) {
			dir, source, files := legacyFixture(t, tc.change)
			before := readBytes(t, source)
			reject(t, dir, source, files, tc.reason)
			if !bytes.Equal(before, readBytes(t, source)) || string(readBytes(t, filepath.Join(files, "file.txt"))) != "文件" {
				t.Fatal("old data changed on failure")
			}
			if _, err := os.Stat(filepath.Join(dir, "clipboard.db")); !os.IsNotExist(err) {
				t.Fatal("failed migration published database")
			}
		})
	}
}

func TestMigrateDeletedIDs(t *testing.T) {
	dir, source, files := legacyFixture(t, `DELETE FROM text_items; DELETE FROM image_items; DELETE FROM file_items; DELETE FROM users;`)
	db := openStore(t, dir, source, files)
	var uid, id int
	must(t, db.QueryRow(`INSERT INTO users(email,password,name) VALUES('new@example.org','hash','New') RETURNING id`).Scan(&uid))
	must(t, db.QueryRow(`INSERT INTO items(user_id,kind,content,created_at) VALUES(?,'text','new','2026-02-01T00:00:00.000Z') RETURNING id`, uid).Scan(&id))
	if uid <= 8 || id <= 73 {
		t.Fatalf("reused deleted IDs: user=%d item=%d", uid, id)
	}
}

func TestRejectSymlinks(t *testing.T) {
	dir, source, files := legacyFixture(t, `UPDATE file_items SET filename='link'`)
	if err := os.Symlink(filepath.Join(files, "file.txt"), filepath.Join(files, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	reject(t, dir, source, files, "not a regular file")
	alias := filepath.Join(filepath.Dir(dir), "alias")
	must(t, os.Symlink(files, alias))
	reject(t, filepath.Join(alias, "nested", "new"), source, files, "must not contain")
	if _, err := os.Stat(filepath.Join(files, "nested")); !os.IsNotExist(err) {
		t.Fatal("created a directory in legacy uploads")
	}
}

func TestRejectAmbiguousPaths(t *testing.T) {
	dir, source, files := legacyFixture(t, "")
	reject(t, dir, source, "", "both legacy")
	reject(t, dir, source+".missing", files, ".missing")
	reject(t, dir, source, files+".missing", ".missing")
	reject(t, filepath.Join(files, "nested", "store"), source, files, "must not contain")
	must(t, os.WriteFile(source+"-wal", []byte("not checkpointed"), 0600))
	reject(t, dir, source, files, "checkpoint")
	must(t, os.MkdirAll(filepath.Join(dir, ".initializing"), 0700))
	reject(t, dir, "", "", "interrupted")
}

func TestRejectMissingUploadsAndUnknownDatabase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "clipboard.db")
	db, err := connect(path, "rwc")
	must(t, err)
	_, err = db.Exec(`CREATE TABLE unknown(id INTEGER)`)
	must(t, err)
	must(t, db.Close())
	reject(t, dir, "", "", "uploads unavailable")
	must(t, os.Mkdir(filepath.Join(dir, "uploads"), 0700))
	reject(t, dir, "", "", "unsupported database version")
}
