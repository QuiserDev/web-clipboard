# Keep variables, functions and preferences local when invoked with irm | iex.
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    $origin = '@ORIGIN@'
    $version = '@VERSION@'
    $bin = Join-Path $env:LOCALAPPDATA 'WebClipboard\bin'
    $commands = 'cbt', 'cbf', 'cbd'
    $marker = '.web-clipboard-cli.sha256'
    $cpu = $env:PROCESSOR_ARCHITEW6432
    if (!$cpu) { $cpu = $env:PROCESSOR_ARCHITECTURE }
    $arch = switch ($cpu) {
        'AMD64' { 'amd64' }
        'ARM64' { 'arm64' }
        'x86'   { '386' }
        default { throw "不支持此架构：$cpu" }
    }
    $asset = "web-clipboard-cli-windows-$arch.exe"

    function Download($name, $path) {
        Invoke-WebRequest -UseBasicParsing -MaximumRedirection 0 -TimeoutSec 300 -Uri "$origin/cli/$name" -OutFile $path
    }
    function Digest($path) {
        (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash
    }
    function CheckFile($path) {
        $item = Get-Item -LiteralPath $path -Force
        if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw "文件冲突，未覆盖：$path"
        }
    }

    # No existing command is executed before we verify its release digest.
    $old = $null
    $stamp = Join-Path $bin $marker
    if (Test-Path -LiteralPath $stamp) {
        CheckFile $stamp
        $old = [IO.File]::ReadAllText($stamp).Trim()
        if ($old -notmatch '^[a-f0-9]{64}$') { throw "文件冲突，未覆盖：$stamp" }
    }
    if ($env:WEB_CLIPBOARD_UPDATE_FROM -and $old -ne $env:WEB_CLIPBOARD_UPDATE_FROM) {
        throw '本机安装已变化或不是标准安装，未覆盖。请重新运行安装命令。'
    }
    $missing = @()
    foreach ($name in $commands) {
        $dest = Join-Path $bin "$name.exe"
        foreach ($cmd in (Get-Command -Name $name -All -ErrorAction SilentlyContinue)) {
            if ($cmd.CommandType -ne 'Application' -or $cmd.Path -ne $dest) {
                throw "命令冲突，未覆盖：$name ($($cmd.Source))"
            }
        }
        if (Test-Path -LiteralPath $dest) {
            CheckFile $dest
            if (!$old -or (Digest $dest) -ne $old) { throw "文件冲突，未覆盖：$dest" }
        } else {
            $missing += "$name.exe"
        }
    }

    $stage = Join-Path $bin ('.install-' + [Guid]::NewGuid().ToString('N'))
    [void][IO.Directory]::CreateDirectory($stage)
    $keepBackup = $false
    try {
        $sums = Join-Path $stage 'SHA256SUMS'
        Download 'SHA256SUMS' $sums
        $pattern = '^([a-f0-9]{64})  ' + [regex]::Escape($asset) + '$'
        $hashes = @(foreach ($line in [IO.File]::ReadAllLines($sums)) {
            if ($line -match $pattern) { $Matches[1] }
        })
        if ($hashes.Count -ne 1) { throw "缺少唯一有效的 SHA256 校验值：$asset" }
        $want = $hashes[0]
        $client = Join-Path $bin 'cbt.exe'
        if ($old -ne $want -or $missing.Count) {
            $client = Join-Path $stage 'cbt.exe'
            Download $asset $client
        }
        if ((Digest $client) -ne $want) { throw 'SHA256 校验失败' }
        $actual = & $client -v
        if ($LASTEXITCODE -ne 0 -or @($actual).Count -ne 1 -or $actual -cne $version) {
            throw "版本不匹配：需要 $version，得到 $actual"
        }
        if (!$env:WEB_CLIPBOARD_UPDATE_FROM) {
            & $client --setup $origin
            if ($LASTEXITCODE -ne 0) { throw '配置 Web Clipboard 失败' }
        }

        if ($old -ne $want -or $missing.Count) {
            # Copies work with both CMD and PowerShell without symlink privileges.
            foreach ($name in 'cbf.exe', 'cbd.exe') {
                [IO.File]::Copy($client, (Join-Path $stage $name))
            }
            [IO.File]::WriteAllText((Join-Path $stage $marker), $want)
            $written = @()
            try {
                foreach ($file in 'cbt.exe', 'cbf.exe', 'cbd.exe', $marker) {
                    $dest = Join-Path $bin $file
                    $src = Join-Path $stage $file
                    if ($file -in $missing -or ($file -eq $marker -and !$old)) {
                        [IO.File]::Move($src, $dest)
                    } else {
                        # The file may have changed while waiting for login.
                        CheckFile $dest
                        $before = if ($file -eq $marker) { [IO.File]::ReadAllText($dest).Trim() } else { Digest $dest }
                        if ($before -ne $old) { throw "文件发生变化，未覆盖：$dest" }
                        [IO.File]::Replace($src, $dest, "$src.bak")
                    }
                    $written += $file
                }
            } catch {
                $keepBackup = $true
                foreach ($file in $written) {
                    $dest = Join-Path $bin $file
                    $backup = Join-Path $stage "$file.bak"
                    if ([IO.File]::Exists($backup)) {
                        [IO.File]::Replace($backup, $dest, $null)
                    } else {
                        [IO.File]::Delete($dest)
                    }
                }
                $keepBackup = $false
                throw
            }
        }
    } finally {
        if ($keepBackup) { Write-Warning "原版本备份保留在 $stage" }
        else { Remove-Item -LiteralPath $stage -Recurse -Force }
    }
    Write-Host "Web Clipboard $version ($bin): cbt, cbf, cbd"
    if ($bin -notin ($env:Path -split ';')) {
        Write-Host "请将 $bin 添加到用户 PATH 并重新打开终端。当前 PowerShell 可执行："
        Write-Host '$env:Path += ";$env:LOCALAPPDATA\WebClipboard\bin"'
    }
}
