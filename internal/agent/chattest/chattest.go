// Package chattest is a claude for tests of conversations: it reads stream-json from its input, a line at a time,
// and answers as Claude Code does, by what each message says.
package chattest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// script answers each message by a word in it: LIST lists the files with Bash, ASK asks for Bash's permission first
// and says how it was answered, PLAN asks to leave plan mode with ExitPlanMode, QUESTION asks with AskUserQuestion and says what the user chose, SLOW writes a little and waits for what comes next, which an interrupt stops,
// DELEGATE writes a line of plan.txt and has a subagent of a call to Agent write sub.txt with Bash, saying what it did,
// APART leaves a subagent in the background, of a call to Agent too, which never ends,
// BACKGROUND ends its turn and, once there is a file called wake next to it, starts another by itself, which waits for
// what comes next as SLOW does, and CRASH ends with an error. Anything else gets "Hello" in two fragments. It says it takes the command /review when asked for its commands,
// takes any model but nope, late only once there is a file called wake next to it, which is when it refuses late-nope too,
// and any effort but xhigh, and says
// so as Claude Code does. It keeps its arguments, input and pid next
// to itself, and runs in its own folder, since kamar gives it no environment of the test's.
const script = `#!/bin/sh
dir="$(dirname "$0")"
{ for a in "$@"; do printf '%s\n' "$a"; done; echo ---; } >> "$dir/args"
env | grep '^CLAUDE_CODE_' | sort > "$dir/env"
echo $$ >> "$dir/pids"
pwd > "$dir/pwd"
session=s-new
prev=
model=claude-fake-1
effort=medium
late=
for a in "$@"; do
  [ "$prev" = "--resume" ] && session="$a"
  [ "$prev" = "--effort" ] && effort="$a"
  prev="$a"
done
emit() { printf '%s\n' "$1"; }
delta() { emit '{"type":"stream_event","session_id":"'$session'","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"'"$1"'"}}}'; }
text() { emit '{"type":"assistant","session_id":"'$session'","message":{"role":"assistant","content":[{"type":"text","text":"'"$1"'"}]}}'; }
init() { emit '{"type":"system","subtype":"init","session_id":"'$session'","model":"'$model'","fast_mode_state":"off"}'; }
answer() { emit '{"type":"control_response","response":{"subtype":"'$1'","request_id":"'$(printf '%s' "$line" | sed 's/.*"request_id":"\([^"]*\)".*/\1/')'",'"$2"'}}'; }
slow() {
  delta "Working"
  IFS= read -r next
  printf '%s\n' "$next" >> "$dir/stdin"
  case "$next" in
  *'"interrupt"'*)
    id=$(printf '%s' "$next" | sed 's/.*"request_id":"\([^"]*\)".*/\1/')
    emit '{"type":"control_response","response":{"subtype":"success","request_id":"'$id'","response":{}}}'
    emit '{"type":"user","session_id":"'$session'","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}'
    result error_during_execution ;;
  *)
    text "Done slowly."
    result ;;
  esac
}
result() { emit '{"type":"result","subtype":"'"${1:-success}"'","is_error":false,"result":"","session_id":"'$session'","num_turns":1,"total_cost_usd":0.25,"usage":{"input_tokens":3,"output_tokens":7}}'; }
while IFS= read -r line; do
  printf '%s\n' "$line" >> "$dir/stdin"
  case "$line" in
  *'"type":"user"'*) ;;
  *'"initialize"'*)
    emit '{"type":"control_response","response":{"subtype":"success","request_id":"kamar-commands","response":{"commands":[{"name":"review","description":"Review a change","argumentHint":"[n]"}]}}}'
    continue ;;
  *'"set_permission_mode"'*)
    case "$line" in
    *bypassPermissions*) answer error '"error":"Cannot set permission mode to bypassPermissions"' ;;
    *) answer success '"response":{}' ;;
    esac
    continue ;;
  *'"set_model"'*)
    asked=$(printf '%s' "$line" | sed 's/.*"model":"\([^"]*\)".*/\1/')
    if [ "$asked" = nope ]; then
      answer error '"error":"Model '"'nope'"' not found"'
      continue
    fi
    if [ "$asked" = late ]; then
      late=1
      { while [ ! -e "$dir/wake" ]; do sleep 0.01; done; answer success '"response":{"model":"claude-late-1"}'; } &
      continue
    fi
    if [ "$asked" = late-nope ]; then
      { while [ ! -e "$dir/wake" ]; do sleep 0.01; done; answer error '"error":"Model '"'late-nope'"' not found"'; } &
      continue
    fi
    model="claude-$asked-1"
    emit '{"type":"user","session_id":"'$session'","isReplay":true,"message":{"role":"user","content":"<local-command-stdout>Set model to \u0060'$asked' ('$model')\u0060</local-command-stdout>"},"local_command_run":{"command":"model","args":"'$asked'"}}'
    answer success '"response":{"model":"'$model'"}'
    continue ;;
  *'"apply_flag_settings"'*)
    case "$line" in
    *'"fastMode"'*) ;;
    *'"effortLevel":null'*) effort=medium ;;
    *'"xhigh"'*) ;;
    *) effort=$(printf '%s' "$line" | sed 's/.*"effortLevel":"\([^"]*\)".*/\1/') ;;
    esac
    answer success '"response":{}'
    continue ;;
  *'"get_settings"'*)
    if [ -n "$late" ] && [ -e "$dir/wake" ]; then model=claude-late-1 late=; fi
    answer success '"response":{"applied":{"model":"'$model'","effort":"'$effort'","advisor":null}}'
    continue ;;
  *) continue ;;
  esac
  init
  case "$line" in
  *LIST*)
    emit '{"type":"assistant","session_id":"'$session'","message":{"role":"assistant","content":[{"type":"thinking","thinking":"I will list them."}]}}'
    emit '{"type":"assistant","session_id":"'$session'","message":{"role":"assistant","content":[{"type":"tool_use","id":"t-1","name":"Bash","input":{"command":"ls"}}]}}'
    emit '{"type":"user","session_id":"'$session'","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t-1","content":"'"$(ls | tr '\n' ' ')"'","is_error":false}]}}'
    text "Listed."
    result ;;
  *QUESTION*)
    q='{"questions":[{"question":"Which way?","header":"Way","options":[{"label":"Left (Recommended)","description":"The short one"},{"label":"Right","description":"The long one"}],"multiSelect":false}]}'
    emit '{"type":"assistant","session_id":"'$session'","message":{"role":"assistant","content":[{"type":"tool_use","id":"t-3","name":"AskUserQuestion","input":'"$q"'}]}}'
    emit '{"type":"control_request","request_id":"q-1","request":{"subtype":"can_use_tool","tool_name":"AskUserQuestion","input":'"$q"',"tool_use_id":"t-3"}}'
    IFS= read -r answer
    printf '%s\n' "$answer" >> "$dir/stdin"
    chose=$(printf '%s' "$answer" | sed -n 's/.*"answers":{"Which way?":"\([^"]*\)".*/\1/p')
    case "$answer" in
    *'"behavior":"allow"'*)
      emit '{"type":"user","session_id":"'$session'","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t-3","content":"Answered: '"$chose"'","is_error":false}]}}'
      text "Going $chose." ;;
    *)
      emit '{"type":"user","session_id":"'$session'","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t-3","content":"declined","is_error":true}]}}'
      text "Not asked then." ;;
    esac
    result ;;
  *PLAN*)
    emit '{"type":"assistant","session_id":"'$session'","message":{"role":"assistant","content":[{"type":"tool_use","id":"t-4","name":"ExitPlanMode","input":{"plan":"1. Do it"}}]}}'
    emit '{"type":"control_request","request_id":"p-2","request":{"subtype":"can_use_tool","tool_name":"ExitPlanMode","input":{"plan":"1. Do it"},"tool_use_id":"t-4"}}'
    IFS= read -r answer
    printf '%s\n' "$answer" >> "$dir/stdin"
    text "Planned."
    result ;;
  *ASK*)
    emit '{"type":"assistant","session_id":"'$session'","message":{"role":"assistant","content":[{"type":"tool_use","id":"t-2","name":"Bash","input":{"command":"touch made.txt"}}]}}'
    emit '{"type":"control_request","request_id":"p-1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"touch made.txt"},"permission_suggestions":[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"touch made.txt"}],"behavior":"allow","destination":"localSettings"}],"tool_use_id":"t-2"}}'
    IFS= read -r answer
    printf '%s\n' "$answer" >> "$dir/stdin"
    case "$answer" in
    *'"behavior":"allow"'*)
      touch made.txt
      emit '{"type":"user","session_id":"'$session'","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t-2","content":"","is_error":false}]}}'
      text "Made it." ;;
    *)
      emit '{"type":"user","session_id":"'$session'","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t-2","content":"denied","is_error":true}]}}'
      text "I was not let." ;;
    esac
    result ;;
  *DELEGATE*)
    echo "a step" >> plan.txt
    emit '{"type":"assistant","parent_tool_use_id":null,"session_id":"'$session'","message":{"role":"assistant","content":[{"type":"tool_use","id":"a-1","name":"Agent","input":{"description":"Write sub.txt","subagent_type":"general-purpose","prompt":"Write it"}}]}}'
    emit '{"type":"user","parent_tool_use_id":"a-1","session_id":"'$session'","message":{"role":"user","content":[{"type":"text","text":"Write it"}]}}'
    emit '{"type":"assistant","parent_tool_use_id":"a-1","session_id":"'$session'","message":{"role":"assistant","content":[{"type":"tool_use","id":"b-1","name":"Bash","input":{"command":"echo sub > sub.txt"}}]}}'
    echo sub > sub.txt
    emit '{"type":"user","parent_tool_use_id":"a-1","session_id":"'$session'","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"b-1","content":"","is_error":false}]}}'
    emit '{"type":"assistant","parent_tool_use_id":"a-1","session_id":"'$session'","message":{"role":"assistant","content":[{"type":"text","text":"Wrote sub.txt."}]}}'
    emit '{"type":"user","parent_tool_use_id":null,"session_id":"'$session'","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"a-1","content":[{"type":"text","text":"Wrote sub.txt."}],"is_error":false}]}}'
    text "Delegated."
    result ;;
  *APART*)
    emit '{"type":"assistant","parent_tool_use_id":null,"session_id":"'$session'","message":{"role":"assistant","content":[{"type":"tool_use","id":"a-2","name":"Agent","input":{"description":"Look around","subagent_type":"Explore","prompt":"Look","run_in_background":true}}]}}'
    emit '{"type":"system","subtype":"task_started","session_id":"'$session'","tool_use_id":"a-2","task_type":"local_agent","is_backgrounded":true}'
    emit '{"type":"user","parent_tool_use_id":null,"session_id":"'$session'","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"a-2","content":"Launched.","is_error":false}]}}'
    text "It goes on."
    result ;;
  *SLOW*)
    slow ;;
  *BACKGROUND*)
    text "Left it running."
    result
    while [ ! -e "$dir/wake" ]; do sleep 0.01; done
    init
    slow ;;
  *CRASH*)
    echo "it broke" >&2
    exit 3 ;;
  *)
    delta "Hel"
    delta "lo"
    text "Hello"
    result ;;
  esac
done
`

