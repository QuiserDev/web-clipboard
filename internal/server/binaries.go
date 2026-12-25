package server

import (
	"net/http"
	"os"
	"regexp"
	"strings"
)

// An optional, separately packaged release directory. Never expose a directory
// listing or serve an arbitrary file from the installation/data directory.
var artifact = regexp.MustCompile(`^web-clipboard-cli-((linux|darwin|android|freebsd|openbsd)-(386|amd64|arm|arm64|riscv64)|windows-(386|amd64|arm64)\.exe)$`)

func binaries(dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/cli/")
		if name != "SHA256SUMS" && !artifact.MatchString(name) {
			http.NotFound(w, r)
			return
		}
		f, err := os.OpenInRoot(dir, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(w, r, name, info.ModTime(), f)
	}
}
