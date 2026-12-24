import express from 'express'
import bcrypt from 'bcryptjs'
import jwt from 'jsonwebtoken'
import { get, run } from '../database/db.js'
import { jwtSecret } from '../config.js'
import { authenticateToken } from '../middleware/auth.js'
import asyncHandler from '../middleware/asyncHandler.js'

const router = express.Router()

function startSession(res, { id, email, name }) {
  const user = { id, email, name }
  const token = jwt.sign(user, jwtSecret, { expiresIn: '24h' })
  res.json({ token, user })
}

function filled(...fields) {
  return fields.every(value => typeof value === 'string' && value.length > 0)
}

router.post('/register', asyncHandler(async (req, res) => {
  const { email, password, name } = req.body
  if (!filled(email, password, name) || !name.trim()) {
    return res.status(400).json({ message: '请填写所有字段' })
  }
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) {
    return res.status(400).json({ message: '邮箱格式不正确' })
  }
  if (name.length > 50) return res.status(400).json({ message: '姓名不能超过50个字符' })
  if (password.length < 6) return res.status(400).json({ message: '密码长度至少6位' })

  const hash = await bcrypt.hash(password, 10)
  const { lastID, changes } = await run(
    'INSERT INTO users (email, password, name) VALUES (?, ?, ?) ON CONFLICT(email) DO NOTHING',
    [email, hash, name]
  )
  if (!changes) return res.status(400).json({ message: '邮箱已被注册' })
  startSession(res, { id: lastID, email, name })
}))

router.post('/login', asyncHandler(async (req, res) => {
  const { email, password } = req.body
  if (!filled(email, password)) return res.status(400).json({ message: '请填写所有字段' })

  const user = await get('SELECT * FROM users WHERE email = ?', [email])
  if (!user || !await bcrypt.compare(password, user.password)) {
    return res.status(400).json({ message: '邮箱或密码错误' })
  }
  startSession(res, user)
}))

router.get('/me', authenticateToken, asyncHandler(async (req, res) => {
  const user = await get('SELECT id, email, name FROM users WHERE id = ?', [req.user.id])
  if (!user) return res.status(401).json({ message: '用户不存在' })
  res.json({ user })
}))

router.post('/change-password', authenticateToken, asyncHandler(async (req, res) => {
  const { currentPassword, newPassword } = req.body
  if (!filled(currentPassword, newPassword)) {
    return res.status(400).json({ message: '请填写所有字段' })
  }
  if (newPassword.length < 6) return res.status(400).json({ message: '新密码长度至少6位' })

  const user = await get('SELECT password FROM users WHERE id = ?', [req.user.id])
  if (!user) return res.status(401).json({ message: '用户不存在' })
  if (!await bcrypt.compare(currentPassword, user.password)) {
    return res.status(400).json({ message: '当前密码错误' })
  }
  const hash = await bcrypt.hash(newPassword, 10)
  const { changes } = await run(
    'UPDATE users SET password = ? WHERE id = ? AND password = ?',
    [hash, req.user.id, user.password]
  )
  if (!changes) return res.status(409).json({ message: '密码已变更，请重试' })
  res.json({ message: '密码修改成功' })
}))

export default router
