#!/bin/sh
DELETE=no # yes to delete, no to show only / yes 才会删除，no 只显示
DAYS=30   # older than this many days / 早于多少天
set -eu

if ! command -v find >/dev/null 2>&1; then
	echo "The program find is not on this host." >&2
	exit 1
fi

# Logs that were rotated: the present ones are never touched.
old_logs() {
	find /var/log -xdev \( -path /var/log/journal -o -path /var/log/installer \) -prune -o \
		-type f -mtime +"$DAYS" \( -name '*.gz' -o -name '*.xz' -o -name '*.bz2' -o -name '*.zst' -o -name '*.old' \
		-o -name '*.[0-9]' -o -name '*.[0-9][0-9]' -o -name '*-[12][0-9][0-9][0-9][01][0-9][0-3][0-9]' \) "$@"
}

old_logs -exec du -k {} + | sort -rn | awk '
	{ n++; sum += $1 }
	n <= 50 { size = $1; sub(/^[0-9]+[ \t]+/, ""); printf "%8d KB  %s\n", size, $0 }
	n == 51 { print "          ..." }
	END { printf "%d rotated logs, %d KB in all\n", n, sum }'

journal=no
if command -v journalctl >/dev/null 2>&1 && [ -d /var/log/journal ]; then
	journal=yes
	journalctl --disk-usage
fi

if [ "$DELETE" != yes ]; then
	echo "Nothing was deleted. With DELETE=yes these logs go, and what the journal has from more than $DAYS days ago."
	exit 0
fi
old_logs -exec rm -f -- {} +
[ "$journal" = no ] || journalctl --vacuum-time="${DAYS}d" 2>&1 | tail -n 1
echo "Deleted."
