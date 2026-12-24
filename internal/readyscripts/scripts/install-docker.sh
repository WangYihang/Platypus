#!/bin/sh
# Where the packages come from: Docker itself, or a mirror of it that you trust, if Docker is slow or blocked here.
# 软件包的下载地址：默认是 Docker 官方；访问很慢或被屏蔽时，换成你信任的镜像站。
MIRROR=https://download.docker.com/linux
set -eu

if command -v docker >/dev/null 2>&1; then
	echo "Already there: $(docker --version)"
	exit 0
fi
if [ "$(id -u)" != 0 ]; then
	echo "Only root can install packages." >&2
	exit 1
fi

# shellcheck disable=SC1091
. /etc/os-release
packages='docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin'
docker=https://download.docker.com/linux
MIRROR=${MIRROR%/}
# Debian, Ubuntu, Fedora and Red Hat get the packages of Docker, the others those of the system.
# shellcheck disable=SC2086 # several names
case $ID in
debian | ubuntu)
	export DEBIAN_FRONTEND=noninteractive
	apt-get -qq update
	apt-get -qq -o DPkg::Lock::Timeout=300 install --no-install-recommends --no-remove ca-certificates curl
	install -m 0755 -d /etc/apt/keyrings
	curl -fsSL "$MIRROR/$ID/gpg" -o /etc/apt/keyrings/docker.asc
	chmod a+r /etc/apt/keyrings/docker.asc
	echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] $MIRROR/$ID $VERSION_CODENAME stable" \
		>/etc/apt/sources.list.d/docker.list
	apt-get -qq update
	apt-get -qq -o DPkg::Lock::Timeout=300 install --no-remove $packages
	;;
fedora | rhel | centos | rocky | almalinux)
	system=centos
	[ "$ID" = fedora ] && system=fedora
	[ "$ID" = rhel ] && system=rhel
	curl -fsSL "$MIRROR/$system/docker-ce.repo" -o /etc/yum.repos.d/docker-ce.repo
	# The file names the address of Docker, also on a mirror.
	sed -i "s|$docker|$MIRROR|g" /etc/yum.repos.d/docker-ce.repo
	dnf -q -y install $packages
	;;
alpine) apk add --no-cache docker docker-cli-buildx docker-cli-compose ;;
opensuse*) zypper --quiet --non-interactive install docker docker-buildx docker-compose ;;
arch)
	pacman -S --needed --noconfirm docker docker-buildx docker-compose || {
		echo "The package lists of this host may be missing or old. Update it first with pacman -Syu, then run this again." >&2
		exit 1
	}
	;;
*)
	echo "This script does not know the system $ID." >&2
	exit 1
	;;
esac

if [ -d /run/systemd/system ]; then
	systemctl enable --now docker
elif command -v rc-update >/dev/null 2>&1; then
	rc-update add docker default
	rc-service docker start
else
	echo "Docker is installed but not started: this host has neither systemd nor OpenRC."
fi
docker --version
