// Package wslkamar has the shell lines with which the app runs kamar in WSL, wherever it is installed there.
package wslkamar

// find leaves in k the kamar of WSL, as kamar.sh of kamar's plugin finds it.
const find = `k=$(cat "${XDG_STATE_HOME:-$HOME/.local/state}/kamar/program" 2>/dev/null); [ -f "$k" ] && [ -x "$k" ] || k=$(command -v kamar) || k=$HOME/.local/bin/kamar; `

// Installed ends well when kamar is in WSL.
const Installed = find + `test -x "$k"`

// Run runs kamar with the arguments that follow it.
const Run = find + `exec "$k" `

// Worker, State, Drain and Wait run kamar worker, ask the one that runs how it goes and to stop once its tasks end, and
// wait for it to end. With KAMAR_NOTICE_LINES the worker hands its system notifications to the app, which shows them as Kamar.
const (
	Worker = find + `KAMAR_NOTICE_LINES=1 exec "$k" worker`
	State  = Run + `worker state`
	Drain  = Run + `worker drain`
	Wait   = Run + `worker wait`
)

// Hold runs until its input ends, and does nothing.
const Hold = `exec cat >/dev/null`

// Signal sends sig, a number, to the kamar worker that runs in WSL, which keeps its pid in worker.json.
func Signal(sig string) string {
	return `p=$(sed -n 's/.*"pid":\([0-9][0-9]*\).*/\1/p' "${XDG_STATE_HOME:-$HOME/.local/state}/kamar/worker.json" 2>/dev/null); ` +
		`[ -z "$p" ] || ! tr '\0' ' ' <"/proc/$p/cmdline" 2>/dev/null | grep -q ' worker ' || kill -` + sig + ` "$p"; true`
}
