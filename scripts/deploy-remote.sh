#!/bin/sh
# deploy-remote.sh runs on kamar's server for make deploy, from the folder it uploads it and the binaries to.
# It runs kamar as the user of the kamar service, with that service's data folder.
# kamar goes where the service starts it from, the path of its ExecStart, unless KAMAR_DEPLOY_BIN says where.
# KAMAR_DEPLOY_PROC, for the tests, stands in for /proc.
set -eu

dir=$(cd "$(dirname "$0")" && pwd)
service=kamar
proc=${KAMAR_DEPLOY_PROC:-/proc}

fail() {
	printf 'deploy on %s: %s\n' "$(hostname)" "$*" >&2
	exit 1
}

user=$(systemctl show -p User --value "$service")
[ -n "$user" ] || user=root

bin=${KAMAR_DEPLOY_BIN:-}
if [ -z "$bin" ]; then
	exec_start=$(systemctl show -p ExecStart --value "$service" || true)
	# It reads as { path=/home/kamar/.local/bin/kamar ; argv[]=... ; ... }.
	bin=$(printf '%s\n' "$exec_start" | sed -n 's/^{ path=\([^ ;]*\) ;.*/\1/p' | head -n 1)
	case $bin in
	/*) ;;
	*) fail "cannot tell where $service starts kamar from: systemctl show -p ExecStart --value $service says \"$exec_start\"; look at its ExecStart with systemctl cat $service, or set KAMAR_DEPLOY_BIN to the path of kamar there: nothing done" ;;
	esac
fi
# An ExecStart such as /usr/bin/env kamar serve names another program, which must not be replaced.
[ "$(basename "$bin")" = kamar ] || fail "$bin is not kamar, so it is not replaced: set KAMAR_DEPLOY_BIN to the path of kamar there: nothing done"

# The service's own HOME, KAMAR_DATA and XDG_DATA_HOME, read from the running process when there is one, so that
# kamar here opens the database the service does.
service_env() {
	pid=$(systemctl show -p MainPID --value "$service")
	if [ "${pid:-0}" -gt 0 ]; then
		sudo cat "$proc/$pid/environ" | tr '\0' '\n'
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

# kamar creates an empty database where it finds none, so the folder is checked before anything runs kamar: a folder
# that came out wrong would otherwise look like a server with no tasks, and get the binaries of dist.
data=$(as_service sh -c 'printf %s "${KAMAR_DATA:-${XDG_DATA_HOME:-$HOME/.local/share}/kamar}"')
sudo test -f "$data/kamar.db" || fail "the data folder of $service came out as $data, which has no kamar.db: nothing done"

case "${1:-}" in
check)
	now=$(running)
	if [ -n "$now" ]; then
		printf 'running now:\n%s\n' "$now"
		exit 3
	fi
	;;
paused)
	# Exits with 0 when the queue is paused already, and with 4 when it is not.
	now=$(as_service "$bin" pause --status) || fail "$bin cannot say whether the queue is paused"
	case $now in
	"paused since"*) printf 'the queue is %s, and stays paused after the deploy\n' "$now" ;;
	"not paused") exit 4 ;;
	*) fail "$bin pause --status said \"$now\"" ;;
	esac
	;;
pause-and-wait | wait)
	if [ "$1" = pause-and-wait ]; then
		as_service "$bin" pause
		# A worker may have claimed a task just before the pause; give its claim a moment to land.
		sleep "${KAMAR_DEPLOY_SETTLE:-5}"
	fi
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
	# Tasks may have started during the build; with the queue paused none can, and check is not asked for.
	if [ "${3:-}" = check ]; then
		now=$(running)
		if [ -n "$now" ]; then
			printf 'running now:\n%s\n' "$now"
			exit 3
		fi
	fi
	# Owned by the service's user, so that kamar serve can replace it when it updates itself, but only in a folder of
	# its own: in another, such as /usr/local/bin, it could not replace it anyway, and whoever runs kamar there would
	# run what that user wrote.
	if [ "$(sudo stat -c %U "$(dirname "$bin")")" = "$user" ]; then
		sudo install -o "$user" -g "$group" -m 755 "$dir/kamar-linux-amd64" "$bin" || fail "installing $bin"
	else
		sudo install -m 755 "$dir/kamar-linux-amd64" "$bin" || fail "installing $bin"
		printf '%s\n' "$bin stays root's, since its folder is not $user's: kamar cannot update itself there"
	fi
	sudo install -d -o "$user" -g "$group" -m 755 "$data/dist" || fail "making $data/dist"
	for f in "$dir"/dist/*; do
		sudo install -o "$user" -g "$group" -m 755 "$f" "$data/dist/" || fail "installing $f in $data/dist"
	done
	sudo systemctl restart "$service" || fail "restarting $service"
	sleep "${KAMAR_DEPLOY_SETTLE:-5}"
	systemctl is-active --quiet "$service" || fail "$service is not active after the restart: sudo journalctl -u $service says why"
	# What runs is checked, not the file just installed, which the service might not start.
	pid=$(systemctl show -p MainPID --value "$service")
	[ "${pid:-0}" -gt 0 ] || fail "$service has no main process after the restart: sudo journalctl -u $service says why"
	exe=$(sudo readlink "$proc/$pid/exe" || true)
	got=$(as_service "$proc/$pid/exe" version) || fail "the process of $service, $pid, from ${exe:-$proc/$pid/exe}, cannot say its version"
	[ "$got" = "kamar $version" ] || fail "$service runs $got from ${exe:-$proc/$pid/exe}, not kamar $version, which went to $bin: look at its ExecStart with systemctl cat $service"
	printf '%s is active and runs kamar %s\n' "$service" "$version"
	;;
*)
	fail "usage: deploy-remote.sh check | paused | pause-and-wait | wait | resume | install <version> [check]"
	;;
esac
