#!/usr/bin/env bash
# Checks .github/scripts/wait-for-night.sh at times around the night in Juneau.
set -euo pipefail
cd "$(dirname "$0")/.."

# at <UTC time> <seconds it should wait, "go" for none, or "skip">
at() {
  local got
  if got=$(NOW=$(date -u -d "2026-12-29 $1" +%s) SLEEP=echo .github/scripts/wait-for-night.sh); then got=${got:-go}; else got=skip; fi
  [ "$got" = "$2" ] || { echo "FAIL: at $1 UTC it said $got, not $2" >&2; exit 1; }
}

at 02:00:00 skip   # 5 PM in Juneau
at 03:09:59 skip   # more than a job can wait
at 03:10:00 21030  # 6:10 PM
at 08:59:59 31
at 09:00:00 go     # midnight
at 12:59:59 go
at 13:00:00 skip   # 4 AM
at 23:59:59 skip
at 00:00:00 skip
echo "wait-for-night.sh: ok"
