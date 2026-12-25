package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const commonHelp = `
公共选项：
  -c, --config    登录、切换账号、退出登录或检查并安装更新
  --check-update  只检查本站客户端版本，不安装
  -h, --help      查看帮助
  -v, --version   查看本地版本
`

var usage = map[string]string{
	"cbt": `用法：cbt [--] [文字]
上传一条文字，省略参数时从管道或重定向读取。保留原始空白，最多 10000 个字符。
  cbt "部署完成"
  df -h | cbt
  cbt < nginx.conf
`,
	"cbf": `用法：cbf [--] 文件 [文件 ...]
按顺序上传文件，自动按内容识别图片。支持通配符。
  cbf nginx.conf "项目 截图.png"
  cbf *.log
`,
	"cbd": `用法：cbd -l [-t|-f|-i] [-n 数量]
      cbd [-t|-f|-i] [序号 ...] [-o 路径] [--force]
默认获取最新一条。终端显示文字时按需补换行，管道和重定向保留原文。文件和图片保存到当前目录。
  -l, --list   只列出最近记录，不下载，默认 10 条
  -t, -f, -i   只选文字、文件（含图片）或图片；三者互斥
  -n 数量      列表条数；数量和序号必须为正整数
  -o 路径      另存为文件或写入目录；多项须指定已有目录
  --force      允许覆盖已有文件，非交互环境默认拒绝覆盖

示例：
  cbd -lfn20             列出最近 20 个文件（含图片）
  cbd -t2 -o nginx.conf  保存第二条文字
  cbd -f 1 2 3 -o ./     下载前三个文件
`,
}

type downloadOptions struct {
	list, force, directory bool
	kind, output           string
	limit                  int
	positions              []int
}

func positive(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || strings.HasPrefix(s, "+") {
		return 0, errors.New("序号和数量必须是正整数")
	}
	return n, nil
}

func (o *downloadOptions) position(s string) error {
	n, err := positive(s)
	if err == nil {
		o.positions = append(o.positions, n)
	}
	return err
}

func (o *downloadOptions) shortFlags(flags string, rest *[]string) error {
	if flags == "" {
		return errors.New("无效参数：-")
	}
	for flags != "" {
		flag := flags[0]
		flags = flags[1:]
		switch flag {
		case 'l':
			if o.list {
				return errors.New("重复的 -l")
			}
			o.list = true
		case 't', 'f', 'i':
			if o.kind != "" {
				return errors.New("-t、-f、-i 只能指定一个")
			}
			o.kind = map[byte]string{'t': "text", 'f': "file", 'i': "image"}[flag]
			if flags != "" && flags[0] >= '0' && flags[0] <= '9' {
				return o.position(flags)
			}
		case 'n':
			if o.limit != 0 {
				return errors.New("重复的 -n")
			}
			if flags == "" {
				if len(*rest) == 0 {
					return errors.New("-n 缺少数量")
				}
				flags, *rest = (*rest)[0], (*rest)[1:]
			}
			var err error
			o.limit, err = positive(flags)
			return err
		default:
			return fmt.Errorf("无效选项 -%c，参见 cbd -h", flag)
		}
	}
	return nil
}

func parseDownload(args []string) (downloadOptions, error) {
	var o downloadOptions
	for len(args) != 0 {
		arg := args[0]
		args = args[1:]
		if arg == "--list" {
			arg = "-l"
		}
		switch {
		case arg == "--force":
			if o.force {
				return o, errors.New("重复的 --force")
			}
			o.force = true
		case arg == "-o":
			if o.output != "" || len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "-") {
				return o, errors.New("-o 需要一个保存路径，且只能指定一次")
			}
			o.output, args = args[0], args[1:]
		case strings.HasPrefix(arg, "-"):
			if err := o.shortFlags(arg[1:], &args); err != nil {
				return o, err
			}
		default:
			if err := o.position(arg); err != nil {
				return o, err
			}
		}
	}
	if o.list {
		if o.output != "" || o.force || len(o.positions) != 0 {
			return o, errors.New("列表模式不能指定序号、-o 或 --force")
		}
		if o.limit == 0 {
			o.limit = 10
		}
		return o, nil
	}
	if o.limit != 0 {
		return o, errors.New("-n 仅用于列表，请加 -l")
	}
	if len(o.positions) == 0 {
		o.positions = []int{1}
	}
	if o.output != "" {
		info, err := os.Stat(o.output)
		if err != nil && !os.IsNotExist(err) {
			return o, err
		}
		o.directory = err == nil && info.IsDir()
		if !o.directory && (len(o.positions) > 1 || os.IsPathSeparator(o.output[len(o.output)-1])) {
			return o, errors.New("-o 需要指向已存在的目录")
		}
		if !o.directory {
			if parent, err := os.Stat(filepath.Dir(o.output)); err != nil || !parent.IsDir() {
				return o, errors.New("-o 的上级目录不存在或不可访问")
			}
		}
	}
	return o, nil
}
