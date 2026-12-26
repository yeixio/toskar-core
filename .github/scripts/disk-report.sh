#!/usr/bin/env bash
# What fills a home runner's disk, as far as this user can see: its Docker's
# images, build cache and volumes, and the folders jobs keep between runs.
# The cleanup only removes what it knows how to download again, so when the
# disk fills anyway, this says where to look (#1086). It removes nothing.
#
# Workflow runs are public, so it names only Toskar's own volumes and
# folders. Any others are counted together.
set -uo pipefail

# Lines of "<bytes> <name>": Toskar's by name, largest first, then the rest.
report() {
  sort -rn | awk '
    function gb(n) { return sprintf("%.1fG", n / 1e9) }
    $2 ~ /^toskar-/ { print "  " gb($1) " " $2; next }
    { others++; size += $1 }
    END { if (others) print "  " gb(size) " in " others " others" }'
}

echo "Docker:"
docker system df 2>/dev/null || echo "  no Docker here"
echo
echo "Volumes:"
docker system df -v --format '{{range .Volumes}}{{.Size}} {{.Name}}{{println}}{{end}}' 2>/dev/null |
  awk 'NF == 2 { u = $1; sub(/^[0-9.]+/, "", u); m = 1
    if (u == "kB") m = 1e3; if (u == "MB") m = 1e6; if (u == "GB") m = 1e9; if (u == "TB") m = 1e12
    printf "%.0f %s\n", $1 * m, $2 }' | report
echo
echo "Kept folders:"
for d in "$HOME/.cache"/* "${RUNNER_TOOL_CACHE:-/nonexistent}"/*; do
  [ -d "$d" ] && printf '%s %s\n' "$(du -sB1 "$d" 2>/dev/null | cut -f1)" "$(basename "$d")"
done | report
