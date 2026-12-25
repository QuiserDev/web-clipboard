"""Optional release smoke test through a disposable loopback Caddy HTTPS proxy.

Run: python3 test/proxy.py release/v2.0.0-rc.1
Only this process trusts the generated certificate; no system trust changes.
"""
import hashlib
import http.client
import json
import os
import platform
import shutil
import socket
import ssl
import subprocess
import sys
import tempfile
import time
from contextlib import contextmanager
from pathlib import Path


@contextmanager
def running(args, port):
    with subprocess.Popen(args, cwd=work, env=env, stdout=subprocess.DEVNULL) as p:
        try:
            deadline = time.monotonic() + 10
            while time.monotonic() < deadline:
                if p.poll() is not None:
                    raise RuntimeError(f'{args[0]} exited before listening')
                try:
                    with socket.create_connection(('127.0.0.1', port), timeout=.3):
                        break
                except OSError:
                    time.sleep(.05)
            else:
                raise TimeoutError(args[0])
            yield
        finally:
            if p.poll() is None:
                p.terminate()
                try:
                    p.wait(timeout=8)
                except subprocess.TimeoutExpired:
                    p.kill()


def request(path, token=None, body=None, status=200, content_type='application/json'):
    client = http.client.HTTPSConnection('127.0.0.1', external, context=trust, timeout=10)
    headers = {'Content-Type': content_type}
    if token:
        headers['Authorization'] = 'Bearer ' + token
    try:
        client.request('GET' if body is None else 'POST', path, body, headers)
        response = client.getresponse()
        assert response.status == status, (path, response.status)
        return response.read()
    finally:
        client.close()


release = Path(sys.argv[1]).resolve()
arch = {'x86_64': 'amd64', 'aarch64': 'arm64', 'armv7l': 'arm'}.get(platform.machine(), platform.machine())
target = f'{platform.system().lower()}-{arch}'
with tempfile.TemporaryDirectory() as temp:
    work = Path(temp).resolve()
    env = dict(os.environ, HOME=str(work), XDG_CONFIG_HOME=str(work / 'config'),
               XDG_DATA_HOME=str(work / 'share'), XDG_CACHE_HOME=str(work / 'cache'))
    binary = work / 'web-clipboard'
    shutil.copy2(release / f'web-clipboard-{target}', binary)
    asset = 'web-clipboard-cli-' + target
    (work / 'cli').mkdir()
    for name in (asset, 'SHA256SUMS'):
        shutil.copy2(release / 'cli' / name, work / 'cli')
    with socket.socket() as a, socket.socket() as b:
        a.bind(('127.0.0.1', 0))
        b.bind(('127.0.0.1', 0))
        internal, external = a.getsockname()[1], b.getsockname()[1]
    origin = f'https://127.0.0.1:{external}'
    subprocess.run(['openssl', 'req', '-new', '-newkey', 'rsa:2048', '-nodes', '-x509',
                    '-days', '1', '-subj', '/CN=localhost', '-addext', 'subjectAltName=IP:127.0.0.1',
                    '-keyout', 'test.key', '-out', 'test.crt'], cwd=work, env=env, check=True,
                   stderr=subprocess.PIPE)
    trust = ssl.create_default_context(cafile=str(work / 'test.crt'))
    (work / 'Caddyfile').write_text('''{
    admin off
    auto_https off
    persist_config off
    skip_install_trust
}
''' + f'''{origin} {{
    bind 127.0.0.1
    tls test.crt test.key
    reverse_proxy 127.0.0.1:{internal}
}}
''')
    conf = f'[server]\nhost="127.0.0.1"\nport={internal}\n[storage]\ndata_dir="./data"\n'
    (work / 'config.toml').write_text(conf)
    with running(['caddy', 'run', '--config', 'Caddyfile'], external):
        with running([binary], internal):
            assert b'/assets/' in request('/')
            request('/api/auth/me', status=401)
            for script in ('/install.sh', '/install.ps1'):
                data = request(script).decode()
                assert origin in data and f'127.0.0.1:{internal}' not in data
            checksum = hashlib.sha256(request('/cli/' + asset)).hexdigest()
            assert f'{checksum}  {asset}' in request('/cli/SHA256SUMS').decode().splitlines()
            user = dict(email='tls@example.test', name='HTTPS', password='example-only')
            token = json.loads(request('/api/auth/register', body=json.dumps(user)))['token']
            data = os.urandom(2 * 1024 * 1024)
            form = (b'--test-boundary\r\nContent-Disposition: form-data; name="file"; filename="test.bin"\r\n'
                    b'Content-Type: application/octet-stream\r\n\r\n' + data + b'\r\n--test-boundary--\r\n')
            result = request('/api/clipboard/file', token, form, content_type='multipart/form-data; boundary=test-boundary')
            url = json.loads(result)['item']['url']
            request(url, status=401)
            assert request(url, token) == data
        with running([binary], internal):
            assert request(url, token) == data
            assert (work / 'config.toml').read_text() == conf
    print('PASS: isolated TLS proxy, public port, installers, manifest, 2 MiB round trip, restart')
