"""Unix PTY integration: real installer, server and commands, disposable HOME."""
import base64
import hashlib
import json
import os
import platform
import pty
import select
import shutil
import socket
import subprocess
import sys
import tempfile
import termios
import time
import urllib.request
from pathlib import Path


def interactive(argv, prompts, data=None, ok=True):
    pid, fd = pty.fork()
    if pid == 0:
        if data is not None:
            os.dup2(data.fileno(), 0)
        os.execvpe(argv[0], argv, env)
    output = b''
    deadline = time.monotonic() + 20
    try:
        while True:
            assert time.monotonic() < deadline, ('PTY timeout', argv)
            if select.select([fd], [], [], .1)[0]:
                try:
                    chunk = os.read(fd, 16384)
                except OSError:
                    break
                if not chunk:
                    break
                output += chunk
                if prompts and prompts[0][0].encode() in output:
                    prompt, answer = prompts.pop(0)
                    if '密码' in prompt:
                        while termios.tcgetattr(fd)[3] & termios.ECHO:
                            assert time.monotonic() < deadline, 'password echo enabled'
                            time.sleep(.01)
                    os.write(fd, (answer + '\n').encode())
                    output = b''
    finally:
        os.close(fd)
        _, status = os.waitpid(pid, 0)
    assert (status == 0) == ok and not prompts, (argv, status, len(prompts))
    return output.replace(b'\r\n', b'\n')


def command(*args, data=b'', ok=True):
    result = subprocess.run(args, env=env, cwd=work, input=data, capture_output=True,
                            start_new_session=True, timeout=15)
    assert (result.returncode == 0) == ok, (args, result.stderr)
    if ok:
        assert not result.stderr, args
    return result.stdout


def post(path, body, token=None):
    headers = {'Content-Type': 'application/json'}
    if token:
        headers['Authorization'] = 'Bearer ' + token
    req = urllib.request.Request(url + path, json.dumps(body).encode(), headers)
    with urllib.request.urlopen(req, timeout=5) as resp:
        return json.load(resp)


def update_from(previous):
    # Create an older standard install inside this test's disposable HOME.
    # Keep the new binary on the server, not in the installation directory.
    bindir = work / '.local/bin'
    link = bindir / 'web-clipboard-cli'
    current = link.resolve(strict=True)
    assert current.parent == bindir and current.name.startswith('.web-clipboard-cli-')
    old = bindir / ('.web-clipboard-cli-' + hashlib.sha256(previous.read_bytes()).hexdigest())
    assert not old.exists()
    shutil.copy2(previous, old)
    link.unlink()
    link.symlink_to(old.name)
    current.unlink()
    check = command('cbd', '--check-update')
    assert '发现新版本'.encode() in check and version.encode() in check
    assert '已取消更新'.encode() in interactive(['cbf', '-c'], [('请选择 [0]', '4'), ('[y/N]', '')])
    assert link.resolve(strict=True) == old
    sums = cli / 'SHA256SUMS'
    manifest = sums.read_bytes()
    sums.write_text('0' * 64 + f'  web-clipboard-cli-{target}\n')
    confirm = [('请选择 [0]', '4'), ('[y/N]', 'y')]
    assert 'SHA256 校验失败'.encode() in interactive(['cbt', '-c'], confirm.copy(), ok=False)
    assert link.resolve(strict=True) == old and command('cbt', '-v') != (version + '\n').encode()
    sums.write_bytes(manifest)
    assert '更新成功'.encode() in interactive(['cbd', '-c'], confirm.copy())
    assert link.resolve(strict=True) == current and not old.exists()
    print('PASS: check only, default cancel, bad checksum keeps old install, confirmed upgrade')


