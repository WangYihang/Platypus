#!/bin/sh
DELETE=no # yes to delete, no to show only / yes 才会删除，no 只显示
set -eu

if ! command -v find >/dev/null 2>&1; then
	echo "The program find is not on this host." >&2
	exit 1
fi

if command -v apt-get >/dev/null 2>&1; then
	set -- /var/cache/apt/archives
	clean() { apt-get clean; }
elif command -v dnf >/dev/null 2>&1; then
	set -- /var/cache/dnf /var/cache/libdnf5
	clean() { dnf -q clean packages; }
elif command -v zypper >/dev/null 2>&1; then
	set -- /var/cache/zypp/packages
	clean() { zypper --quiet clean; }
elif command -v pacman >/dev/null 2>&1; then
	set -- /var/cache/pacman/pkg
	clean() { find /var/cache/pacman/pkg -maxdepth 1 -type f -name '*.pkg.tar*' -exec rm -f -- {} +; }
else
	echo "This host has none of apt, dnf, zypper and pacman." >&2
	exit 1
fi

# Only what was downloaded to install packages. No package is removed.
downloads() {
	for dir; do
		[ ! -d "$dir" ] || find "$dir" -type f \( -name '*.deb' -o -name '*.rpm' -o -name '*.pkg.tar*' \) -exec du -k {} +
	done
}

downloads "$@" | sort -rn | awk '
	{ n++; sum += $1 }
	n <= 50 { size = $1; sub(/^[0-9]+[ \t]+/, ""); printf "%8d KB  %s\n", size, $0 }
	n == 51 { print "          ..." }
	END { printf "%d downloaded packages, %d KB in all\n", n, sum }'

if [ "$DELETE" != yes ]; then
	echo "Nothing was deleted. With DELETE=yes these files go. No package is removed."
	exit 0
fi
clean
echo "Deleted."
