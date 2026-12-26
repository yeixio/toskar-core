#!/usr/bin/env bash
# Keeps one Docker's build cache and unused images inside a size budget, not
# only an age. Pruning by age alone (7 days) let a busy week outgrow it: on
# linux-rig the two Dockers held 125G of build cache and 100G of images no
# container used (2026-12-20).
#
#   BUILD_CACHE_DAYS  build cache unused this long goes (default 7)
#   BUILD_CACHE_GB    then the oldest goes until the rest fits (default 20)
#   IMAGE_HOURS       images no container uses, made this long ago (default 48)
#   DISK_FLOOR_GB     with less than this free on the disk, the build cache
#                     keeps a quarter of its budget, and unused images go
#                     after 12 hours (default 100; 0 turns it off)
#
# Volumes and running containers are never touched.
set -euo pipefail

days="${BUILD_CACHE_DAYS:-7}"
gb="${BUILD_CACHE_GB:-20}"
hours="${IMAGE_HOURS:-48}"
floor="${DISK_FLOOR_GB:-100}"
for v in "$days" "$gb" "$hours" "$floor"; do
  [[ "$v" =~ ^[0-9]+$ ]] || { echo "::error::BUILD_CACHE_DAYS, BUILD_CACHE_GB, IMAGE_HOURS and DISK_FLOOR_GB must be whole numbers."; exit 1; }
done

free="$(df -Pk / | awk 'NR==2 {print int($4 / 1048576)}')"
if [ "$free" -lt "$floor" ]; then
  gb=$((gb / 4))
  if [ "$hours" -gt 12 ]; then hours=12; fi
  echo "Only ${free}G free, under the ${floor}G floor: keeping less."
fi

echo "Build cache older than $days days: $(docker builder prune -af --filter "until=$((days * 24))h" | tail -1)"
# --max-used-space is buildx 0.17's name for --keep-storage.
if out="$(docker builder prune -af --max-used-space "${gb}g" 2>/dev/null)"; then :; else
  out="$(docker builder prune -af --keep-storage "${gb}g")"
fi
echo "Build cache over ${gb}G: $(tail -1 <<<"$out")"
echo "Unused images over ${hours}h old: $(docker image prune -af --filter "until=${hours}h" | tail -1)"
