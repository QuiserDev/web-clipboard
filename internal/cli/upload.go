package cli

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/QuiserDev/web-clipboard/internal/protocol"
)

// Bound memory even on a pipe with no EOF. ValidateText enforces the exact
// UTF-16 count; no valid input can exceed this byte bound.
func readText(r io.Reader) ([]byte, error) {
	const maxBytes = 10000 * utf8.UTFMax
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if len(data) > maxBytes {
		return nil, errors.New("文字内容不能超过10000个字符")
	}
	return data, err
}

func (c command) uploadText(args []string, stdin io.Reader) error {
	var text string
	switch len(args) {
	case 0:
		if stdin == nil {
			return errors.New("请提供一个文字参数或通过管道输入，参见 cbt -h")
		}
		data, err := readText(stdin)
		if err != nil {
			return err
		}
		text = string(data)
	case 1:
		text = args[0]
	default:
		return errors.New("cbt 只接受一个文字参数，请用引号包住含空格的文字")
	}
	if err := protocol.ValidateText(text); err != nil {
		return err
	}
	if err := c.json("/api/clipboard/text", map[string]string{"content": text}, nil); err != nil {
		return err
	}
	if c.interactive {
		fmt.Fprintln(c.stderr, "文字上传成功")
	}
	return nil
}

func (c command) uploadFiles(args []string) error {
	if len(args) == 0 {
		return errors.New("请指定文件，参见 cbf -h")
	}
	var paths []string
	for _, arg := range args {
		if arg == "" {
			return errors.New("文件路径不能为空")
		}
		// Unix shells usually expand patterns themselves. Prefer an existing
		// literal path so names such as report[1].log still work.
		if strings.ContainsAny(arg, "*?[") {
			if _, err := os.Lstat(arg); err != nil {
				matches, err := filepath.Glob(arg)
				if err != nil {
					return fmt.Errorf("%s：%w", arg, err)
				}
				if len(matches) != 0 {
					paths = append(paths, matches...)
					continue
				}
			}
		}
		paths = append(paths, arg)
	}
	var limits protocol.Limits
	if err := c.json("/api/cli/limits", nil, &limits); err != nil {
		return err
	}
	return c.batch(len(paths), func(i int) (string, error) {
		path := paths[i]
		resp, err := c.client.Do(func() (*http.Request, error) {
			return c.fileRequest(path, limits.MaxFileBytes)
		})
		if err == nil {
			defer resp.Body.Close()
			_, err = io.Copy(io.Discard, resp.Body)
		}
		return "上传 " + path, err
	})
}

type uploadBody struct {
	io.Reader
	io.Closer
}

// A shortened file must abort the upload rather than emit a valid multipart
// footer after a partial file. Ignore later appends beyond the checked size.
type exactReader struct{ io.LimitedReader }

func (r *exactReader) Read(p []byte) (int, error) {
	n, err := r.LimitedReader.Read(p)
	if err == io.EOF && r.N > 0 {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func contentType(probe []byte) string {
	// Supplement net/http's sniffing with image formats it reports as plain
	// text or generic binary. Only inspect the bounded prefix, never the suffix.
	if len(probe) >= 12 && string(probe[4:8]) == "ftyp" {
		switch string(probe[8:12]) {
		case "avif", "avis":
			return "image/avif"
		case "heic", "heix":
			return "image/heic"
		}
	}
	if bytes.HasPrefix(bytes.TrimSpace(probe), []byte("<")) {
		d := xml.NewDecoder(bytes.NewReader(probe))
		for {
			token, err := d.Token()
			if err != nil {
				break
			}
			if start, ok := token.(xml.StartElement); ok {
				if start.Name.Local == "svg" {
					return "image/svg+xml"
				}
				break
			}
		}
	}
	return http.DetectContentType(probe)
}

// Reopen on every attempt so a 401 partway through a transfer never reuses a
// consumed reader. Only multipart framing and a MIME probe live in memory.
func (c command) fileRequest(path string, limit *int64) (*http.Request, error) {
	name := filepath.Base(path)
	if !utf8.ValidString(name) || strings.ContainsAny(name, "\\\r\n") {
		return nil, errors.New("文件名无效")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("只能上传普通文件")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	req, err := c.multipartRequest(file, name, limit)
	if err != nil {
		file.Close()
	}
	return req, err
}

func (c command) multipartRequest(f *os.File, name string, limit *int64) (*http.Request, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if limit != nil && size > *limit {
		actual, maximum := compareSizes(size, *limit)
		return nil, fmt.Errorf("文件大小 %s，超过服务端上限 %s", actual, maximum)
	}
	var probe [512]byte
	n, err := f.ReadAt(probe[:], 0)
	if err != nil && err != io.EOF {
		return nil, err
	}
	typ := contentType(probe[:n])
	kind := "file"
	if strings.HasPrefix(typ, "image/") {
		kind = "image"
	}
	var framing bytes.Buffer
	mw := multipart.NewWriter(&framing)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": kind, "filename": name}))
	h.Set("Content-Type", typ)
	if _, err := mw.CreatePart(h); err != nil {
		return nil, err
	}
	split := framing.Len()
	if err := mw.Close(); err != nil {
		return nil, err
	}
	data := &exactReader{io.LimitedReader{R: f, N: size}}
	r := io.MultiReader(bytes.NewReader(framing.Bytes()[:split]),
		c.progress(data, name, size), bytes.NewReader(framing.Bytes()[split:]))
	req, err := http.NewRequest(http.MethodPost, "/api/clipboard/"+kind, uploadBody{r, f})
	if err != nil {
		return nil, err
	}
	req.ContentLength = size + int64(framing.Len())
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req, nil
}
