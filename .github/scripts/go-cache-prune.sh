#!/usr/bin/env bash
# Drops entries no build has used lately from the home runners' Go build
# caches: the one they share (ops/ci-runner/README.md), and each runner's own
# from before that. Go itself only drops what five days left unused, and each
# runner's own on linux-rig had reached 28-35G (2026-12-27).
#
#   GO_CACHE_HOURS  an entry unused this long goes (default 24; 0 turns this off)
#
# It is safe while another runner builds: Go sets an entry's time again when a
# build uses it, at most once an hour, so an entry in use is never this old.
# A build that misses an entry makes it again.
set -euo pipefail

hours="${GO_CACHE_HOURS:-24}"
root="${RUNNERS_ROOT:-$(dirname "$(dirname "$(dirname "${RUNNER_WORKSPACE:?}")")")}"
if ! [[ "$hours" =~ ^(0|[1-9][0-9]{0,4})$ ]] || [ "$hours" = 1 ]; then
  echo "::error::GO_CACHE_HOURS must be a whole number, 2 or more, or 0 for off."
  exit 1
fi
[ "$hours" != 0 ] || exit 0

for cache in "$root"/go-build "$root"/runner-*/.cache/go-build; do
  [ -d "$cache" ] || continue
  before="$(du -sh "$cache" 2>/dev/null | cut -f1 || true)"
  # Only Go's entries: folders 00 to ff. Builds elsewhere may add or drop
  # files meanwhile, so one that is already gone is no failure.
  find "$cache" -ignore_readdir_race -mindepth 2 -maxdepth 2 -type f -path "$cache/[0-9a-f][0-9a-f]/*" \
    -mmin "+$((hours * 60))" -delete 2>/dev/null || true
  echo "${cache#"$root"/}: $before before, $(du -sh "$cache" 2>/dev/null | cut -f1 || true) after"
done
