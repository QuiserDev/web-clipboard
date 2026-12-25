package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/QuiserDev/web-clipboard/internal/install"
	"golang.org/x/mod/semver"
)

// This public request never uses the login/retry path or sends a session.
func (c *client) latestVersion() (string, error) {
	if c.Server == "" {
		return "", errUnconfigured
	}
	if _, err := origin(c.Server); err != nil {
		return "", err
	}
	asset := "web-clipboard-cli-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		asset += ".exe"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Server+"/api/cli/version?asset="+asset, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("检查更新失败：%w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return "", errors.New("本站暂不支持检查更新，请重新运行安装命令")
	case http.StatusServiceUnavailable:
		return "", errors.New("本站暂时无法提供此平台的安装包")
	case http.StatusOK:
	default:
		return "", fmt.Errorf("检查更新失败：HTTP %d", resp.StatusCode)
	}
	var info struct{ Version string }
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil || len(data) > 4096 || json.Unmarshal(data, &info) != nil || len(info.Version) > 128 || (!semver.IsValid(info.Version) && info.Version != "dev") {
		return "", errors.New("服务器未返回有效的客户端版本")
	}
	return info.Version, nil
}

func (c *client) checkUpdate(out io.Writer, offer bool) error {
	latest, err := c.latestVersion()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "本机版本：%s\n本站版本：%s\n", version, latest)
	if !semver.IsValid(version) || !semver.IsValid(latest) {
		fmt.Fprintln(out, "开发版本仅展示版本号，不执行更新。")
		return nil
	}
	switch semver.Compare(version, latest) {
	case 0:
		fmt.Fprintln(out, "已是最新版本。")
		return nil
	case 1:
		fmt.Fprintln(out, "本机版本较新，不降级。")
		return nil
	}
	if !offer {
		fmt.Fprintln(out, "发现新版本。运行 cbt -c，选择 [4] 检查更新并确认安装。")
		return nil
	}
	answer, err := c.Prompt("现在更新 cbt、cbf、cbd 吗？[y/N]：")
	if err != nil {
		return err
	}
	if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
		fmt.Fprintln(out, "已取消更新。")
		return nil
	}
	return c.upgrade(latest)
}

func (c *client) upgrade(latest string) error {
	windows := runtime.GOOS == "windows"
	script, err := install.UpdateScript(c.Server, latest, windows)
	if err != nil {
		return err
	}
	// Only replace an installation that still matches the running client.
	path, err := os.Executable()
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	digest := sha256.New()
	_, err = io.Copy(digest, f)
	f.Close()
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	if windows {
		// Windows locks the running .exe. Let the updater wait for this
		// process to exit before it attempts to replace the three copies.
		wait := fmt.Sprintf("$p = Get-Process -Id %d -ErrorAction SilentlyContinue; if ($p -and !$p.WaitForExit(15000)) { throw 'CLI still running' };\n", os.Getpid())
		cmd = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", wait+script)
	} else {
		cmd = exec.Command("sh")
		cmd.Stdin = strings.NewReader(script)
	}
	cmd.Env = append(os.Environ(), fmt.Sprintf("WEB_CLIPBOARD_UPDATE_FROM=%x", digest.Sum(nil)))
	cmd.Stdout, cmd.Stderr = c.out, c.out
	if windows {
		if err := cmd.Start(); err != nil {
			return err
		}
		fmt.Fprintln(c.out, "更新将在本命令退出后继续，请等待安装结果再使用客户端。")
		return cmd.Process.Release()
	}
	fmt.Fprintf(c.out, "正在更新到 %s…\n", latest)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("更新失败：%w。可重试或重新运行安装命令", err)
	}
	fmt.Fprintln(c.out, "更新成功。")
	return nil
}
