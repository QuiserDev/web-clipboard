import React, { useState } from 'react'
import api from '../../api/client'
import ClipboardItems from './ClipboardItems'

export default function TextClipboard({ items, onItemAdd, onItemDelete }) {
  const [text, setText] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  async function save(event) {
    event.preventDefault()
    if (saving) return
    if (!text.trim()) {
      setError('请输入文字内容')
      return
    }

    setSaving(true)
    setError('')
    try {
      const { data } = await api.post('/api/clipboard/text', { content: text })
      onItemAdd(data.item)
      // 请求期间可能正在编辑下一条文字。
      setText(current => current === text ? '' : current)
    } catch (err) {
      setError(err.response?.data?.message || '保存失败，请重试')
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="clipboard-section">
      <h3>📝 文字剪贴板</h3>
      <form onSubmit={save}>
        <textarea className="form-control" value={text} onChange={event => setText(event.target.value)}
          aria-label="文字内容" placeholder="粘贴或输入文字内容..." />
        <button type="submit" className="btn btn-primary btn-block" disabled={saving}>
          {saving ? '保存中...' : '保存文字'}
        </button>
        {error && <div className="error" role="alert">{error}</div>}
      </form>
      <ClipboardItems recent type="text" items={items} onItemDelete={onItemDelete} />
    </div>
  )
}
