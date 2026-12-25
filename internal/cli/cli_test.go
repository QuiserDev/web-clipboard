package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/QuiserDev/web-clipboard/internal/protocol"
)

type fakeClient struct {
	handle func(*http.Request) (*http.Response, error)
	prompt func(string) (string, error)
}

var retry = errors.New("模拟重登后重发请求")

func (c fakeClient) Do(build func() (*http.Request, error)) (*http.Response, error) {
	for {
		r, err := build()
		if err != nil {
			return nil, err
		}
		resp, err := c.handle(r)
		if r.Body != nil {
			r.Body.Close()
		}
		if err != retry {
			return resp, err
		}
	}
}

func (c fakeClient) Prompt(message string) (string, error) { return c.prompt(message) }

func response(s string) (*http.Response, error) {
	return &http.Response{Body: io.NopCloser(strings.NewReader(s)), ContentLength: int64(len(s))}, nil
}

func items(records ...protocol.Item) (*http.Response, error) {
	data, err := json.Marshal(protocol.Items{Items: records})
	if err != nil {
		return nil, err
	}
	return response(string(data))
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("%s: %q, %v; want %q", path, data, err, want)
	}
}

func TestOfflineHelpAndValidation(t *testing.T) {
	for _, cmd := range []string{"cbt", "cbf", "cbd"} {
		for _, flag := range []string{"-h", "--help"} {
			var out bytes.Buffer
			if err := Run(cmd, []string{flag}, nil, nil, &out, io.Discard, false); err != nil || !strings.Contains(out.String(), cmd) {
				t.Errorf("%s %s: %v %s", cmd, flag, err, out.String())
			}
		}
	}
	for _, args := range []string{
		"cbt", "cbt foo bar", "cbt -x", "cbf", "cbf -l", "cbf x -x", "cbd -", "cbd -x", "cbd --help 1", "cbd -tf", "cbd -t -i", "cbd -f0", "cbd -1", "cbd 0", "cbd 3x", "cbd +2", "cbd 999999999999999999999", "cbd -l -n", "cbd -nl20", "cbd -ln0", "cbd -n20", "cbd -lf2", "cbd -l 2", "cbd -l -o x", "cbd -l --force", "cbd -o", "cbd -o --force", "cbd -o a -o b", "cbd -lfn2i", "cbd -ln2 -n 3",
	} {
		parts := strings.Fields(args)
		if err := Run(parts[0], parts[1:], nil, nil, io.Discard, io.Discard, false); err == nil {
			t.Errorf("accepted %s", args)
		}
	}
	if err := Run("cbd", []string{"1", "2", "-o", filepath.Join(t.TempDir(), "one.txt")}, nil, nil, io.Discard, io.Discard, false); err == nil {
		t.Error("accepted a single output file for a batch")
	}
}

func TestTextUpload(t *testing.T) {
	for _, text := range []string{"", " \t\n", "\xff", strings.Repeat("字", 10001), strings.Repeat("🚀", 5001), strings.Repeat("a", 100000)} {
		if err := Run("cbt", nil, nil, strings.NewReader(text), io.Discard, io.Discard, false); err == nil {
			t.Error("accepted invalid text")
		}
	}
	for _, text := range []string{"\t 部署\n  下一行\n ", strings.Repeat("🚀", 5000), "-h"} {
		for _, args := range [][]string{nil, {"--", text}} {
			var out bytes.Buffer
			calls := 0
			client := fakeClient{handle: func(r *http.Request) (*http.Response, error) {
				var in struct{ Content string }
				if r.Method != "POST" || r.URL.Path != "/api/clipboard/text" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Content != text {
					t.Fatalf("wrong request or text for %d bytes", len(text))
				}
				calls++
				if calls == 1 {
					return nil, retry
				}
				return response("{}")
			}}
			if err := Run("cbt", args, client, strings.NewReader(text), &out, &out, false); err != nil || out.Len() != 0 || calls != 2 {
				t.Fatalf("%v, %q, calls %d", err, out.String(), calls)
			}
		}
	}
}

