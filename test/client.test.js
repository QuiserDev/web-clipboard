import assert from 'node:assert/strict'
import test from 'node:test'
import { copyText, formatFileSize } from '../src/components/clipboards/clipboard.js'

test('空文件和多种大小单位正确显示', () => {
  assert.equal(formatFileSize(0), '0 Bytes')
  assert.equal(formatFileSize(1536), '1.5 KB')
  assert.equal(formatFileSize(1024 ** 2), '1 MB')
})

test('复制保留空白；浏览器拒绝写入时回退，成功或失败都会恢复焦点', async t => {
  const original = '  abc\n   '
  let copied, restored = 0, removed = 0
  const field = { style: {}, focus() {}, select() {}, remove() { removed++ } }
  const mocks = {
    window: { isSecureContext: true },
    navigator: { clipboard: { async writeText(value) { copied = value } } },
    document: {
      activeElement: { focus() { restored++ } },
      body: { appendChild() {} },
      createElement: () => field,
      execCommand: command => {
        assert.equal(command, 'copy')
        copied = field.value
        return true
      }
    }
  }
  for (const [name, value] of Object.entries(mocks)) {
    const descriptor = Object.getOwnPropertyDescriptor(globalThis, name)
    Object.defineProperty(globalThis, name, { value, configurable: true })
    t.after(() => {
      if (descriptor) Object.defineProperty(globalThis, name, descriptor)
      else delete globalThis[name]
    })
  }

  await copyText(original)
  assert.equal(copied, original)
  assert.equal(removed, 0)
  navigator.clipboard.writeText = async () => { throw new Error('denied') }
  await copyText('  fallback ')
  assert.equal(copied, '  fallback ')
  assert.equal(restored, 1)
  assert.equal(removed, 1)
  window.isSecureContext = false
  document.execCommand = () => false
  await assert.rejects(copyText(original), /复制失败/)
  assert.equal(restored, 2)
  assert.equal(removed, 2)
})
