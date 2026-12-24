import { randomBytes } from 'node:crypto'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import dotenv from 'dotenv'

const root = fileURLToPath(new URL('../', import.meta.url))
// Keep existing deployments working even when started outside the project directory.
dotenv.config({ path: path.join(root, '.env.production') })

export const port = Number(process.env.PORT || 5000)
export const distDir = path.join(root, 'dist')
export const dbPath = path.resolve(root, process.env.DATABASE_PATH || 'server/database/clipboard.db')
export const uploadsDir = path.resolve(root, process.env.UPLOAD_PATH || 'server/uploads')

if (!process.env.JWT_SECRET?.trim() && process.env.NODE_ENV === 'production') {
  throw new Error('生产环境请设置 JWT_SECRET')
}
// An unconfigured development server should never share a fixed key across installs.
export const jwtSecret = process.env.JWT_SECRET?.trim() ? process.env.JWT_SECRET : randomBytes(32)
