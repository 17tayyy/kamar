package neutral

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const root = "../.."

func rules(t *testing.T) Rules {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, List))
	if err != nil {
		t.Fatal(err)
	}
	rs, err := Parse(data)
	if err != nil {
		t.Fatalf("%s: %v", List, err)
	}
	return rs
}

func TestTheTreeNamesNothingOfItsOwnersEnvironment(t *testing.T) {
	rs := rules(t)
	files, err := Files(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 100 {
		t.Fatalf("only %d files of the repository", len(files))
	}
	for _, f := range files {
		data, ok := Text(root, f)
		if !ok {
			continue
		}
		for _, found := range rs.Scan(f, data) {
			t.Error(found)
		}
	}
}

func TestTheFixturesOfClaudeCodeKeepNothingOfTheirRecorder(t *testing.T) {
	files, err := Files(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !strings.Contains("/"+f, "/testdata/") || !strings.HasSuffix(f, ".jsonl") {
			continue
		}
		data, ok := Text(root, f)
		if !ok {
			continue
		}
		for _, p := range FixtureProblems(f, data) {
			t.Error(p)
		}
	}
}

// Each rule of the list catches its name in the forms it has taken, and lets through the names kamar uses instead and
// its own that look alike.
func TestTheListCatchesTheOwnersNames(t *testing.T) {
	rs := rules(t)
	for _, s := range []string{
		`Machine: "PC-Casa"`, `"pc-casa:7473"`, `{"name":"Mac Book"}`, "such as MacBook",
		"https://kamar.bytay.dev", "kamar.bytay.example", "me@intake.es", "the taynet cluster", "box.tailc90e05.ts.net", "ssh 192.168.1.89",
		"remote_control: /home/tay/code", `C:\Users\tay\code`,
		`issue("INT-1", "x")`, "kamar/ab12-int-245", `[]string{"INT"}`, `Team: "INT"`, `count["INT:Me"]`, "INT's queue",
		"https://github.com/acme/intake.git", "~/Intake/api", "github.com/Intake/api", "~/code/intake",
	} {
		if got := rs.Scan("x.go", []byte(s)); len(got) == 0 {
			t.Errorf("nothing found in %q", s)
		} else if got[0].Instead == "" || !strings.Contains(got[0].String(), "instead") {
			t.Errorf("%q: %s", s, got[0])
		}
	}
	for _, s := range []string{
		`Machine: "workstation"`, "laptop", "https://kamar.example.com", "/home/user/code", "box.tail1234.ts.net", "192.168.1.20",
		`issue("ENG-1", "x")`, `Team: "ENG"`, "uint-8", "print-1", "INTERNAL", "INT64", `trap 'exit 130' INT TERM`,
		`"github.com/17tayyy/kamar/internal/intake"`, "kamar/internal/intake/plan.go", "the Linear intake", "l.intake()", "17tayyy",
	} {
		if got := rs.Scan("x.go", []byte(s)); len(got) != 0 {
			t.Errorf("%q: %v", s, got)
		}
	}
}

func TestAFindingSaysWhereAndWhatToWriteInstead(t *testing.T) {
	rs, err := Parse([]byte("# a comment\n\n(?i)\\bpc-casa\\b => workstation\nallow PC-Casa-ok\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := rs.Scan("internal/x_test.go", []byte("one\nMachine: \"PC-Casa\"\n"))
	if len(got) != 1 || got[0].String() != `internal/x_test.go:2: "PC-Casa" names the owner's environment; write workstation instead` {
		t.Errorf("found %v", got)
	}
	for _, bad := range []string{"pc-casa\n", "(pc => x\n", "allow (\n"} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestAFixtureThatKeepsItsRecorderFails(t *testing.T) {
	clean := `{"type":"system","subtype":"init","cwd":"/home/user/project","session_id":"s","tools":["Bash"],"model":"m","permissionMode":"default","claude_code_version":"2","uuid":"u","mcp_servers":[]}
{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"t","signature":""}]}}
{"type":"stream_event","event":{"delta":{"type":"signature_delta","signature":"sig"}}}
not json`
	if got := FixtureProblems("f.jsonl", []byte(clean)); len(got) != 0 {
		t.Errorf("a clean fixture: %v", got)
	}
	leaky := `{"type":"system","subtype":"init","cwd":"/home/someone/tmp/x","plugins":[{"name":"p"}],"slash_commands":["mine"],"mcp_servers":[{"name":"claude.ai Gmail"}]}
{"type":"rate_limit_event","rate_limit_info":{}}
{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"t","signature":"EqoBCkYIBxgCKkA0123456789abcdef"}]}}`
	got := strings.Join(FixtureProblems("f.jsonl", []byte(leaky)), "\n")
	for _, want := range []string{"f.jsonl:1: the init line keeps plugins, slash_commands", "f.jsonl:1: the init line names the recording user's MCP servers",
		`f.jsonl:1: the working folder "/home/someone/tmp/x"`, "f.jsonl:2: a rate_limit_event", "f.jsonl:3: a thinking signature"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}
