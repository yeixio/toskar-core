#!/bin/sh
# Runs before every job on a self-hosted runner (ACTIONS_RUNNER_HOOK_JOB_STARTED).
# It clears a job's workspace that a git checkout can no longer reuse, so the
# job clones a fresh copy instead of failing with "not uptodate; will not
# remove from working tree" and then "cmd/daemon: directory not found"
# (home-ci-5, 2026-12-07). A workspace that is fine is left alone.
#
# Broken means any of: git can't read it, a sparse checkout or files marked
# skip-worktree, extra git worktrees, or a lock left by a killed git.
#
# It also clears temporary files jobs left behind. On linux-rig /tmp is a
# 31 GB tmpfs in RAM, shared by all the runners, while the disk has hundreds
# of GB free: builds and scripts killed mid-job (a cancelled run, a timeout)
# never ran their cleanup, and their 2-3 GB leftovers filled /tmp until every
# Go build failed with "no space left on device" (2026-12-18). Each runner's
# .env now points TMPDIR at a folder of its own on the disk (README.md), and
# this hook empties what an earlier job left there.
set -u

# This runner's own temp folder: anything older than an hour is from an
# earlier job, since a runner runs one job at a time.
tmp="${TMPDIR:-}"
case "$tmp" in
  */runner-*/_tmp)
    if [ -d "$tmp" ]; then
      find "$tmp" -mindepth 1 -maxdepth 1 -mmin +60 -exec rm -rf {} + 2>/dev/null || true
    else
      mkdir -p "$tmp"
    fi
    ;;
esac
# Leftovers this user made in the shared /tmp, from tools that ignore
# TMPDIR or from before it was set, once they are a day old: no job runs
# that long.
find /tmp -mindepth 1 -maxdepth 1 -user "$(id -u)" -mmin +1440 \
  \( -name 'tmp.*' -o -name 'go-build*' -o -name 'Test*' -o -name 'pytest-*' -o -name 'node-compile-cache' \) \
  -exec rm -rf {} + 2>/dev/null || true

ws="${GITHUB_WORKSPACE:-}"
work="${RUNNER_WORKSPACE:-}"
[ -n "$ws" ] && [ -d "$ws/.git" ] || exit 0
# Only ever a folder inside this runner's own _work folder.
case "$ws" in
  */_work/*) ;;
  *) exit 0 ;;
esac
[ -z "$work" ] || case "$ws" in "$work"/*|"$work") ;; *) exit 0 ;; esac

why=""
if ! git -C "$ws" status --porcelain >/dev/null 2>&1; then
  why="git can't read it"
elif [ "$(git -C "$ws" config --get core.sparseCheckout 2>/dev/null)" = true ]; then
  why="a sparse checkout was left in it"
elif git -C "$ws" ls-files -t 2>/dev/null | grep -q '^S '; then
  why="files are marked skip-worktree"
elif [ "$(git -C "$ws" worktree list --porcelain 2>/dev/null | grep -c '^worktree ')" -gt 1 ]; then
  why="it has extra git worktrees"
elif [ -e "$ws/.git/index.lock" ]; then
  why="a git lock was left in it"
fi
[ -n "$why" ] || exit 0

echo "Clearing $ws before this job: $why."
find "$ws" -mindepth 1 -maxdepth 1 -exec rm -rf {} + 2>/dev/null || true
exit 0
