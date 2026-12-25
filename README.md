# Web Clipboard · 在线剪贴板

在网页和无桌面终端之间传文字、图片和文件。Go 服务端内嵌 React 网页，SQLite 记录账号、会话和历史，上传内容保存在本机。运行时不需要 Node.js、Go、外部数据库或 JWT 密钥。

> **已有 Node 版数据？先不要启动新程序或原地更新。** 先确认真实存储位置、停写、备份，再按[迁移与回退指南](docs/deployment.md)在独立目录切换。首次切换需要重新登录，不需要重新注册。

## 全新部署

选择目标架构的服务端，校验 SHA-256，放在有写权限的私有目录下。例如 Linux ARM64：

```sh
chmod +x web-clipboard-linux-arm64
./web-clipboard-linux-arm64
```

打开 `http://127.0.0.1:5000` 注册。首次启动在程序旁创建 `config.toml`、初始化标记和 `data/`。要另存配置，传 `-config /absolute/path/to/config.toml`。路径相对配置文件解析，修改后重启生效：

```toml
[server]
host = "127.0.0.1"
port = 5000

[storage]
data_dir = "./data"
```

- 外网使用 HTTPS 反向代理，保留 Host 和端口，设置 `X-Forwarded-Proto`。不要直接公开 `data/`。公开站点仍允许注册，应用没有文件大小上限，请结合代理限制和磁盘容量决定开放范围。
- 若要提供终端安装，把**同版本**的 `web-clipboard-clients.tar.gz` 解压到程序旁，得到 `cli/SHA256SUMS` 和各平台客户端。单独的服务端即可运行网页，但没有客户端包时安装脚本无法完成下载。
- Web 登录有效期 24 小时，终端 30 天，重启不会强制登出。改密撤销该账号全部会话。数据库保存令牌摘要；文件预览和下载也必须登录。

## 终端

只在信任的实例上执行安装脚本。替换示例地址，保留实际端口。旧版菜单没有「检查更新」时，先重新运行一次安装命令。日常使用不检查更新。

```sh
# Linux / macOS / BSD / Termux
curl -fsSL https://cb.example.com:8443/install.sh | sh
```

```powershell
# Windows PowerShell
irm https://cb.example.com:8443/install.ps1 | iex
```

默认安装到 `~/.local/bin`、Termux 的 `$PREFIX/bin` 或 Windows 的 `%LOCALAPPDATA%\WebClipboard\bin`。按安装提示配置 PATH。首次登录使用网页账号；密码不回显、不保存，不占用管道。没有交互终端时先在对应系统用户的交互环境下运行 `cbt -c`。

```sh
cbt "部署完成"            # 上传文字
printf '  hello' | cbt    # 原样保留空白，不补换行
cbf nginx.conf *.png      # 按内容识别图片
cbd -l                    # 只列最近 10 条
cbd -lfn20                # 列最近 20 个文件，包括图片
cbd                       # 获取最新一条：文字到 stdout，文件落盘
cbd -t2 -o nginx.conf     # 第二条文字另存为文件
cbd -f 1 2 3 -o ./        # 批量获取，单次确定目标
cbd -i                    # 获取最新图片
cbt --check-update        # 只比较本机和本站版本，不安装
cbt -c                    # 共享菜单：账号管理、[4] 检查更新
```

三个命令都支持 `--check-update` 和 `-c`。在菜单选 `[4]` 后，发现新版本时输入 `y` 一并更新三个命令，回车取消。无需登录，不修改账号配置。Windows 请等待安装器报告结果后再运行命令。`-v` 仍然只显示本机版本。

序号按本次查询实时计算，不缓存。非交互环境遇同名文件默认拒绝覆盖，需要时显式指定 `--force`。Shell 的 `>` 可能提前截断文件，需要保护时请用 `-o`。文字最多 10,000 个 UTF-16 单元，拒绝纯空白。更多用法见[命令约定](docs/cli-requirements.md)。

## 开发与发布

使用 Go（版本见 `go.mod`）、Node.js 24+ 和 npm。先构建网页，Go 才能嵌入 `dist/`。

```sh
npm ci
npm run dev              # Vite 和 Go，开发配置位于 tmp/dev/
npm test                 # 构建网页、Go 测试、生成 bin/、HTTP 和前端测试
python3 test/terminal.py # Unix：隔离 HOME 和伪终端，使用上一步的二进制
go vet ./...
go test -race ./...
```

`npm run dev` 的代理默认指向 `http://127.0.0.1:5000`，更换开发端口后同步设置 `CLIPBOARD_DEV_TARGET`。只构建当前平台：

```sh
npm run build
go build -o bin/ . ./cmd/web-clipboard-cli
```

完整发行由 GitHub Actions 的 `v*` 标签触发，手动运行只构建测试产物。也可运行 `node scripts/release.mjs vX.Y.Z`，输出目录 `release/vX.Y.Z/` 必须不存在。Android ARM 32 位需要 NDK，Linux x86_64 环境设置 `ANDROID_NDK_HOME` 或直接指定 `ANDROID_ARM_CC`；缺少 NDK 时可用 `SKIP_ANDROID_ARM=1` 构建其余目标。不要把跳过的目标标为可用。

- `main.go`、`internal/config`：内嵌资源、启动、配置、正常关闭。
- `internal/storage`、`internal/auth`：SQLite 初始化、迁移、账号与会话。
- `internal/server`、`internal/protocol`：网页接口、统一时间线、流式传输与共享协议。
- `cmd/web-clipboard-cli`、`internal/cli`、`internal/install`：终端会话、命令、安装和更新。
- `src/`：React 网页。`test/`、`scripts/`：跨进程回归、备份、对比与构建工具。

[部署与回退](docs/deployment.md) · [验证记录与平台限制](docs/validation.md) · [服务端需求](docs/server-requirements.md) · [终端需求](docs/cli-requirements.md)

## License

MIT
