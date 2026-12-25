// Optional integration test: pass an isolated npm ci checkout of Node 626b5a3.
import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { cp, mkdtemp, rm, writeFile } from 'node:fs/promises'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import path from 'node:path'

if (!process.argv[2]) throw Error('usage: node test/rollback.mjs PATH_TO_NODE_CHECKOUT')
const legacy = path.resolve(process.argv[2])
const binary = path.resolve('bin/web-clipboard')
const probe = createServer().listen(0, '127.0.0.1')
await once(probe, 'listening')
const { port } = probe.address()
await new Promise(resolve => probe.close(resolve))
const root = await mkdtemp(path.join(tmpdir(), 'clipboard-drill-'))
const url = `http://127.0.0.1:${port}`
const user = { name: '回退测试', email: 'rollback@example.test', password: 'example-password' }
const text = '  original\r\n记录 '
const content = Buffer.from([0, 1, 240, 127, 255])
const original = '旧文件 📝.dat'
const config = path.join(root, 'config.toml')
let oldToken, fileURL

async function withServer(dir, test) {
  const boot = `import app from './server/app.js'; import {initDatabase} from './server/database/db.js'; await initDatabase(); app.listen(${port}, '127.0.0.1', () => console.error('ready'))`
  // Each Node launch gets a different development signing key; no production secrets.
  const env = { ...process.env, DATABASE_PATH: path.join(dir, 'legacy.db'), UPLOAD_PATH: path.join(dir, 'uploads'), NODE_ENV: 'development', JWT_SECRET: '' }
  const child = dir ? spawn(process.execPath, ['--input-type=module', '-e', boot], { cwd: legacy, env }) : spawn(binary, ['-config', config], { cwd: root })
  const exit = once(child, 'exit')
  try {
    await new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(Error('startup timeout')), 15000)
      let logs = ''
      child.stderr.on('data', data => {
        logs += data
        if (logs.includes(dir ? 'ready' : url)) { clearTimeout(timer); resolve() }
      })
      child.once('exit', () => { clearTimeout(timer); reject(Error(logs)) })
    })
    await test()
  } finally { child.kill(); await exit }
}

async function request(route, token, body) {
  const headers = token ? { Authorization: `Bearer ${token}` } : {}
  if (body && !(body instanceof FormData)) {
    headers['Content-Type'] = 'application/json'
    body = JSON.stringify(body)
  }
  const res = await fetch(url + route, { method: body ? 'POST' : 'GET', headers, body })
  assert.equal(res.status, 200, route)
  return res
}

async function verify() {
  const old = await fetch(url + '/api/auth/me', { headers: {Authorization: `Bearer ${oldToken}`} })
  assert.ok([401,403].includes(old.status))
  const { token } = await (await request('/api/auth/login', null, user)).json()
  const texts = await (await request('/api/clipboard/text', token)).json()
  assert.deepEqual(texts.items.map(i => i.content), [text])
  const files = await (await request('/api/clipboard/file', token)).json()
  assert.equal(files.items[0].originalName, original)
  assert.equal(files.items[0].url, fileURL)
  assert.deepEqual(Buffer.from(await (await request(fileURL, token)).arrayBuffer()), content)
  return token
}

try {
  await withServer(root, async () => {
    oldToken = (await (await request('/api/auth/register', null, user)).json()).token
    await request('/api/clipboard/text', oldToken, { content: text })
    const form = new FormData()
    form.set('file', new Blob([content]), original)
    fileURL = (await (await request('/api/clipboard/file', oldToken, form)).json()).item.url
  })
  const backup = execFileSync('sh', ['scripts/backup-node.sh', path.join(root, 'legacy.db'), path.join(root, 'uploads'), root], { encoding: 'utf8' }).trim()
  const dir = path.basename(backup)
  await writeFile(config, `[server]\nhost="127.0.0.1"\nport=${port}\n[storage]\ndata_dir="data"\nlegacy_database="${dir}/legacy.db"\nlegacy_uploads="${dir}/uploads"\n`)
  await withServer('', async () => {
    const token = await verify()
    await request('/api/clipboard/text', token, { content: 'Go-only write' })
  })
  const restored = path.join(root, 'restored')
  await cp(backup, restored, {recursive:true, force:false, errorOnExist:true})
  await withServer(restored, verify)
  await withServer('', async () => {
    const { token } = await (await request('/api/auth/login', null, user)).json()
    const texts = await (await request('/api/clipboard/text', token)).json()
    assert.deepEqual(texts.items.map(i => i.content), ['Go-only write', text])
  })
  console.log('PASS Node → verified backup → Go → restored Node with rotated JWT key → intact Go data')
} finally {
  if (path.dirname(root) === path.resolve(tmpdir()) && path.basename(root).startsWith('clipboard-drill-')) await rm(root, {recursive:true})
}
