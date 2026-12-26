#!/bin/sh
MIN_MB=100 # smallest size in MB / 最小文件大小（MB）
SHOW=20    # how many to list / 列出的数量
DIR=       # where to look, empty for all disks / 查找的目录，留空为所有磁盘
set -eu

if ! command -v find >/dev/null 2>&1; then
	echo "The program find is not on this host." >&2
	exit 1
fi

places() {
	if [ -n "$DIR" ]; then
		echo "$DIR"
		return
	fi
	echo /
	awk '$2 != "/" && $3 ~ /^(ext[234]|xfs|btrfs|zfs|f2fs)$/ { print $2 }' /proc/mounts
}

if [ -n "$DIR" ] && [ ! -d "$DIR" ]; then
	echo "There is no directory $DIR" >&2
	exit 1
fi

# The size is what a file takes on the disk. Files that vanish or that this user may not read are left out.
found=$(places | while IFS= read -r place; do
	find "$place" -xdev -type f -size +"$((MIN_MB * 1024 - 1))"k -exec du -k {} + 2>/dev/null || true
done | sort -rnu | awk -v min="$MIN_MB" '$1 >= min * 1024')

if [ -z "$found" ]; then
	echo "No file takes $MIN_MB MB or more."
	exit 0
fi
echo "$found" | awk -v show="$SHOW" '
	{ n++; sum += $1 }
	n <= show { size = $1; sub(/^[0-9]+[ \t]+/, ""); printf "%8d MB  %s\n", size / 1024, $0 }
	END { printf "%d files, %d MB in all\n", n, sum / 1024 }'
