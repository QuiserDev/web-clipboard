package server

import (
	"database/sql"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"

	"github.com/QuiserDev/web-clipboard/internal/auth"
	"github.com/QuiserDev/web-clipboard/internal/install"
	"github.com/QuiserDev/web-clipboard/internal/protocol"
)

type service struct {
	db      *sql.DB
	uploads string
}

func New(db *sql.DB, uploads string, web fs.FS, cliDir, version string) http.Handler {
	s := service{db, uploads}
	mux := http.NewServeMux()
	a := auth.New(db)
	a.Register(mux)
	install.Register(mux, version)
	mux.Handle("GET /cli/", binaries(cliDir))
	mux.HandleFunc("GET /api/cli/version", cliVersion(cliDir, version))
	for _, kind := range []string{"text", "file", "image"} {
		path := "/api/clipboard/" + kind
		register := func(pattern string, h http.HandlerFunc) {
			mux.HandleFunc(pattern, a.Require(func(w http.ResponseWriter, r *http.Request) { r.SetPathValue("kind", kind); h(w, r) }))
		}
		register("GET "+path, s.list)
		register("DELETE "+path, s.delete)
		register("DELETE "+path+"/{id}", s.delete)
		if kind == "text" {
			register("POST "+path, s.text)
		} else {
			register("POST "+path, s.upload)
		}
	}
	mux.HandleFunc("GET /uploads/{name}", a.Require(s.download))
	mux.HandleFunc("GET /api/cli/limits", a.Require(func(w http.ResponseWriter, r *http.Request) { reply(w, 200, protocol.Limits{}) }))
	mux.HandleFunc("GET /api/cli/items", a.Require(s.timeline))
	mux.HandleFunc("POST /api/cli/resolve", a.Require(s.resolve))
	mux.HandleFunc("GET /api/cli/text/{id}", a.Require(s.readText))
	files := http.FileServerFS(web)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if r.Method != "GET" && r.Method != "HEAD" || path == "/api" || path == "/uploads" || strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/uploads/") {
			fail(w, 404, "资源不存在")
			return
		}
		if !strings.HasPrefix(path, "/assets/") {
			r.URL.Path = "/"
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/uploads/") {
			w.Header().Set("Cache-Control", "private, no-store")
		}
		mux.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"message": msg})
}
func internal(w http.ResponseWriter, err error) {
	log.Printf("处理剪贴板请求失败: %v", err)
	fail(w, 500, "无法处理请求")
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, "无效的请求内容或内容过长")
		return false
	}
	return true
}
