#!/bin/sh
# Parse the entire installer before doing any work (curl | sh).
(
set -eu
umask 077
origin='@ORIGIN@'
version='@VERSION@'

die() { printf '%s\n' "$*" >&2; exit 1; }
conflict() { die "命令或文件冲突，未覆盖：$1"; }
exists() { [ -e "$1" ] || [ -L "$1" ]; }
valid_hash() {
    case "$1" in *[!0123456789abcdef]*) return 1 ;; esac
    [ "${#1}" -eq 64 ]
}
digest() {
    if command -v sha256sum >/dev/null 2>&1; then
        line=$(sha256sum < "$1") || exit 1
    elif command -v shasum >/dev/null 2>&1; then
        line=$(shasum -a 256 < "$1") || exit 1
    elif command -v sha256 >/dev/null 2>&1; then
        line=$(sha256 -q < "$1") || exit 1
    else
        die '需要 sha256sum、shasum 或 sha256'
    fi
    printf '%s\n' "${line%% *}"
}
fetch() {
    # Disable curlrc, URL globbing and redirects; both files must be same-origin.
    code=$(curl -q -gfsS --connect-timeout 15 --max-time 300 -o "$2" -w '%{http_code}' "$origin/cli/$1") || die "下载失败：$1"
    [ "$code" = 200 ] || die "下载失败：$1 (HTTP $code)"
}

bin=${HOME:?}/.local/bin
case "$(uname -s)" in
    Linux)
        os=linux
        if [ -n "${TERMUX_VERSION:-}${ANDROID_ROOT:-}" ] || [ -x /system/bin/getprop ]; then
            os=android
            bin=${PREFIX:?请在 Termux 中运行安装命令}/bin
        fi ;;
    Darwin) os=darwin ;;
    FreeBSD) os=freebsd ;;
    OpenBSD) os=openbsd ;;
    *) die '不支持此操作系统' ;;
esac
case "$bin" in /*) ;; *) die '安装目录必须是绝对路径' ;; esac
machine=$(uname -m)
if [ "$os" = android ] && command -v dpkg >/dev/null 2>&1; then
    machine=$(dpkg --print-architecture)
fi
case "$machine" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    i[3-6]86|x86) arch=386 ;;
    armv7*|armv8l) arch=arm ;;
    arm) [ "$os" = android ] || die 'Linux ARM 需要 ARMv7 或更新版本'; arch=arm ;;
    riscv64) arch=riscv64 ;;
    *) die "不支持此架构：$machine" ;;
esac
case "$os-$arch" in
    linux-*|android-arm|android-arm64|darwin-amd64|darwin-arm64|freebsd-amd64|freebsd-arm64|openbsd-amd64|openbsd-arm64) ;;
    *) die "不支持此平台：$os-$arch" ;;
esac
asset=web-clipboard-cli-$os-$arch
main=$bin/web-clipboard-cli

# Never execute an existing command to decide whether we own it. Only manage
# our exact symlink layout, with the installed file named after its digest.
old=''
if exists "$main"; then
    [ -L "$main" ] || conflict "$main"
    target=$(readlink "$main")
    old=${target#.web-clipboard-cli-}
    [ "$old" != "$target" ] && valid_hash "$old" || conflict "$main"
    [ -f "$bin/$target" ] && [ ! -L "$bin/$target" ] && [ "$main" -ef "$bin/$target" ] || conflict "$main"
    [ "$(digest "$main")" = "$old" ] || conflict "$main"
fi
if [ -n "${WEB_CLIPBOARD_UPDATE_FROM:-}" ] && [ "$old" != "$WEB_CLIPBOARD_UPDATE_FROM" ]; then
    die '本机安装已变化或不是标准安装，未覆盖。请重新运行安装命令。'
fi
for name in web-clipboard-cli cbt cbf cbd; do
    if found=$(command -v "$name"); then
        [ "$found" = "$bin/$name" ] || conflict "$found"
    fi
    if [ "$name" != web-clipboard-cli ] && exists "$bin/$name"; then
        [ -n "$old" ] && [ -L "$bin/$name" ] && [ "$(readlink "$bin/$name")" = web-clipboard-cli ] && [ "$bin/$name" -ef "$main" ] || conflict "$bin/$name"
    fi
done

mkdir -p "$bin"
stage=$(mktemp -d "$bin/.web-clipboard-install.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
trap 'exit 1' HUP INT TERM
fetch SHA256SUMS "$stage/sums"
want=$(awk -v name="$asset" 'substr($0,65)=="  " name {print substr($0,1,64)}' "$stage/sums")
valid_hash "$want" || die "缺少唯一有效的 SHA256 校验值：$asset"
if [ "$old" = "$want" ]; then
    client=$main
    [ "$(digest "$client")" = "$want" ] || conflict "$client"
else
    blob=.web-clipboard-cli-$want
    if exists "$bin/$blob"; then conflict "$bin/$blob"; fi
    client=$stage/web-clipboard-cli
    fetch "$asset" "$client"
    [ "$(digest "$client")" = "$want" ] || die 'SHA256 校验失败'
    chmod 700 "$client"
fi
actual=$("$client" -v </dev/null)
[ "$actual" = "$version" ] || die "版本不匹配：需要 $version，得到 $actual"
if [ -z "${WEB_CLIPBOARD_UPDATE_FROM:-}" ]; then
    "$client" --setup "$origin" </dev/null
fi

# The login prompt can take arbitrarily long. Recheck ownership immediately
# before switching all three commands, and never clobber on first install.
activate() {
    if [ -z "$old" ]; then
        ln -s "$blob" "$main"
    else
        [ -L "$main" ] && [ "$(readlink "$main")" = "$target" ] &&
            [ "$(digest "$main")" = "$old" ] && mv -f "$stage/current" "$main"
    fi
}
if [ "$old" != "$want" ]; then
    ln -s "$blob" "$stage/current"
    ln "$client" "$bin/$blob"
    if ! activate; then
        rm -f "$bin/$blob"
        die "无法安全安装：$main"
    fi
    if [ -n "$old" ]; then rm -f "$bin/.web-clipboard-cli-$old"; fi
fi
for name in cbt cbf cbd; do
    if ! exists "$bin/$name"; then ln -s web-clipboard-cli "$bin/$name"; fi
done
printf 'Web Clipboard %s：%s (cbt, cbf, cbd)\n' "$version" "$bin" >&2
case ":$PATH:" in
    *":$bin:"*) ;;
    *) printf '请将 %s 添加到 PATH 后使用。\n' "$bin" >&2 ;;
esac
)
