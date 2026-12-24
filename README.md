# 在线剪贴板 (Web Clipboard)

一个支持文字、图片、文件存储的在线剪贴板应用，基于 React + Express + SQLite 构建。

## 功能特性

- **文字剪贴板** — 复制粘贴文字内容，随时查看历史记录
- **图片剪贴板** — 上传图片到云端，支持预览和下载
- **文件剪贴板** — 上传任意文件，支持下载和原文件名保留
- **用户认证** — 注册 / 登录 / 修改密码，JWT 令牌鉴权
- **数据隔离** — 每位用户只能查看和管理自己的剪贴板内容
- **响应式设计** — 适配桌面和移动端浏览器

## 技术栈

| 层面 | 技术 |
|------|------|
| 前端框架 | React 18 + React Router 6 |
| 构建工具 | Vite 4 |
| 后端框架 | Express 4 |
| 数据库 | SQLite 3 |
| 认证方式 | JWT (jsonwebtoken) + bcryptjs |
| 文件上传 | Multer |
| 开发工具 | concurrently（并行启动前后端） |

## 项目结构

```
web-clipboard/
├── server/
│   ├── index.js                 # 初始化数据库、监听端口
│   ├── app.js                   # Express 应用、路由、错误处理
│   ├── config.js                # 环境变量和存储路径
│   ├── database/
│   │   └── db.js                # 数据库初始化与连接管理
│   ├── middleware/
│   │   ├── auth.js              # JWT 认证中间件
│   │   └── asyncHandler.js      # 异步路由的统一异常处理
│   ├── routes/
│   │   ├── auth.js              # 注册 / 登录 / 用户信息 / 修改密码
│   │   └── clipboard.js         # 文字 / 图片 / 文件 CRUD
│   └── uploads/                 # 上传文件存储目录
├── src/
│   ├── main.jsx                 # 应用入口
│   ├── App.jsx                  # 路由配置
│   ├── index.css                # 全局样式
│   ├── api/client.js            # Axios 实例与登录过期处理
│   ├── contexts/AuthContext.jsx # 用户认证上下文
│   └── components/
│       ├── Header.jsx           # 导航栏
│       ├── Login.jsx            # 登录页
│       ├── Register.jsx         # 注册页
│       ├── Dashboard.jsx        # 主面板（三类剪贴板）
│       ├── ChangePassword.jsx   # 修改密码页
│       ├── Toast.jsx            # 消息提示组件
│       ├── FileIcon.jsx         # 文件类型图标
│       └── clipboards/
│           ├── TextClipboard.jsx    # 文字剪贴板
│           ├── UploadClipboard.jsx  # 图片和文件上传
│           ├── ClipboardItems.jsx   # 首页与历史页共用列表
│           ├── ImagePreview.jsx     # 已登录用户的图片预览
│           ├── DeleteDialog.jsx     # 删除确认
│           ├── clipboard.js         # 复制、下载、大小与时间格式化
│           └── ViewAllItems.jsx     # 查看全部记录
├── test/                       # HTTP + SQLite、前端工具函数回归测试
├── index.html                  # HTML 模板
├── vite.config.js              # Vite 配置（含 API 代理）
├── .env.production             # 本地配置，不提交到版本库
└── package.json
```

## 快速开始

### 环境要求

- 推荐 Node.js 22 或 24 LTS（运行测试需要 Node.js 18 或更高版本）
- npm >= 7

### 安装

```bash
cd web-clipboard
npm ci
```

### 配置环境变量

服务端读取项目根目录的 `.env.production`，同名的系统环境变量优先。开发时可不创建；生产部署时请配置 `NODE_ENV=production` 并设置独立的随机 `JWT_SECRET`。例如：

```env
NODE_ENV=production
PORT=5000
DATABASE_PATH=./server/database/clipboard.db
UPLOAD_PATH=./server/uploads
JWT_SECRET=
```

可执行 `node -e "console.log(require('node:crypto').randomBytes(32).toString('hex'))"` 生成随机值填入 `JWT_SECRET`，不要提交到仓库。生产模式下留空会拒绝启动；开发环境未配置时使用临时密钥，重启后需重新登录。

`DATABASE_PATH`、`UPLOAD_PATH` 支持绝对路径；相对路径以项目根目录为基准。**从旧版升级时，务必确认路径指向已有数据库和上传目录**，旧版忽略这两个配置。默认位置及表结构未变。不要把数据目录放在公开的 `dist/` 目录中。

### 开发模式

前后端并行启动，支持热更新：

```bash
npm run dev
```

- 前端：`http://localhost:3000`
- 后端 API：`http://localhost:5000`
- Vite 自动将 `/api` 和 `/uploads` 请求代理到后端

### 回归测试

```bash
npm test
```

使用 Node.js 内置测试框架、随机本地端口和临时数据库/上传目录，覆盖认证、文字保真、上传下载、用户隔离、删除和旧记录读取。不会读写已有剪贴板数据。

### 生产部署

```bash
# 构建前端
npm run build

# 启动后端（服务 /api 和静态文件）
npm run server
```

构建后 Express 直接托管 `dist/` 目录，只需访问 `http://localhost:5000` 即可。

## API 接口

### 认证相关

| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| POST | `/api/auth/register` | 用户注册 | 否 |
| POST | `/api/auth/login` | 用户登录 | 否 |
| GET | `/api/auth/me` | 获取当前用户 | 是 |
| POST | `/api/auth/change-password` | 修改密码 | 是 |

### 剪贴板相关

| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| POST | `/api/clipboard/text` | 保存文字 | 是 |
| GET | `/api/clipboard/text?limit=N` | 获取文字列表 | 是 |
| DELETE | `/api/clipboard/text/:id` | 删除文字 | 是 |
| POST | `/api/clipboard/image` | 上传图片 | 是 |
| GET | `/api/clipboard/image?limit=N` | 获取图片列表 | 是 |
| DELETE | `/api/clipboard/image/:id` | 删除图片 | 是 |
| POST | `/api/clipboard/file` | 上传文件 | 是 |
| GET | `/api/clipboard/file?limit=N` | 获取文件列表 | 是 |
| DELETE | `/api/clipboard/file/:id` | 删除文件 | 是 |
| GET | `/uploads/:filename` | 读取本人上传的图片或文件 | 是 |

所有需认证的接口都应携带 `Authorization: Bearer <token>`。旧上传地址仍然有效，但不能匿名打开；网页通过带认证的请求获取内容后预览或下载。升级时请一起更新前后端。删除仅需记录 ID，不需要提交文件名。

## 数据库

使用 SQLite 单文件数据库，包含四张表：

- **users** — 用户信息（邮箱、加密密码、昵称）
- **text_items** — 文字内容（关联用户 ID）
- **image_items** — 图片元信息（文件名、MIME、大小）
- **file_items** — 文件元信息（文件名、MIME、大小）

默认数据库文件和上传文件位于 `server/` 目录下，不纳入版本控制。使用自定义位置时请自行配置忽略和备份。

## 限制说明

- 文字内容最大 **10,000** 个字符
- 文件上传大小受 Multer 默认限制（无 body 大小限制，文件无硬性截断）
- 单用户数据量取决于 SQLite 和磁盘空间
- 暂无分页，前端默认拉取最近 5 条，查看全部页面一次性加载所有记录

## License

MIT
