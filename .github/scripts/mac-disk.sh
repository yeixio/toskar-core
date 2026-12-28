#!/usr/bin/env bash
# Keeps the Mac runner's leftovers inside a budget, like runner-work-prune.sh
# does on Linux. It filled up to 15G free of 926G (2026-12-27): the runner's
# checkouts held 53G and Xcode's build files 31G.
#
#   MAC_WORK_DAYS     a repository folder no job has touched this long goes (default 14)
#   MAC_WORK_GB       then, least recently used first, until they fit (default 15)
#   MAC_DERIVED_DAYS  Xcode build files unused this long go (default 14; 0 keeps all)
#   DRY_RUN           "true" says what would go and removes nothing
#
# Everything removed is made again by the next job or build that needs it.
# The Mac is also someone's own computer, so nothing else is touched, and this
# log is public, so it prints sizes and never folder names.
# macOS has bash 3.2 and BSD tools: no mapfile, no find -printf.
set -euo pipefail

days="${MAC_WORK_DAYS:-14}"
gb="${MAC_WORK_GB:-15}"
derived_days="${MAC_DERIVED_DAYS:-14}"
work="${WORK_ROOT:-$(dirname "${RUNNER_WORKSPACE:?}")}"
derived="${DERIVED_ROOT:-$HOME/Library/Developer/Xcode/DerivedData}"
for v in "$days" "$gb" "$derived_days"; do
  [[ "$v" =~ ^[0-9]+$ ]] || { echo "::error::The MAC_ settings must be whole numbers."; exit 1; }
done
[ -d "$work" ] || { echo "::error::No runner folder at the expected place."; exit 1; }

size_kb() { { du -skx "$1" 2>/dev/null || true; } | awk '{s = $1} END {print s + 0}'; }
in_gb() { awk -v k="$1" 'BEGIN {printf "%.1fG", k / 1048576}'; }

# Minutes since anything in a folder changed, looking a few levels down
# (a checkout updates .git/FETCH_HEAD).
idle_minutes() {
  local newest
  newest="$({ find "$1" -maxdepth 4 -exec stat -f %m {} + 2>/dev/null || true; } | sort -n | tail -1)"
  echo $(( ($(date +%s) - ${newest:-$(date +%s)}) / 60 ))
}

remove() { # folder, KB, idle minutes, what it is
  if [ "${DRY_RUN:-}" = true ]; then
    echo "Would remove $4 ($(in_gb "$2")), idle $(($3 / 1440)) days"
  else
    echo "Removing $4 ($(in_gb "$2")), idle $(($3 / 1440)) days"
    rm -rf "$1"
  fi
}

# "idle KB folder" for each folder inside $1, most idle first. The runner's own
# folders in _work start with an underscore.
folders() {
  local f
  find "$1" -mindepth 1 -maxdepth 1 -type d ! -name '_*' -print0 |
    while IFS= read -r -d '' f; do
      echo "$(idle_minutes "$f") $(size_kb "$f") $f"
    done | sort -rn
}

list="$(folders "$work")"
total="$(awk '{s += $2} END {print s + 0}' <<<"$list")"
echo "Checkouts: $(in_gb "$total")"
while read -r idle kb folder; do
  # One touched in the last two hours may be this job's.
  [ -n "$folder" ] && [ "$idle" -ge 120 ] || continue
  if [ "$idle" -ge $((days * 1440)) ] || [ "$total" -gt $((gb * 1048576)) ]; then
    remove "$folder" "$kb" "$idle" "a checkout"
    total=$((total - kb))
  fi
done <<<"$list"

if [ -d "$derived" ]; then
  echo "Xcode build files: $(in_gb "$(size_kb "$derived")")"
  if [ "$derived_days" != 0 ]; then
    while read -r idle kb folder; do
      [ -n "$folder" ] && [ "$idle" -ge $((derived_days * 1440)) ] || continue
      remove "$folder" "$kb" "$idle" "build files"
    done <<<"$(folders "$derived")"
  fi
fi

for f in _tool _actions _temp; do
  [ -d "$work/$f" ] && echo "$f: $(in_gb "$(size_kb "$work/$f")")"
done
exit 0
