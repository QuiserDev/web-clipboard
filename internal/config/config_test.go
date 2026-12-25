package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigLifecycle(t *testing.T) {
	t.Setenv("DATABASE_PATH", "")
	t.Setenv("UPLOAD_PATH", "")
	root := t.TempDir()
	path := filepath.Join(root, "config.toml")
	c, err := Load(path)
	if err != nil || c.Address() != "127.0.0.1:5000" || c.Storage.Dir != filepath.Join(root, "data") {
		t.Fatal(c, err)
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, invalid := range []string{"", strings.Replace(defaults, "5000", "0", 1), defaults + "typo = 1\n", defaults + "legacy_database='broken'\n"} {
		write(invalid)
		if _, err := Load(path); err == nil {
			t.Fatalf("accepted %q", invalid)
		}
	}
	write(strings.Replace(defaults, "5000", "8200", 1))
	c, err = Load(path)
	if err != nil || c.Address() != "127.0.0.1:8200" {
		t.Fatal(c, err)
	}
	if err := os.MkdirAll(filepath.Join(root, "server/uploads"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("accepted incomplete legacy paths")
	}
	if err := os.MkdirAll(filepath.Join(root, "server/database"), 0700); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(root, "server/database/clipboard.db")
	if err := os.WriteFile(db, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err = Load(path)
	if err != nil || c.Storage.Database != db {
		t.Fatal(c, err)
	}
	if err := c.MarkInitialized(); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("missing data_dir silently reinitialized")
	}
}
