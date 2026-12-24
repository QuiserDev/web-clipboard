import assert from 'node:assert/strict'
import { once } from 'node:events'
import { mkdtemp, readdir, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { after, before, test } from 'node:test'

// Set all data paths before loading the application, including on developer machines.
const root = await mkdtemp(path.join(tmpdir(), 'web-clipboard-test-'))
const uploads = path.join(root, 'uploads')
process.env.DATABASE_PATH = path.join(root, 'db', 'test.db')
process.env.UPLOAD_PATH = uploads
process.env.JWT_SECRET = 'temporary-test-session'
const { initDatabase, closeDatabase, run } = await import('../server/database/db.js')
const { default: app } = await import('../server/app.js')
let server, base, owner, other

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
  await initDatabase()
  server = app.listen(0, '127.0.0.1')
  await once(server, 'listening')
  base = `http://127.0.0.1:${server.address().port}`
  owner = await post('/api/auth/register', credentials)
  other = await post('/api/auth/register', { ...credentials, email: 'other@example.test' }, 200, null)
})

after(async () => {
  if (server) {
    server.close()
    server.closeAllConnections()
    await once(server, 'close')
    await closeDatabase()
  }
  await rm(root, { recursive: true, force: true })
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
  await run(`INSERT INTO text_items (user_id, content, created_at) VALUES
    (?, 'old', '2100-01-01 00:00:00'), (?, 'new', '2100-01-01 00:00:00')`, [owner.user.id, owner.user.id])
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

test('重新打开现有数据库后，旧文件仍然可以读取和删除', async () => {
  const filename = '1700000000000-321.txt'
  await writeFile(path.join(uploads, filename), 'legacy')
  const { lastID } = await run(`INSERT INTO file_items (user_id, filename, original_name, size, mime_type)
    VALUES (?, ?, 'old.txt', 6, 'text/plain')`, [owner.user.id, filename])
  await closeDatabase()
  await initDatabase()
  assert.equal(await (await request(`/uploads/${filename}`)).text(), 'legacy')
  assert.equal((await request(`/api/clipboard/file/${lastID}`, { method: 'DELETE' })).status, 200)
  assert.deepEqual(await readdir(uploads), [])
})
