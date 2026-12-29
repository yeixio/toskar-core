#!/usr/bin/env bash
#
# Prints docker's arguments that give a container the AMD graphics card with
# the most memory of its own, for the MoE bench workflow (#1138).
#
#   scripts/moe-bench/card.sh IMAGE
#
# ROCm finds no card at all unless the container has the node of every AMD
# graphics chip in the computer, the processor's own included: given only the
# card's, Avalon ran a whole night on the processor. So the container gets all
# of them, and HIP is told which one to use. IMAGE has llama-server, which
# lists what ROCm finds. The processor's chip counts system memory as its own,
# so the card is the one whose size matches the driver's.
set -euo pipefail

DRM="${MOE_CARD_DRM:-/sys/class/drm}" # a stand-in, for the test
most=0 give=(--device /dev/kfd)
for d in "$DRM"/renderD*/device; do
  [ "$(cat "$d/vendor" 2>/dev/null)" = 0x1002 ] || continue
  give+=(--device "/dev/dri/$(basename "$(dirname "$d")")")
  size=$(($(cat "$d/mem_info_vram_total" 2>/dev/null || echo 0) / 1048576))
  if [ "$size" -gt "$most" ]; then most=$size; fi
done
[ "$most" -gt 0 ] || { echo "::error::There's no AMD graphics card." >&2; exit 1; }

found=$(timeout 60 docker run --rm --init --label toskar-moe --security-opt seccomp=unconfined "${give[@]}" \
  "$1" /src/build/bin/llama-server --list-devices 2>&1 || true)
line=$(grep -E "^ *ROCm[0-9]+: .*\($most MiB," <<< "$found" | head -1 || true)
if [ -z "$line" ]; then
  printf '%s\n' "$found" | tail -15 >&2
  echo "::error::ROCm doesn't find the card with $most MiB." >&2
  exit 1
fi
echo "Using $(sed 's/^ *//' <<< "$line")" >&2
n=${line#*ROCm}
echo "${give[*]} -e HIP_VISIBLE_DEVICES=${n%%:*}"
