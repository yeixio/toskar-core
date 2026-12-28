#!/usr/bin/env bash
#
# Keeps a record of the computer's memory, temperatures, and power while a
# heavy job runs on our own runner (#1316). When the computer freezes or loses
# power, the job's log on GitHub and the end of the system's journal are lost,
# so each line is on the disk before the next is measured. Our rig cut its own
# power twice when its processor overheated, so this also keeps a job from
# starting on a computer that is hot before any work, and stops one that gets
# too hot.
#
#   .github/scripts/rig-watch.sh start   show the last record that was cut off, and begin one
#   .github/scripts/rig-watch.sh stop    end it, and say the highest and lowest it saw
#
# RIG_WATCH_DIR is where the records are (default ~/.toskar-rig-watch; the
# newest 20 stay), and RIG_WATCH_SECONDS how often it measures (default 2).
# RIG_WATCH_STOP says which containers to stop when the processor gets too hot,
# as filters of docker ps with spaces between, such as name=toskar-quality-.
# The job's log is public: a record holds only these numbers.
set -uo pipefail

DIR="${RIG_WATCH_DIR:-$HOME/.toskar-rig-watch}"
EVERY="${RIG_WATCH_SECONDS:-2}"
# A desktop processor holds itself at 95 or below by slowing down, and cuts the
# power at about 115. Above 100, slowing down no longer helps.
TOO_HOT="${RIG_WATCH_TOO_HOT:-100}"
# Without work, a processor whose cooler runs is far below this. Our rig holds
# itself at 85, which another job may have it at just then, so it is above that.
HOT_AT_START="${RIG_WATCH_HOT_AT_START:-90}"
ROOT="${RIG_WATCH_ROOT:-}" # a stand-in for /proc and /sys, for the test
SUMMARY="${GITHUB_STEP_SUMMARY:-/dev/null}"

read_file() { cat "$1" 2>/dev/null || true; }

# Every sensor the kernel has of the processor, the graphics card, and the
# disks, such as amdgpu.junction=71C and amdgpu.power=312W.
sensors() {
  local chip name input label n
  for chip in "$ROOT"/sys/class/hwmon/hwmon*; do
    name="$(read_file "$chip/name")"
    case "$name" in amdgpu | k10temp | zenpower | coretemp | nvme) ;; *) continue ;; esac
    for input in "$chip"/temp*_input; do
      n="$(read_file "$input")"
      [[ "$n" =~ ^-?[0-9]+$ ]] || continue
      label="$(read_file "${input%_input}_label" | tr ' ' '-')"
      # One for each core would be most of the line.
      [[ "$label" == Core-* ]] && continue
      printf ' %s.%s=%dC' "$name" "${label:-temp}" $((n / 1000))
    done
    for input in "$chip"/power1_average "$chip"/power1_input; do
      n="$(read_file "$input")"
      [[ "$n" =~ ^[0-9]+$ ]] || continue
      printf ' %s.power=%dW' "$name" $((n / 1000000))
      break
    done
  done
}

# The hottest the processor says it is, in whole degrees, or 0 without a sensor.
processor() {
  local chip input n most=0
  for chip in "$ROOT"/sys/class/hwmon/hwmon*; do
    case "$(read_file "$chip/name")" in k10temp | zenpower | coretemp) ;; *) continue ;; esac
    for input in "$chip"/temp*_input; do
      n="$(read_file "$input")"
      [[ "$n" =~ ^[0-9]+$ ]] && ((n / 1000 > most)) && most=$((n / 1000))
    done
  done
  echo "$most"
}

line() {
  local mem waits load used
  mem="$(awk '/^MemAvailable:/ { printf " memory_free=%dMB", $2 / 1024 } /^SwapFree:/ { printf " swap_free=%dMB", $2 / 1024 }' "$ROOT/proc/meminfo" 2>/dev/null)"
  # How much of the last 10 seconds everything stood still for memory.
  waits="$(awk '/^full/ { sub("avg10=", "", $2); printf " memory_stall=%s%%", $2 }' "$ROOT/proc/pressure/memory" 2>/dev/null)"
  load="$(awk '{ printf " load=%s", $1 }' "$ROOT/proc/loadavg" 2>/dev/null)"
  used=""
  for f in "$ROOT"/sys/class/drm/card*/device/mem_info_vram_used; do
    [[ -r "$f" ]] && used+=" card_memory=$(($(read_file "$f") / 1048576))MB"
  done
  printf '%s%s%s%s%s%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$mem" "$waits" "$load" "$used" "$(sensors)"
}

