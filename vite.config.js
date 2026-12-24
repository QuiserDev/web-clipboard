import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import dotenv from 'dotenv'

// 只读取服务端端口，不把生产配置写入 Vite 的开发环境。
const { parsed } = dotenv.config({ path: '.env.production', processEnv: {} })
const target = `http://localhost:${process.env.PORT || parsed?.PORT || 5000}`

export default defineConfig({
  plugins: [react()],
  server: {
    port: 3000,
    proxy: {
      '/api': { target, changeOrigin: true },
      '/uploads': { target, changeOrigin: true }
    }
  }
})
