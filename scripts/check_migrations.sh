#!/usr/bin/env bash
# Fails when HEAD edits, renames or deletes a migration that the base ref
# already has, or adds one whose name does not sort after every migration of
# the base. A deployment that applied the base's files checks their SHA-256 at
# startup and aborts on a change, and the runner applies files in name order.
#
# Usage: scripts/check_migrations.sh [base-ref]   (default origin/main)
set -euo pipefail

base="$(git merge-base "${1:-origin/main}" HEAD)"
status=0

while IFS=$'\t' read -r change path; do
	if [ "$change" != "A" ]; then
		echo "check_migrations: $path is changed ($change) since the base; applied migrations are immutable, add a new file instead" >&2
		status=1
	fi
done < <(git diff --name-status --no-renames "$base" HEAD -- 'migrations/*.sql')

last="$(git ls-tree --name-only "$base" migrations/ | grep '\.sql$' | sort | tail -n 1)"
while read -r path; do
	if [ -n "$path" ] && [[ ! "$path" > "$last" ]]; then
		echo "check_migrations: $path must sort after the base's last migration $last" >&2
		status=1
	fi
done < <(git diff --name-only --diff-filter=A "$base" HEAD -- 'migrations/*.sql')

exit "$status"
