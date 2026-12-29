#!/usr/bin/env bash
# Waits for midnight in Juneau (UTC-9, 09:00 UTC) if that's less than six hours
# away, so a night job doesn't depend on GitHub starting its schedule between
# midnight and 4 AM: it starts most of them hours late, and drops many.
# Prints nothing and returns 0 when it's time, or says why not and returns 1.
#
# Run it on one of GitHub's computers: a job there may take six hours, and a
# home runner would do nothing else meanwhile. NOW and SLEEP are for tests.
set -euo pipefail
now=${NOW:-$(date +%s)}
left=$(((32400 - now % 86400 + 86400) % 86400))
# From midnight until 4 AM there's nothing to wait for.
if ((left == 0 || left > 72000)); then exit 0; fi
if ((left > 21000)); then
  echo "it's $(date -u -d "@$((now - 32400))" +%H:%M) in Juneau, and this starts between midnight and 4 AM."
  exit 1
fi
${SLEEP:-sleep} $((left + 30))
