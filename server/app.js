import express from 'express'
import cors from 'cors'
import path from 'node:path'
import multer from 'multer'
import { distDir } from './config.js'
import { authenticateToken } from './middleware/auth.js'
import authRoutes from './routes/auth.js'
import clipboardRoutes, { serveUpload } from './routes/clipboard.js'

const app = express()
app.use(cors())
app.use(express.json())
app.use('/api/auth', authRoutes)
app.use('/api/clipboard', clipboardRoutes)
app.get('/uploads/:filename', authenticateToken, serveUpload)

// Missing API and attachment URLs must never resolve to the SPA's HTML.
app.use(['/api', '/uploads'], (req, res) => {
  res.status(404).json({ message: '请求的资源不存在' })
})
app.use(express.static(distDir))
app.get('*', (req, res) => res.sendFile(path.join(distDir, 'index.html')))

app.use((err, req, res, next) => {
  if (res.headersSent) return next(err)
  if (err instanceof multer.MulterError) {
    return res.status(400).json({ message: '上传内容不符合要求' })
  }
  if (err.status >= 400 && err.status < 500) {
    return res.status(err.status).json({ message: err.status === 404 ? '资源不存在' : '请求内容无效' })
  }
  console.error('未处理的服务器错误:', err.message)
  res.status(500).json({ message: '服务器内部错误' })
})

export default app
