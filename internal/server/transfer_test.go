package server

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuiserDev/web-clipboard/internal/auth"
	"github.com/QuiserDev/web-clipboard/internal/storage"
)

func TestCancelledUploadDoesNotBlockOrPublish(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	uploadDir := filepath.Join(dir, "uploads")
	s := service{db: db, uploads: uploadDir}
	var header bytes.Buffer
	m := multipart.NewWriter(&header)
	if _, err := m.CreateFormFile("file", "broken.dat"); err != nil {
		t.Fatal(err)
	}
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	req := httptest.NewRequest(http.MethodPost, "/", pr)
	req.Header.Set("Content-Type", m.FormDataContentType())
	req.SetPathValue("kind", "file")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); s.upload(w, req) }()
	if _, err := pw.Write(header.Bytes()); err != nil {
		t.Fatal(err)
	}
	if _, err := pw.Write(make([]byte, 1<<20)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var n int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM items WHERE user_id=?", auth.UserID(req)).Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	pw.Close()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("upload stuck")
	}
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
	if entries, err := os.ReadDir(uploadDir); err != nil || len(entries) > 0 {
		t.Fatal(entries, err)
	}
}
