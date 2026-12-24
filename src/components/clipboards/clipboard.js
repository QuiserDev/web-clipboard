import api from '../../api/client.js'

export const labels = { text: '文字', image: '图片', file: '文件' }

export function formatFileSize(bytes) {
  if (!Number.isFinite(bytes) || bytes < 0) return ''
  const units = ['Bytes', 'KB', 'MB', 'GB', 'TB']
  let unit = 0
  while (bytes >= 1024 && unit < units.length - 1) {
    bytes /= 1024
    unit++
  }
  return `${Number(bytes.toFixed(2))} ${units[unit]}`
}

export async function copyText(content) {
  if (window.isSecureContext && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(content)
      return
    } catch {
      // 部分浏览器提供 Clipboard API，但拒绝写入；尝试兼容方式。
    }
  }

  const previous = document.activeElement
  const field = document.createElement('textarea')
  field.value = content
  field.readOnly = true
  field.style.cssText = 'position:fixed;top:0;left:-9999px'
  document.body.appendChild(field)
  try {
    field.focus()
    field.select()
    if (!document.execCommand('copy')) throw new Error('复制失败')
  } finally {
    field.remove()
    previous?.focus({ preventScroll: true })
  }
}

export async function fetchBlob(url, signal) {
  const { data } = await api.get(url, { responseType: 'blob', signal })
  return data
}

export async function downloadFile(item, signal) {
  const blob = await fetchBlob(item.url, signal)
  if (signal.aborted) return
  const link = document.createElement('a')
  link.href = URL.createObjectURL(blob.slice(0, blob.size, 'application/octet-stream'))
  link.download = item.originalName || item.filename
  document.body.appendChild(link)
  try {
    link.click()
  } finally {
    link.remove()
    // 让浏览器先接管下载，避免过早释放 URL。
    setTimeout(() => URL.revokeObjectURL(link.href), 1000)
  }
}
