#!/usr/bin/env bash
# Keeps each home runner's _work folder (checkouts, node_modules, build
# output) inside a budget. Nothing removed them: on linux-rig the nine
# runners held 21-31G each (2026-12-20). A checkout removed here is cloned
# again by the next job that needs it.
#
#   WORK_DAYS  a repository folder no job has touched this long goes (default 14)
#   WORK_GB    then, least recently used first, until a runner's _work fits (default 15)
#
# A folder touched in the last two hours is never removed: another runner's
# job may be using it.
set -euo pipefail

days="${WORK_DAYS:-14}"
gb="${WORK_GB:-15}"
root="${RUNNERS_ROOT:-$(dirname "$(dirname "$(dirname "${RUNNER_WORKSPACE:?}")")")}"
for v in "$days" "$gb"; do
  [[ "$v" =~ ^[0-9]+$ ]] || { echo "::error::WORK_DAYS and WORK_GB must be whole numbers."; exit 1; }
done

# Minutes since anything in a folder changed, looking a few levels down
# (a checkout updates .git/FETCH_HEAD).
idle_minutes() {
  local newest
  newest="$(find "$1" -maxdepth 4 -printf '%T@\n' 2>/dev/null | sort -n | tail -1)"
  echo $(( ($(date +%s) - ${newest%.*}) / 60 ))
}

for work in "$root"/runner-*/_work; do
  [ -d "$work" ] || continue
  # Repository folders only, never the runner's own.
  mapfile -t repos < <(find "$work" -mindepth 1 -maxdepth 1 -type d ! -name '_*')
  lines=()
  for r in "${repos[@]}"; do
    lines+=("$(idle_minutes "$r") $r")
  done
  [ "${#lines[@]}" -gt 0 ] || continue
  # Most idle first.
  mapfile -t sorted < <(printf '%s\n' "${lines[@]}" | sort -rn)
  for line in "${sorted[@]}"; do
    idle="${line%% *}"
    r="${line#* }"
    [ "$idle" -ge 120 ] || continue
    size_kb="$(du -sk "$work" | cut -f1)"
    if [ "$idle" -lt $((days * 1440)) ] && [ "$size_kb" -le $((gb * 1024 * 1024)) ]; then
      continue
    fi
    echo "Removing ${r#"$root"/} ($(du -sh "$r" | cut -f1)), idle $((idle / 1440)) days"
    rm -rf "$r"
  done
done
