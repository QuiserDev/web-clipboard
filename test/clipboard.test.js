import assert from 'node:assert/strict'
import { once } from 'node:events'
import { mkdir, mkdtemp, readdir, rm, writeFile } from 'node:fs/promises'
import { spawn } from 'node:child_process'
import { createServer } from 'node:net'
import { DatabaseSync } from 'node:sqlite'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { after, before, test } from 'node:test'

// Always run the actual embedded server against a disposable deployment.
const root = await mkdtemp(path.join(tmpdir(), 'web-clipboard-test-'))
const uploads = path.join(root, 'data', 'uploads')
const config = path.join(root, 'config.toml')
const binary = path.resolve('bin', process.platform === 'win32' ? 'web-clipboard.exe' : 'web-clipboard')
let server, base, owner, other

function run(query, params) {
  const db = new DatabaseSync(path.join(root, 'data', 'clipboard.db'))
  try { return db.prepare(query).run(...params) } finally { db.close() }
}

async function start() {
  server = spawn(binary, ['-config', config], { cwd: root, stdio: ['ignore', 'ignore', 'pipe'] })
  await new Promise((resolve, reject) => {
    const timer = setTimeout(() => { server.kill(); reject(new Error('startup timeout')) }, 10000)
    let logs = ''
    server.once('error', reject)
    server.once('exit', () => { clearTimeout(timer); reject(new Error(logs)) })
    server.stderr.on('data', data => {
      logs += data
      if (logs.includes(base)) { clearTimeout(timer); resolve() }
    })
  })
}

async function stop() {
  if (!server || server.exitCode !== null || server.signalCode) return
  const done = once(server, 'exit')
  server.kill()
  await done
}

function request(url, { token = owner?.token, method = 'GET', body } = {}) {
  const headers = {}
  if (token) headers.Authorization = `Bearer ${token}`
  if (body && !(body instanceof FormData)) {
    headers['Content-Type'] = 'application/json'
    body = JSON.stringify(body)
  }
  return fetch(base + url, { method, headers, body })
}

async function post(url, body, status = 200, token) {
  const response = await request(url, { method: 'POST', body, token })
  const data = await response.json()
  assert.equal(response.status, status, JSON.stringify(data))
  return data
}

const credentials = { email: 'owner@example.test', name: '测试', password: 'test_password' }
before(async () => {
  const probe = createServer().listen(0, '127.0.0.1')
  await once(probe, 'listening')
  const { port } = probe.address()
  base = `http://127.0.0.1:${port}`
  await new Promise(resolve => probe.close(resolve))
  await mkdir(path.join(root, 'originals'))
  const legacy = new DatabaseSync(path.join(root, 'old.db'))
  legacy.exec(`CREATE TABLE users(id INTEGER PRIMARY KEY, email TEXT,password TEXT,name TEXT,created_at DATETIME);
    CREATE TABLE text_items(id INTEGER PRIMARY KEY,user_id INTEGER,content TEXT,created_at DATETIME);
    CREATE TABLE file_items(id INTEGER PRIMARY KEY,user_id INTEGER,filename TEXT,original_name TEXT,size INTEGER,mime_type TEXT,created_at DATETIME);
    CREATE TABLE image_items AS SELECT * FROM file_items;
    INSERT INTO users VALUES (7,'legacy@example.test','$2a$10$/smwK4aM2UFja2s2M0l3LeRkvGFyN5V7sNi.xfcvGCFs83wPrHWca','旧用户',CURRENT_TIMESTAMP);
    INSERT INTO file_items VALUES (15,7,'1700000000000-321.txt','旧文件.txt',6,'text/plain',CURRENT_TIMESTAMP);`)
  legacy.close()
  await writeFile(path.join(root, 'originals', '1700000000000-321.txt'), 'legacy')
  await writeFile(config, `[server]\nhost="127.0.0.1"\nport=${port}\n[storage]\ndata_dir="./data"\nlegacy_database="old.db"\nlegacy_uploads="originals"\n`)
  await start()
  owner = await post('/api/auth/register', credentials)
  other = await post('/api/auth/register', { ...credentials, email: 'other@example.test' }, 200, null)
})

after(async () => {
  await stop()
  await rm(root, { recursive: true, force: true })
})