// Claude is a claude that answers as script says, in a folder of its own, which it returns too.
func Claude(t testing.TB) (bin, dir string) {
	t.Helper()
	dir = t.TempDir()
	bin = filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, dir
}

// SlowToEnd has the claude in dir, once its input ends, keep a file called ending there and wait for one called end
// before it ends, as Claude Code takes its time to.
func SlowToEnd(t testing.TB, dir string) {
	t.Helper()
	bin := filepath.Join(dir, "claude")
	data, err := os.ReadFile(bin)
	if err == nil {
		err = os.WriteFile(bin, append(data, "touch \"$dir/ending\"\nwhile [ ! -e \"$dir/end\" ]; do sleep 0.01; done\n"...), 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// Read is what the claude in dir kept in its file name: args, stdin, pwd or pids.
func Read(t testing.TB, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

// Runs are the arguments of each time the claude in dir was started.
func Runs(t testing.TB, dir string) [][]string {
	var out [][]string
	for _, run := range strings.Split(Read(t, dir, "args"), "---\n") {
		if run = strings.TrimSpace(run); run != "" {
			out = append(out, strings.Split(run, "\n"))
		}
	}
	return out
}

// Eventually waits up to five seconds for ok.
func Eventually(t testing.TB, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("waited 5s for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// GitGate has git stop from now on as it starts the command given, until open is called; looking says it got there.
func GitGate(t testing.TB, command string) (looking func() bool, open func()) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	gate := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" %[3]s \"*) : > %[1]s/looking; while [ ! -e %[1]s/go ]; do sleep 0.01; done ;; esac\nexec %[2]s \"$@\"\n", gate, git, command)
	if err := os.WriteFile(filepath.Join(gate, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", gate+string(os.PathListSeparator)+os.Getenv("PATH"))
	open = func() { _ = os.WriteFile(filepath.Join(gate, "go"), nil, 0o644) }
	t.Cleanup(open)
	return func() bool { _, err := os.Stat(filepath.Join(gate, "looking")); return err == nil }, open
}
