import React, { useEffect, useState } from 'react'
import { Navigate, useNavigate, useParams } from 'react-router-dom'
import api from '../../api/client'
import ClipboardItems from './ClipboardItems'
import { labels } from './clipboard'

export default function ViewAllItems() {
  const { type } = useParams()
  if (!Object.keys(labels).includes(type)) return <Navigate to="/dashboard" replace />
  return <History key={type} type={type} />
}

function History({ type }) {
  const navigate = useNavigate()
  const [items, setItems] = useState(null)
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    api.get(`/api/clipboard/${type}`, { signal: controller.signal })
      .then(({ data }) => {
        if (!controller.signal.aborted) setItems(data.items)
      })
      .catch(err => {
        if (!controller.signal.aborted) setError(err.response?.data?.message || '获取项目失败，请重试')
      })
    return () => controller.abort()
  }, [type, attempt])

  function retry() {
    setError('')
    setAttempt(previous => previous + 1)
  }

  function remove(id) {
    setItems(previous => previous.filter(item => item.id !== id))
  }

  return (
    <div className="container">
      <div className="view-all-header">
        <button onClick={() => navigate('/')} className="btn btn-secondary">← 返回仪表盘</button>
        <h1>所有{labels[type]}项目</h1>
        {items && <span className="item-count">共 {items.length} 个项目</span>}
      </div>
      {error && (
        <div className="error" role="alert">
          <p>{error}</p>
          <button onClick={retry} className="btn btn-primary">重试</button>
        </div>
      )}
      {!items && !error && <div className="loading">加载中...</div>}
      {items && <ClipboardItems type={type} items={items} onItemDelete={remove} />}
    </div>
  )
}