test('迁移后用原密码登录，重启保留会话，旧文件 URL 和删除 ID 继续可用', async () => {
  const { token } = await post('/api/auth/login', { email: 'legacy@example.test', password: credentials.password })
  await stop()
  await start()
  const url = '/uploads/1700000000000-321.txt'
  assert.equal((await request(url)).status, 404)
  assert.equal(await (await request(url, { token })).text(), 'legacy')
  assert.equal((await request('/api/clipboard/file/15', { token, method: 'DELETE' })).status, 200)
  assert.deepEqual(await readdir(uploads), [])
  assert.deepEqual(await readdir(path.join(root, 'originals')), ['1700000000000-321.txt'])
  assert.match(await (await request('/view-all/text')).text(), /\/assets\//)
})

test('注册去重、登录和修改密码', async () => {
  const url = '/api/auth'
  await post(`${url}/register`, credentials, 400)
  const me = await request(`${url}/me`)
  assert.deepEqual((await me.json()).user, owner.user)
  assert.equal((await request(`${url}/me`, { token: null })).status, 401)
  const newPassword = 'replacement_password'
  await post(`${url}/change-password`, { currentPassword: credentials.password, newPassword }, 200, other.token)
  const fields = { email: other.user.email, password: newPassword }
  await post(`${url}/login`, { ...fields, password: credentials.password }, 400)
  const session = await post(`${url}/login`, fields)
  assert.deepEqual(session.user, other.user)
  other = session
})

test('未匹配的 API 和上传资源不返回前端页面', async () => {
  for (const url of ['/api/missing', '/uploads/not-found.png']) {
    const result = await request(url)
    assert.equal(result.status, 404)
    assert.match(result.headers.get('content-type'), /application\/json/)
  }
})

test('文字原样保存、时间一致、同秒稳定排序且兼容旧删除请求', async () => {
  const url = '/api/clipboard/text'
  for (const content of [123, null, '  \n', 'a'.repeat(10001)]) {
    await post(url, { content }, 400)
  }
  const content = '  \t代码片段\r\n👋\n  '
  const { item } = await post(url, { content })
  assert.equal(item.content, content)
  assert.equal(new Date(item.createdAt).toISOString(), item.createdAt)
  assert.deepEqual((await (await request(url)).json()).items, [item])
  assert.deepEqual((await (await request(url, { token: other.token })).json()).items, [])
  run(`INSERT INTO items (user_id,kind,content,created_at) VALUES
    (?, 'text','old','2100-01-01T00:00:00.000Z'), (?, 'text','new','2100-01-01T00:00:00.000Z')`, [owner.user.id, owner.user.id])
  const { items } = await (await request(`${url}?limit=1`)).json()
  assert.deepEqual(items.map(row => row.content), ['new'])
  const deleted = await request(url, { method: 'DELETE', body: { id: item.id } })
  assert.equal(deleted.status, 200)
  assert.equal((await request(`${url}/${item.id}`, { method: 'DELETE' })).status, 404)
})

for (const type of ['image', 'file']) {
  test(`${type} 上传、列表、按用户下载、删除和磁盘清理`, async () => {
    const url = `/api/clipboard/${type}`
    const content = type === 'image'
      ? Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64')
      : Buffer.alloc(0)
    const mime = type === 'image' ? 'image/png' : 'application/octet-stream'
    const name = type === 'image' ? '截图 01.png' : '中文文件 📝.dat'
    const form = new FormData()
    form.append(type, new Blob([content], { type: mime }), name)
    const { item } = await post(url, form)
    assert.equal(item.originalName, name)
    assert.equal(item.mimeType, mime)
    assert.equal(item.size, content.length)
    assert.deepEqual((await (await request(url)).json()).items, [item])
    assert.equal((await request(item.url, { token: null })).status, 401)
    assert.equal((await request(item.url, { token: other.token })).status, 404)
    assert.equal((await request(`${url}/${item.id}`, { token: other.token, method: 'DELETE' })).status, 404)
    const result = await request(item.url)
    assert.equal(result.status, 200)
    assert.match(result.headers.get('content-disposition'), /^attachment/)
    assert.deepEqual(Buffer.from(await result.arrayBuffer()), content)
    const deleted = type === 'image'
      ? await request(`${url}/${item.id}`, { method: 'DELETE' })
      : await request(url, { method: 'DELETE', body: { id: item.id } })
    assert.equal(deleted.status, 200)
    assert.equal((await request(item.url)).status, 404)
    assert.deepEqual(await readdir(uploads), [])
  })
}

test('非图片上传被拒绝时不遗留文件', async () => {
  const form = new FormData()
  form.append('image', new Blob(['text'], { type: 'text/plain' }), 'text.txt')
  await post('/api/clipboard/image', form, 400)
  assert.deepEqual(await readdir(uploads), [])
})

test('批量定位只返回标识，插入、删除后不替换目标，跨账号不可访问', async () => {
  const { items } = await post('/api/cli/resolve', { kind: 'text', positions: [2, 1, 99, 1] })
  assert.equal(items[0].content, undefined)
  assert.equal(items[2].id, 0)
  assert.equal(items[1].id, items[3].id)
  await post('/api/clipboard/text', { content: 'later' })
  const url = `/api/cli/text/${items[0].id}`
  assert.equal(await (await request(url)).text(), 'old')
  assert.equal((await request(url, { token: other.token })).status, 404)
  assert.equal((await request(`/api/clipboard/text/${items[0].id}`, { method: 'DELETE' })).status, 200)
  assert.equal((await request(url)).status, 404)
})
