import React, { useEffect, useRef, useState } from 'react'
import { fetchBlob } from './clipboard'

const previewTypes = new Set(['image/jpeg', 'image/png', 'image/gif', 'image/webp', 'image/avif', 'image/bmp'])

export default function ImagePreview({ item, className }) {
  const placeholder = useRef(null)
  const [url, setUrl] = useState(null)
  const [failed, setFailed] = useState(false)
  const source = item.url
  const mimeType = item.mimeType?.toLowerCase()
  const supported = previewTypes.has(mimeType)

  useEffect(() => {
    if (!supported || failed) return
    const controller = new AbortController()
    let objectUrl
    let observer
    async function load() {
      try {
        const blob = await fetchBlob(source, controller.signal)
        if (controller.signal.aborted) return
        objectUrl = URL.createObjectURL(blob.slice(0, blob.size, mimeType))
        setUrl(objectUrl)
      } catch {
        if (!controller.signal.aborted) setFailed(true)
      }
    }

    // 历史页只为接近视口的图片请求原图。
    if (window.IntersectionObserver && placeholder.current) {
      observer = new IntersectionObserver(([entry]) => {
        if (!entry.isIntersecting) return
        observer.disconnect()
        load()
      }, { rootMargin: '200px' })
      observer.observe(placeholder.current)
    } else {
      load()
    }
    return () => {
      observer?.disconnect()
      controller.abort()
      if (objectUrl) URL.revokeObjectURL(objectUrl)
    }
  }, [source, mimeType, supported, failed])

  if (!supported || failed) return <span>无法预览</span>
  if (!url) return <span ref={placeholder}>加载中...</span>
  return (
    <img src={url} className={className} alt={item.originalName || '预览'}
      onError={() => setFailed(true)} />
  )
}
