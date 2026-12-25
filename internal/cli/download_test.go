package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/QuiserDev/web-clipboard/internal/protocol"
)

func TestList(t *testing.T) {
	for _, test := range []struct{ args, kind, limit string }{
		{"-l", "", "10"}, {"--list", "", "10"}, {"-lt", "text", "10"}, {"-li", "image", "10"}, {"-lf", "file", "10"}, {"-ln20", "", "20"}, {"-ltn20", "text", "20"}, {"-lfn20", "file", "20"}, {"-lf -n20", "file", "20"}, {"-l -f -n 20", "file", "20"}, {"--list -f -n 20", "file", "20"},
	} {
		calls := 0
		client := fakeClient{handle: func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "GET" || r.URL.Path != "/api/cli/items" || r.URL.Query().Get("kind") != test.kind || r.URL.Query().Get("limit") != test.limit {
				t.Fatalf("%s: %s", test.args, r.URL)
			}
			return items(protocol.Item{Kind: "text", Content: "abc \n def\x1b[31m", CreatedAt: "2026-12-01"}, protocol.Item{Kind: "image", OriginalName: "图 片.png", Size: 56})
		}}
		var out, report bytes.Buffer
		err := Run("cbd", strings.Fields(test.args), client, nil, &out, &report, false)
		if err != nil || calls != 1 || report.Len() != 0 || strings.Count(out.String(), "\n") != 2 || strings.Contains(out.String(), "\x1b") {
			t.Fatalf("%s %v %q", test.args, err, out.String())
		}
		for _, s := range []string{"[1] 文本", "abc def", "2026-12-01", "[2] 图片", "图 片.png", "56 B"} {
			if !strings.Contains(out.String(), s) {
				t.Errorf("missing %q in %q", s, out.String())
			}
		}
	}
}

func TestDownloadOptions(t *testing.T) {
	for _, test := range []struct {
		args, kind string
		positions  []int
	}{
		{"", "", []int{1}}, {"1", "", []int{1}}, {"-t", "text", []int{1}}, {"-t1", "text", []int{1}}, {"-i 1", "image", []int{1}}, {"-i4", "image", []int{4}}, {"-f", "file", []int{1}}, {"-f2 1 8", "file", []int{2, 1, 8}}, {"1 2 3", "", []int{1, 2, 3}},
	} {
		o, err := parseDownload(strings.Fields(test.args))
		if err != nil || o.list || o.kind != test.kind || !reflect.DeepEqual(test.positions, o.positions) {
			t.Errorf("%s: %+v %v", test.args, o, err)
		}
	}
}

func TestPrintedText(t *testing.T) {
	for _, tt := range []struct {
		args, text string
		tty        bool
		want       string
	}{
		{"", "abc", true, "abc\n"}, {"-t", "abc", false, "abc"},
		{"-t", " abc\t ", true, " abc\t \n"}, {"-t1", "abc\r\n", true, "abc\r\n"},
		{"1 2", "abc\n\n", true, "abc\n\nabc\n\n"}, {"1 2", "abc", true, "abc\nabc\n"},
		{"1 2", "abc\n", false, "abc\n\nabc\n"},
	} {
		args := strings.Fields(tt.args)
		client := fakeClient{handle: func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/api/cli/resolve" {
				record := protocol.Item{ID: 1, Kind: "text"}
				if len(args) == 2 {
					return items(record, record)
				}
				return items(record)
			}
			return response(tt.text)
		}}
		var out, report bytes.Buffer
		if err := Run("cbd", args, client, nil, &out, &report, tt.tty); err != nil || out.String() != tt.want || report.Len() != 0 {
			t.Errorf("%+v: got %q, stderr %q, err %v", tt, out.String(), report.String(), err)
		}
	}
}

func TestResolveOnceMixedBatch(t *testing.T) {
	t.Chdir(t.TempDir())
	var calls []string
	client := fakeClient{handle: func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		switch r.URL.Path {
		case "/api/cli/resolve":
			var sel protocol.Selection
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&sel) != nil || sel.Kind != "" || !reflect.DeepEqual(sel.Positions, []int{3, 1, 9, 2, 4}) {
				t.Fatalf("bad selection %+v", sel)
			}
			return items(protocol.Item{ID: 4, Kind: "text"}, protocol.Item{ID: 6, Kind: "image", URL: "/uploads/image", OriginalName: `../../folder\图 🚀.png`, Size: 3}, protocol.Item{}, protocol.Item{ID: 5, Kind: "file", URL: "/uploads/deleted", OriginalName: "deleted"}, protocol.Item{ID: 2, Kind: "text"})
		case "/api/cli/text/4":
			return response("\tA\n")
		case "/uploads/image":
			return response("\x00\x01\x02")
		case "/uploads/deleted":
			return nil, errors.New("404 已删除")
		case "/api/cli/text/2":
			return response(" B ")
		default:
			t.Fatalf("unexpected request %s", r.URL)
			return nil, nil
		}
	}}
	var out, report bytes.Buffer
	err := Run("cbd", []string{"3", "1", "9", "2", "4"}, client, nil, &out, &report, false)
	if err == nil || out.String() != "\tA\n\n B " || !strings.Contains(report.String(), "[9]") || !strings.Contains(report.String(), "404") {
		t.Fatalf("%v: %q %q", err, out.String(), report.String())
	}
	if !reflect.DeepEqual(calls, []string{"/api/cli/resolve", "/api/cli/text/4", "/uploads/image", "/uploads/deleted", "/api/cli/text/2"}) {
		t.Fatal(calls)
	}
	checkFile(t, "图 🚀.png", "\x00\x01\x02")
	if files, err := os.ReadDir("."); err != nil || len(files) != 1 {
		t.Fatalf("leftovers %v %v", files, err)
	}
}

