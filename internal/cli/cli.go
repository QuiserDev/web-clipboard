// Package cli implements the three clipboard commands. The caller owns the
// authenticated session and reports the error returned by Run on stderr.
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var ErrAuth = errors.New("鉴权失败")

type Client interface {
	// Do may call makeRequest again after authentication. It closes each
	// request body and returns a response only for successful HTTP statuses.
	Do(makeRequest func() (*http.Request, error)) (*http.Response, error)
	Prompt(message string) (string, error)
}

type command struct {
	client         Client
	stdout, stderr io.Writer
	interactive    bool
}

func Run(name string, args []string, client Client, stdin io.Reader, stdout, stderr io.Writer, interactive bool) error {
	help, ok := usage[name]
	if !ok {
		return fmt.Errorf("未知命令：%s", name)
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		_, err := io.WriteString(stdout, help+commonHelp)
		return err
	}
	c := command{client, stdout, stderr, interactive}
	if name == "cbd" {
		opts, err := parseDownload(args)
		if err != nil {
			return err
		}
		if opts.list {
			return c.list(opts)
		}
		return c.download(opts)
	}
	var operands []string
	for i, arg := range args {
		if arg == "--" {
			operands = append(operands, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("%s 参数无效，参见 %s -h；传入以 - 开头的内容请先加 --", name, name)
		}
		operands = append(operands, arg)
	}
	if name == "cbt" {
		return c.uploadText(operands, stdin)
	}
	return c.uploadFiles(operands)
}

func (c command) json(path string, input, output any) error {
	var payload []byte
	if input != nil {
		var err error
		payload, err = json.Marshal(input)
		if err != nil {
			return err
		}
	}
	resp, err := c.client.Do(func() (*http.Request, error) {
		if input == nil {
			return http.NewRequest(http.MethodGet, path, nil)
		}
		req, err := http.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return req, err
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if output == nil {
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	return json.NewDecoder(resp.Body).Decode(output)
}

// A failed item never causes a second resolution or a replay of earlier work.
// An empty success label means the output itself is the result (printed text).
func (c command) batch(count int, transfer func(int) (string, error)) error {
	ok, failed := 0, 0
	reported := false
	if c.interactive && count > 1 {
		defer func() {
			if reported || failed > 0 {
				fmt.Fprintf(c.stderr, "成功 %d，失败 %d\n", ok, failed)
			}
		}()
	}
	for i := range count {
		label, err := transfer(i)
		if err != nil {
			failed++
			err = fmt.Errorf("%s：%w", singleLine(label), err)
			if count == 1 || errors.Is(err, ErrAuth) {
				return err
			}
			fmt.Fprintln(c.stderr, err)
			continue
		}
		ok++
		if c.interactive && label != "" {
			reported = true
			fmt.Fprintf(c.stderr, "%s 成功\n", singleLine(label))
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d 项操作失败", failed)
	}
	return nil
}

// Keep untrusted names and previews from injecting terminal controls. Never
// apply this to the actual text written to a pipe or file.
func singleLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s)
}

// Match the web UI: 1024 per unit and at most two fractional digits.
func fileSize(n int64) string {
	value := float64(n)
	for _, unit := range []string{"B", "KB", "MB", "GB", "TB", "PB", "EB"} {
		rounded := math.Round(value*100) / 100
		if rounded < 1024 {
			return strconv.FormatFloat(rounded, 'f', -1, 64) + " " + unit
		}
		value /= 1024
	}
	return fmt.Sprintf("%d B", n)
}

// Keep a one-byte discrepancy visible even when the rounded sizes coincide.
func compareSizes(a, b int64) (string, string) {
	x, y := fileSize(a), fileSize(b)
	if a != b && x == y {
		return fmt.Sprintf("%s (%d B)", x, a), fmt.Sprintf("%s (%d B)", y, b)
	}
	return x, y
}

type progressReader struct {
	io.Reader
	label       string
	total, done int64
	last        time.Time
	width       int
	out         io.Writer
}

func (c command) progress(r io.Reader, label string, size int64) io.Reader {
	if !c.interactive {
		return r
	}
	return &progressReader{Reader: r, label: singleLine(label), total: size, out: c.stderr}
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.Reader.Read(b)
	p.done += int64(n)
	complete := p.done == p.total
	refresh := n > 0 && (complete || time.Since(p.last) >= 200*time.Millisecond)
	if p.last.IsZero() || refresh || (err != nil && !complete) {
		percent := 100
		if p.total > 0 && p.done < p.total {
			percent = min(99, int(float64(p.done)/float64(p.total)*100))
		}
		status := fmt.Sprintf("%3d%%  %s / %s", percent, fileSize(p.done), fileSize(p.total))
		fmt.Fprintf(p.out, "\r%s %-*s", p.label, p.width, status)
		p.width = len(status)
		if complete || err != nil {
			fmt.Fprintln(p.out)
		}
		p.last = time.Now()
	}
	return n, err
}
