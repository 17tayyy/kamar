package account_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/vault"
)

// recorder is a claude that leaves how it was started beside it, and answers as a run that cost usd.
const recorder = `#!/bin/sh
here="$(dirname "$0")"
for a in "$@"; do printf '%s\n' "$a"; done > "$here/args"
env > "$here/env"
cat > /dev/null
echo '{"type":"result","subtype":"success","result":"ok","session_id":"s-1","total_cost_usd":0.25}'
`

// environment is what the claude beside dir was started with, without what every shell adds.
func environment(t *testing.T, dir string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "env"))
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for line := range strings.Lines(string(raw)) {
		if name, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			env[name] = value
		}
	}
	return env
}

// accountVars are the variables that choose the account of a Claude Code and of its provider.
func accountVars(env map[string]string) map[string]string {
	out := map[string]string{}
	for name, value := range env {
		for _, p := range []string{"ANTHROPIC_", "CLAUDE_", "AWS_", "GOOGLE_", "GCLOUD_", "CLOUD_ML_", "VERTEX_"} {
			if strings.HasPrefix(name, p) {
				out[name] = value
			}
		}
	}
	return out
}

// TestEachKindOfAccountStartsClaudeCodeWithItsOwn starts Claude Code with each kind of account, in a run whose
// environment names other accounts: the arguments are the same for all, and of the account it gets only its own.
func TestEachKindOfAccountStartsClaudeCodeWithItsOwn(t *testing.T) {
	// What a repository's secrets may have, which must not change the account.
	run := []string{"API_TOKEN=repo", "ANTHROPIC_API_KEY=repo", "CLAUDE_CODE_USE_BEDROCK=repo", "AWS_REGION=repo", "AWS_ACCESS_KEY_ID=repo",
		"AWS_SECRET_ACCESS_KEY=repo", "GOOGLE_CLOUD_PROJECT=repo", "GOOGLE_APPLICATION_CREDENTIALS=repo"}
	repoAWS := map[string]string{"AWS_REGION": "repo", "AWS_ACCESS_KEY_ID": "repo", "AWS_SECRET_ACCESS_KEY": "repo"}
	repoGoogle := map[string]string{"GOOGLE_CLOUD_PROJECT": "repo", "GOOGLE_APPLICATION_CREDENTIALS": "repo"}
	with := func(ms ...map[string]string) map[string]string {
		out := map[string]string{}
		for _, m := range ms {
			for k, v := range m {
				out[k] = v
			}
		}
		return out
	}
	var args []string
	for _, c := range []struct {
		name string
		paid *account.Paid
		want func(dir string) map[string]string
	}{
		{"a subscription", nil, func(string) map[string]string { return with(repoAWS, repoGoogle) }},
		{"an API key", &account.Paid{Kind: account.APIKey, Secrets: map[string]string{account.AnthropicKey: "sk-test"}},
			func(string) map[string]string {
				return with(repoAWS, repoGoogle, map[string]string{"ANTHROPIC_API_KEY": "sk-test"})
			}},
		{"Bedrock with its key", &account.Paid{Kind: account.Bedrock, Region: "us-east-1", Secrets: map[string]string{account.BedrockKey: "bedrock-test"}},
			func(string) map[string]string {
				return with(repoAWS, repoGoogle, map[string]string{"CLAUDE_CODE_USE_BEDROCK": "1", "AWS_REGION": "us-east-1", "AWS_BEARER_TOKEN_BEDROCK": "bedrock-test"})
			}},
		{"Bedrock with an access key", &account.Paid{Kind: account.Bedrock, Region: "eu-west-1",
			Secrets: map[string]string{account.AWSKeyID: "id-test", account.AWSSecretKey: "secret-test"}},
			func(string) map[string]string {
				return with(repoGoogle, map[string]string{"CLAUDE_CODE_USE_BEDROCK": "1", "AWS_REGION": "eu-west-1", "AWS_ACCESS_KEY_ID": "id-test", "AWS_SECRET_ACCESS_KEY": "secret-test"})
			}},
		{"Bedrock with a profile", &account.Paid{Kind: account.Bedrock, Region: "eu-west-1", Profile: "claude"},
			func(string) map[string]string {
				return with(repoGoogle, map[string]string{"CLAUDE_CODE_USE_BEDROCK": "1", "AWS_REGION": "eu-west-1", "AWS_PROFILE": "claude"})
			}},
		{"Vertex", &account.Paid{Kind: account.Vertex, Region: "global", Project: "my-project", Secrets: map[string]string{account.VertexKey: `{"type":"service_account"}`}},
			func(dir string) map[string]string {
				return with(repoAWS, map[string]string{"CLAUDE_CODE_USE_VERTEX": "1", "CLOUD_ML_REGION": "global", "ANTHROPIC_VERTEX_PROJECT_ID": "my-project",
					"GOOGLE_APPLICATION_CREDENTIALS": filepath.Join(dir, "kamar-vertex-key.json")})
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			// The session that started kamar has its own account, which must reach no run.
			t.Setenv("ANTHROPIC_API_KEY", "of-the-session")
			bin, dir := filepath.Join(home, "claude"), filepath.Join(home, ".claude-other")
			write(t, bin, recorder)
			os.Chmod(bin, 0o700)
			write(t, filepath.Join(dir, ".claude.json"), "{}")
			t.Cleanup(func() { account.UsePaid(nil) })
			if c.paid != nil {
				p := *c.paid
				p.Folder = "~/.claude-other"
				if err := account.UsePaid([]account.Paid{p}); err != nil {
					t.Fatal(err)
				}
			}
			want := c.want(dir)
			want["CLAUDE_CONFIG_DIR"] = dir
			check := func(how string) {
				t.Helper()
				env := environment(t, home)
				got := accountVars(env)
				for name, value := range want {
					if got[name] != value {
						t.Errorf("%s: %s = %q, want %q", how, name, got[name], value)
					}
				}
				for name := range got {
					if _, ok := want[name]; !ok && !strings.HasPrefix(name, "CLAUDE_CODE_FORWARD") && name != "CLAUDE_CODE_ENABLE_TODO_TOOLS" {
						t.Errorf("%s: the run got %s", how, name)
					}
				}
				if env["API_TOKEN"] != "repo" {
					t.Errorf("%s: the run lost the repository's secrets", how)
				}
			}
			// The tasks' account is the folder kamar itself runs with.
			if _, err := account.UseForTasks(dir); err != nil {
				t.Fatal(err)
			}
			if _, err := (agent.Runner{Binary: bin}).Run(context.Background(), agent.Spec{Dir: home, Prompt: "x", Model: "opus", Env: run}); err != nil {
				t.Fatal(err)
			}
			check("a task")
			raw, _ := os.ReadFile(filepath.Join(home, "args"))
			got := strings.Fields(string(raw))
			if !slices.Contains(got, "-p") || slices.Contains(got, "--bare") {
				t.Errorf("args = %q", got)
			}
			if args == nil {
				args = got
			} else if !slices.Equal(got, args) {
				t.Errorf("args = %q, want those of a subscription, %q", got, args)
			}

			v, err := agent.StartChat(bin, agent.Chat{Dir: home, ConfigDir: dir, Env: run}, nil)
			if err != nil {
				t.Fatal(err)
			}
			v.Close()
			<-v.Done()
			check("a conversation")
			// With another folder, a run gets nothing of the account.
			if _, err := (agent.Runner{Binary: bin, ConfigDir: filepath.Join(home, ".claude")}).Run(context.Background(), agent.Spec{Dir: home, Prompt: "x"}); err != nil {
				t.Fatal(err)
			}
			if got := accountVars(environment(t, home)); len(got) != 0 {
				t.Errorf("a run with another account got %q", got)
			}
		})
	}
}

