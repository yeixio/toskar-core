#!/usr/bin/env bash
# Checks .github/scripts/rig-watch.sh against a stand-in for /proc and /sys.
set -euo pipefail
cd "$(dirname "$0")/.."
WATCH=.github/scripts/rig-watch.sh
tmp="$(mktemp -d)"
trap '"$WATCH" stop >/dev/null 2>&1 || true; rm -rf "$tmp"' EXIT
export RIG_WATCH_DIR="$tmp/records" RIG_WATCH_ROOT="$tmp/root" RIG_WATCH_SECONDS=0.2 GITHUB_STEP_SUMMARY="$tmp/summary"

fail() { echo "FAIL: $1" >&2; exit 1; }
has() { grep -qF -- "$2" "$1" || { cat "$1" >&2; fail "no \"$2\""; }; }

cpu="$tmp/root/sys/class/hwmon/hwmon2" gpu="$tmp/root/sys/class/hwmon/hwmon0" other="$tmp/root/sys/class/hwmon/hwmon1"
card="$tmp/root/sys/class/drm/card1/device"
mkdir -p "$tmp/bin" "$tmp/root/proc/pressure" "$cpu" "$gpu" "$other" "$card"
printf 'MemTotal: 62914560 kB\nMemAvailable: 20480000 kB\nSwapFree: 1024000 kB\n' > "$tmp/root/proc/meminfo"
printf 'some avg10=9.00 avg60=0 total=0\nfull avg10=1.50 avg60=0 total=0\n' > "$tmp/root/proc/pressure/memory"
echo "4.20 3.0 2.0 1/900 1234" > "$tmp/root/proc/loadavg"
echo amdgpu > "$gpu/name"; echo 71000 > "$gpu/temp2_input"; echo junction > "$gpu/temp2_label"; echo 312000000 > "$gpu/power1_average"
echo k10temp > "$cpu/name"; echo 45000 > "$cpu/temp1_input"; echo Tctl > "$cpu/temp1_label"
echo mystery > "$other/name"; echo 99000 > "$other/temp1_input"
echo 21474836480 > "$card/mem_info_vram_used"

"$WATCH" start > "$tmp/out"
has "$tmp/out" "memory_free=20000MB swap_free=1000MB memory_stall=1.50% load=4.20 card_memory=20480MB amdgpu.junction=71C amdgpu.power=312W k10temp.Tctl=45C"
if grep -q "mystery\|cut off" "$tmp/out"; then fail "said more than it should"; fi
sleep 1
echo 95000 > "$gpu/temp2_input"
sleep 1
read -r pid record < "$RIG_WATCH_DIR/current"
[[ "$(wc -l < "$record")" -ge 4 ]] || fail "recorded too little"

# As a freeze leaves it: the recorder gone and no last line.
kill "$pid"
rm "$RIG_WATCH_DIR/current"
sleep 1.1 # records are named by the second
"$WATCH" start > "$tmp/out"
has "$tmp/out" "An earlier job's record was cut off"
has "$tmp/out" "amdgpu.junction: 71 to 95C"
has "$tmp/summary" "amdgpu.junction=95C"

"$WATCH" stop > "$tmp/out"
has "$tmp/out" "The computer while the job ran"
sleep 1.1
"$WATCH" start > "$tmp/out"
if grep -q "cut off" "$tmp/out"; then fail "showed a record twice, or one that ended well"; fi
read -r pid _ < "$RIG_WATCH_DIR/current"
"$WATCH" stop > /dev/null
sleep 0.5
if tr '\0' ' ' < "/proc/$pid/cmdline" 2>/dev/null | grep -q "rig-watch.sh watch"; then fail "still recording after stop"; fi
"$WATCH" stop > /dev/null || fail "a second stop fails"

# A stand-in for docker: one container, and a note of what was asked.
cat > "$tmp/bin/docker" <<EOF
#!/bin/sh
echo "\$*" >> "$tmp/docker"
[ "\$1" = ps ] && echo c0ffee
exit 0
EOF
chmod +x "$tmp/bin/docker"
export PATH="$tmp/bin:$PATH" RIG_WATCH_STOP=name=toskar-quality-
sleep 1.1
"$WATCH" start > /dev/null
sleep 0.6
[[ ! -e "$tmp/docker" ]] || fail "stopped work on a cool processor"
echo 101000 > "$cpu/temp1_input"
sleep 1
"$WATCH" stop > "$tmp/out"
has "$tmp/docker" "ps -q --filter name=toskar-quality-"
has "$tmp/docker" "kill c0ffee"
has "$tmp/out" "::error::The processor got too hot"
sleep 1.1
if "$WATCH" start > "$tmp/out"; then fail "started on a hot processor"; fi
has "$tmp/out" "at 101 degrees before any work"
[[ ! -e "$RIG_WATCH_DIR/current" ]] || fail "records without a job"
echo "rig-watch: ok"
