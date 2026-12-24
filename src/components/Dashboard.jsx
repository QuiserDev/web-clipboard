import React, { useEffect, useRef, useState } from 'react'
import TextClipboard from './clipboards/TextClipboard'
import UploadClipboard from './clipboards/UploadClipboard'
import api from '../api/client'

const limit = 5

// Each panel loads independently; a failed request must not hide the other two.
function RecentItems({ type, component: Clipboard }) {
  const [items, setItems] = useState(null)
  const [failed, setFailed] = useState(false)
  const [revision, setRevision] = useState(0)
  const pending = useRef(null)

  useEffect(() => {
    const controller = new AbortController()
    pending.current = controller
    const { signal } = controller
    setFailed(false)
    api.get(`/api/clipboard/${type}`, { params: { limit }, signal })
      .then(({ data }) => {
        if (!signal.aborted) setItems(data.items)
      })
      .catch(() => {
        if (!signal.aborted) setFailed(true)
      })
      .finally(() => {
        if (pending.current === controller) pending.current = null
      })
    return () => controller.abort()
  }, [type, revision])

  function add(item) {
    // A refill started before this upload may still contain an older list.
    pending.current?.abort()
    setItems(previous => [item, ...previous.filter(row => row.id !== item.id)].slice(0, limit))
  }

  function remove(id) {
    setItems(previous => previous.filter(item => item.id !== id))
    // Refill the last slot if there may be more records in history.
    if (items.length === limit || pending.current) {
      pending.current?.abort()
      setRevision(value => value + 1)
    }
  }

  return (
    <div className="clipboard-panel">
      {failed && (
        <div className="error" role="alert">
          加载失败。{' '}
          <button className="btn btn-secondary" onClick={() => setRevision(value => value + 1)}>重试</button>
        </div>
      )}
      {!items && !failed && <div className="loading">加载中...</div>}
      {items && <Clipboard type={type} items={items} onItemAdd={add} onItemDelete={remove} />}
    </div>
  )
}

export default function Dashboard() {
  return (
    <div className="container">
      <h1 style={{ textAlign: 'center', margin: '2rem 0' }}>我的剪贴板</h1>
      <div className="clipboard-grid">
        <RecentItems type="text" component={TextClipboard} />
        <RecentItems type="image" component={UploadClipboard} />
        <RecentItems type="file" component={UploadClipboard} />
      </div>
    </div>
  )
}
