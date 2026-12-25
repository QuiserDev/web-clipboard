# 部署与从 Node 版切换

网页已经内嵌。运行机器只需对应平台的服务端程序；提供终端安装时还需**同版本**的 `cli/`。不要把数据库、配置或旧站目录放到 Nginx 静态目录中。下文以同机反代、Linux 普通用户为例，示例端口、用户和路径均需核对。

## 1. 在新目录准备程序

先核对 `uname -m` 和用户空间架构。树莓派 64 位系统一般用 `linux-arm64`；32 位 ARMv7 用 `linux-arm`（非 ARMv6）。在空目录下载对应程序、`web-clipboard-clients.tar.gz` 和 `SHA256SUMS`。核对来源和 SHA-256，检查两项都显示 OK。以 ARM64 为例：

```sh
sha256sum -c --ignore-missing SHA256SUMS
chmod 755 web-clipboard-linux-arm64
./web-clipboard-linux-arm64 -version
tar -xzf web-clipboard-clients.tar.gz
(cd cli && sha256sum -c SHA256SUMS)
```

`-version` 不创建数据库。本文余下示例将选定的程序命名为 `web-clipboard`，`cli/` 与其同级。若使用树莓派候选合包，先核验外部摘要，在空目录解包后执行 `sha256sum -c PI-SHA256SUMS`，跳过重复解包客户端的步骤。**有旧数据时不要直接启动**，先做下一节。全新部署可直接运行 `./web-clipboard`，默认访问 `http://127.0.0.1:5000`。

## 2. 停写并备份（仅从 Node 版升级）

1. 保存旧版本号、原服务启动参数、托管和反代配置，保留旧程序及依赖、网页构建目录。不要原地拉取覆盖正在运行的旧程序。核实实际数据库、上传目录和端口，检查旧服务进程配置、环境变量和 `.env.production`，不要在日志中打印密钥。旧版本可能忽略自定义路径；**不要只凭路径存在判断**。
2. 预留原数据之外至少一份备份和一份新数据，以及 SQLite 临时空间。关闭外部写入、停止旧服务及自动重启，确认没有其他写入进程。下面的脚本不负责停服务。使用应用用户，给出三个真实、独立的绝对路径。建议将备份存放在另一块受保护的磁盘。

```sh
set -eu
umask 077
backup=$(sh scripts/backup-node.sh /path/to/clipboard.db /path/to/uploads /path/to/private-backups)
test -f "$backup/VERIFIED"
printf '%s\n' "$backup"
```

脚本新建私有目录，复制整个旧上传目录，逐字节比较数据库和文件。仅用于原版平铺普通文件；有符号链接、子目录、非空 WAL 或回滚日志等情况应停止并查明原因，不能直接删日志。保留校验过的副本和原件，建议另做离线备份。**备份脚本不保证活库的一致性。**

## 3. 迁移和验收

在新位置手写 `config.toml`，将两个 `legacy_` 值替换成上一步打印的实际备份路径。使用**未被公网转发**的回环测试端口和全新空数据目录。不要把 `data_dir` 指向原目录或备份目录。

```toml
[server]
host = "127.0.0.1"
port = 15001

[storage]
data_dir = "./data"
legacy_database = "/path/to/private-backups/node-backup.XXXXXXXX/legacy.db"
legacy_uploads = "/path/to/private-backups/node-backup.XXXXXXXX/uploads"
```

```sh
./web-clipboard -config /absolute/path/to/config.toml
```

- 相对路径从配置所在目录解析。未指定两个旧路径时只检查配置旁的 `server/database/clipboard.db` 和 `server/uploads/`。遇到旧生产环境配置或路径不全会停止要求确认。若配置在新目录，程序无法猜出别处的旧站位置，**应显式填写两个旧路径**。
- 先在 `.initializing` 暂存，检查源库版本、完整性、用户、所属关系、各类记录和旧 ID，逐文件检查长度与复制摘要，最后发布新库。仅复制有记录的文件，未引用文件仍在原始备份。首次切换需重新登录。若报错或断电，保留失败现场，核查源和空间，在另一个空目录重新迁移。切勿手动伪造版本标识或删除原库。
- 确认日志中源和目标正确，检查 `/`、`/install.sh`、`/cli/SHA256SUMS`，未登录的 `/api/auth/me` 应返回 401。通过 SSH 本地转发访问测试端口，用原账号核对文字空白、图片预览和文件名/下载字节，确认重启后仍在。不要把密码或令牌发给他人。验证通过才把端口改为反代使用的端口并启用服务。可去掉两行 `legacy_`，已初始化的数据库不会重新导入。
- `config.toml.initialized` 是防误建空库标记，和配置一起保管。后续升级只替换程序和同版 `cli/`，保持原配置、标记和数据路径。停机后备份完整 `data/`（含 SQLite 伴随文件）而非只复制活跃的主数据库。不要并行启动两套服务写同一数据目录。

## 4. systemd 与 Nginx

按实际情况调整以下 systemd 示例（程序及 `cli/` 放在 `/opt/web-clipboard`，另由服务用户拥有 `/var/lib/web-clipboard`）。新站第一次运行前确认配置路径正确。大规模迁移建议先手动完成，再交给服务管理器。

```ini
[Unit]
Description=Web Clipboard
After=network.target
RequiresMountsFor=/var/lib/web-clipboard

[Service]
User=clipboard
WorkingDirectory=/var/lib/web-clipboard
ExecStart=/opt/web-clipboard/web-clipboard -config /var/lib/web-clipboard/config.toml
Restart=on-failure
TimeoutStopSec=45
UMask=0077
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
```

放到 `/etc/systemd/system/web-clipboard.service` 后运行 `sudo systemctl daemon-reload` 和 `sudo systemctl enable --now web-clipboard`。已有同名服务时先保留原定义，并确认旧进程不会再次拉起。使用 `systemctl status web-clipboard` 核实。

在已配置证书的 HTTPS 虚拟主机内转发**所有路径**。仅接收本站域名，默认虚拟主机拒绝其他 Host。不要为 `/uploads/` 设置静态别名。使用 `$http_host` 保留外部非标准端口，覆盖客户端传来的协议头：

```nginx
location / {
    proxy_pass http://127.0.0.1:5000;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_request_buffering off;
    proxy_buffering off;
    # 按站点策略配置 client_max_body_size；0 表示不在此层限制。
}
```

先 `nginx -t`，确认通过才重载。Nginx 默认上传限制可能比应用小，遇到 413 检查反代。避免将裸 HTTP 端口暴露到公网。外网经真实 HTTPS 入口复查网页登录、上传、预览、下载和终端安装，安装脚本内地址应含外部端口。旧 JWT 不再有效。

## 5. 回退

关闭写入并停 Go，先保全新配置、标记和完整新数据。未产生新写入时，可让匹配的旧程序使用备份副本恢复出来的数据库和上传目录，**换全新随机 JWT_SECRET**，确认旧 JWT 失效，验证原密码和历史文件后再切回。不要直接让程序写入唯一备份。若 Go 上已有新增、改密或删除，旧快照不含这些变化，须先对账、导出增量并处理账号差异，不能自动覆盖或直接开放旧站。迁移是单向的，Node 不认识新版库。
