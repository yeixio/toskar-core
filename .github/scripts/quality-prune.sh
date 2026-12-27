#!/usr/bin/env bash
# Keep the quality runner's Docker from filling its disk. The volume
# toskar-quality-models keeps every model any run ever installed, and every
# run's `docker build` leaves build cache, and nothing removed either: on
# linux-rig they reached 221G and 48G (2026-11).
#
# A model no run has read for QUALITY_MODEL_DAYS days (default 21) is
# removed; a run that needs it again downloads it again, through the LAN
# cache when it is up (ops/lan-cache). An image or video model is a folder,
# kept whole while any of its files was read. Build cache older than a week
# goes too. QUALITY_MODEL_DAYS=0 turns the model pruning off.
#
# Age alone let the volume reach 161G (2026-12-20), so the models are also
# kept under QUALITY_MODEL_GB (default 100): past that, the models read
# longest ago go first. The build cache and images keep to
# .github/scripts/docker-budget.sh's budget.
#
# With less than DISK_FLOOR_GB (default 100) free on the disk, the models
# keep to half their budget until there is room again (#1086); 0 turns
# that off.
set -euo pipefail

days="${QUALITY_MODEL_DAYS:-21}"
budget="${QUALITY_MODEL_GB:-100}"
[[ "$days" =~ ^[0-9]+$ ]] || { echo "::error::QUALITY_MODEL_DAYS must be a whole number."; exit 1; }
[[ "$budget" =~ ^[0-9]+$ ]] || { echo "::error::QUALITY_MODEL_GB must be a whole number."; exit 1; }
floor="${DISK_FLOOR_GB:-100}"
[[ "$floor" =~ ^[0-9]+$ ]] || { echo "::error::DISK_FLOOR_GB must be a whole number."; exit 1; }

"$(dirname "$0")/docker-budget.sh" | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}" || true

if [ "$days" = 0 ] || ! docker volume inspect toskar-quality-models >/dev/null 2>&1; then
  exit 0
fi

# After the Docker cleanup above, which may have made room enough.
free="$(df -Pk / | awk 'NR==2 {print int($4 / 1048576)}')"
if [ "$free" -lt "$floor" ] && [ "$budget" != 0 ]; then
  budget=$((budget / 2))
  echo "Only ${free}G free, under the ${floor}G floor: keeping ${budget}G of models." | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}"
fi

# GNU find, for -atime; the run pulls this image for its tests anyway.
docker run --rm --network none -e DAYS="$days" -e BUDGET="$budget" \
  -v toskar-quality-models:/m golang:1.26-bookworm bash -c '
    set -u
    before=$(du -sh /m | cut -f1)
    removed=0
    for e in /m/* /m/images/* /m/video/*; do
      [ -e "$e" ] || continue
      case "$e" in /m/images|/m/video|*/active) continue ;; esac
      if [ -z "$(find "$e" -type f -atime "-$DAYS" -print -quit)" ]; then
        echo "Removing ${e#/m/} ($(du -sh "$e" | cut -f1)), unread for $DAYS days"
        rm -rf "$e"
        removed=$((removed + 1))
      fi
    done
    # Over the budget, the models read longest ago go first.
    if [ "$BUDGET" != 0 ]; then
      for e in $(for e in /m/* /m/images/* /m/video/*; do
          [ -e "$e" ] || continue
          case "$e" in /m/images|/m/video|*/active|/m/.partial) continue ;; esac
          echo "$(find "$e" -type f -printf "%A@\n" | sort -n | tail -1 | cut -d. -f1) $e"
        done | sort -n | cut -d" " -f2-); do
        [ "$(du -sk /m | cut -f1)" -gt $((BUDGET * 1024 * 1024)) ] || break
        echo "Removing ${e#/m/} ($(du -sh "$e" | cut -f1)) to keep the models under ${BUDGET}G"
        rm -rf "$e"
        removed=$((removed + 1))
      done
    fi
    # Downloads an interrupted run left half done.
    find /m/.partial -type f -mtime +1 -delete 2>/dev/null || true
    echo "Models volume: $before before, $(du -sh /m | cut -f1) after; $removed removed."
  ' | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}"
