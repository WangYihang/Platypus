#!/bin/sh
# Installs recording shims at the absolute tool paths the look-only command
# table names, then execs the agent. A shim appends its own path + argv (NUL
# delimited, one record per line) to /lo/shim.argv and its cwd to /lo/shim.cwd,
# then execs the real tool if one was shadowed (<path>.real), else prints a
# canned read-only answer so the reader returns data. Non-privileged: this
# only rewrites files inside the throwaway container.
set -e
mkdir -p /lo
# Idempotent: on an agent restart this entrypoint runs again; install the shims
# only once, so a restart neither double-shims (mv a shim onto <path>.real) nor
# wipes the recorded argv.
if [ -f /lo/.shims-done ]; then
  exec "$@"
fi
: > /lo/shim.argv
: > /lo/shim.cwd

# Tool paths that matter for the Linux readers. For each, if a real binary is
# there, move it aside; then drop the shim in its place.
PATHS="/usr/bin/df /bin/df /usr/bin/ps /bin/ps /usr/sbin/nft /sbin/nft \
/usr/sbin/iptables-save /sbin/iptables-save /usr/sbin/ip6tables-save /sbin/ip6tables-save \
/usr/bin/journalctl /bin/journalctl /usr/bin/systemctl /bin/systemctl \
/usr/bin/dpkg-query /usr/bin/dpkg /usr/bin/apt /usr/bin/apt-cache /usr/bin/apt-config \
/usr/bin/rpm /usr/bin/dnf /usr/bin/yum /usr/sbin/smartctl /usr/bin/smartctl \
/usr/sbin/netstat /usr/bin/crictl /usr/local/bin/crictl /usr/bin/docker /usr/local/bin/docker \
/usr/bin/podman /usr/local/bin/podman /usr/bin/psql /usr/local/bin/psql \
/usr/bin/mysql /usr/bin/mariadb /usr/bin/redis-cli /usr/local/bin/redis-cli /usr/bin/valkey-cli \
/usr/sbin/nginx /usr/local/nginx/sbin/nginx /usr/bin/caddy /usr/local/bin/caddy \
/usr/sbin/ufw /usr/bin/firewall-cmd"

for p in $PATHS; do
  dir=$(dirname "$p")
  mkdir -p "$dir"
  if [ -e "$p" ] && [ ! -e "$p.real" ]; then
    mv "$p" "$p.real"
  fi
  cat > "$p" <<'SHIM'
#!/bin/sh
{
  printf '%s' "$0" >> /lo/shim.argv
  for a in "$@"; do printf '\037%s' "$a" >> /lo/shim.argv; done
  printf '\n' >> /lo/shim.argv
  printf '%s\037%s\n' "$0" "$(pwd)" >> /lo/shim.cwd
} 2>/dev/null
real="$0.real"
if [ -x "$real" ]; then exec "$real" "$@"; fi
case "${0##*/}" in
  smartctl) echo '{"json_format_version":[1,0],"smartctl":{"exit_status":0},"device":{"name":"/dev/sda"}}' ;;
  crictl)   echo '{"containers":[]}' ;;
  docker|podman) echo '' ;;
  psql|mysql|mariadb) echo '' ;;
  redis-cli|valkey-cli) echo '# Server' ;;
  nginx)   echo 'nginx version: nginx/1.24.0' 1>&2 ;;
  caddy)   echo 'v2.7.6' ;;
  rpm)     echo '' ;;
  dnf|yum|zypper|pacman|apk) echo '' ;;
  ufw)     echo 'Status: inactive' ;;
  firewall-cmd) echo '' ;;
  netstat) echo '' ;;
  *) : ;;
esac
exit 0
SHIM
  chmod 0755 "$p"
done

touch /lo/.shims-done
exec "$@"
