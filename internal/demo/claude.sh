#!/bin/sh
# A claude for kamar demo: it answers each of kamar's agents as Claude Code would, from a script, without network
# and without a plan. It keeps each prompt next to itself, since kamar runs it with an environment of its own.
S="$(dirname "$0")"
n=$(( $(cat "$S/runs" 2>/dev/null || echo 0) + 1 )); echo $n > "$S/runs"
case " $* " in
*" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > "$S/prompt-$n" ;;
*) cat > "$S/prompt-$n" ;;
esac
says() { printf '%s\n' '{"type":"assistant","session_id":"'"$1"'","message":{"role":"assistant","content":[{"type":"text","text":"'"$2"'"}]}}'; }
uses() { printf '%s\n' '{"type":"assistant","session_id":"'"$1"'","message":{"role":"assistant","content":[{"type":"tool_use","id":"t-'$n'","name":"'"$2"'","input":{"'"$3"'":"'"$4"'"}}]}}'; }
result() { printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"'"$2"'","session_id":"'"$1"'","num_turns":'"$3"',"total_cost_usd":0}'; }
maps='\n\nEVIDENCE MAP\n1: test-run.txt\n\nWORK MAP\n1: greet.sh:3\n2: test.sh:4\nREMOVED\n- nothing'
if grep -q "An issue was handed to kamar" "$S/prompt-$n"; then
	says plan "The issue is clear: greet.sh takes a name, and test.sh checks it."
	plan='{"verdict":"ready","why":"greet.sh greets only the world; the issue asks it to greet whoever it is given.",'
	plan=$plan'"what":["Make `greet.sh` greet the name it is given as its first argument, and the world without one","Check both greetings in `test.sh`"],'
	plan=$plan'"done_when":[{"point":"`sh greet.sh Ada` prints Hello, Ada! and `sh greet.sh` still prints Hello, world!","proof":"the output of `sh test.sh`"}],'
	plan=$plan'"out":["Greeting more than one name at once"],"decided":["Without a name, it greets the world as before"],"questions":[],"done_in":""}'
	printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"ready","session_id":"plan","num_turns":4,"total_cost_usd":0,"structured_output":'"$plan"'}'
	exit 0
fi
if grep -q "Now try it end to end" "$S/prompt-$n"; then
	uses implementer Bash command "sh greet.sh Ada; sh greet.sh"
	{
		echo "# Trying greet.sh"
		echo
		echo "1. sh greet.sh Ada printed: $(sh greet.sh Ada)"
		echo "2. sh greet.sh printed: $(sh greet.sh)"
	} > "$KAMAR_EVIDENCE/log.md"
	result implementer "I ran greet.sh with a name and without one: it greets Ada, and the world as before.$maps\nVerified: ran sh greet.sh Ada, which printed Hello, Ada!, and sh greet.sh, which printed Hello, world!" 2
	exit 0
fi
if grep -q "The work is over" "$S/prompt-$n"; then
	result implementer 'Nothing worth keeping.\n\n```json\n{\"notes\":[]}\n```' 1
	exit 0
fi
if grep -q "write the pull request's description" "$S/prompt-$n"; then
	result implementer "DESCRIPTION\ngreet.sh greets the name it is given, and the world without one.\nEND DESCRIPTION" 1
	exit 0
fi
case " $* " in
*" --json-schema "*)
	says reviewer "The change does what the task asks, and test.sh covers both greetings."
	printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"reviewed","session_id":"reviewer","num_turns":3,"total_cost_usd":0,"structured_output":{"summary":"greet.sh greets the name it is given, and test.sh checks it and the default.","findings":[]}}'
	exit 0 ;;
esac
round=$(( $(cat "$S/implemented" 2>/dev/null || echo 0) + 1 )); echo $round > "$S/implemented"
if [ "$round" = 1 ]; then
	says implementer "I will have greet.sh take a name, and check it in test.sh."
	uses implementer Edit file_path greet.sh
	cat > greet.sh <<'SCRIPT'
#!/bin/sh
# Greets the name it is given, or the world without one.
echo "Hello, ${1:-world}"
SCRIPT
	uses implementer Edit file_path test.sh
	cat > test.sh <<'SCRIPT'
#!/bin/sh
set -e
test "$(sh greet.sh)" = "Hello, world!"
test "$(sh greet.sh Ada)" = "Hello, Ada!"
echo "greet.sh greets as it should"
SCRIPT
	git add greet.sh test.sh && git commit --quiet -m "Greet the name greet.sh is given"
	result implementer "greet.sh greets the name it is given, and test.sh checks it." 6
	exit 0
fi
says implementer "The gate caught it: the greeting lost its exclamation mark. Putting it back."
uses implementer Edit file_path greet.sh
cat > greet.sh <<'SCRIPT'
#!/bin/sh
# Greets the name it is given, or the world without one.
echo "Hello, ${1:-world}!"
SCRIPT
uses implementer Bash command "sh test.sh"
sh test.sh > "$KAMAR_EVIDENCE/test-run.txt" 2>&1
git commit --quiet -am "Keep the exclamation mark of the greeting"
result implementer "Fixed: greet.sh ends its greeting with an exclamation mark again, and sh test.sh passes.$maps\nVerified: sh test.sh printed greet.sh greets as it should" 3
