package install

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func render(path, host, proto, version string, secure bool) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	Register(mux, version)
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Host = host
	if proto != "" {
		r.Header.Set("X-Forwarded-Proto", proto)
	}
	if secure {
		r.TLS = &tls.ConnectionState{}
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestRegister(t *testing.T) {
	for _, path := range []string{"/install.sh", "/install.ps1"} {
		for _, tc := range []struct {
			host, proto, want string
			tls               bool
		}{
			{"cb.example.com:8443", "https", "https://cb.example.com:8443", false},
			{"localhost:8080", "", "http://localhost:8080", false},
			{"[::1]:8080", "", "http://[::1]:8080", false},
			{"127.0.0.2:8080", "", "http://127.0.0.2:8080", false},
			{"[::1]:8443", "", "https://[::1]:8443", true},
			{"[2001:db8::1]", "HTTPS", "https://[2001:db8::1]", false},
			{"127.0.0.1", "http", "https://127.0.0.1", true},
		} {
			w := render(path, tc.host, tc.proto, "v1.2.3-rc.1+build", tc.tls)
			body := w.Body.String()
			if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(body, "'"+tc.want+"'") || !strings.Contains(body, "'v1.2.3-rc.1+build'") || strings.Contains(body, "@ORIGIN@") || strings.Contains(body, "@VERSION@") {
				t.Errorf("%s %s: invalid installer response (%d)", path, tc.host, w.Code)
			}
		}
		for _, host := range []string{"", ":80", "user@example.org", "test#foo", "test?foo", "x/other", "x:xyz", "x:0", "x:", "x:65536", "x:443:80", "::1", "[abc]", "[::1%25lo0]", "x..y", "x; echo hello", "x'$(cmd)'", "x\nfoo"} {
			if w := render(path, host, "https", "dev", false); w.Code != 400 {
				t.Errorf("%s accepted invalid Host %q", path, host)
			}
		}
		for _, host := range []string{"cb.example.com:8443", "192.0.2.1", "[2001:db8::1]", "localhost.example.org"} {
			if w := render(path, host, "", "dev", false); w.Code != 400 || !strings.Contains(w.Body.String(), "X-Forwarded-Proto") {
				t.Errorf("%s failed to reject non-local HTTP: %q", path, host)
			}
		}
		for _, proto := range []string{"https, http", "ftp", "https';cmd"} {
			if w := render(path, "localhost", proto, "dev", false); w.Code != 400 {
				t.Errorf("%s accepted invalid proto %q", path, proto)
			}
		}
		if w := render(path, "localhost", "", "dev';cmd", false); w.Code != 500 {
			t.Errorf("%s accepted unsafe version", path)
		}
	}
}

func TestEmbeddedUpdater(t *testing.T) {
	for _, ps := range []bool{true, false} {
		const base = "https://cb.example.com:8443"
		const v = "v1.2.3-rc.10"
		for _, host := range []string{"https://example.com/path", "http://example.com", "https://example.com'", "https://a@b", "https://example.com:0"} {
			if _, err := UpdateScript(host, v, ps); err == nil {
				t.Errorf("accepted unexpected origin %q", host)
			}
		}
		if _, err := UpdateScript(base, "bad'version", ps); err == nil {
			t.Fatal("accepted invalid version")
		}
		script, err := UpdateScript(base, v, ps)
		if err != nil || !strings.Contains(script, "'"+base+"'") || !strings.Contains(script, "'"+v+"'") || !strings.Contains(script, "WEB_CLIPBOARD_UPDATE_FROM") {
			t.Fatal("missing origin, version or ownership check", err)
		}
	}
}

func TestPowerShellSyntax(t *testing.T) {
	for _, name := range []string{"pwsh", "powershell"} {
		if exe, err := exec.LookPath(name); err == nil {
			cmd := exec.Command(exe, "-NoProfile", "-NonInteractive", "-Command", "[void][scriptblock]::Create([Console]::In.ReadToEnd())")
			cmd.Stdin = strings.NewReader(windows)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			return
		}
	}
	t.Skip("PowerShell unavailable")
}

func requireUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("requires curl")
	}
}

const systemPath = ":/usr/bin:/bin:/usr/sbin:/sbin:/usr/local/bin"

