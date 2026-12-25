#!/bin/sh
SIZE_MB=2048   # size in MB / 大小（MB）
FILE=/swapfile # where it is / 文件位置
set -eu

fail() {
	echo "$1" >&2
	exit 1
}

if [ "$(wc -l </proc/swaps)" -gt 1 ]; then
	echo "This host has swap already:"
	cat /proc/swaps
	exit 0
fi
[ "$(id -u)" = 0 ] || fail "Only root can add swap."
[ ! -e "$FILE" ] || fail "$FILE is there already. Nothing was changed."
dir=$(dirname "$FILE")
free=$(df -Pm "$dir" | awk 'NR == 2 { print $4 }')
[ "$free" -ge $((SIZE_MB + 1024)) ] || fail "Only $free MB are free in $dir: $SIZE_MB MB and 1024 MB to spare are needed."

undo() {
	swapoff "$FILE" 2>/dev/null || true
	rm -f "$FILE"
	echo "It failed, and $FILE was removed again." >&2
}
trap undo EXIT
umask 077
: >"$FILE"
# Btrfs takes a swap file only without copy-on-write.
[ "$(stat -f -c %T "$dir")" != btrfs ] || chattr +C "$FILE"
dd if=/dev/zero of="$FILE" bs=1M count="$SIZE_MB" 2>/dev/null
mkswap "$FILE" >/dev/null
swapon "$FILE"
# The next start of the host needs this line.
[ -z "$(tail -c 1 /etc/fstab 2>/dev/null)" ] || echo >>/etc/fstab
echo "$FILE none swap sw 0 0" >>/etc/fstab
trap - EXIT
echo "Added $SIZE_MB MB of swap:"
cat /proc/swaps