func TestUploadBatch(t *testing.T) {
	dir := t.TempDir()
	data := map[string]string{"a.jpg": "plain", "b 中文 🚀.bin": "\x89PNG\r\n\x1a\n", "c.log": "", "d.log": "拒绝", "e.log": "123456789"}
	for name, contents := range data {
		writeFile(t, filepath.Join(dir, name), contents)
	}
	var calls []string
	client := fakeClient{handle: func(r *http.Request) (*http.Response, error) {
		if r.Method == "GET" && r.URL.Path == "/api/cli/limits" {
			calls = append(calls, "limits")
			return response(`{"maxFileBytes":8}`)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil || int64(len(body)) != r.ContentLength {
			t.Fatalf("wrong body length: %d/%d, %v", len(body), r.ContentLength, err)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		mr, err := r.MultipartReader()
		if err != nil {
			t.Fatal(err)
		}
		p, err := mr.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		name := p.FileName()
		calls = append(calls, name)
		kind := "file"
		if strings.HasSuffix(name, ".bin") {
			kind = "image"
			if p.Header.Get("Content-Type") != "image/png" {
				t.Fatalf("not identified as PNG: %v", p.Header)
			}
			if len(calls) == 3 {
				return nil, retry
			}
		}
		got, err := io.ReadAll(p)
		if err != nil || r.Method != "POST" || r.URL.Path != "/api/clipboard/"+kind || p.FormName() != kind || string(got) != data[name] {
			t.Fatalf("wrong upload %s %s %q: %v", r.URL, p.FormName(), got, err)
		}
		if _, err := mr.NextPart(); err != io.EOF {
			t.Fatal("unexpected extra part", err)
		}
		if name == "d.log" {
			return nil, errors.New("HTTP 413 上传被拒绝")
		}
		return response("{}")
	}}
	args := []string{filepath.Join(dir, "a.jpg"), filepath.Join(dir, "missing"), filepath.Join(dir, "*.bin"), filepath.Join(dir, "d.log"), filepath.Join(dir, "e.log"), filepath.Join(dir, "c.log")}
	var out, report bytes.Buffer
	err := Run("cbf", args, client, nil, &out, &report, false)
	if err == nil || out.Len() != 0 || !reflect.DeepEqual(calls, []string{"limits", "a.jpg", "b 中文 🚀.bin", "b 中文 🚀.bin", "d.log", "c.log"}) {
		t.Fatalf("calls=%v out=%q err=%v", calls, out.String(), err)
	}
	for _, s := range []string{"missing", "413", "9 B", "8 B"} {
		if !strings.Contains(report.String(), s) {
			t.Errorf("missing %q in %q", s, report.String())
		}
	}
}

func TestImageProbe(t *testing.T) {
	for prefix, want := range map[string]string{
		`<?xml version="1.0"?><svg width="12">`: "image/svg+xml",
		"\x00\x00\x00\x20ftypavif":              "image/avif",
		"\x00\x00\x00\x20ftypheic":              "image/heic",
		`<html><svg>`:                           "text/html; charset=utf-8",
	} {
		if got := contentType([]byte(prefix)); got != want {
			t.Errorf("%q: got %q, want %q", prefix, got, want)
		}
	}
}

func TestShortUploadAbortsBeforeFooter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "changing")
	writeFile(t, path, "initial data")
	req, err := (command{}).fileRequest(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer req.Body.Close()
	writeFile(t, path, "short")
	if _, err := io.Copy(io.Discard, req.Body); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected short read error, got %v", err)
	}
}

func TestFileSizes(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 B", 1023: "1023 B", 1024: "1 KB", 1536: "1.5 KB", 2047: "2 KB",
		1<<20 - 1: "1 MB", 12345678: "11.77 MB", 3 << 30: "3 GB", 1 << 40: "1 TB",
	} {
		if got := fileSize(n); got != want {
			t.Errorf("%d: got %s, want %s", n, got, want)
		}
	}
	path := filepath.Join(t.TempDir(), "over")
	writeFile(t, path, strings.Repeat("x", 1025))
	limit := int64(1024)
	if _, err := (command{}).fileRequest(path, &limit); err == nil || !strings.Contains(err.Error(), "1 KB (1025 B)，超过服务端上限 1 KB (1024 B)") {
		t.Fatalf("rounded sizes obscured limit: %v", err)
	}
}

func TestProgress(t *testing.T) {
	var out bytes.Buffer
	r := (command{interactive: true, stderr: &out}).progress(strings.NewReader(strings.Repeat("x", 3072)), "demo", 3072)
	if _, err := io.ReadFull(r, make([]byte, 1536)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, r); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "\rdemo  50%  1.5 KB / 3 KB\rdemo 100%  3 KB / 3 KB  \n" {
		t.Fatalf("progress: %q", got)
	}
}

func TestStreamingUploadAndAuthStop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large")
	writeFile(t, path, "")
	if err := os.Truncate(path, 2<<20); err != nil {
		t.Fatal(err)
	}
	calls := 0
	client := fakeClient{handle: func(r *http.Request) (*http.Response, error) {
		if r.Method == "GET" {
			return response(`{"maxFileBytes":null}`)
		}
		calls++
		if calls == 2 {
			return nil, fmt.Errorf("%w：取消", ErrAuth)
		}
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Fatal(err)
		}
		return response("{}")
	}}
	var out, report bytes.Buffer
	err := Run("cbf", []string{path, path, path}, client, nil, &out, &report, true)
	if !errors.Is(err, ErrAuth) || calls != 2 || out.Len() != 0 || !strings.Contains(report.String(), "100%  2 MB / 2 MB") || !strings.Contains(report.String(), "成功 1，失败 1") {
		t.Fatalf("%v %d %q", err, calls, report.String())
	}
}
