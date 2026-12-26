#!/usr/bin/env bash
# What fills a home runner's disk, as far as this user can see: its Docker's
# images, build cache and volumes, and the folders jobs keep between runs.
# The cleanup only removes what it knows how to download again, so when the
# disk fills anyway, this says where to look (#1086). It removes nothing.
set -uo pipefail

echo "Docker:"
docker system df 2>/dev/null || echo "  no Docker here"
echo
echo "Largest volumes:"
docker system df -v --format '{{range .Volumes}}{{.Size}} {{.Name}}{{println}}{{end}}' 2>/dev/null | sort -rh | head -8
echo
echo "Kept folders:"
for d in "$HOME/.cache"/* "${RUNNER_TOOL_CACHE:-/nonexistent}"/*; do
  [ -d "$d" ] && du -sh "$d" 2>/dev/null
done | sort -rh | head -12
