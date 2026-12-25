#!/bin/sh
set -eu

if [ "$(id -u)" != 0 ]; then
	echo "Only root can set this up." >&2
	exit 1
fi

if command -v apt-get >/dev/null 2>&1; then
	export DEBIAN_FRONTEND=noninteractive
	apt-get -qq update
	apt-get -qq -o DPkg::Lock::Timeout=300 install --no-install-recommends --no-remove unattended-upgrades
	cat >/etc/apt/apt.conf.d/20auto-upgrades <<'EOF'
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
EOF
	timer=apt-daily-upgrade.timer
elif command -v dnf5 >/dev/null 2>&1; then
	dnf5 -q -y install dnf5-plugin-automatic
	config=/etc/dnf/automatic.conf
	timer=dnf5-automatic.timer
elif command -v dnf >/dev/null 2>&1; then
	dnf -q -y install dnf-automatic
	config=/etc/dnf/automatic.conf
	timer=dnf-automatic.timer
else
	echo "This host has neither apt nor dnf." >&2
	exit 1
fi

if [ -n "${config:-}" ]; then
	if [ -s "$config" ]; then
		[ -e "$config.before-platypus" ] || cp -p "$config" "$config.before-platypus"
		sed -i 's/^upgrade_type *=.*/upgrade_type = security/; s/^apply_updates *=.*/apply_updates = yes/' "$config"
	else
		printf '[commands]\nupgrade_type = security\napply_updates = yes\n' >"$config"
	fi
	if ! grep -q '^upgrade_type = security$' "$config" || ! grep -q '^apply_updates = yes$' "$config"; then
		echo "$config could not be changed: set upgrade_type and apply_updates in it." >&2
		exit 1
	fi
fi

if [ -d /run/systemd/system ]; then
	systemctl enable --now "$timer"
	echo "Security updates now install themselves every day. The host does not restart by itself."
else
	echo "Set up, but nothing starts it: this host has no systemd."
fi
