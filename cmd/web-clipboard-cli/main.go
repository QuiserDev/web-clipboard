package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuiserDev/web-clipboard/internal/cli"
	"golang.org/x/term"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	args := os.Args[1:]
	if len(args) == 1 && (args[0] == "-v" || args[0] == "--version") {
		fmt.Println(version)
		return nil
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		return cli.Run(name, args, nil, nil, os.Stdout, os.Stderr, false)
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 60 * time.Second
	c := &client{path: filepath.Join(root, "web-clipboard", "session.json"), http: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	defer c.close()
	if err := c.load(); err != nil {
		return err
	}
	if len(args) == 2 && args[0] == "--setup" {
		return c.setup(args[1])
	}
	if name != "cbt" && name != "cbf" && name != "cbd" {
		return errors.New("请使用 cbt、cbf 或 cbd 命令")
	}
	if len(args) == 1 && (args[0] == "-c" || args[0] == "--config") {
		return c.menu()
	}
	if len(args) == 1 && args[0] == "--check-update" {
		return c.checkUpdate(os.Stdout, false)
	}
	var input io.Reader = os.Stdin
	if term.IsTerminal(int(os.Stdin.Fd())) {
		input = nil
	}
	interactive := input == nil && term.IsTerminal(int(os.Stdout.Fd())) && term.IsTerminal(int(os.Stderr.Fd()))
	return cli.Run(name, args, c, input, os.Stdout, os.Stderr, interactive)
}
