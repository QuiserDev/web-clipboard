#!/bin/sh
# Run as the application user AFTER stopping all Node writers. No source writes.
set -eu
umask 077
die() { printf '%s\n' "$*" >&2; exit 1; }
[ "$#" = 3 ] || die '用法：backup-node.sh 原数据库绝对路径 原上传目录绝对路径 已存在的备份父目录绝对路径'
for p do case "$p" in /*) ;; *) die '需要绝对路径' ;; esac; done
db=$1
[ -f "$db" ] && [ ! -L "$db" ] && [ -s "$db" ] || die '数据库不存在、为空或不是普通文件'
[ ! -L "$2" ] || die '请提供上传目录真实路径'
uploads=$(cd -P "$2" && pwd -P)
parent=$(cd -P "$3" && pwd -P)
[ "$uploads" != / ] || die '上传目录不能是根目录'
case "$parent/" in "$uploads/"*) die '备份不能写入上传目录' ;; esac
for entry in "$uploads"/* "$uploads"/.[!.]* "$uploads"/..?*; do
    [ ! -L "$entry" ] || die '请先核实上传目录中的符号链接'
    [ ! -e "$entry" ] || [ -f "$entry" ] || die '上传目录含子目录或特殊文件，需单独核对'
done
check_stopped() {
    for side in "$db-wal" "$db-journal"; do
        [ ! -s "$side" ] && [ ! -L "$side" ] || die '检测到 SQLite 日志，请在停机、完成检查点或恢复后再备份。不要手动删除日志。'
    done
}
check_stopped
backup=$(mktemp -d "$parent/node-backup.XXXXXXXX")
printf '正在备份至 %s，只有含 VERIFIED 的副本才通过了校验。\n' "$backup" >&2
cp "$db" "$backup/legacy.db"
cp -RP "$uploads" "$backup/uploads"
cmp "$db" "$backup/legacy.db"
diff -qr "$uploads" "$backup/uploads" >/dev/null || die '上传目录校验失败'
check_stopped
printf 'Verified by byte comparison. Keep private.\n' > "$backup/VERIFIED"
printf '%s\n' "$backup"
