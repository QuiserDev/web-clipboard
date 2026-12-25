package cli

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/QuiserDev/web-clipboard/internal/protocol"
)

func (c command) list(o downloadOptions) error {
	var records protocol.Items
	endpoint := fmt.Sprintf("/api/cli/items?limit=%d&kind=%s", o.limit, o.kind)
	if err := c.json(endpoint, nil, &records); err != nil {
		return err
	}
	kinds := map[string]string{"text": "文本", "file": "文件", "image": "图片"}
	for i, item := range records.Items {
		name, size := item.OriginalName, fileSize(item.Size)
		if item.Kind == "text" {
			name, size = strings.Join(strings.Fields(item.Content), " "), ""
		}
		if _, err := fmt.Fprintf(c.stdout, "[%d] %s\t%s\t%s\t%s\n", i+1, kinds[item.Kind], singleLine(name), size, singleLine(item.CreatedAt)); err != nil {
			return err
		}
	}
	return nil
}

func (c command) download(o downloadOptions) error {
	var records protocol.Items
	sel := protocol.Selection{Kind: o.kind, Positions: o.positions}
	if err := c.json("/api/cli/resolve", sel, &records); err != nil {
		return err
	}
	if len(records.Items) != len(o.positions) {
		return errors.New("服务端返回的记录数量与请求不符")
	}
	wroteText := false
	var saved []os.FileInfo
	return c.batch(len(records.Items), func(i int) (string, error) {
		item := records.Items[i]
		label := fmt.Sprintf("获取 [%d]", o.positions[i])
		if item.ID <= 0 {
			return label, errors.New("序号超出范围，记录不存在")
		}
		if item.Kind == "text" && o.output == "" {
			resp, err := c.fetch(item)
			if err != nil {
				return label, err
			}
			defer resp.Body.Close()
			// Only text records (limited to 10000 characters) are buffered, so a
			// failed fetch cannot leave a separator or partial record in the pipe.
			data, err := readText(resp.Body)
			if err != nil {
				return label, err
			}
			if wroteText && !c.interactive {
				if _, err := io.WriteString(c.stdout, "\n"); err != nil {
					return label, err
				}
			}
			if c.interactive && len(data) > 0 && data[len(data)-1] != '\n' {
				data = append(data, '\n')
			}
			if _, err := c.stdout.Write(data); err != nil {
				return label, err
			}
			wroteText = true
			return "", nil
		}
		target, err := o.destination(item)
		if err != nil {
			return label, err
		}
		target, replace, err := c.confirm(target, o.force, saved)
		if err != nil {
			return label, err
		}
		if err := c.save(item, target, replace); err != nil {
			return label + " " + target, err
		}
		if info, err := os.Lstat(target); err == nil {
			saved = append(saved, info)
		}
		return label + " " + target, nil
	})
}

func (c command) fetch(item protocol.Item) (*http.Response, error) {
	endpoint := item.URL
	switch item.Kind {
	case "text":
		endpoint = "/api/cli/text/" + strconv.FormatInt(item.ID, 10)
	case "file", "image":
		if !strings.HasPrefix(endpoint, "/uploads/") {
			return nil, errors.New("无效的文件地址")
		}
	default:
		return nil, errors.New("未知的记录类型")
	}
	return c.client.Do(func() (*http.Request, error) {
		return http.NewRequest(http.MethodGet, endpoint, nil)
	})
}

func (o downloadOptions) destination(item protocol.Item) (string, error) {
	if o.output != "" && !o.directory {
		return o.output, nil
	}
	name := path.Base(strings.ReplaceAll(item.OriginalName, `\`, "/"))
	if item.Kind == "text" {
		name = fmt.Sprintf("text-%d.txt", item.ID)
	}
	if name == "." || !filepath.IsLocal(name) || strings.ContainsAny(name, "\x00\r\n") {
		return "", errors.New("远端文件名无效")
	}
	return filepath.Join(o.output, name), nil
}

func nextName(target string) (string, error) {
	ext := filepath.Ext(target)
	if ext == filepath.Base(target) {
		ext = "" // .env -> .env (1)
	}
	stem := strings.TrimSuffix(target, ext)
	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate, nil
		} else if err != nil {
			return "", err
		}
	}
}

func (c command) confirm(target string, force bool, saved []os.FileInfo) (string, bool, error) {
	info, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return target, false, nil
	}
	if err != nil {
		return "", false, err
	}
	if info.IsDir() {
		return "", false, fmt.Errorf("%s 已是目录", target)
	}
	// Even --force must not overwrite an earlier result of this batch, including
	// names that differ only in case on a case-insensitive filesystem.
	for _, previous := range saved {
		if os.SameFile(info, previous) {
			candidate, err := nextName(target)
			return candidate, false, err
		}
	}
	if force {
		return target, true, nil
	}
	if !c.interactive {
		return "", false, fmt.Errorf("%s 已存在，拒绝覆盖；确认覆盖请使用 --force", target)
	}
	candidate, err := nextName(target)
	if err != nil {
		return "", false, err
	}
	answer, err := c.client.Prompt(fmt.Sprintf("文件 %s 已存在。\n[y] 覆盖\n[n] 取消\n[r] 重命名为 %s\n请选择 [n]: ", singleLine(target), singleLine(candidate)))
	if err != nil {
		return "", false, err
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y":
		return target, true, nil
	case "r":
		return candidate, false, nil
	default:
		return "", false, errors.New("已取消覆盖")
	}
}

func (c command) save(item protocol.Item, target string, replace bool) error {
	f, err := os.CreateTemp(filepath.Dir(target), ".clipboard-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	copyErr := c.copyRecord(f, item, target)
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if replace {
		return os.Rename(f.Name(), target)
	}
	// Publishing via a hard link is exclusive even if another process creates
	// the destination between the conflict check and the end of the transfer.
	return os.Link(f.Name(), target)
}

func (c command) copyRecord(dst io.Writer, item protocol.Item, target string) error {
	resp, err := c.fetch(item)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if item.Kind == "text" {
		_, err = io.Copy(dst, resp.Body)
		return err
	}
	n, err := io.Copy(dst, c.progress(resp.Body, target, item.Size))
	if err == nil && n != item.Size {
		want, got := compareSizes(item.Size, n)
		return fmt.Errorf("文件大小不符：应为 %s，收到 %s", want, got)
	}
	return err
}
