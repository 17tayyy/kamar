#!/bin/sh
# make deploy: builds kamar from a clean tree and installs it on the server KAMAR_DEPLOY_SSH names, without cutting the
# tasks that run. WAIT=1 pauses the queue and waits for them instead of refusing; FORCE=1 skips looking at them.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
dest=${KAMAR_DEPLOY_SSH:-}
wait=${WAIT:-}
force=${FORCE:-}
step=""
paused=""
remote_dir=""

say() { printf '%s\n' "$*"; }
fail() {
	say "deploy: $*" >&2
	exit 1
}
begin() {
	step=$1
	say "==> $step"
}

tty=""
if [ -t 0 ]; then
	tty="-t"
fi
# remote runs an action of deploy-remote.sh on the server, with a terminal when there is one for sudo to ask on.
remote() {
	ssh $tty "$dest" sh "$remote_dir/deploy-remote.sh" "$@"
}

busy="tasks are running, and deploying would cut them: wait for them, or run make deploy WAIT=1 to pause the queue and deploy once they end"
refuse_running() {
	case $1 in
	0) ;;
	3) fail "$busy" ;;
	*) exit "$1" ;;
	esac
}

finish() {
	status=$?
	trap - EXIT INT TERM
	if [ -n "$paused" ]; then
		say "==> resuming the queue"
		if ! remote resume; then
			say "deploy: the queue is still paused on $dest: run kamar resume there" >&2
			status=1
		fi
	fi
	if [ -n "$remote_dir" ]; then
		ssh "$dest" rm -rf "$remote_dir" || true
	fi
	if [ "$status" -ne 0 ] && [ -n "$step" ]; then
		say "deploy: failed at: $step" >&2
	fi
	exit "$status"
}
trap finish EXIT
trap 'exit 130' INT TERM

if [ -z "$dest" ]; then
	fail "KAMAR_DEPLOY_SSH is not set: set it to the ssh destination of kamar's server, as in KAMAR_DEPLOY_SSH=user@host make deploy"
fi

begin "checking the tree is committed"
dirty=$(git status --porcelain)
if [ -n "$dirty" ]; then
	say "$dirty" >&2
	fail "the tree has uncommitted changes: commit or drop them first"
fi
version=$(git describe --always --dirty --exclude='*')

# The checks' whole output goes to a file under build/, which git ignores, besides the terminal, so that what failed
# is still there once the terminal is gone.
mkdir -p build/deploy
checks="$(pwd)/build/deploy/checks-$(date -u +%Y%m%dT%H%M%SZ)-$version.log"
: >"$checks"
# check runs a check, with its output in $checks too, and on failure says which tests failed and where the output is.
check() {
	begin "$*"
	say "==> $*" >>"$checks"
	code="$checks.status"
	{
		status=0
		"$@" 2>&1 || status=$?
		echo "$status" >"$code"
	} | tee -a "$checks"
	status=$(cat "$code")
	rm -f "$code"
	[ "$status" -eq 0 ] && return 0
	failed=$(grep -e '--- FAIL' "$checks" || true)
	if [ -z "$failed" ]; then
		failed=$(grep -e '^FAIL' "$checks" || true)
	fi
	if [ -n "$failed" ]; then
		say "deploy: $* failed:" >&2
		say "$failed" >&2
	fi
	fail "$* failed; its whole output is in $checks"
}
check go vet ./...
check go test ./...

begin "copying the deploy helper to $dest"
remote_dir=$(ssh "$dest" mktemp -d /tmp/kamar-deploy.XXXXXX)
[ -n "$remote_dir" ] || fail "ssh $dest made no folder to upload to"
scp -q "$here/deploy-remote.sh" "$dest:$remote_dir/"

if [ -n "$force" ]; then
	say "==> FORCE=1: not looking at the running tasks"
elif [ -n "$wait" ]; then
	begin "pausing the queue and waiting for the running tasks"
	# paused exits with 4 when the queue is not paused; only then does the deploy pause it, and resume it at the end.
	status=0
	remote paused || status=$?
	case $status in
	0) ;;
	4) paused=1 ;;
	*) exit "$status" ;;
	esac
	if [ -n "$paused" ]; then
		remote pause-and-wait
	else
		remote wait
	fi
else
	begin "looking for running tasks"
	# check exits with 3 when tasks run; its output is not captured, so that sudo can ask for a password.
	status=0
	remote check || status=$?
	refuse_running "$status"
fi

begin "make server"
make server VERSION="$version"
for f in build/kamar-linux-amd64 build/dist/*; do
	[ -f "$f" ] || fail "make server did not leave $f"
done

begin "uploading the binaries to $dest"
scp -q -r build/kamar-linux-amd64 build/dist "$dest:$remote_dir/"

begin "installing and restarting kamar on $dest"
# Without WAIT or FORCE, install looks at the tasks again, since some may have started while make server ran.
recheck=""
if [ -z "$force" ] && [ -z "$wait" ]; then
	recheck=check
fi
status=0
remote install "$version" $recheck || status=$?
refuse_running "$status"

step=""
say "deployed kamar $version to $dest"
