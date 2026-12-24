import React, { useEffect, useRef, useState } from 'react'
import api from '../../api/client'
import { labels } from './clipboard'

const classifiers = { text: '条', image: '张', file: '个' }

export default function DeleteDialog({ type, item, onDeleted, onClose }) {
  const dialog = useRef(null)
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    const element = dialog.current
    element.showModal()
    return () => element.close()
  }, [])

  async function confirm() {
    if (deleting) return
    setDeleting(true)
    setError('')
    try {
      await api.delete(`/api/clipboard/${type}/${item.id}`)
    } catch (err) {
      setError(err.response?.data?.message || '删除失败，请重试')
      setDeleting(false)
      return
    }
    onDeleted(item.id)
    onClose()
  }

  return (
    <dialog ref={dialog} className="modal-content" aria-label="确认删除"
      onCancel={event => {
        event.preventDefault()
        if (!deleting) onClose()
      }}>
      <h3>⚠️ 确认删除</h3>
      <p>确定要删除这{classifiers[type]}{labels[type]}吗？此操作不可撤销。</p>
      {error && <div role="alert" className="error">{error}</div>}
      <div className="modal-actions">
        <button className="btn btn-secondary" onClick={onClose} disabled={deleting}>取消</button>
        <button className="btn btn-danger" onClick={confirm} disabled={deleting}>
          {deleting ? '删除中...' : '确认删除'}
        </button>
      </div>
    </dialog>
  )
}
