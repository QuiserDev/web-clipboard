import jwt from 'jsonwebtoken'
import { jwtSecret } from '../config.js'

// 中间件：验证JWT token
export function authenticateToken(req, res, next) {
  const token = /^Bearer (\S+)$/i.exec(req.headers.authorization)?.[1]

  if (!token) {
    return res.status(401).json({ message: '访问令牌缺失' })
  }

  jwt.verify(token, jwtSecret, (err, user) => {
    if (err || !Number.isSafeInteger(user?.id)) {
      return res.status(403).json({ message: '令牌无效' })
    }
    req.user = user
    next()
  })
}
