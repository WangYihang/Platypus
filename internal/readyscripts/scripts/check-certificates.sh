#!/bin/sh
DAYS=21      # fail when one ends within this many days / 在此天数内到期即视为失败
ADDRESSES='' # for example 'example.com:443 mail.example.com:993' / 要检查的地址，用空格分开
DIRS='/etc/letsencrypt/live /etc/nginx /etc/apache2 /etc/httpd /etc/haproxy' # with certificate files / 证书文件所在目录
set -eu

for program in find openssl; do
	command -v "$program" >/dev/null 2>&1 || { echo "The program $program is not on this host." >&2 && exit 1; }
done

# Reads a certificate and says until when it is good.
check() {
	if ! cert=$(openssl x509 2>/dev/null) || [ -z "$cert" ]; then
		echo "FAILED  $1: no answer, or no certificate"
		return 1
	fi
	end=$(echo "$cert" | openssl x509 -noout -enddate)
	if ! echo "$cert" | openssl x509 -noout -checkend 0 >/dev/null; then
		echo "ENDED   $1: ${end#*=}"
	elif ! echo "$cert" | openssl x509 -noout -checkend $((DAYS * 86400)) >/dev/null; then
		echo "SOON    $1: ${end#*=}"
	else
		echo "ok      $1: ${end#*=}"
		return 0
	fi
	return 1
}

seen=0 bad=0
for address in $ADDRESSES; do
	seen=$((seen + 1))
	timeout 15 openssl s_client -connect "$address" -servername "${address%:*}" </dev/null 2>/dev/null | check "$address" || bad=$((bad + 1))
done
# chain.pem is of who signed, not of this host.
# shellcheck disable=SC2086 # several directories
files=$(find -L $DIRS -type f \( -name '*.pem' -o -name '*.crt' -o -name '*.cer' \) ! -name chain.pem \
	-exec grep -l 'BEGIN CERTIFICATE' {} + 2>/dev/null | sort || true)
# shellcheck disable=SC2094 # its name is only printed
while IFS= read -r file; do
	[ -n "$file" ] || continue
	seen=$((seen + 1))
	check "$file" <"$file" || bad=$((bad + 1))
done <<EOF
$files
EOF

echo "$seen certificates, $bad of them need attention"
[ "$bad" = 0 ]