func TestTextOutputConflict(t *testing.T) {
	for _, test := range []struct {
		answer                 string
		force, interactive, ok bool
	}{
		{"", false, false, false}, {"", false, true, false}, {"n", false, true, false}, {"y", false, true, true}, {"r", false, true, true}, {"", true, false, true},
	} {
		dir := t.TempDir()
		target := filepath.Join(dir, "a.txt")
		writeFile(t, target, "old")
		writeFile(t, filepath.Join(dir, "a (1).txt"), "keep")
		prompted, gotText := false, false
		client := fakeClient{handle: func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/api/cli/resolve" {
				return items(protocol.Item{ID: 2, Kind: "text"})
			}
			gotText = true
			return response("\n  新文字 ")
		}, prompt: func(msg string) (string, error) {
			if !strings.Contains(msg, "a (2).txt") || !strings.Contains(msg, "[n]:") {
				t.Fatal(msg)
			}
			prompted = true
			return test.answer, nil
		}}
		args := []string{"-t2", "-o", target}
		if test.force {
			args = append(args, "--force")
		}
		var out, report bytes.Buffer
		err := Run("cbd", args, client, nil, &out, &report, test.interactive)
		if (err == nil) != test.ok || prompted != test.interactive || gotText != test.ok || out.Len() != 0 || (!test.interactive && report.Len() != 0) {
			t.Fatalf("%+v: %v prompted=%t fetched=%t %q %q", test, err, prompted, gotText, out.String(), report.String())
		}
		checkFile(t, filepath.Join(dir, "a (1).txt"), "keep")
		if !test.ok || test.answer == "r" {
			checkFile(t, target, "old")
		} else {
			checkFile(t, target, "\n  新文字 ")
		}
		if test.answer == "r" {
			checkFile(t, filepath.Join(dir, "a (2).txt"), "\n  新文字 ")
		}
	}
}

func TestDownloadBatchDirectory(t *testing.T) {
	dir := t.TempDir()
	client := fakeClient{handle: func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/cli/resolve":
			return items(protocol.Item{ID: 6, Kind: "file", URL: "/uploads/a", OriginalName: "x"}, protocol.Item{ID: 7, Kind: "file", URL: "/uploads/b", OriginalName: "x", Size: 3}, protocol.Item{ID: 8, Kind: "text"})
		case "/uploads/a":
			return response("")
		case "/uploads/b":
			return response("abc")
		default:
			return response(" text ")
		}
	}}
	var out, report bytes.Buffer
	err := Run("cbd", []string{"1", "2", "3", "-o", dir, "--force"}, client, nil, &out, &report, true)
	if err != nil || out.Len() != 0 || !strings.Contains(report.String(), "100%  3 B / 3 B") || !strings.Contains(report.String(), "100%  0 B / 0 B") || !strings.Contains(report.String(), "成功 3，失败 0") {
		t.Fatalf("%v: %q %q", err, out.String(), report.String())
	}
	checkFile(t, filepath.Join(dir, "x"), "")
	checkFile(t, filepath.Join(dir, "x (1)"), "abc")
	checkFile(t, filepath.Join(dir, "text-8.txt"), " text ")
}

func TestPublishOnlyCompletedDownloads(t *testing.T) {
	for _, mode := range []string{"short", "interrupted", "conflict"} {
		dir := t.TempDir()
		target := filepath.Join(dir, "x")
		args := []string{"-f", "-o", target}
		if mode != "conflict" {
			writeFile(t, target, "before")
			args = append(args, "--force")
		}
		client := fakeClient{handle: func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/api/cli/resolve" {
				return items(protocol.Item{ID: 1, Kind: "file", Size: 5, URL: "/uploads/id"})
			}
			switch mode {
			case "short":
				return response("a")
			case "interrupted":
				return &http.Response{Body: io.NopCloser(io.MultiReader(strings.NewReader("a"), brokenReader{}))}, nil
			default:
				writeFile(t, target, "before")
				return response("after")
			}
		}}
		if err := Run("cbd", args, client, nil, io.Discard, io.Discard, false); err == nil {
			t.Fatalf("%s should fail", mode)
		}
		checkFile(t, target, "before")
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
			t.Fatalf("%s leftovers: %v %v", mode, entries, err)
		}
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
