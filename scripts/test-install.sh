#!/usr/bin/env bash
# CI test of scripts/install.sh on Ubuntu with systemd (#40): install the
# .deb from a local release, check the service runs, then install-and-join
# a second computer's network with the one-line command a join token gives.
#
# Run on a disposable Linux runner: it installs a package and a service.
# Usage: ./scripts/test-install.sh   (after ONLY=linux-amd64 package-core-release.sh)
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

[[ "$(uname -s)" == "Linux" ]] || { echo "test-install.sh runs on Linux" >&2; exit 1; }
ls dist/*.deb dist/SHA256SUMS.txt >/dev/null

work="$(mktemp -d)"
cleanup() {
	if [[ -f "$work/ci/toskar.pid" ]]; then kill "$(cat "$work/ci/toskar.pid")" 2>/dev/null || true; fi
	if [[ -n "${http_pid:-}" ]]; then kill "$http_pid" 2>/dev/null || true; fi
	if [[ -n "${script_pid:-}" ]]; then kill "$script_pid" 2>/dev/null || true; fi
	if [[ -n "${issuer_pid:-}" ]]; then kill "$issuer_pid" 2>/dev/null || true; fi
}
trap cleanup EXIT

python3 -m http.server 18090 --bind 127.0.0.1 --directory dist >"$work/http.log" 2>&1 &
http_pid=$!
for _ in $(seq 1 20); do curl -fsS -o /dev/null http://127.0.0.1:18090/SHA256SUMS.txt && break; sleep 0.5; done
# The old name on purpose: install.sh still reads the names from before the
# rename (#237); toskarctl below gets the new one.
export YGGDRASIL_RELEASE_URL=http://127.0.0.1:18090

echo "== install"
# The user guide's own line (install-script in docs/user-guide/guide.json),
# with this test's local release in place of GitHub's (#885).
cp scripts/install.sh "$work/install.sh"
guide="$(python3 scripts/guide-example.py install-script)"
line="${guide//https:\/\/github.com\/yeixio\/toskar-core\/releases\/latest\/download\/install.sh/http://127.0.0.1:18091/install.sh}"
if [[ "$line" == "$guide" || "$line" == *https://* ]]; then
	echo "The guide's install line changed: point this test at its new address." >&2
	exit 1
fi
python3 -m http.server 18091 --bind 127.0.0.1 --directory "$work" >"$work/script-http.log" 2>&1 &
script_pid=$!
for _ in $(seq 1 20); do curl -fsS -o /dev/null http://127.0.0.1:18091/install.sh && break; sleep 0.5; done
sh -c "$line"
kill "$script_pid"
systemctl is-active --quiet toskar.service || { sudo journalctl -u toskar --no-pager | tail -50; exit 1; }
# The name from before the rename is an alias (#237).
systemctl is-active --quiet yggdrasil.service
toskarctl version | head -1
# The names from before the rename still run (#237).
yggctl version | head -1
yggdrasil-daemon -version | head -1
curl -fsS http://127.0.0.1:7331/api/v1/health
echo "== GPU support (#317)"
# The service user may open the GPU's render device, and apt brought the
# Vulkan packages the .deb recommends.
if getent group render >/dev/null; then
	id -nG yggdrasil | tr ' ' '\n' | grep -qx render || { echo "yggdrasil is not in the render group: $(id -nG yggdrasil)" >&2; exit 1; }
fi
for vk in libvulkan1 mesa-vulkan-drivers; do
	dpkg -s "$vk" >/dev/null 2>&1 && continue
	apt-cache policy "$vk" >&2
	# apt skips a recommendation it can't install without upgrading what's
	# already installed, as when this image's Mesa is older than the
	# mirror's newest; that isn't the .deb's doing.
	if ! apt-get install -s -y "$vk" >"$work/vk.log" 2>&1 || grep -q '^Inst [^ ]* \[' "$work/vk.log"; then
		grep '^Inst' "$work/vk.log" >&2 || tail -n 20 "$work/vk.log" >&2
		echo "$vk needs other packages upgraded first here, so apt rightly left it; not counted" >&2
		continue
	fi
	tail -n 20 "$work/vk.log" >&2
	echo "the recommended Vulkan package $vk wasn't installed" >&2
	exit 1
done

echo "== installing again leaves it running"
sh scripts/install.sh | grep -q "already installed and running"

echo "== the issuer"
mkdir -p "$work/issuer"
cat >"$work/issuer/config.json" <<EOF
{"data_dir":"$work/issuer","models_dir":"$work/issuer/models","runtimes_dir":"$work/issuer/runtimes","logs_dir":"$work/issuer/logs",
 "api_host":"127.0.0.1","api_port":17431,"internal_port":17432,"discovery_enabled":true,"node_name":"issuer"}
EOF
# llama.cpp doesn't start without it, and Ubuntu Server doesn't have it (#68).
dpkg-deb -f dist/toskar_*.deb Depends | grep -qw libgomp1
stage="$(mktemp -d)"
dpkg-deb -x dist/toskar_*.deb "$stage"
"$stage/usr/bin/toskar" --data-dir "$work/issuer" >"$work/issuer.log" 2>&1 &
issuer_pid=$!
for _ in $(seq 1 60); do curl -fsS -o /dev/null http://127.0.0.1:17431/api/v1/health && break; sleep 0.5; done

token="$(curl -fsS -X POST http://127.0.0.1:17431/api/v1/join-tokens)"
install_command="$(python3 -c 'import json,sys; print(json.load(sys.stdin)["install_command"])' <<<"$token")"
join_args="${install_command#* join }"
echo "== install-and-join"
# The user guide's join line (computers-join in docs/user-guide/guide.json,
# #896), with this test's local release and the issuer's own words in
# place of the guide's placeholders. It must start as Toskar's command does.
guide_join="$(python3 scripts/guide-example.py computers-join)"
if [[ "${guide_join%% join *}" != "${install_command%% join *}" ]]; then
	echo "The guide's join line no longer matches the command Toskar makes: $install_command" >&2
	exit 1
fi
join_line="${guide_join%% join *}"
join_line="${join_line//https:\/\/github.com\/yeixio\/toskar-core\/releases\/latest\/download\/install.sh/http://127.0.0.1:18091/install.sh} join $join_args"
python3 -m http.server 18091 --bind 127.0.0.1 --directory "$work" >"$work/script-http.log" 2>&1 &
script_pid=$!
for _ in $(seq 1 20); do curl -fsS -o /dev/null http://127.0.0.1:18091/install.sh && break; sleep 0.5; done
sh -c "$join_line" | tee "$work/join.txt"
kill "$script_pid"
grep -q "Joined the Toskar network" "$work/join.txt"

echo "== the issuer sees it"
sleep 3
TOSKAR_URL=http://127.0.0.1:17431 toskarctl network | tee "$work/network.txt"
grep -q "Paired computers" "$work/network.txt"

echo "== running the command again says it already joined"
# shellcheck disable=SC2086
if sh scripts/install.sh join $join_args >"$work/again.txt" 2>&1; then
	grep -q "already joined" "$work/again.txt"
else
	cat "$work/again.txt"
	exit 1
fi
echo "== ci: in a folder, with no root or service (#455)"
: >"$work/github_env"
: >"$work/github_path"
GITHUB_ENV="$work/github_env" GITHUB_PATH="$work/github_path" sh scripts/install.sh ci --dir "$work/ci" --port 17451
grep -qx "TOSKAR_URL=http://127.0.0.1:17451" "$work/github_env"
curl -fsS http://127.0.0.1:17451/api/v1/health
"$(cat "$work/github_path")/toskarctl" version | head -1
# Its own port: a second one there is refused, not started over the first.
if sh scripts/install.sh ci --dir "$work/ci2" --port 17451 >"$work/ci2.txt" 2>&1; then
	echo "a second ci on the same port should be refused"
	exit 1
fi
grep -q "already answers on port 17451" "$work/ci2.txt"
# --no-start: toskarctl only, beside the one running.
: >"$work/github_path3"
GITHUB_PATH="$work/github_path3" sh scripts/install.sh ci --dir "$work/ci3" --port 17451 --no-start
"$(cat "$work/github_path3")/toskarctl" version | head -1
echo "installer test passed"
