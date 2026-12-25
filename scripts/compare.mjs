// Compare an isolated checkout of Node 626b5a3 with a locally built Go server.
// Both listen on loopback only. Never run against a production URL or database.
import assert from 'node:assert/strict'
import { execFile, spawn } from 'node:child_process'
import { promisify } from 'node:util'
import { once } from 'node:events'
import { openAsBlob } from 'node:fs'
import { mkdir, mkdtemp, open, writeFile, rm } from 'node:fs/promises'
import { createServer } from 'node:net'
import { cpus, tmpdir } from 'node:os'
import path from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'

if (!process.argv[2]) throw Error('usage: node scripts/compare.mjs PATH_TO_NODE_CHECKOUT')
const legacy = path.resolve(process.argv[2])
const binary = path.resolve('bin/web-clipboard')
const parent = path.resolve(tmpdir())
const root = await mkdtemp(path.join(parent, 'clipboard-benchmark-'))
const probe = createServer().listen(0, '127.0.0.1')
await once(probe, 'listening')
const { port } = probe.address()
await new Promise(resolve => probe.close(resolve))
const url = `http://127.0.0.1:${port}`
const env = { ...process.env, DATABASE_PATH: path.join(root, 'old.db'), UPLOAD_PATH: path.join(root, 'originals'), PORT: String(port), JWT_SECRET: '' , NODE_ENV: 'development' }
const size = 128
const file = path.join(root, 'payload.bin')
const credentials = { name: 'benchmark', email: 'bench@example.test', password: 'benchmark-only' }
const rss = async pid => Number((await promisify(execFile)('ps', ['-o', 'rss=', '-p', String(pid)])).stdout) / 1024
const round = x => Number(x.toFixed(2))
const p95 = xs => round(xs.sort((a,b) => a-b)[Math.ceil(.95 * xs.length) - 1])

async function measure(node) {
  const boot = `import app from './server/app.js'; import {initDatabase} from './server/database/db.js'; await initDatabase(); app.listen(${port}, '127.0.0.1', () => console.error('ready'))`
  const server = node ? spawn(process.execPath, ['--input-type=module', '-e', boot], { cwd: legacy, env }) :
    spawn(binary, ['-config', path.join(root, 'config.toml')], { cwd: root })
  const exit = once(server, 'exit')
  const headers = {}
  async function request(route, body) {
    const json = body && !(body instanceof FormData)
    const res = await fetch(url + route, { method: body ? 'POST' : 'GET', headers: json ? { ...headers, 'Content-Type': 'application/json' } : headers, body: json ? JSON.stringify(body) : body })
    assert.equal(res.status, 200, route)
    return res
  }
  try {
    await new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(Error('startup timeout')), 15000)
      let logs = ''
      server.stderr.on('data', data => {
        logs += data
        if (logs.includes(node ? 'ready' : url)) { clearTimeout(timer); resolve() }
      })
      server.once('exit', () => { clearTimeout(timer); reject(Error(logs)) })
    })
    const auth = await request(node ? '/api/auth/register' : '/api/auth/login', credentials)
    headers.Authorization = `Bearer ${(await auth.json()).token}`
    if (node) for (let i = 0; i < 100; i++) await (await request('/api/clipboard/text', { content: `item ${i}` })).json()
    const list = async () => {
      const begin = performance.now()
      const data = await (await request('/api/clipboard/text?limit=5')).json()
      assert.equal(data.items[0].content, 'item 99')
      return performance.now() - begin
    }
    for (let i = 0; i < 10; i++) await list()
    await delay(500)
    const idle = await rss(server.pid)
    const times = [], concurrent = []
    for (let i = 0; i < 200; i++) times.push(await list())
    let peak = idle, done = false, failures = 0
    const monitor = (async () => {
      while (!done) {
        peak = Math.max(peak, await rss(server.pid))
        await delay(35)
      }
    })()
    const reads = (async () => {
      while (!done) {
        try { concurrent.push(await list()) } catch { failures++ }
        await delay(5)
      }
    })()
    try {
      const form = new FormData()
      form.set('file', await openAsBlob(file), 'large.bin')
      const start = performance.now()
      const { item } = await (await request('/api/clipboard/file', form)).json()
      const uploaded = performance.now()
      let bytes = 0
      for await (const chunk of (await request(item.url)).body) bytes += chunk.length
      const end = performance.now()
      assert.equal(bytes, size * 2 ** 20)
      done = true
      await Promise.all([reads, monitor])
      console.log({ runtime: node ? 'Node' : 'Go', idleMiB: round(idle), peakMiB: round(peak), listP95ms: p95(times), uploadMiBs: round(size * 1000 / (uploaded - start)), downloadMiBs: round(size * 1000 / (end - uploaded)), concurrentP95ms: p95(concurrent), samples: concurrent.length, failures })
      const removed = await fetch(url + '/api/clipboard/file/' + item.id, { method: 'DELETE', headers })
      assert.equal(removed.status, 200)
    } finally { done = true; await Promise.all([reads, monitor]) }
  } finally { server.kill(); await exit }
}

try {
  console.log(cpus()[0].model, process.platform, process.arch, process.version, size + ' MiB')
  await mkdir(env.UPLOAD_PATH)
  const handle = await open(file, 'wx')
  await handle.truncate(size * 2 ** 20)
  await handle.close()
  await writeFile(path.join(root, 'config.toml'), `[server]\nhost="127.0.0.1"\nport=${port}\n[storage]\ndata_dir="data"\nlegacy_database="old.db"\nlegacy_uploads="originals"\n`)
  await measure(true)
  await measure(false)
} finally {
  if (path.dirname(root) === parent && path.basename(root).startsWith('clipboard-benchmark-')) await rm(root, { recursive: true })
}