// Simulate uname and Termux's package architecture, not the actual platforms.
// With an empty manifest the installer must report the exact missing asset.
func TestUnixPlatformSelection(t *testing.T) {
	requireUnix(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cli/SHA256SUMS" {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
	}))
	defer server.Close()
	for _, tc := range []struct{ kernel, machine, termux, asset string }{
		{"Linux", "x86_64", "", "linux-amd64"},
		{"Linux", "i686", "", "linux-386"},
		{"Linux", "aarch64", "", "linux-arm64"},
		{"Linux", "riscv64", "", "linux-riscv64"},
		{"Darwin", "x86_64", "", "darwin-amd64"},
		{"Darwin", "arm64", "", "darwin-arm64"},
		{"FreeBSD", "amd64", "", "freebsd-amd64"},
		{"FreeBSD", "arm64", "", "freebsd-arm64"},
		{"OpenBSD", "amd64", "", "openbsd-amd64"},
		{"OpenBSD", "arm64", "", "openbsd-arm64"},
		{"Linux", "aarch64", "arm", "android-arm"},
		{"Linux", "aarch64", "aarch64", "android-arm64"},
	} {
		t.Run(tc.asset, func(t *testing.T) {
			home := t.TempDir()
			uname := fmt.Sprintf("#!/bin/sh\ncase $1 in -s) echo %s;; -m) echo %s;; esac\n", tc.kernel, tc.machine)
			if err := os.WriteFile(filepath.Join(home, "uname"), []byte(uname), 0700); err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(home, ".local", "bin")
			cmd := exec.Command("/bin/sh")
			cmd.Env = []string{"HOME=" + home, "PATH=" + home + systemPath}
			if tc.termux != "" {
				bin = filepath.Join(home, "usr", "bin")
				cmd.Env = append(cmd.Env, "TERMUX_VERSION=test", "PREFIX="+filepath.Dir(bin))
				if err := os.WriteFile(filepath.Join(home, "dpkg"), []byte("#!/bin/sh\necho "+tc.termux+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			cmd.Stdin = render("/install.sh", strings.TrimPrefix(server.URL, "http://"), "", "dev", false).Body
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "web-clipboard-cli-"+tc.asset) {
				t.Fatalf("%v: %s", err, out)
			}
			if _, err := os.Stat(bin); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Use only a temporary HOME, a loopback release server and stub CLI files. The
// installer itself runs unmodified through sh's stdin and uses the real curl.
func TestUnixInstaller(t *testing.T) {
	requireUnix(t)
	home := filepath.Join(t.TempDir(), "user with spaces")
	bin := filepath.Join(home, ".local", "bin")
	tools := filepath.Join(home, "tools")
	if err := os.MkdirAll(tools, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// Keep the release fixture deterministic even on hosts with emulation.
	write(filepath.Join(tools, "uname"), "#!/bin/sh\ncase $1 in -s) echo Linux;; -m) echo armv7l;; esac\n")
	const asset = "web-clipboard-cli-linux-arm"
	const stub = `#!/bin/sh
case "$1" in
  -v) echo %s ;;
  --setup) printf '%%s' "$2" > "$HOME/setup"; exit %d ;;
  *) exit 2 ;;
esac
`
	type release struct{ version, fault string }
	var current atomic.Value
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := current.Load().(release)
		setup := 0
		if rel.fault == "setup" {
			setup = 1
		}
		data := fmt.Sprintf(stub, rel.version, setup)
		switch r.URL.Path {
		case "/cli/SHA256SUMS":
			line := fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(data)), asset)
			fmt.Fprint(w, line)
			if rel.fault == "duplicate" {
				fmt.Fprint(w, line)
			}
		case "/cli/" + asset:
			downloads.Add(1)
			switch rel.fault {
			case "corrupt":
				fmt.Fprint(w, "#!/bin/sh\ntouch \"$HOME/executed\"\n")
			case "download":
				http.Error(w, "unavailable", 503)
			case "redirect":
				http.Redirect(w, r, "/redirected", 302)
			default:
				fmt.Fprint(w, data)
			}
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	path := tools + systemPath
	run := func(version, fault string) string {
		t.Helper()
		current.Store(release{version, fault})
		if fault == "version" {
			version = "unexpected"
		}
		w := render("/install.sh", strings.TrimPrefix(server.URL, "http://"), "", version, false)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/bin/sh")
		cmd.Env = []string{"HOME=" + home, "PATH=" + path}
		cmd.Dir = home
		cmd.Stdin = w.Body
		out, err := cmd.CombinedOutput()
		if (err == nil) != (fault == "") || ctx.Err() != nil {
			t.Fatalf("version=%s fault=%s: %v, %s", version, fault, err, out)
		}
		return string(out)
	}
	thirdParty := "#!/bin/sh\ntouch \"$HOME/executed\"\n"
	write(filepath.Join(tools, "cbf"), thirdParty)
	if out := run("v1", "collision"); !strings.Contains(out, "cbf") || downloads.Load() != 0 {
		t.Fatal(out)
	}
	if read(filepath.Join(tools, "cbf")) != thirdParty {
		t.Fatal("changed external command")
	}
	if err := os.Remove(filepath.Join(tools, "cbf")); err != nil {
		t.Fatal(err)
	}
	if out := run("v1", ""); !strings.Contains(out, "PATH") || !strings.Contains(out, bin) {
		t.Fatal(out)
	}
	if read(filepath.Join(home, "setup")) != server.URL {
		t.Fatal("lost origin or port")
	}
	path = bin + ":" + path
	check := func(version string) {
		t.Helper()
		for _, name := range []string{"cbt", "cbf", "cbd"} {
			p := filepath.Join(bin, name)
			if target, err := os.Readlink(p); err != nil || target != "web-clipboard-cli" || read(p) != fmt.Sprintf(stub, version, 0) {
				t.Fatalf("broken %s: %s, %v", name, target, err)
			}
		}
		if files, err := os.ReadDir(bin); err != nil || len(files) != 5 {
			t.Fatalf("unexpected leftovers: %v, %v", files, err)
		}
	}
	check("v1")
	run("v1", "")
	if downloads.Load() != 1 {
		t.Fatal("redownloaded unchanged release")
	}
	for _, fault := range []string{"download", "corrupt", "duplicate", "redirect", "version", "setup"} {
		run("v2", fault)
		check("v1")
	}
	run("v2", "")
	check("v2")
	local := filepath.Join(bin, "cbd")
	if err := os.Remove(local); err != nil {
		t.Fatal(err)
	}
	write(local, thirdParty)
	run("v3", "collision")
	if read(local) != thirdParty || read(filepath.Join(bin, "cbt")) != fmt.Sprintf(stub, "v2", 0) {
		t.Fatal("overwrote existing command")
	}
	if _, err := os.Stat(filepath.Join(home, "executed")); !os.IsNotExist(err) {
		t.Fatal("ran unverified program")
	}
}
