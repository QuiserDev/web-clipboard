// Package install serves the per-instance CLI installers.
package install

import (
	_ "embed"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

//go:embed install.sh
var unix string

//go:embed install.ps1
var windows string

var (
	label     = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	versionID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.+_-]*$`)
)

// Both scripts interpolate the origin as a single-quoted literal. Accept only
// DNS names, IPv4 and bracketed IPv6, with an optional numeric TCP port.
func validHost(host string, localOnly bool) bool {
	name := host
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		name = host[1 : len(host)-1]
	} else if strings.Contains(host, ":") {
		h, p, err := net.SplitHostPort(host)
		if err != nil {
			return false
		}
		if port, err := strconv.ParseUint(p, 10, 16); err != nil || port == 0 {
			return false
		}
		name = h
	}
	// Match the client's --setup policy before downloading executable code.
	if localOnly && name != "localhost" && !net.ParseIP(name).IsLoopback() {
		return false
	}
	if strings.HasPrefix(host, "[") {
		ip, err := netip.ParseAddr(name)
		return err == nil && ip.Is6() && ip.Zone() == ""
	}
	name = strings.TrimSuffix(name, ".")
	if len(name) > 253 {
		return false
	}
	for _, s := range strings.Split(name, ".") {
		if !label.MatchString(s) {
			return false
		}
	}
	return true
}

func origin(r *http.Request) (string, bool) {
	scheme := "http"
	if proto := r.Header.Values("X-Forwarded-Proto"); len(proto) != 0 {
		scheme = strings.ToLower(strings.TrimSpace(proto[0]))
		if len(proto) != 1 || (scheme != "http" && scheme != "https") {
			return "", false
		}
	}
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host, validHost(r.Host, scheme == "http")
}

func Register(mux *http.ServeMux, version string) {
	for path, script := range map[string]string{"/install.sh": unix, "/install.ps1": windows} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			base, ok := origin(r)
			if !ok {
				http.Error(w, "服务地址无效。非本机安装请使用 HTTPS；反向代理应保留外部 Host 并设置 X-Forwarded-Proto: https。", http.StatusBadRequest)
				return
			}
			if !versionID.MatchString(version) {
				http.Error(w, "Invalid CLI version", http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte(strings.NewReplacer("@ORIGIN@", base, "@VERSION@", version).Replace(script)))
		})
	}
}