def exercise():
    email, other = 'tty@example.test', 'other@example.test'
    password, new = 'sample-password', 'sample-replacement'
    web, _ = [post('/api/auth/register', dict(name='TTY', email=name, password=password))
              for name in [email, other]]
    installer = ['sh', '-c', 'curl -fsS ' + url + '/install.sh | sh']
    interactive(installer, [('邮箱：', email), ('的密码：', password)])
    interactive(installer, [])
    if len(sys.argv) == 3:
        update_from(Path(sys.argv[2]).resolve(strict=True))
    for name in ('cbt', 'cbf', 'cbd'):
        assert command(name, '-v') == (version + '\n').encode()
        assert version.encode() in command(name, '--check-update')
    assert version.encode() in interactive(['cbt', '-c'], [('请选择 [0]', '4')])
    raw = ' \t中文\r\n  无末尾换行🙂  '.encode()
    assert not command('cbt', data=raw)
    assert command('cbd') == command('cbd', '-t1') == raw
    assert interactive(['cbd', '-t'], []) == raw + b'\n'
    assert not interactive(['sh', '-c', 'cbd -t > "$HOME/redirect.txt"'], [])
    assert (work / 'redirect.txt').read_bytes() == raw
    post('/api/auth/change-password', dict(currentPassword=password, newPassword=new), web['token'])
    command('cbt', data=b'not submitted', ok=False)
    with tempfile.TemporaryFile() as f:
        f.write(raw + b'!')
        f.seek(0)
        interactive(['cbt'], [('的密码：', new)], f)
    assert command('cbd', '-t', '1', '2') == raw + b'!\n' + raw
    assert len(command('cbd', '-lt').splitlines()) == 2
    image = base64.b64decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=')
    (work / '截图 📷.dat').write_bytes(image)
    (work / 'fake.png').write_bytes(b'')
    out = work / 'out'
    out.mkdir()
    assert not command('cbf', '截图 📷.dat', 'fake.png')
    assert command('cbd', '-lfn20') == command('cbd', '--list', '-f', '-n', '20')
    assert len(command('cbd', '-li').splitlines()) == 1
    assert not command('cbd', '-f', '1', '2', '-o', str(out))
    assert (out / '截图 📷.dat').read_bytes() == image and (out / 'fake.png').read_bytes() == b''
    command('cbd', '-i', '-o', str(out), ok=False)
    interactive(['cbd', '-i', '-o', str(out)], [('请选择 [n]', 'r')])
    assert (out / '截图 📷 (1).dat').read_bytes() == image
    names = [f'item-{n:02d}.txt' for n in range(21)]
    for name in names:
        (work / name).write_bytes(name.encode())
    command('cbf', *names)
    assert len(command('cbd', '-l').splitlines()) == 10
    listed = command('cbd', '-lfn20')
    assert listed == command('cbd', '-lf', '-n20') == command('cbd', '-l', '-f', '-n', '20')
    assert listed == command('cbd', '--list', '-f', '-n', '20')
    assert [line.split(b'\t')[1].decode() for line in listed.splitlines()] == names[:0:-1]
    assert not (out / names[-1]).exists()
    command('cbf', 'missing.file', names[0], ok=False)
    command('cbd', '-f', '-o', str(out))
    assert (out / names[0]).read_bytes() == names[0].encode()
    assert command('cbd', '-t') == raw + b'!'
    command('cbd', '-t', '-o', str(out / names[0]), '--force')
    assert (out / names[0]).read_bytes() == raw + b'!'
    command('cbt', data=b'line\n')
    assert interactive(['cbd'], []) == b'line\n'
    assert interactive(['cbd', '-t', '1', '2'], []) == b'line\n' + raw + b'!\n'
    sample = work / 'size.bin'
    sample.write_bytes(b'x' * 1536)
    progress = b'100%  1.5 KB / 1.5 KB'
    assert progress in interactive(['cbf', str(sample)], [])
    assert b'\tsize.bin\t1.5 KB\t' in command('cbd', '-lfn1')
    assert progress in interactive(['cbd', '-f', '-o', str(out)], [])
    assert (out / sample.name).read_bytes() == sample.read_bytes()
    mixed = interactive(['cbd', '2', '1', '-o', str(out), '--force'], [])
    assert '成功 2，失败 0'.encode() in mixed
    interactive(['cbf', '-c'], [('请选择 [0]', '2'), ('邮箱：', other), ('的密码：', password)])
    assert command('cbd', '-l') == b''
    interactive(['cbd', '--config'], [('请选择 [0]', '3')])
    assert version.encode() in command('cbf', '--check-update')
    command('cbt', 'logged out', ok=False)
    print('PASS: install, reinstall, login, TTY newlines, pipes, redirect, revocation, batch, sizes, progress, overwrite, switch, logout')


with tempfile.TemporaryDirectory() as temp:
    work = Path(temp).resolve()
    env = dict(os.environ, HOME=str(work), XDG_CONFIG_HOME=str(work / '.config'),
               PATH=f'{work}/.local/bin:/usr/bin:/bin:/usr/sbin:/sbin')
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0))
        port = sock.getsockname()[1]
    url = f'http://127.0.0.1:{port}'
    (work / 'config.toml').write_text(f'[server]\nhost="127.0.0.1"\nport={port}\n[storage]\ndata_dir="./data"\n')
    arch = {'x86_64': 'amd64', 'aarch64': 'arm64', 'armv7l': 'arm'}.get(platform.machine(), platform.machine())
    target = f'{platform.system().lower()}-{arch}'
    cli = work / 'cli'
    if len(sys.argv) >= 2:
        release = Path(sys.argv[1]).resolve()
        version = release.name
        shutil.copy2(release / f'web-clipboard-{target}', work / 'web-clipboard')
        shutil.copytree(release / 'cli', cli)
    else:
        version = 'dev'
        shutil.copy2('bin/web-clipboard', work)
        cli.mkdir()
        asset = f'web-clipboard-cli-{target}'
        shutil.copy2('bin/web-clipboard-cli', cli / asset)
        digest = hashlib.sha256((cli / asset).read_bytes()).hexdigest()
        (cli / 'SHA256SUMS').write_text(f'{digest}  {asset}\n')
    with subprocess.Popen([work / 'web-clipboard'], env=env, stderr=subprocess.PIPE) as server:
        try:
            assert url.encode() in server.stderr.readline(), 'startup failed'
            exercise()
        finally:
            server.terminate()
