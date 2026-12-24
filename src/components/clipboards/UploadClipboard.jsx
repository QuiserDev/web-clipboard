import React, { useCallback, useEffect, useRef, useState } from 'react'
import api from '../../api/client'
import ClipboardItems from './ClipboardItems'
import { labels } from './clipboard'

export default function UploadClipboard({ type, items, onItemAdd, onItemDelete }) {
  const isImage = type === 'image'
  const input = useRef(null)
  const queue = useRef([])
  const active = useRef(null)
  const [dragging, setDragging] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => () => {
    active.current?.abort()
    queue.current = []
  }, [])

  // 选取、拖放与连续粘贴共享队列。单个文件失败不影响其余任务。
  const enqueue = useCallback(async files => {
    if (!files.length) return
    if (isImage) {
      const image = files.find(file => file.type.startsWith('image/'))
      if (!image) {
        setError('请选择图片文件')
        return
      }
      queue.current.push(image)
    } else {
      queue.current.push(...files)
    }
    if (active.current) return

    const controller = new AbortController()
    active.current = controller
    setUploading(true)
    setError('')
    let failures = 0
    while (queue.current.length) {
      const file = queue.current.shift()
      const form = new FormData()
      form.append(type, file)
      try {
        const { data } = await api.post(`/api/clipboard/${type}`, form, { signal: controller.signal })
        if (controller.signal.aborted) return
        onItemAdd(data.item)
      } catch (err) {
        if (controller.signal.aborted) return
        failures++
        const reason = err.response?.data?.message || '上传失败，请重试'
        setError(`${failures > 1 ? `${failures} 项上传失败，最近一项：` : ''}${file.name}：${reason}`)
      }
    }
    active.current = null
    setUploading(false)
  }, [isImage, type, onItemAdd])

  useEffect(() => {
    if (!isImage) return
    function paste(event) {
      const image = Array.from(event.clipboardData?.items || []).find(item => item.type.startsWith('image/'))
      const file = image?.getAsFile()
      if (file) enqueue([file])
    }
    document.addEventListener('paste', paste)
    return () => document.removeEventListener('paste', paste)
  }, [isImage, enqueue])

  function handleSelect(event) {
    const files = Array.from(event.target.files)
    event.target.value = ''
    enqueue(files)
  }

  function handleDrop(event) {
    event.preventDefault()
    setDragging(false)
    enqueue(Array.from(event.dataTransfer.files))
  }

  const select = () => input.current.click()
  return (
    <div className="clipboard-section">
      <h3>{isImage ? '🖼️ 图片' : '📁 文件'}剪贴板</h3>
      <input hidden type="file" ref={input} accept={isImage ? 'image/*' : undefined}
        multiple={!isImage} onChange={handleSelect} />
      <button type="button" className={dragging ? 'upload-area dragover' : 'upload-area'}
        onDrop={handleDrop} onDragLeave={() => setDragging(false)}
        onDragOver={event => {
          event.preventDefault()
          setDragging(true)
        }}
        onClick={select}>
        <span>📎 点击选择{labels[type]} 或 拖拽{labels[type]}到这里</span>
        {isImage && <small>支持 Ctrl+V 粘贴图片</small>}
      </button>
      <button type="button" className="btn btn-primary btn-block" onClick={select} disabled={uploading}>
        {uploading ? '上传中...' : isImage ? '选择图片' : '选择文件'}
      </button>
      {error && <div className="error" role="alert">{error}</div>}
      <ClipboardItems recent type={type} items={items} onItemDelete={onItemDelete} />
    </div>
  )
}
