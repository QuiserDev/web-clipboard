import React, { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { useAuth } from '../contexts/AuthContext'
import { copyText } from './clipboards/clipboard'
import './TerminalGuide.css'

const examples = [
  ['cbt', '上传文字', [
    ['cbt "Hello World"', '保存一条文字'],
    ['df -h | cbt', '将磁盘使用情况作为文字上传'],
    ['cbt < nginx.conf', '按原文上传，保留缩进和换行']
  ]],
  ['cbf', '上传文件和图片', [
    ['cbf nginx.conf', '上传单个文件'],
    ['cbf *.png', '批量上传当前目录的 PNG 文件'],
    ['cbf "项目 截图.png" notes.txt', '混合上传，按内容识别图片']
  ]],
  ['cbd', '查看和获取', [
    ['cbd -l', '只列出最近 10 条，不下载'],
    ['cbd -lfn20', '列出最近 20 个文件，包含图片'],
    ['cbd', '获取最新一条：文字直接输出，文件保存到当前目录'],
    ['cbd -t2', '显示第二条文字，管道和重定向保留原文'],
    ['cbd -f', '下载最新文件，包含图片'],
    ['cbd -i', '只下载最新图片'],
    ['cbd -f 1 2 3 -o ./', '将前三个文件下载到当前目录'],
    ['cbd -t -o notes.txt', '把最新文字另存为文件，保留同名保护']
  ]],
  ['-c', '账号、更新与帮助', [
    ['cbt -c', '管理账号，或选择 [4] 检查并安装更新'],
    ['cbt --check-update', '对比本机与本站版本，只检查，不安装'],
    ['cbd -h', '查看获取命令的完整帮助'],
    ['cbt -v', '查看本机版本，不联网']
  ]]
]

function Command({ value, description }) {
  const [status, setStatus] = useState('')
  useEffect(() => {
    if (!status) return
    const id = setTimeout(() => setStatus(''), 2200)
    return () => clearTimeout(id)
  }, [status])

  async function copy() {
    try {
      await copyText(value)
      setStatus('已复制')
    } catch {
      setStatus('请手动复制')
    }
  }

  return (
    <div className="cli-command">
      <code>{value}</code>
      {description && <span>{description}</span>}
      <button type="button" onClick={copy} aria-label={`复制命令：${value}`}>
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true">
          <rect x="8" y="8" width="13" height="13" rx="2" />
          <path d="M16 5V4a1 1 0 0 0-1-1H4a1 1 0 0 0-1 1v11a1 1 0 0 0 1 1h1" />
        </svg>
        <span aria-live="polite">{status || '复制'}</span>
      </button>
    </div>
  )
}

export default function TerminalGuide() {
  const { user } = useAuth()
  const [windows, setWindows] = useState(() => /Windows|^Win/i.test(navigator.userAgentData?.platform || navigator.platform || navigator.userAgent))
  const { origin, protocol, hostname } = window.location
  const local = ['localhost', '[::1]'].includes(hostname) || /^127\.\d+\.\d+\.\d+$/.test(hostname)
  const canInstall = (protocol === 'https:' || local) && /^[a-z0-9.:[\]-]+$/i.test(hostname)
  const script = windows ? '/install.ps1' : '/install.sh'
  const install = windows ? `irm ${origin}${script} | iex` : `curl -fsSL ${origin}${script} | sh`

  return (
    <main className="container cli-guide">
      <div className="cli-heading">
        <h1>终端工具</h1>
        <Link to={user ? '/dashboard' : '/login'}>{user ? '返回剪贴板' : '登录网页版'} →</Link>
      </div>
      <p>在电脑或 SSH 终端里收发文字、图片和文件，与网页共用同一个剪贴板。</p>

      <section className="card cli-install">
        <h2>一键安装</h2>
        <div className="cli-platform" role="group" aria-label="安装平台">
          <button aria-pressed={!windows} onClick={() => setWindows(false)}>Linux / macOS / BSD / Termux</button>
          <button aria-pressed={windows} onClick={() => setWindows(true)}>Windows PowerShell</button>
        </div>
        {canInstall ? (
          <>
            <Command key={script} value={install} />
            <p>在目标设备的{windows ? ' PowerShell ' : '终端'}中运行。仅在信任本站时执行，可先<a href={script} target="_blank" rel="noreferrer">查看安装脚本 ↗</a>。</p>
          </>
        ) : <p role="alert">请通过本站的 HTTPS 地址打开此页，再复制安装命令。</p>}
        <p>首次安装使用网页账号登录，输入密码时不会显示字符。终端登录有效期为 30 天，改密后需重新登录。</p>
      </section>

      <h2>常用命令</h2>
      <p>先试试上传一句话，再获取最新内容。{windows ? '下方使用 PowerShell 示例。' : '下方使用 Shell 示例。'}</p>
      {examples.map(([name, title, rows]) => (
        <section className="card cli-group" key={name}>
          <h3><code>{name}</code>{title}</h3>
          {rows.map(([command, description]) => {
            const value = windows && command === 'df -h | cbt' ? 'Get-PSDrive | Out-String | cbt' : command
            if (windows && command === 'cbt < nginx.conf') return null
            return <Command key={value} value={value} description={description} />
          })}
        </section>
      ))}

      <h2>使用说明与常见问题</h2>
      <section className="card cli-faq">
        <details>
          <summary>如何按序号下载？</summary>
          <p>先按类型筛选，再从最新一条开始编号。-t 只选文字，-f 包含文件和图片，-i 只选图片。加 -l 只看列表，不加则直接获取。每次执行都重新编号；一次请求多个序号时，所有目标同时确定。</p>
        </details>
        <details>
          <summary>管道、重定向和同名文件如何处理？</summary>
          <p>单条文字原样输出，图片和文件只写入磁盘。文字上限为 10,000 个 UTF-16 单元。使用 -o 另存时，遇到同名文件可取消、改名或覆盖，直接回车默认取消。非交互模式会拒绝覆盖，除非显式指定 --force。Shell 的 &gt; 可能提前清空目标文件。</p>
        </details>
        <details>
          <summary>支持哪些系统？安装后找不到命令怎么办？</summary>
          <p>已在 Linux ARM64 和 macOS Apple Silicon 实测。另提供 Linux x86、x64、ARMv7、RISC-V 64，macOS Intel，Windows x86、x64、ARM64，FreeBSD / OpenBSD x64、ARM64 和 Android Termux ARM64 构建。iPhone 和 iPad 请使用网页版。</p>
          <p>确认安装目录在 PATH 中，再重新打开终端。{windows ? 'Windows：%LOCALAPPDATA%\\WebClipboard\\bin。' : '一般为 ~/.local/bin，Termux 为 $PREFIX/bin。'} 如果提示命令冲突，请先确认同名程序的来源，安装器不会覆盖第三方程序。</p>
        </details>
        <details>
          <summary>怎样更新或卸载？</summary>
          <p>运行 <code>cbt -c</code>，选择 [4] 检查更新。发现新版后输入 y，三个命令会一起更新，保留登录状态。直接回车取消。只想查看版本差异可运行 <code>cbt --check-update</code>。日常使用不会自动检查。</p>
          <p>如果菜单还没有 [4]，请先重新运行一次本页的安装命令。</p>
          <p>卸载前先在账号菜单中退出登录。确认文件属于本工具后，{windows ? '从 %LOCALAPPDATA%\\WebClipboard\\bin 删除 cbt.exe、cbf.exe、cbd.exe 和 .web-clipboard-cli.sha256。' : '从安装目录删除 cbt、cbf、cbd、web-clipboard-cli 四个软链接及它们指向的 .web-clipboard-cli- 开头的版本文件。'}</p>
        </details>
        <details>
          <summary>登录失败或上传出现 413 怎么办？</summary>
          <p>请先在有交互终端的环境中打开账号菜单登录，密码不能通过管道传入。HTTP 413 表示服务端或反向代理拒绝了上传，请检查文件大小和代理限制。</p>
        </details>
      </section>
    </main>
  )
}
