package server

import (
	"bufio"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/QuiserDev/web-clipboard/internal/auth"
	"github.com/QuiserDev/web-clipboard/internal/protocol"
)

func safeName(name string) bool {
	return filepath.IsLocal(name) && name != "." && !strings.ContainsAny(name, "/\\\x00\r\n") && utf8.ValidString(name)
}

func (s service) upload(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	// Keep multipart's 4 KiB scans from becoming individual network reads.
	const bufferSize = 128 << 10
	if r.ContentLength >= bufferSize || r.ContentLength < 0 {
		r.Body = struct {
			io.Reader
			io.Closer
		}{bufio.NewReaderSize(r.Body, bufferSize), r.Body}
	}
	reader, err := r.MultipartReader()
	if err != nil {
		fail(w, 400, "请选择文件")
		return
	}
	part, err := reader.NextRawPart()
	if err != nil || part.FormName() != kind || !safeName(part.FileName()) {
		fail(w, 400, "请选择有效文件")
		return
	}
	original := part.FileName()
	typ, _, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
	if err != nil {
		typ = "application/octet-stream"
	}
	if kind == "image" && !strings.HasPrefix(typ, "image/") {
		fail(w, 400, "请选择有效的图片文件")
		return
	}
	// Files become readable only after the complete multipart body and DB insert.
	// Do not keep a connection or write transaction open while reading the client.
	name := rand.Text()
	path := filepath.Join(s.uploads, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		internal(w, err)
		return
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(path)
		}
	}()
	// multipart.Part returns small chunks. Coalesce disk writes without
	// retaining the file, especially on flash-backed filesystems.
	buffered := bufio.NewWriterSize(f, bufferSize)
	size, copyErr := io.Copy(buffered, part)
	if copyErr == nil {
		copyErr = buffered.Flush()
	}
	if err := f.Close(); err != nil {
		internal(w, err)
		return
	}
	if copyErr != nil {
		if errors.Is(copyErr, io.ErrUnexpectedEOF) {
			fail(w, 400, "上传中断")
		} else {
			internal(w, copyErr)
		}
		return
	}
	if _, err := reader.NextRawPart(); err != io.EOF {
		fail(w, 400, "每次仅支持上传一个完整文件")
		return
	}
	if r.Context().Err() != nil {
		return
	}
	// Make the SQL commit (not response delivery) the publication point. A
	// disconnect during RETURNING must not leave a row pointing at a removed file.
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	i, err := scan(tx.QueryRowContext(r.Context(), `INSERT INTO items(user_id,kind,filename,original_name,size,mime_type,created_at) VALUES(?,?,?,?,?,?,`+nowSQL+`) RETURNING `+fields, auth.UserID(r), kind, name, original, size, typ))
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internal(w, err)
		return
	}
	committed = true
	reply(w, 200, map[string]protocol.Item{"item": i})
}

func (s service) download(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	missing := func() { fail(w, 404, "文件不存在") }
	if !safeName(name) {
		missing()
		return
	}
	var original, typ string
	err := s.db.QueryRowContext(r.Context(), `SELECT original_name,mime_type FROM items WHERE user_id=? AND filename=?`, auth.UserID(r), name).Scan(&original, &typ)
	if errors.Is(err, sql.ErrNoRows) {
		missing()
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	file, err := os.OpenInRoot(s.uploads, name)
	if err != nil {
		missing()
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		missing()
		return
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": original}))
	w.Header().Set("Content-Type", typ)
	http.ServeContent(w, r, original, info.ModTime(), file)
}
