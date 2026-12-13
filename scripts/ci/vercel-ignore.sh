#!/usr/bin/env bash
# Vercel "Ignored Build Step" (set as ignoreCommand in each vercel.json).
# Exit 0 = skip this build, exit 1 = build it.
#
# Guarantees production is only ever built from main, whatever the Vercel
# dashboard's production-branch setting says. That turns the GitHub ruleset on
# main into the real production gate. Previews build for every other branch.
set -u
ref="${VERCEL_GIT_COMMIT_REF:-}"
env="${VERCEL_ENV:-}"

if [ "$env" = "production" ] && [ -n "$ref" ] && [ "$ref" != "main" ]; then
  echo "Skipping: production builds come only from main (this is '$ref')."
  exit 0
fi
echo "Building $env deployment for '${ref:-unknown}'."
exit 1