// withVertex has kamar know an account on Vertex in a home folder of the test's own, and gives where its key is.
func withVertex(t *testing.T) (home, key string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Cleanup(func() { account.UsePaid(nil) })
	if err := account.UsePaid([]account.Paid{{Folder: "~/.claude-vertex", Kind: account.Vertex, Region: "global", Project: "p",
		Secrets: map[string]string{account.VertexKey: `{"type":"service_account"}`}}}); err != nil {
		t.Fatal(err)
	}
	return home, filepath.Join(home, ".claude-vertex", "kamar-vertex-key.json")
}

func there(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestTheKeyOfVertexIsReadableOnlyByTheUser(t *testing.T) {
	_, key := withVertex(t)
	st, err := os.Stat(key)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the key: %v, %v", st, err)
	}
	account.UsePaid(nil)
	if there(key) {
		t.Error("the key of an account the computer no longer runs with stayed")
	}
}

// TestTheKeyOfVertexStaysWhileARunReadsIt takes the account off in the middle of a run with it: Claude Code reads the
// key again as it goes, and once it ended the Keeper removes it.
func TestTheKeyOfVertexStaysWhileARunReadsIt(t *testing.T) {
	home, key := withVertex(t)
	bin := filepath.Join(home, "claude")
	write(t, bin, `#!/bin/sh
cat > /dev/null
touch "$HOME/started"
while [ ! -e "$HOME/go" ]; do sleep 0.01; done
cat "$GOOGLE_APPLICATION_CREDENTIALS" > "$HOME/read"
echo '{"type":"result","subtype":"success","result":"ok","session_id":"s-1"}'
`)
	os.Chmod(bin, 0o700)
	ran := make(chan error, 1)
	go func() {
		_, err := (agent.Runner{Binary: bin, ConfigDir: filepath.Dir(key)}).Run(context.Background(), agent.Spec{Dir: home, Prompt: "x"})
		ran <- err
	}()
	for i := 0; !there(filepath.Join(home, "started")); i++ {
		if i > 1000 {
			t.Fatal("the run did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	account.UsePaid(nil)
	write(t, filepath.Join(home, "go"), "")
	if err := <-ran; err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(home, "read")); !strings.Contains(string(raw), "service_account") {
		t.Errorf("the run read %q as its key", raw)
	}
	var r reports
	k := &account.Keeper{Bin: bin, Data: filepath.Join(home, "data"), Tell: r.tell, Look: 5 * time.Millisecond}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx) }()
	defer func() { stop(); <-done }()
	for i := 0; there(key); i++ {
		if i > 1000 {
			t.Fatal("the key stayed once nothing ran with it")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestTheKeyOfVertexStaysWhileAnotherKamarRunsWithIt has another kamar of the computer, as kamar run, go with the
// account this one leaves: its next steps need the key, which goes once that kamar ends.
func TestTheKeyOfVertexStaysWhileAnotherKamarRunsWithIt(t *testing.T) {
	vertex := []account.Paid{{Folder: "~/.claude-vertex", Kind: account.Vertex, Region: "global", Project: "p",
		Secrets: map[string]string{account.VertexKey: `{"type":"service_account"}`}}}
	if os.Getenv("KAMAR_TEST_HOLDS_KEY") != "" {
		if err := account.UsePaid(vertex); err != nil {
			t.Fatal(err)
		}
		fmt.Println("holds it")
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	if runtime.GOOS == "windows" {
		t.Skip("no lock there")
	}
	_, key := withVertex(t)
	other := exec.Command(os.Args[0], "-test.run=^TestTheKeyOfVertexStaysWhileAnotherKamarRunsWithIt$")
	other.Env = append(os.Environ(), "KAMAR_TEST_HOLDS_KEY=1")
	in, err := other.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := other.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "holds it\n" {
		t.Fatalf("the other kamar said %q, %v", line, err)
	}
	account.UsePaid(nil)
	if !there(key) {
		t.Error("the key went while another kamar runs with it")
	}
	// Nor does a kamar that starts meanwhile take it for one left behind.
	account.StartOver()
	account.UsePaid(nil)
	if !there(key) {
		t.Error("a kamar that started took the key another runs with")
	}
	in.Close()
	if err := other.Wait(); err != nil {
		t.Fatal(err)
	}
	account.UsePaid(nil)
	if there(key) {
		t.Error("the key stayed once no kamar runs with it")
	}
}

func TestAKeyOfVertexTheKamarBeforeLeftGoes(t *testing.T) {
	home, key := withVertex(t)
	other := filepath.Join(home, "vertex", "kamar-vertex-key.json")
	write(t, other, "{}")
	account.StartOver()
	if err := account.UsePaid(nil); err != nil {
		t.Fatal(err)
	}
	if there(key) || there(other) {
		t.Errorf("a key no account has stayed: %v, %v", there(key), there(other))
	}
}

func TestAnAccountPaidByUseSaysWhatIsWrongWithIt(t *testing.T) {
	for _, c := range []struct {
		p    account.Paid
		says string
	}{
		{account.Paid{Folder: "~/.claude", Kind: account.APIKey}, "Claude Code's own folder"},
		{account.Paid{Folder: "claude-api", Kind: account.APIKey}, "whole path"},
		{account.Paid{Folder: "~/.claude-x", Kind: "foundry"}, "api_key, bedrock, vertex"},
		{account.Paid{Folder: "~/.claude-x", Kind: account.Bedrock}, "region"},
		{account.Paid{Folder: "~/.claude-x", Kind: account.Vertex, Region: "global"}, "project"},
		{account.Paid{Folder: "~/.claude-x", Kind: account.Bedrock, Region: "us-east-1\nX=1"}, "region"},
	} {
		if err := c.p.Check(); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%+v: %v, want %q", c.p, err, c.says)
		}
	}
	if err := account.UsePaid([]account.Paid{{Folder: "~/.claude-x", Kind: account.APIKey}}); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Errorf("an account with no key: %v", err)
	}
}

// TestTheKeeperTellsWhatAnAccountPaidByUseSpends has the account counted in money, a session that goes on only once,
// and never asked for a plan.
func TestTheKeeperTellsWhatAnAccountPaidByUseSpends(t *testing.T) {
	home, bin := setup(t)
	t.Cleanup(func() { account.UsePaid(nil); agent.OnSpent = nil })
	if err := account.UsePaid([]account.Paid{{Folder: "~/.claude-api", Kind: account.APIKey, Secrets: map[string]string{account.AnthropicKey: "sk-test"}}}); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(home, "data")
	account.CountSpent(data, func(line string) { t.Error(line) })
	agent.OnSpent("~/.claude-tasks", "s-1", 1)
	agent.OnSpent("~/.claude-api", "s-1", 1.5)
	agent.OnSpent("~/.claude-api", "s-2", 0.25)
	agent.OnSpent("~/.claude-api", "s-2", 0.75)
	var r reports
	k := &account.Keeper{Bin: bin, Data: data, Tell: r.tell, Look: 5 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go k.Run(ctx)
	got := r.wait(t, "the accounts", func(r account.Report) bool { return r.Accounts != nil && len(r.Accounts.Known) == 2 })
	i := slices.IndexFunc(got.Accounts.Known, func(k account.Known) bool { return k.Folder == "~/.claude-api" })
	if i < 0 {
		t.Fatalf("known = %+v", got.Accounts.Known)
	}
	api := got.Accounts.Known[i]
	if api.Kind != account.APIKey || !api.SignedIn || api.Usage != nil {
		t.Errorf("the API key: %+v", api)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude-api", "asked")); err == nil {
		t.Error("an account paid by use was asked for its plan")
	}
	if sub := got.Accounts.Known[1-i]; sub.Kind != "" || sub.Usage == nil {
		t.Errorf("the subscription: %+v", sub)
	}

	if spent := got.Accounts.Spent["~/.claude-api"]; spent.MonthUSD != 1.25 || spent.TotalUSD != 1.25 {
		t.Errorf("the API key spent %+v", spent)
	}

	// What a run spends later is told without reading the accounts again.
	agent.OnSpent("~/.claude-api", "s-3", 2)
	got = r.wait(t, "what the run spent", func(r account.Report) bool { return r.Accounts.Spent["~/.claude-api"].MonthUSD == 3.25 })
	if len(got.Accounts.Known) != 2 || got.TasksUsage != nil || slices.ContainsFunc(got.Accounts.Known, func(k account.Known) bool { return k.Usage != nil }) {
		t.Errorf("what was spent came with a plan's usage read before: %+v", got)
	}
	if asked, _ := os.ReadFile(filepath.Join(home, ".claude-tasks", "asked")); strings.Count(string(asked), "\n") != 1 {
		t.Errorf("the subscription's plan was read %d times", strings.Count(string(asked), "\n"))
	}
}

// TestEveryKamarHereCountsInOneFile has several kamars of one computer, as kamar run beside kamar serve, count at once.
func TestEveryKamarHereCountsInOneFile(t *testing.T) {
	const each = 40
	if data := os.Getenv("KAMAR_TEST_SPENDS"); data != "" {
		if err := account.UsePaid([]account.Paid{{Folder: "~/.claude-api", Kind: account.APIKey, Secrets: map[string]string{account.AnthropicKey: "sk-test"}}}); err != nil {
			t.Fatal(err)
		}
		account.CountSpent(data, func(line string) { t.Error(line) })
		for i := range each {
			agent.OnSpent("~/.claude-api", fmt.Sprintf("s-%d-%d", os.Getpid(), i), 1)
		}
		return
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Cleanup(func() { account.UsePaid(nil) })
	data := filepath.Join(home, "data")
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			cmd := exec.Command(os.Args[0], "-test.run=^TestEveryKamarHereCountsInOneFile$")
			cmd.Env = append(os.Environ(), "KAMAR_TEST_SPENDS="+data)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
	all.Wait()
	raw, err := os.ReadFile(filepath.Join(data, "claude-spent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), `"s-`); n != 4*each {
		t.Errorf("%d of %d sessions were counted", n, 4*each)
	}
}

// TestTheKeeperNoticesClaudeNoLongerReadsTheSubscription has claude -p answer as it does in its bare mode, with an
// account still signed in.
func TestTheKeeperNoticesClaudeNoLongerReadsTheSubscription(t *testing.T) {
	home, bin := setup(t)
	write(t, bin, strings.Replace(fakeClaude, `read -r prompt`,
		`cat "`+bareUsage(t)+`"; exit 0`, 1))
	var r reports
	said := make(chan string, 10)
	k := &account.Keeper{Bin: bin, Data: filepath.Join(home, "data"), Tell: r.tell, Say: func(line string) { said <- line }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go k.Run(ctx)
	got := r.wait(t, "the accounts", func(r account.Report) bool { return r.Accounts != nil && len(r.Accounts.Known) == 1 })
	if known := got.Accounts.Known[0]; !known.Unread || known.Usage != nil {
		t.Errorf("known = %+v", known)
	}
	if line := <-said; !strings.Contains(line, account.PlanUnread) {
		t.Errorf("said %q", line)
	}
}

// bareUsage is the file with what the real claude -p --bare answers to /usage.
func bareUsage(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "agent", "testdata", "usage-bare.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// TestARunSignedOutHasThePlanReadAtOnce has Claude Code change right after a reading that counts for 15 minutes: the
// first run that says nobody is signed in has the plan read again then, and no task starts until that is told.
func TestARunSignedOutHasThePlanReadAtOnce(t *testing.T) {
	home, bin := setup(t)
	write(t, bin, strings.Replace(fakeClaude, `read -r prompt`,
		`[ ! -f "$HOME/bare" ] || { [ ! -f "$HOME/slow" ] || sleep 0.3; cat "`+bareUsage(t)+`"; exit 0; }
	read -r prompt`, 1))
	var r reports
	k := &account.Keeper{Bin: bin, Data: filepath.Join(home, "data"), Tell: r.tell, Look: 5 * time.Millisecond}
	if !k.Unsure() {
		t.Error("a task may start before the first reading")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	known := func(unread bool) func(account.Report) bool {
		return func(r account.Report) bool {
			return r.Accounts != nil && len(r.Accounts.Known) == 1 && r.Accounts.Known[0].Unread == unread
		}
	}
	sure := func() {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); k.Unsure(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("no task may start although the accounts were told")
			}
		}
	}
	if got := r.wait(t, "the plan", known(false)); got.Accounts.Known[0].Usage == nil {
		t.Errorf("known = %+v", got.Accounts.Known)
	}
	sure()

	write(t, filepath.Join(home, "slow"), "")
	write(t, filepath.Join(home, "bare"), "")
	k.Doubt("~/.claude-tasks")
	if !k.Unsure() {
		t.Error("a task may start before the plan is read again")
	}
	r.wait(t, "a plan claude -p no longer reads", known(true))
	sure()

	if err := os.Remove(filepath.Join(home, "bare")); err != nil {
		t.Fatal(err)
	}
	k.Wake()
	r.wait(t, "the plan once claude -p reads it", known(false))
}

// TestASubscriptionThatUsageDoesNotKnowIsUnread has claude auth status say who is signed in while claude -p answers,
// to /usage too, that nobody is: the account is told as not read, once, and the tasks of other accounts may start.
func TestASubscriptionThatUsageDoesNotKnowIsUnread(t *testing.T) {
	home, bin := setup(t)
	signedOut, err := filepath.Abs(filepath.Join("..", "agent", "testdata", "signed-out.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, bin, strings.Replace(fakeClaude, `read -r prompt`, `[ "$1" != --version ] || { echo 2.1.354; exit; }
	echo x >> "$HOME/asked"; cat "`+signedOut+`"; exit 1`, 1))
	var r reports
	k := &account.Keeper{Bin: bin, Data: filepath.Join(home, "data"), Tell: r.tell, Look: 5 * time.Millisecond}
	agent.OnSignedOut = k.Doubt
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done; agent.OnSignedOut = nil })
	got := r.wait(t, "the account", func(r account.Report) bool { return r.Accounts != nil && len(r.Accounts.Known) == 1 })
	if known := got.Accounts.Known[0]; !known.Unread || !known.SignedIn {
		t.Errorf("known = %+v", known)
	}
	time.Sleep(300 * time.Millisecond)
	if asked, _ := os.ReadFile(filepath.Join(home, "asked")); k.Unsure() || strings.Count(string(asked), "x") != 1 {
		t.Errorf("no task may start: %v, after the plan was asked for %d times", k.Unsure(), strings.Count(string(asked), "x"))
	}
}

// TestTheKeysOfTheAccountsAreHidden has every key given here hidden, those of accounts already gone too, and the lines
// of Vertex's, which a log has escaped.
func TestTheKeysOfTheAccountsAreHidden(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(func() { account.UsePaid(nil) })
	for _, key := range []string{"sk-hide-1", "sk-hide-2"} {
		if err := account.UsePaid([]account.Paid{
			{Folder: "~/.claude-api", Kind: account.APIKey, Secrets: map[string]string{account.AnthropicKey: key}},
			{Folder: "~/.claude-vertex", Kind: account.Vertex, Region: "global", Project: "p", Secrets: map[string]string{
				account.VertexKey: `{"private_key":"-----BEGIN PRIVATE KEY-----\nMIIhideme1\nMIIhideme2\n-----END PRIVATE KEY-----\n"}`}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	account.UsePaid(nil)
	hide := account.Hide(map[string]string{"TOKEN": "repo-value"})
	text := vault.Redact(`{"text":"sk-hide-1 sk-hide-2 repo-value \\\"-----BEGIN PRIVATE KEY-----\\\\nMIIhideme1\\\\nMIIhideme2\\\\n"}`, hide)
	for _, value := range []string{"sk-hide", "MIIhideme", "repo-value"} {
		if strings.Contains(text, value) {
			t.Errorf("%s is shown: %s", value, text)
		}
	}
	if !strings.Contains(text, "[secret TOKEN]") || !json.Valid([]byte(text)) {
		t.Errorf("hidden as %s", text)
	}
}

// TestARunSignedOutHasAPlanKamarStoppedReadingReadAgain has kamar's server stop the readings of a plan whose /usage it
// cannot read: a run there that says nobody is signed in has it read all the same, to know whether that is why.
func TestARunSignedOutHasAPlanKamarStoppedReadingReadAgain(t *testing.T) {
	home, bin := setup(t)
	write(t, filepath.Join(home, ".claude-tasks", "odd"), "")
	asked := func() int {
		said, _ := os.ReadFile(filepath.Join(home, ".claude-tasks", "asked"))
		return strings.Count(string(said), "/usage")
	}
	var r reports
	k := &account.Keeper{Bin: bin, Data: filepath.Join(home, "data"), Tell: r.tell, Every: 20 * time.Millisecond, Look: 5 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	r.wait(t, "a plan kamar cannot read", func(r account.Report) bool { return len(r.Unread) == 1 })
	k.StopReading([]string{"~/.claude-tasks"})
	r.wait(t, "a report with that plan left alone", func(r account.Report) bool { return r.Accounts != nil && len(r.Unread) == 0 })
	before := asked()
	r.wait(t, "another", func(r account.Report) bool { return r.Accounts != nil })
	if n := asked(); n != before {
		t.Fatalf("the plan was asked for %d times more", n-before)
	}
	k.Doubt("~/.claude-tasks")
	r.wait(t, "the plan asked for again", func(r account.Report) bool { return len(r.Unread) == 1 })
}
