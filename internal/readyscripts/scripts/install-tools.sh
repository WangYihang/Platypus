#!/bin/sh
TOOLS='curl git vim tmux rsync unzip lsof jq' # what to install / 要安装的工具
set -eu

missing=''
for tool in $TOOLS; do
	command -v "$tool" >/dev/null 2>&1 || missing="$missing $tool"
done
if [ -z "$missing" ]; then
	echo "All there already: $TOOLS"
	exit 0
fi
if [ "$(id -u)" != 0 ]; then
	echo "Only root can install packages." >&2
	exit 1
fi

echo "Installing:$missing"
# shellcheck disable=SC2086 # several names
if command -v apt-get >/dev/null 2>&1; then
	export DEBIAN_FRONTEND=noninteractive
	apt-get -qq update
	apt-get -qq -o DPkg::Lock::Timeout=300 install --no-install-recommends --no-remove $missing
elif command -v dnf >/dev/null 2>&1; then
	dnf -q -y install $missing
elif command -v apk >/dev/null 2>&1; then
	apk add --no-cache $missing
elif command -v zypper >/dev/null 2>&1; then
	zypper --quiet --non-interactive install --no-recommends $missing
elif command -v pacman >/dev/null 2>&1; then
	pacman -S --needed --noconfirm $missing || {
		echo "The package lists of this host may be missing or old. Update it first with pacman -Syu, then run this again." >&2
		exit 1
	}
else
	echo "This host has none of apt, dnf, apk, zypper and pacman." >&2
	exit 1
fi

for tool in $missing; do
	command -v "$tool" >/dev/null 2>&1 || echo "Installed, but there is no command of the name $tool."
done
echo "Done."
