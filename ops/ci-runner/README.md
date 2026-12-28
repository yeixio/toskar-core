# Self-hosted runner hook

`job-started.sh` runs before every job on a self-hosted runner. When a job's
workspace is one git can no longer check out into (a sparse checkout, files
marked skip-worktree, extra worktrees, a stale lock), it clears the
workspace, and the job's checkout clones a fresh copy. A workspace that is
fine is left alone. It only touches folders inside the runner's own `_work`.

Without it, a runner whose workspace broke fails every job it picks up until
someone clears `_work/<repo>` by hand (home-ci-5 on 2026-12-07).

## Install once on each runner machine

Copy the script somewhere all runners can read, add it to each runner's
`.env`, and restart the runners:

```sh
sudo install -m 0755 ops/ci-runner/job-started.sh /usr/local/lib/gh-runner-job-started.sh
for env in /home/gh-ci/runner-*/.env; do
  grep -q '^ACTIONS_RUNNER_HOOK_JOB_STARTED=' "$env" ||
    echo 'ACTIONS_RUNNER_HOOK_JOB_STARTED=/usr/local/lib/gh-runner-job-started.sh' | sudo tee -a "$env" >/dev/null
done
sudo systemctl restart 'actions.runner.*'
```

## Temporary files on the disk, not in /tmp

On linux-rig `/tmp` is a 31 GB tmpfs in RAM that all runners share. Jobs that
were cancelled or timed out left 2-3 GB folders there (`tmp.*`, `go-build*`)
until builds failed with "no space left on device", while the disk had
hundreds of GB free (2026-12-18). Each runner gets its own temp folder on the
disk, and the hook empties what earlier jobs left in it (and the runner
user's day-old leftovers in `/tmp`). Run this once, when no job is running:

```sh
sudo install -m 0755 ops/ci-runner/job-started.sh /usr/local/lib/gh-runner-job-started.sh
for d in /home/gh-ci/runner-*/; do
  sudo -u gh-ci mkdir -p "$d/_tmp"
  grep -q '^TMPDIR=' "$d/.env" || echo "TMPDIR=${d%/}/_tmp" | sudo tee -a "$d/.env" >/dev/null
done
sudo systemctl restart 'actions.runner.*'
```

## One Go cache for all the runners

Each runner's service has a home folder of its own, so each filled its own Go
build cache (28 to 35 GB each) and module cache (3 GB). Go lets many
builds share both at once. Run this once, when no job is running; it stops if
one is:

```sh
sudo sh -eu <<'EOF'
if pgrep -f Runner.Worker >/dev/null; then echo "A job is running. Try again later."; exit 1; fi
sudo -u gh-ci mkdir -p /home/gh-ci/go-build /home/gh-ci/go-mod
for env in /home/gh-ci/runner-*/.env; do
  grep -q '^GOCACHE=' "$env" && continue
  printf '\nGOCACHE=/home/gh-ci/go-build\nGOMODCACHE=/home/gh-ci/go-mod\n' >> "$env"
done
systemctl restart 'actions.runner.*'
EOF
```

The first builds after it are slower while the shared cache fills. The daily
Runner disk workflow keeps the shared build cache to what the last day used,
and empties the old ones within a day or so. Once a Go job has passed, remove
the old module caches:

```sh
sudo sh -c 'rm -rf /home/gh-ci/runner-*/go/pkg/mod'
```

To go back, delete the two lines from each `.env` and restart the runners.

A job that runs the hook shows a "Set up runner" step with its output.

## The runners on their own drive

On linux-rig `/home/gh-ci` is a bind mount of `/data/gh-ci`, on a drive of its
own since 2026-12-27. Paths stay the same, and the runner services wait for the
mount. Runner disk reports both drives.

## The Mac

The Mac's runner is on someone's own computer. `runner-disk-mac.yml` keeps its
checkouts to 15 GB and drops Xcode build files unused for 14 days, once a day
when the Mac is awake. It touches nothing else.
