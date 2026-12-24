import React, { useCallback, useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import FileIcon from '../FileIcon'
import Toast from '../Toast'
import DeleteDialog from './DeleteDialog'
import ImagePreview from './ImagePreview'
import { copyText, downloadFile, formatFileSize, labels } from './clipboard'

function ItemContent({ type, item, recent }) {
  const name = item.originalName || item.filename
  if (type === 'text') {
    return (
      <div className={recent ? 'text-item' : 'text-content'} title={recent ? item.content : undefined}>
        {item.content}
      </div>
    )
  }
  if (type === 'image' && !recent) {
    return (
      <>
        <div className="image-preview-container">
          <ImagePreview item={item} className="image-preview-large" />
        </div>
        <div className="item-info">大小: {formatFileSize(item.size)}</div>
      </>
    )
  }
  return (
    <div className="file-info">
      {type === 'image'
        ? <ImagePreview item={item} className="image-preview" />
        : <FileIcon filename={name} />}
      <div className="file-details">
        <div className="file-name" title={name}>{name}</div>
        {type === 'file' && <div className="file-size">{formatFileSize(item.size)}</div>}
      </div>
    </div>
  )
}

function ClipboardItem({ type, item, recent, onDelete, notify }) {
  const [busy, setBusy] = useState(false)
  const request = useRef(null)
  useEffect(() => () => request.current?.abort(), [])

  async function activate() {
    if (busy) return
    setBusy(true)
    try {
      if (type === 'text') {
        await copyText(item.content)
        notify('✓ 已复制到剪贴板', 'success')
      } else {
        request.current = new AbortController()
        await downloadFile(item, request.current.signal)
      }
    } catch {
      if (!request.current?.signal.aborted) {
        notify(type === 'text' ? '复制失败，请重试' : '下载失败，请重试', 'error')
      }
    } finally {
      setBusy(false)
    }
  }

  const content = <ItemContent type={type} item={item} recent={recent} />
  return (
    <div className={recent ? 'preview-item' : 'item-card'} onClick={recent ? activate : undefined}>
      {recent ? content : (
        <div className="item-content">
          <div className="item-header">
            {type === 'image' && <span className="item-filename">{item.originalName || item.filename}</span>}
            <span className="item-date">{new Date(item.createdAt).toLocaleString('zh-CN')}</span>
          </div>
          {content}
        </div>
      )}
      <div className={recent ? 'action-buttons' : 'item-actions action-buttons'} onClick={event => event.stopPropagation()}>
        <button className={recent ? 'btn btn-secondary btn-sm' : 'btn btn-primary btn-sm'}
          onClick={activate} disabled={busy}>
          {type === 'text' ? '复制' : busy ? '下载中...' : '下载'}
        </button>
        <button className="btn btn-danger btn-sm" onClick={() => onDelete(item)}>删除</button>
      </div>
    </div>
  )
}

export default function ClipboardItems({ type, items, onItemDelete, recent = false }) {
  const navigate = useNavigate()
  const [selected, setSelected] = useState(null)
  const [toast, setToast] = useState(null)
  const closeToast = useCallback(() => setToast(null), [])
  function notify(message, type) {
    setToast(previous => ({ message, type, id: (previous?.id || 0) + 1 }))
  }

  const verb = type === 'text' ? '保存' : '上传'
  return (
    <>
      <div className={recent ? 'preview-area' : 'items-grid'}>
        {recent && <h4>最近{verb}的{labels[type]}</h4>}
        {items.length === 0 && (recent
          ? <p className="empty-state">暂无{verb}的{labels[type]}</p>
          : <div className="empty-state">
              <p>暂无项目</p>
              <button onClick={() => navigate('/')} className="btn btn-primary">返回仪表盘添加项目</button>
            </div>)}
        {items.map(item => (
          <ClipboardItem key={item.url || item.id} item={item} type={type} recent={recent}
            onDelete={setSelected} notify={notify} />
        ))}
        {recent && items.length > 0 && (
          <button className="more-btn" onClick={() => navigate(`/view-all/${type}`)}>查看更多 →</button>
        )}
      </div>
      {selected && (
        <DeleteDialog item={selected} type={type} onDeleted={onItemDelete} onClose={() => setSelected(null)} />
      )}
      {toast && <Toast key={toast.id} type={toast.type} message={toast.message} onClose={closeToast} />}
    </>
  )
}
