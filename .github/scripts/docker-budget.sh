#!/usr/bin/env bash
# Keeps one Docker's build cache and unused images inside a size budget, not
# only an age. Pruning by age alone (7 days) let a busy week outgrow it: on
# linux-rig the two Dockers held 125G of build cache and 100G of images no
# container used (2026-12-20).
#
#   BUILD_CACHE_DAYS  build cache unused this long goes (default 7)
#   BUILD_CACHE_GB    then the oldest goes until the rest fits (default 20)
#   IMAGE_HOURS       images no container uses, made this long ago (default 48)
#
# Volumes and running containers are never touched.
set -euo pipefail

days="${BUILD_CACHE_DAYS:-7}"
gb="${BUILD_CACHE_GB:-20}"
hours="${IMAGE_HOURS:-48}"
for v in "$days" "$gb" "$hours"; do
  [[ "$v" =~ ^[0-9]+$ ]] || { echo "::error::BUILD_CACHE_DAYS, BUILD_CACHE_GB and IMAGE_HOURS must be whole numbers."; exit 1; }
done

echo "Build cache older than $days days: $(docker builder prune -af --filter "until=$((days * 24))h" | tail -1)"
# --max-used-space is buildx 0.17's name for --keep-storage.
if out="$(docker builder prune -af --max-used-space "${gb}g" 2>/dev/null)"; then :; else
  out="$(docker builder prune -af --keep-storage "${gb}g")"
fi
echo "Build cache over ${gb}G: $(tail -1 <<<"$out")"
echo "Unused images over ${hours}h old: $(docker image prune -af --filter "until=${hours}h" | tail -1)"
