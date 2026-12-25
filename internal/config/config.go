// Package config resolves all persistent paths relative to the TOML file.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const defaults = `[server]
host = "127.0.0.1"
port = 5000

[storage]
data_dir = "./data"
# Migrating from Node with custom paths? Stop Node and set both before first run.
# legacy_database = "./server/database/clipboard.db"
# legacy_uploads = "./server/uploads"
`

type Config struct {
	Server struct {
		Host string `toml:"host"`
		Port int    `toml:"port"`
	} `toml:"server"`
	Storage struct {
		Dir      string `toml:"data_dir"`
		Database string `toml:"legacy_database"`
		Uploads  string `toml:"legacy_uploads"`
	} `toml:"storage"`
	marker string
}

func (c Config) Address() string { return net.JoinHostPort(c.Server.Host, strconv.Itoa(c.Server.Port)) }

func createOnce(path, value string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(value)
	return errors.Join(err, f.Close())
}

// A guard outside data_dir prevents silently starting over on an unmounted disk.
func (c Config) MarkInitialized() error { return createOnce(c.marker, c.Storage.Dir+"\n") }

func Load(path string) (Config, error) {
	var c Config
	path, err := filepath.Abs(path)
	if err != nil {
		return c, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return c, err
	}
	if err := createOnce(path, defaults); err != nil {
		return c, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := toml.NewDecoder(bytes.NewReader(b)).DisallowUnknownFields().Decode(&c); err != nil {
		return c, fmt.Errorf("配置 %s: %w", path, err)
	}
	s := &c.Storage
	if strings.TrimSpace(c.Server.Host) == "" || c.Server.Port < 1 || c.Server.Port > 65535 || strings.TrimSpace(s.Dir) == "" {
		return c, errors.New("请检查 server.host、server.port (1–65535) 和 storage.data_dir")
	}
	if (s.Database == "") != (s.Uploads == "") {
		return c, errors.New("legacy_database 和 legacy_uploads 必须同时设置")
	}
	resolve := func(p string) string {
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return filepath.Join(filepath.Dir(path), p)
	}
	s.Dir = resolve(s.Dir)
	c.marker = path + ".initialized"
	_, err = os.Stat(filepath.Join(s.Dir, "clipboard.db"))
	if err == nil {
		s.Database, s.Uploads = "", ""
		return c, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return c, err
	}
	if _, err := os.Lstat(c.marker); !errors.Is(err, os.ErrNotExist) {
		return c, fmt.Errorf("已有部署缺少数据库，请检查挂载和配置：%s", s.Dir)
	}
	if s.Database != "" {
		s.Database, s.Uploads = resolve(s.Database), resolve(s.Uploads)
		return c, nil
	}
	// Do not load secrets from .env or guess which paths the old process used.
	for _, p := range []string{".env.production", "server/.env.production"} {
		if _, err := os.Stat(resolve(p)); !errors.Is(err, os.ErrNotExist) {
			return c, fmt.Errorf("发现旧部署配置 %s，请确认原路径并在 %s 中明确设置 legacy_database 和 legacy_uploads", p, path)
		}
	}
	if os.Getenv("DATABASE_PATH") != "" || os.Getenv("UPLOAD_PATH") != "" {
		return c, errors.New("检测到旧存储环境变量，请明确设置 legacy_database 和 legacy_uploads")
	}
	db, uploads := resolve("server/database/clipboard.db"), resolve("server/uploads")
	_, dErr := os.Stat(db)
	_, uErr := os.Stat(uploads)
	if !errors.Is(dErr, os.ErrNotExist) || !errors.Is(uErr, os.ErrNotExist) {
		if dErr != nil || uErr != nil {
			return c, fmt.Errorf("旧版路径不完整，请检查 %s 和 %s", db, uploads)
		}
		s.Database, s.Uploads = db, uploads
	}
	return c, nil
}
