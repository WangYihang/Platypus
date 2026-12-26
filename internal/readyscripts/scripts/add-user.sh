#!/bin/sh
USER_NAME=''  # the name to log in with / 登录名
PUBLIC_KEY='' # one line of a .pub file / .pub 文件中的一行
SUDO=no       # yes: may do all as root, without a password / yes：无需密码即可以 root 身份执行所有命令
set -eu

fail() {
	echo "$1" >&2
	exit 1
}

[ -n "$USER_NAME" ] && [ -n "$PUBLIC_KEY" ] || fail "Edit the script first: USER_NAME and PUBLIC_KEY are empty."
case $USER_NAME in *[!a-z0-9_-]* | [!a-z_]*) fail "USER_NAME may have small letters, digits, _ and -, and begins with a letter." ;; esac
case $PUBLIC_KEY in
*PRIVATE*) fail "PUBLIC_KEY is a private key. Take the .pub file, and replace this key." ;;
ssh-*\ * | ecdsa-*\ * | sk-*\ *) ;;
*) fail "PUBLIC_KEY is not a public key for SSH." ;;
esac
[ "$(id -u)" = 0 ] || fail "Only root can add users."
[ "$SUDO" != yes ] || command -v visudo >/dev/null 2>&1 || fail "SUDO=yes needs sudo, which is not on this host."

shell=/bin/sh
[ ! -x /bin/bash ] || shell=/bin/bash
# The password * fits nothing, but does not lock the account as ! does, which would keep SSH out too.
if id "$USER_NAME" >/dev/null 2>&1; then
	echo "The user $USER_NAME is there already."
elif command -v useradd >/dev/null 2>&1; then
	useradd -m -s "$shell" -p '*' "$USER_NAME"
	echo "Added the user $USER_NAME."
else
	adduser -D -s "$shell" "$USER_NAME"
	echo "$USER_NAME:*" | chpasswd -e 2>/dev/null
	echo "Added the user $USER_NAME."
fi

# As that user: root must not follow links in a home directory.
# shellcheck disable=SC2016 # for the other shell
su -s /bin/sh "$USER_NAME" -c '
	set -eu
	umask 077
	cd
	mkdir -p .ssh
	touch .ssh/authorized_keys
	if grep -qxF -- "$0" .ssh/authorized_keys; then
		echo "The key is there already."
	else
		[ -z "$(tail -c 1 .ssh/authorized_keys)" ] || echo >>.ssh/authorized_keys
		echo "$0" >>.ssh/authorized_keys
		echo "Added the key."
	fi' "$PUBLIC_KEY"
if command -v restorecon >/dev/null 2>&1; then
	restorecon -R "$(getent passwd "$USER_NAME" | cut -d: -f6)/.ssh"
fi

if [ "$SUDO" = yes ]; then
	file=/etc/sudoers.d/90-$USER_NAME
	new=$(mktemp)
	echo "$USER_NAME ALL=(ALL) NOPASSWD: ALL" >"$new"
	visudo -cqf "$new"
	install -m 0440 "$new" "$file"
	rm -f "$new"
	echo "$USER_NAME may use sudo."
fi
