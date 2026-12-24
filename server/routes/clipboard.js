import { randomUUID } from 'node:crypto'
import { unlink } from 'node:fs/promises'
import path from 'node:path'
import express from 'express'
import multer from 'multer'
import { uploadsDir } from '../config.js'
import { get, all } from '../database/db.js'
import { authenticateToken } from '../middleware/auth.js'
import asyncHandler from '../middleware/asyncHandler.js'

const router = express.Router()
const MAX_TEXT_LENGTH = 10000

// SELECT 和 RETURNING 共用投影，始终返回数据库中的 UTC 时间。
const BASE_FIELDS = `id, strftime('%Y-%m-%dT%H:%M:%fZ', created_at) AS createdAt`
const TEXT_FIELDS = `${BASE_FIELDS}, content`
const FILE_FIELDS = `${BASE_FIELDS}, filename, original_name AS originalName, size, mime_type AS mimeType`

const upload = multer({
  defParamCharset: 'utf8',
  storage: multer.diskStorage({
    destination: (req, file, cb) => cb(null, uploadsDir),
    filename: (req, file, cb) => cb(null, randomUUID() + path.extname(file.originalname))
  }),
  fileFilter(req, file, cb) {
    cb(null, file.fieldname !== 'image' || file.mimetype.startsWith('image/'))
  }
})

function fileItem(row) {
  return { ...row, url: `/uploads/${encodeURIComponent(row.filename)}` }
}

function isStoredFilename(filename) {
  return filename && filename !== '.' && filename !== '..' && !/[/\\\0]/.test(filename)
}

async function removeUpload(filename) {
  if (!isStoredFilename(filename)) return
  try {
    await unlink(path.join(uploadsDir, filename))
  } catch (error) {
    // 元数据已删除或未写入，不因清理失败覆盖原操作的结果。
    if (error.code !== 'ENOENT') console.error('清理上传文件失败:', error.message)
  }
}

async function createText(req, res) {
  const content = req.body?.content
  if (typeof content !== 'string' || !content.trim()) {
    return res.status(400).json({ message: '文字内容不能为空' })
  }
  if (content.length > MAX_TEXT_LENGTH) {
    return res.status(400).json({ message: `文字内容不能超过${MAX_TEXT_LENGTH}个字符` })
  }

  const item = await get(
    `INSERT INTO text_items (user_id, content) VALUES (?, ?) RETURNING ${TEXT_FIELDS}`,
    [req.user.id, content]
  )
  res.json({ item })
}

async function createUpload(req, res, table) {
  const file = req.file
  if (!file) {
    const message = table === 'image_items' ? '请选择有效的图片文件' : '请选择文件'
    return res.status(400).json({ message })
  }

  let row
  try {
    row = await get(
      `INSERT INTO ${table} (user_id, filename, original_name, size, mime_type)
       VALUES (?, ?, ?, ?, ?) RETURNING ${FILE_FIELDS}`,
      [req.user.id, file.filename, file.originalname, file.size, file.mimetype]
    )
  } catch (error) {
    await removeUpload(file.filename)
    throw error
  }
  res.json({ item: fileItem(row) })
}

// 表名只取自固定的路由定义，所有请求参数均使用绑定变量。
for (const type of ['text', 'image', 'file']) {
  const table = `${type}_items`
  const isText = type === 'text'
  const fields = isText ? TEXT_FIELDS : FILE_FIELDS
  const route = router.route(`/${type}/:id?`)

  route.get(authenticateToken, asyncHandler(async (req, res) => {
    const limit = Number.parseInt(req.query.limit, 10)
    const rows = await all(
      `SELECT ${fields} FROM ${table} WHERE user_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`,
      [req.user.id, Number.isSafeInteger(limit) && limit > 0 ? limit : -1]
    )
    res.json({ items: isText ? rows : rows.map(fileItem) })
  }))

  route.delete(authenticateToken, asyncHandler(async (req, res) => {
    const id = req.params.id ?? req.body?.id
    if (!id) return res.status(400).json({ message: '项目ID不能为空' })

    // 同一条语句检查归属、删除记录并取得实际存储名，不接受客户端指定文件名。
    const row = await get(
      `DELETE FROM ${table} WHERE id = ? AND user_id = ? RETURNING ${isText ? 'id' : 'filename'}`,
      [id, req.user.id]
    )
    if (!row) return res.status(404).json({ message: '项目不存在或无权删除' })
    if (!isText) await removeUpload(row.filename)
    res.json({ success: true })
  }))

  if (isText) {
    route.post(authenticateToken, asyncHandler(createText))
  } else {
    route.post(
      authenticateToken,
      upload.single(type),
      asyncHandler((req, res) => createUpload(req, res, table))
    )
  }
}

// 由应用在 authenticateToken 之后挂载，兼容原有 /uploads/:filename 地址。
export const serveUpload = asyncHandler(async (req, res, next) => {
  const { filename } = req.params
  const notFound = () => res.status(404).json({ message: '文件不存在' })
  if (!isStoredFilename(filename)) return notFound()

  const file = await get(
    `SELECT original_name, mime_type FROM image_items WHERE user_id = ? AND filename = ?
     UNION ALL
     SELECT original_name, mime_type FROM file_items WHERE user_id = ? AND filename = ?
     LIMIT 1`,
    [req.user.id, filename, req.user.id, filename]
  )
  if (!file) return notFound()

  res.download(filename, file.original_name, {
    root: uploadsDir,
    headers: {
      'Content-Type': file.mime_type,
      'Cache-Control': 'private, no-store',
      'X-Content-Type-Options': 'nosniff'
    }
  }, error => {
    if (!error) return
    if (!res.headersSent && error.code === 'ENOENT') return notFound()
    next(error)
  })
})

export default router
