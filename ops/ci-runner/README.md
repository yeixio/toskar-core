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

A job that runs the hook shows a "Set up runner" step with its output.
