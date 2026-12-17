#!/usr/bin/env bash
# Reject destructive statements in new migrations.
#
# This is the first piece of #438 (zero-downtime rolling upgrades): during a
# rolling upgrade two server versions share one database, so a migration may
# only ADD columns (nullable or with a default), tables and indexes. Dropping,
# renaming or rebuilding a table must wait for a later release, after the old
# version is gone — and only then, marked as a contract step.
#
# A migration is flagged when it contains DROP TABLE, DROP COLUMN, an
# ALTER TABLE ... RENAME, or a RENAME COLUMN, outside SQL comments. Mark an
# intentional contract-phase migration with a line containing the exact
# comment `-- platypus:contract` and it is allowed through.
#
# Migrations that already existed when this rule landed are grandfathered via
# the .lint-grandfathered manifest next to this script. See docs/database.md.
set -euo pipefail

dir="$(cd "$(dirname "$0")" && pwd)"
manifest="$dir/.lint-grandfathered"
fail=0

for f in "$dir"/*.sql; do
	base="$(basename "$f")"
	# Grandfathered (pre-existing) migrations are exempt.
	if [ -f "$manifest" ] && grep -qxF "$base" "$manifest"; then
		continue
	fi
	# An explicit contract step is allowed (expand/contract phase 2).
	if grep -qF -- '-- platypus:contract' "$f"; then
		continue
	fi
	# Strip line comments so a keyword inside a comment does not trip the
	# check, then look for destructive DDL.
	stripped="$(sed 's/--.*//' "$f")"
	if printf '%s' "$stripped" | grep -qiE 'drop[[:space:]]+table|drop[[:space:]]+column|rename[[:space:]]+to|rename[[:space:]]+column'; then
		echo "migration $base contains a destructive statement (DROP TABLE/COLUMN or RENAME)." >&2
		echo "  Rolling upgrades forbid this (#438): make the migration additive, or, only" >&2
		echo "  when the old version is gone, mark it a contract step with a line:" >&2
		echo "    -- platypus:contract <why this drop/rename is now safe>" >&2
		fail=1
	fi
done

if [ "$fail" -ne 0 ]; then
	exit 1
fi
echo "migration lint: no destructive statements in new migrations"
