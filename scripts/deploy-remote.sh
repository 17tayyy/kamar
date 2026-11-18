#!/bin/sh
# deploy-remote.sh runs on kamar's server for make deploy, from the folder it uploads it and the binaries to.
# It runs kamar as the user of the kamar service, with that service's data folder.
# KAMAR_DEPLOY_BIN, for the tests, is where kamar goes instead of /usr/local/bin/kamar.
set -eu

dir=$(cd "$(dirname "$0")" && pwd)
service=kamar
bin=${KAMAR_DEPLOY_BIN:-/usr/local/bin/kamar}

fail() {
	printf 'deploy on %s: %s\n' "$(hostname)" "$*" >&2
	exit 1
}

user=$(systemctl show -p User --value "$service")
[ -n "$user" ] || user=root

# The service's own HOME, KAMAR_DATA and XDG_DATA_HOME, read from the running process when there is one, so that
# kamar here opens the database the service does.
service_env() {
	pid=$(systemctl show -p MainPID --value "$service")
	if [ "${pid:-0}" -gt 0 ]; then
		sudo cat "/proc/$pid/environ" | tr '\0' '\n'
	else
		systemctl show -p Environment --value "$service" | tr ' ' '\n'
	fi | grep -E '^(HOME|KAMAR_DATA|XDG_DATA_HOME)=' || true
}
env=$(service_env)

as_service() {
	# shellcheck disable=SC2086 # one KEY=value a word
	sudo -u "$user" -H env $env "$@"
}

running() {
	as_service "$bin" tasks --running || fail "$bin cannot list the running tasks; look at them with kamar tasks, and deploy with FORCE=1 if none runs"
}

case "${1:-}" in
check)
	now=$(running)
	if [ -n "$now" ]; then
		printf 'running now:\n%s\n' "$now"
		exit 3
	fi
	;;
pause-and-wait)
	as_service "$bin" pause
	# A worker may have claimed a task just before the pause; give its claim a moment to land.
	sleep "${KAMAR_DEPLOY_SETTLE:-5}"
	while :; do
		now=$(running)
		[ -n "$now" ] || break
		printf 'waiting for:\n%s\n' "$now"
		sleep "${KAMAR_DEPLOY_POLL:-30}"
	done
	;;
resume)
	as_service "$bin" resume
	;;
install)
	version=${2:?the version}
	group=$(id -gn "$user")
	data=$(as_service sh -c 'printf %s "${KAMAR_DATA:-${XDG_DATA_HOME:-$HOME/.local/share}/kamar}"')
	sudo install -m 755 "$dir/kamar-linux-amd64" "$bin" || fail "installing $bin"
	sudo install -d -o "$user" -g "$group" -m 755 "$data/dist" || fail "making $data/dist"
	for f in "$dir"/dist/*; do
		sudo install -o "$user" -g "$group" -m 755 "$f" "$data/dist/" || fail "installing $f in $data/dist"
	done
	sudo systemctl restart "$service" || fail "restarting $service"
	sleep "${KAMAR_DEPLOY_SETTLE:-5}"
	systemctl is-active --quiet "$service" || fail "$service is not active after the restart: sudo journalctl -u $service says why"
	got=$("$bin" version)
	[ "$got" = "kamar $version" ] || fail "$bin version says \"$got\", not kamar $version"
	printf '%s is active and runs kamar %s\n' "$service" "$version"
	;;
*)
	fail "usage: deploy-remote.sh check | pause-and-wait | resume | install <version>"
	;;
esac
