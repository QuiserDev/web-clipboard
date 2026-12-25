// Run after npm run build. Each run writes a new directory; never mix releases.
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

const version = process.argv[2] || 'dev'
if (!/^[a-zA-Z0-9][a-zA-Z0-9.+_-]*$/.test(version)) throw Error('Invalid version')
const dir = join('release', version)
mkdirSync('release', { recursive: true })
mkdirSync(dir)
mkdirSync(join(dir, 'cli'))
const platforms = {
  linux: ['arm64', 'arm', 'amd64', '386', 'riscv64'],
  darwin: ['arm64', 'amd64'], windows: ['amd64', 'arm64', '386'],
  freebsd: ['amd64', 'arm64'], openbsd: ['amd64', 'arm64'], android: ['arm64', 'arm']
}
const hashes = [], cliHashes = []
function checksum(file, name) {
  return `${createHash('sha256').update(readFileSync(file)).digest('hex')}  ${name}\n`
}
for (const [os, arches] of Object.entries(platforms)) {
  for (const arch of arches) {
    const env = { ...process.env, GOOS: os, GOARCH: arch, CGO_ENABLED: '0', GOARM: '7' }
    if (os === 'android' && arch === 'arm') {
      // Android/arm requires external linking, unlike android/arm64.
      if (process.env.SKIP_ANDROID_ARM === '1') { console.warn('Skipping android/arm'); continue }
      env.CGO_ENABLED = '1'
      env.CC = process.env.ANDROID_ARM_CC || join(process.env.ANDROID_NDK_HOME || '', 'toolchains/llvm/prebuilt/linux-x86_64/bin/armv7a-linux-androideabi24-clang')
    }
    for (const cli of (os === 'android' ? [true] : [false, true])) {
      const name = `web-clipboard-${cli ? 'cli-' : ''}${os}-${arch}${os === 'windows' ? '.exe' : ''}`
      console.log(name)
      const dest = join(dir, cli ? 'cli' : '', name)
      execFileSync('go', ['build', '-mod=readonly', '-trimpath', '-buildvcs=false', '-ldflags', `-s -w -X main.version=${version}`, '-o', dest, cli ? './cmd/web-clipboard-cli' : '.'], { env, stdio: 'inherit' })
      ;(cli ? cliHashes : hashes).push(checksum(dest, name))
    }
  }
}
writeFileSync(join(dir, 'cli/SHA256SUMS'), cliHashes.join(''))
const bundle = 'web-clipboard-clients.tar.gz'
execFileSync('tar', ['-czf', bundle, 'cli'], { cwd: dir, stdio: 'inherit' })
hashes.push(checksum(join(dir,bundle), bundle))
writeFileSync(join(dir, 'SHA256SUMS'), hashes.concat(cliHashes).join(''))
