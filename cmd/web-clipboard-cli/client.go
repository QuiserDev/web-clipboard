package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/QuiserDev/web-clipboard/internal/cli"
)

type client struct {
	session
	path    string
	http    *http.Client
	in, out *os.File
	lines   *bufio.Reader
}

var errExpired = errors.New("登录已失效")
var errUnconfigured = errors.New("请先通过剪贴板服务提供的安装脚本配置服务地址")

func (c *client) send(req *http.Request, token string) (*http.Response, error) {
	base, err := origin(c.Server)
	if err != nil || req.URL.IsAbs() || req.URL.Host != "" || req.URL.User != nil || !strings.HasPrefix(req.URL.Path, "/") {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, errors.New("拒绝向非本站地址发送请求")
	}
	req.URL.Scheme, req.URL.Host = base.Scheme, base.Host
	req.Host = base.Host
	req.Header.Set("Accept-Encoding", "identity")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if req.ContentLength > 1<<20 {
		req.Header.Set("Expect", "100-continue")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	var result struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result)
	switch resp.StatusCode {
	case 401, 403:
		// A reverse proxy may require its own credentials. Do not prompt for
		// the clipboard password or replay a POST on a generic proxy response.
		if result.Message == "令牌无效" || result.Message == "访问令牌缺失" {
			return nil, errExpired
		}
	case 413:
		return nil, errors.New("HTTP 413：服务器或反向代理拒绝上传，文件可能过大")
	}
	return nil, fmt.Errorf("HTTP %d：%s", resp.StatusCode, strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, result.Message))
}

// Replay only a request explicitly rejected by the auth middleware. A network
// failure after a committed upload must not cause a second write.
func (c *client) Do(makeRequest func() (*http.Request, error)) (*http.Response, error) {
	if c.Server == "" {
		return nil, fmt.Errorf("%w: %w", cli.ErrAuth, errUnconfigured)
	}
	needLogin := c.Token == "" || !time.Now().Before(c.Expires)
	for {
		if needLogin {
			if err := c.login(c.Email); err != nil {
				return nil, fmt.Errorf("%w: %w", cli.ErrAuth, err)
			}
		}
		req, err := makeRequest()
		if err != nil {
			return nil, err
		}
		resp, err := c.send(req, c.Token)
		if !errors.Is(err, errExpired) {
			return resp, err
		}
		if needLogin {
			return nil, fmt.Errorf("%w: %w", cli.ErrAuth, err)
		}
		needLogin = true
	}
}

func (c *client) login(email string) error {
	if err := c.open(); err != nil {
		return err
	}
	fmt.Fprintln(c.out, "Web Clipboard ·", c.Server)
	if email == "" {
		value, err := c.Prompt("邮箱：")
		if err != nil {
			return err
		}
		email = value
	}
	if email == "" || strings.ContainsFunc(email, unicode.IsControl) {
		return errors.New("无效的邮箱")
	}
	password, err := c.password(email)
	if err != nil {
		return err
	}
	data, _ := json.Marshal(map[string]string{"email": email, "password": password})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", "/api/cli/login", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.send(req, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var next session
	if json.NewDecoder(io.LimitReader(resp.Body, 128<<10)).Decode(&next) != nil || next.Token == "" || next.Expires.IsZero() {
		return errors.New("登录响应无效，请确认服务端版本")
	}
	next.Server, next.Email = c.Server, email
	old := c.Token
	if err := c.store(next); err != nil {
		return err
	}
	if old != "" && old != next.Token {
		_ = c.revoke(old)
	}
	return nil
}

func (c *client) revoke(token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", "/api/auth/logout", nil)
	resp, err := c.send(req, token)
	if err == nil {
		resp.Body.Close()
	}
	if errors.Is(err, errExpired) {
		return nil
	}
	return err
}
