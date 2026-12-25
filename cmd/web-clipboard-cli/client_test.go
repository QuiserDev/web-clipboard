package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLocalSession(t *testing.T) {
	for _, raw := range []string{"http://cb.example.com", "https://cb.example.com:", "https://cb.example.com:65536", "https://cb.example.com:0", "https://a@cb.example.com", "https://cb.example.com/login"} {
		if _, err := origin(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	p := filepath.Join(t.TempDir(), "web-clipboard", "session.json")
	c := client{path: p}
	s := session{Server: "https://cb.example.com:8443", Email: "sample@example.test", Token: "example", Expires: time.Now().UTC().Add(time.Hour)}
	if err := c.store(s); err != nil {
		t.Fatal(err)
	}
	if err := c.setup("https://other.example.com"); err == nil {
		t.Fatal("replaced server")
	}
	if err := c.setup(s.Server); err != nil {
		t.Fatal(err)
	}
	next := client{path: p}
	if err := next.load(); err != nil || next.session != s {
		t.Fatal("session not preserved", err)
	}
	if runtime.GOOS != "windows" {
		for file, mode := range map[string]os.FileMode{p: 0600, filepath.Dir(p): 0700} {
			if stat, err := os.Stat(file); err != nil || stat.Mode().Perm() != mode {
				t.Fatal("unexpected permissions", err)
			}
		}
	}
}

func TestProxyErrorNeverReplaysWrite(t *testing.T) {
	for _, code := range []int{401, 403, 413, 500, 502} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer fixture" {
					t.Error("missing authorization")
				}
				http.Error(w, "proxy error", code)
			}))
			defer srv.Close()
			c := client{session: session{Server: srv.URL, Token: "fixture", Expires: time.Now().Add(time.Hour)}, http: srv.Client()}
			count := 0
			_, err := c.Do(func() (*http.Request, error) { count++; return http.NewRequest("POST", "/api/clipboard/text", nil) })
			if count != 1 || err == nil || !strings.Contains(err.Error(), fmt.Sprint(code)) || c.Token != "fixture" {
				t.Fatal(count, err)
			}
		})
	}
}
