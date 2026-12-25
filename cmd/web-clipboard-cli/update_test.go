package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExplicitUpdateCheck(t *testing.T) {
	prev := version
	defer func() { version = prev }()
	version = "v2.0.0-rc.9"
	for _, tc := range []struct {
		remote, message string
		status          int
	}{
		{"v2.0.0-rc.10", "发现新版本", 200}, {"v2.0.0", "发现新版本", 200},
		{"v2.0.0-rc.9+build", "已是最新版本", 200}, {"v1.9.8", "不降级", 200},
		{"dev", "开发版本", 200}, {"invalid", "", 200}, {strings.Repeat("a", 5000), "", 200},
		{"", "", 401}, {"", "", 404}, {"", "", 503},
	} {
		t.Run(fmt.Sprintf("%d-%.20s", tc.status, tc.remote), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api/cli/version" || !strings.HasPrefix(r.URL.Query().Get("asset"), "web-clipboard-cli-") || r.Header.Get("Authorization") != "" {
					t.Error("unexpected or authenticated update request")
				}
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"version":%q}`, tc.remote)
			}))
			defer srv.Close()
			c := client{session: session{Server: srv.URL, Token: "fixture"}, http: srv.Client()}
			var out strings.Builder
			err := c.checkUpdate(&out, false)
			if (err != nil) != (tc.message == "") || !strings.Contains(out.String(), tc.message) || c.Token != "fixture" {
				t.Fatalf("result=%q err=%v", out.String(), err)
			}
		})
	}
}
