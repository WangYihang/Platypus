#!/bin/sh
# Starts PostgreSQL with settings for the memory of its container (see
# docs/database.md#settings-of-postgresql) and the password in the server's
# URL. Arguments are added last, so they win.
set -eu

url=$(cat /run/secrets/platypus_database_url)
POSTGRES_PASSWORD=${url#*://*:}
POSTGRES_PASSWORD=${POSTGRES_PASSWORD%%@*}
export POSTGRES_PASSWORD

limit=$(cat /sys/fs/cgroup/memory.max 2>/dev/null || cat /sys/fs/cgroup/memory/memory.limit_in_bytes)
machine=$(($(sed -n 's/^MemTotal: *\([0-9]*\).*/\1/p' /proc/meminfo) / 1024))
case $limit in
*[!0-9]* | ???????????????*) mb=$machine ;; # no limit
*) mb=$((limit / 1048576)) ;;
esac

exec docker-entrypoint.sh postgres \
	-c "shared_buffers=$((mb / 4))MB" \
	-c "effective_cache_size=$((mb * 3 / 4))MB" \
	-c "maintenance_work_mem=$((mb / 16))MB" \
	-c max_wal_size=4GB \
	-c random_page_cost=1.1 \
	"$@"
