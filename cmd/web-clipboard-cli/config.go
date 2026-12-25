package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type session struct {
	Server  string    `json:"server"`
	Email   string    `json:"email,omitempty"`
	Token   string    `json:"token,omitempty"`
	Expires time.Time `json:"expiresAt"`
}

func origin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || u.String() != raw {
		return nil, errors.New("服务地址无效，请从剪贴板服务重新安装")
	}
	if u.Port() != "" || strings.HasSuffix(u.Host, ":") {
		if port, err := strconv.ParseUint(u.Port(), 10, 16); err != nil || port == 0 {
			return nil, errors.New("服务端口无效")
		}
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())) {
		return nil, errors.New("请通过 HTTPS 安装和访问剪贴板（本机回环地址除外）")
	}
	return u, nil
}

func (c *client) load() error {
	info, err := os.Lstat(c.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return errors.New("客户端配置文件无效")
	}
	if err := protect(c.path, false); err != nil {
		return err
	}
	b, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &c.session); err != nil {
		return errors.New("客户端配置损坏")
	}
	_, err = origin(c.Server)
	return err
}

func (c *client) store(s session) error {
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("配置目录无效: %s", dir)
	}
	if err := protect(dir, true); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".session-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := protect(f.Name(), false); err != nil {
		f.Close()
		return err
	}
	if err := errors.Join(json.NewEncoder(f).Encode(s), f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), c.path); err != nil {
		return err
	}
	c.session = s
	return nil
}

func (c *client) setup(address string) error {
	if _, err := origin(address); err != nil {
		return err
	}
	if c.Server != "" && c.Server != address {
		return errors.New("本机已配置另一剪贴板实例，未更改服务地址或账号")
	}
	if c.Server == "" {
		if err := c.store(session{Server: address}); err != nil {
			return err
		}
	}
	if c.Token != "" || c.open() != nil {
		return nil
	}
	return c.login(c.Email)
}
