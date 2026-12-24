import app from './app.js'
import { port } from './config.js'
import { initDatabase } from './database/db.js'

try {
  await initDatabase()
  const server = app.listen(port, () => {
    console.log(`服务器运行在端口 ${server.address().port}`)
  })
} catch (error) {
  console.error('服务器启动失败:', error.message)
  process.exitCode = 1
}
