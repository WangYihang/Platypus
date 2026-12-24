#!/usr/bin/env bash
# Lint the schema migrations: keep them additive (#438) and portable between
# SQLite and PostgreSQL (#423). Run by `task lint`; see docs/design/postgres.md.
#
# Usage: lint.sh [DIR]   (default: the directory holding this script)
#
# 1. Naming and numbering. Every file is NNNNNN_name.sql (the shared body,
#    used on SQLite and, absent an override, on PostgreSQL) or
#    NNNNNN_name.postgres.sql (a PostgreSQL override). Shared versions run
#    from the lowest one without gaps or duplicates, and an override needs
#    the shared file of its version. A number that another file has on
#    origin/main, as last fetched, is taken: after the merge a database that
#    has the one would never get the other.
#
# 2. Additive only. During a rolling upgrade two server versions share one
#    database, so a migration may only ADD columns (nullable or with a
#    default), tables and indexes. DROP TABLE, DROP COLUMN, ALTER TABLE ...
#    RENAME and RENAME COLUMN (and so the table-rebuild idiom) are rejected
#    unless the file has a line with the exact comment `-- platypus:contract`
#    (the contract phase, once the old version is gone).
#
# 3. Portable. A shared file after the PostgreSQL baseline (version >
#    LINT_PG_BASELINE, default 44) must not use SQLite-only SQL unless a
#    .postgres.sql override of the same version exists.
#
# Files listed in .lint-grandfathered (the history before these rules) skip
# checks 2 and 3. SQL line comments are ignored by checks 2 and 3.
#
# With pipefail, never pipe into a reader that stops early (head, grep -q):
# the writer dies of SIGPIPE and a match reads as a miss.
set -euo pipefail

dir="${1:-$(cd "$(dirname "$0")" && pwd)}"
baseline="${LINT_PG_BASELINE:-44}"
manifest="$dir/.lint-grandfathered"
fail=0

err() {
	echo "migration lint: $*" >&2
	fail=1
}

grandfathered() {
	[ -f "$manifest" ] && grep -qxF "$1" "$manifest"
}

# SQLite-only constructs (extended regex, matched case-insensitively),
# including the DATETIME and BLOB column types (TIMESTAMPTZ / BYTEA on
# PostgreSQL).
sqlite_only='insert[[:space:]]+or[[:space:]]|replace[[:space:]]+into|autoincrement|datetime[[:space:]]*\(|strftime[[:space:]]*\(|julianday[[:space:]]*\(|unixepoch[[:space:]]*\(|pragma[[:space:]]|without[[:space:]]+rowid|fts5|using[[:space:]]+fts|[[:space:]]glob[[:space:]]|`|(^|[^[:alnum:]_])(datetime|blob)([^[:alnum:]_(]|$)'
destructive='drop[[:space:]]+table|drop[[:space:]]+column|rename[[:space:]]+to|rename[[:space:]]+column'

declare -A shared=() override=()
shopt -s nullglob
for f in "$dir"/*.sql; do
	base="$(basename "$f")"
	if ! [[ "$base" =~ ^([0-9]{6})_[A-Za-z0-9_.]+\.sql$ ]]; then
		err "$base: want NNNNNN_name.sql or NNNNNN_name.postgres.sql"
		continue
	fi
	v=$((10#${BASH_REMATCH[1]}))
	if [[ "$base" == *.postgres.sql ]]; then
		[ -n "${override[$v]:-}" ] && err "$base: second PostgreSQL override for version $v (${override[$v]})"
		override[$v]="$base"
	else
		[ -n "${shared[$v]:-}" ] && err "$base: duplicate version $v (also ${shared[$v]})"
		shared[$v]="$base"
	fi
done

# Numbering: contiguous shared versions; overrides need a shared file.
if [ "${#shared[@]}" -gt 0 ]; then
	versions="$(printf '%s\n' "${!shared[@]}" | sort -n)"
	expect="${versions%%$'\n'*}"
	for v in $versions; do
		[ "$v" -ne "$expect" ] && err "version $(printf '%06d' "$expect") is missing (next is ${shared[$v]})"
		expect=$((v + 1))
	done
fi
for v in "${!override[@]}"; do
	[ -z "${shared[$v]:-}" ] && err "${override[$v]}: no shared $(printf '%06d' "$v")_*.sql for this PostgreSQL override"
done

# Nothing to compare with outside of git, or without that branch.
upstream="$(git -C "$dir" ls-tree --name-only origin/main 2>/dev/null || true)"
for base in $upstream; do
	[[ "$base" =~ ^([0-9]{6})_.*\.sql$ && "$base" != *.postgres.sql && ! -e "$dir/$base" ]] || continue
	mine="${shared[$((10#${BASH_REMATCH[1]}))]:-}"
	[ -n "$mine" ] && err "$mine: ${BASH_REMATCH[1]} is taken by $base on origin/main; use the next free number"
done

for f in "$dir"/*.sql; do
	base="$(basename "$f")"
	[[ "$base" =~ ^([0-9]{6})_ ]] || continue
	grandfathered "$base" && continue
	v=$((10#${BASH_REMATCH[1]}))
	stripped="$(sed 's/--.*//' "$f")"
	if ! grep -qF -- '-- platypus:contract' "$f" &&
		grep -qiE "$destructive" <<<"$stripped"; then
		err "$base contains a destructive statement (DROP TABLE/COLUMN or RENAME)."
		echo "  Rolling upgrades forbid this (#438): make the migration additive, or, only" >&2
		echo "  when the old version is gone, mark it a contract step with a line:" >&2
		echo "    -- platypus:contract [requires=NNNNNN] <why this drop/rename is now safe>" >&2
		echo "  (requires= names the oldest server version that may run on the result; see docs/upgrading.md)" >&2
	fi
	if [[ "$base" != *.postgres.sql ]] && [ "$v" -gt "$baseline" ] && [ -z "${override[$v]:-}" ]; then
		hit="$(grep -oiE -m1 "$sqlite_only" <<<"$stripped" || true)"
		hit="${hit%%$'\n'*}"
		if [ -n "$hit" ]; then
			err "$base uses SQLite-only SQL ('$hit'). Write portable SQL, or add"
			echo "  a $(printf '%06d' "$v")_<name>.postgres.sql override with the PostgreSQL body (#423)." >&2
		fi
	fi
done

if [ "$fail" -ne 0 ]; then
	exit 1
fi
echo "migration lint: ok (numbering, additive, portable)"
