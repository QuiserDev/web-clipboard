package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/QuiserDev/web-clipboard/internal/config"
	"github.com/QuiserDev/web-clipboard/internal/server"
	"github.com/QuiserDev/web-clipboard/internal/storage"
)

//go:embed dist/index.html dist/assets
var web embed.FS

var version = "dev"

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	path := flag.String("config", filepath.Join(filepath.Dir(exe), "config.toml"), "配置文件路径")
	showVersion := flag.Bool("version", false, "显示版本")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return nil
	}
	if flag.NArg() != 0 {
		return errors.New("未知参数，请使用 -help 查看用法")
	}
	cfg, err := config.Load(*path)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cfg.Address())
	if err != nil {
		return err
	}
	defer ln.Close()
	s := cfg.Storage
	if s.Database != "" {
		log.Printf("从 %s 和 %s 迁移至 %s，保留旧数据，首次切换需重新登录", s.Database, s.Uploads, s.Dir)
	}
	db, err := storage.Open(s.Dir, s.Database, s.Uploads)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := cfg.MarkInitialized(); err != nil {
		return err
	}
	assets, err := fs.Sub(web, "dist")
	if err != nil {
		return err
	}
	handler := server.New(db, filepath.Join(s.Dir, "uploads"), assets, filepath.Join(filepath.Dir(exe), "cli"), version)
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	log.Printf("Web Clipboard %s http://%s 数据目录：%s", version, ln.Addr(), s.Dir)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		stop()
		shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			srv.Close()
			return err
		}
		return nil
	}
}