# The lowest and highest of every number in a record.
range() {
  awk '!/^stopped/ {
    for (i = 2; i <= NF; i++) {
      if (split($i, kv, "=") != 2) continue
      n = kv[2] + 0; unit = kv[2]; sub(/^-?[0-9.]+/, "", unit)
      if (!(kv[1] in low)) { order[++count] = kv[1]; low[kv[1]] = high[kv[1]] = n; units[kv[1]] = unit }
      if (n < low[kv[1]]) low[kv[1]] = n
      if (n > high[kv[1]]) high[kv[1]] = n
    }
  } END { for (i = 1; i <= count; i++) { k = order[i]; printf "%s: %s to %s%s\n", k, low[k], high[k], units[k] } }' "$1"
}

case "${1:-}" in
start)
  mkdir -p "$DIR"
  for old in "$DIR"/*.log; do
    [[ -f "$old" ]] || continue
    if [[ "$(tail -n 1 "$old")" != "end" ]]; then
      # Ended by the computer, or by GitHub stopping the job, which kills this too.
      {
        echo "### An earlier job's record was cut off"
        echo
        echo "\`$(basename "$old")\`. If the computer stopped then, this is what led to it. The last 30 lines:"
        echo
        echo '```'
        tail -n 30 "$old"
        echo '```'
        echo
        echo "Lowest and highest in all of it:"
        echo
        echo '```'
        range "$old"
        echo '```'
      } | tee -a "$SUMMARY"
      mv "$old" "${old%.log}.cut"
    fi
  done
  find "$DIR" -maxdepth 1 -type f \( -name '*.log' -o -name '*.cut' \) -printf '%T@ %p\n' | sort -rn | tail -n +20 | cut -d' ' -f2- | xargs -r -d '\n' rm -f
  hot="$(processor)"
  if ((hot >= HOT_AT_START)); then
    echo "::error::The processor is at $hot degrees before any work, so its cooler may have failed. Not starting."
    exit 1
  fi
  record="$DIR/$(date -u +%Y%m%dT%H%M%SZ)-${GITHUB_RUN_ID:-local}.log"
  line > "$record"
  sync "$record" "$DIR"
  nohup "$0" watch "$record" </dev/null >/dev/null 2>&1 &
  echo "$! $record" > "$DIR/current"
  echo "Recording to $(basename "$record") every $EVERY seconds: $(head -n 1 "$record")"
  ;;
watch)
  while sleep "$EVERY"; do
    line >> "$2"
    sync "$2"
    hot="$(processor)"
    if ((hot >= TOO_HOT)) && [[ -n "${RIG_WATCH_STOP:-}" ]]; then
      echo "stopped at processor=${hot}C" >> "$2"
      sync "$2"
      for filter in $RIG_WATCH_STOP; do
        docker ps -q --filter "$filter" | xargs -r docker kill >/dev/null 2>&1
      done
    fi
  done
  ;;
stop)
  [[ -s "$DIR/current" ]] || exit 0
  read -r pid record < "$DIR/current"
  # Only this script's own process, in case the number was given to another.
  if tr '\0' ' ' < "/proc/$pid/cmdline" 2>/dev/null | grep -q "rig-watch.sh watch"; then kill "$pid" 2>/dev/null; fi
  rm -f "$DIR/current"
  {
    echo "### The computer while the job ran"
    echo
    echo '```'
    range "$record"
    echo '```'
  } | tee -a "$SUMMARY"
  if grep -q '^stopped at' "$record"; then
    echo "::error::The processor got too hot, so the job's work was stopped: $(grep -m 1 '^stopped at' "$record"). Check the computer's cooler."
  fi
  echo end >> "$record"
  ;;
*)
  echo "usage: $0 start|stop" >&2
  exit 2
  ;;
esac
