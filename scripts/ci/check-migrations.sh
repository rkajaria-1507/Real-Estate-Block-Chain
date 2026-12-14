#!/usr/bin/env bash
# Enforces the forward-only migration policy (see db/migrations.go):
#   1. A migration that exists on the base commit is never modified, renamed or
#      deleted. A fix is a new file. Production has already applied the old one,
#      so editing it silently forks the schema between environments.
#   2. Every file is named NNNNN_snake_case.sql and no version number repeats.
#   3. New migrations sort after every migration on the base commit. goose
#      refuses (or, with allow-missing, silently skips) an out-of-order version
#      that a database newer than it has never seen.
#   4. Every file carries a "-- +goose Up" annotation.
#
# Usage: check-migrations.sh <base-commit-sha>
# With no usable base (first push, new branch, all-zero sha) only checks 2 and 4
# run, against the working tree.
set -euo pipefail

dir="db/migrations"
base="${1:-}"
fail=0
err() { echo "::error file=$1::$2"; fail=1; }

shopt -s nullglob
files=("$dir"/*.sql)
if [ ${#files[@]} -eq 0 ]; then
  echo "no migrations in $dir; nothing to check"
  exit 0
fi

# 2 + 4: naming, uniqueness, annotation.
declare -A seen=()
for f in "${files[@]}"; do
  name="$(basename "$f")"
  if [[ ! "$name" =~ ^([0-9]{5,})_[a-z0-9_]+\.sql$ ]]; then
    err "$f" "migration must be named NNNNN_snake_case.sql"
    continue
  fi
  v=$((10#${BASH_REMATCH[1]}))
  if [ -n "${seen[$v]:-}" ]; then
    err "$f" "version $v is also used by ${seen[$v]}"
  fi
  seen[$v]="$name"
  grep -q -- '-- +goose Up' "$f" || err "$f" "missing '-- +goose Up' annotation"
done

if [ -z "$base" ] || [[ "$base" =~ ^0+$ ]] || ! git cat-file -e "${base}^{commit}" 2>/dev/null; then
  echo "no base commit to compare against; skipped immutability and ordering checks"
  exit "$fail"
fi

# 1: nothing that existed on base may change. --no-renames reports a rename as
# delete + add, so it is caught as a deletion.
while IFS=$'\t' read -r status path; do
  case "$status" in
    A) ;;
    *) err "$path" "merged migrations are immutable (status $status). Revert this change and add a new migration instead." ;;
  esac
done < <(git diff --no-renames --name-status "$base" HEAD -- "$dir")

# 3: new versions must be greater than the highest version on base.
max_base=0
while read -r name; do
  [[ "$name" =~ ^([0-9]+)_ ]] || continue
  v=$((10#${BASH_REMATCH[1]}))
  (( v > max_base )) && max_base=$v
done < <(git ls-tree --name-only "$base" -- "$dir/" | xargs -r -n1 basename)

while read -r path; do
  name="$(basename "$path")"
  [[ "$name" =~ ^([0-9]+)_ ]] || continue
  v=$((10#${BASH_REMATCH[1]}))
  if (( v <= max_base )); then
    err "$path" "version $v is not after the newest merged migration ($max_base). Renumber it; main has moved on."
  fi
done < <(git diff --no-renames --name-only --diff-filter=A "$base" HEAD -- "$dir")

if [ "$fail" -eq 0 ]; then
  echo "migrations OK (newest on base: $max_base)"
fi
exit "$fail"
