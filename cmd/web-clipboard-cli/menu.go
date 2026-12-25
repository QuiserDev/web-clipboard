package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"golang.org/x/term"
)

func (c *client) open() error {
	if c.in != nil {
		return nil
	}
	in, out, err := console()
	if err != nil || !term.IsTerminal(int(in.Fd())) {
		if in != nil {
			in.Close()
			if out != in {
				out.Close()
			}
		}
		return errors.New("需要交互终端，请先在终端运行 cbt -c 登录")
	}
	c.in, c.out, c.lines = in, out, bufio.NewReader(in)
	return nil
}
func (c *client) close() {
	if c.in != nil {
		c.in.Close()
		if c.out != c.in {
			c.out.Close()
		}
	}
}

func (c *client) Prompt(message string) (string, error) {
	if err := c.open(); err != nil {
		return "", err
	}
	fmt.Fprint(c.out, message)
	answer, err := c.lines.ReadString('\n')
	if err != nil {
		return "", errors.New("已取消")
	}
	return strings.TrimSpace(answer), nil
}

func (c *client) password(email string) (string, error) {
	fd := int(c.in.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return "", err
	}
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-done:
			return
		case <-interrupt:
			term.Restore(fd, state)
			fmt.Fprintln(c.out)
			os.Exit(130)
		}
	}()
	fmt.Fprintf(c.out, "%s 的密码：", email)
	value, err := term.ReadPassword(fd)
	fmt.Fprintln(c.out)
	if err != nil || len(value) == 0 {
		return "", errors.New("已取消登录")
	}
	return string(value), nil
}

func (c *client) menu() error {
	if c.Server == "" {
		return errUnconfigured
	}
	if err := c.open(); err != nil {
		return err
	}
	email := c.Email
	if email == "" {
		email = "未设置"
	}
	status := "未登录"
	if c.Token != "" {
		status = "已过期"
		if remaining := time.Until(c.Expires); remaining > 0 {
			status = fmt.Sprintf("已登录（本地记录）\n有效期：剩余 %d 天", int((remaining+24*time.Hour-1)/(24*time.Hour)))
		}
	}
	fmt.Fprintf(c.out, "Web Clipboard %s\n\n服务器：%s\n账号：%s\n状态：%s\n\n[1] 重新登录\n[2] 切换账号\n[3] 退出登录\n[4] 检查更新\n[0] 返回\n", version, c.Server, email, status)
	choice, err := c.Prompt("请选择 [0]：")
	if err != nil {
		return err
	}
	switch choice {
	case "0", "":
		return nil
	case "1":
		return c.login(c.Email)
	case "2":
		return c.login("")
	case "3":
		old := c.Token
		if err := c.store(session{Server: c.Server, Email: c.Email}); err != nil {
			return err
		}
		if old != "" {
			if err := c.revoke(old); err != nil {
				return fmt.Errorf("已清空本地凭证，未能在服务端注销：%w", err)
			}
		}
		return nil
	case "4":
		return c.checkUpdate(c.out, true)
	default:
		return errors.New("选项无效")
	}
}
