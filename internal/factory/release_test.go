package factory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/repo"
)

func TestAReleaseIsWrittenAsAWhole(t *testing.T) {
	dir := t.TempDir()
	got := filepath.Join(dir, "prompt")
	bin := filepath.Join(dir, "claude")
	exetest.Write(t, bin, `#!/bin/sh
cat > `+got+`
echo "$@" > `+got+`.args
echo '{"type":"result","subtype":"success","is_error":false,"result":"x","session_id":"r","num_turns":1,"structured_output":{"headline":"Un widget más seguro","summary":"s","groups":[{"title":"Seguridad","items":["#7 firma la identidad"]}],"risks":[{"level":"high","what":"widgets viejos","pull":7},{"level":"medium","what":"el CSV","pull":8},{"level":"low","what":"algo"}]}}'
`)
	f := Factory{Runner: agent.Runner{Binary: bin}, Language: func() string { return "español" }}
	n, err := f.ReleaseNotes(context.Background(), ReleaseInput{Repo: "acme/api", Name: "v1.1.0", Previous: "v1.0.0", At: time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC),
		Pulls: []ReleasePull{{Number: 7, Title: "fix(widget): sign", Author: "ada", Summary: "Trusts signed data only.", Why: "An audit.", Risks: []string{"high: old widgets"}},
			{Number: 8, Title: "feat(reports): CSV", Author: "bo", Body: "Adds an export."}}})
	if err != nil || n.Headline != "Un widget más seguro" || len(n.Groups) != 1 || n.Language != "español" || n.Written.IsZero() {
		t.Fatalf("notes = %+v, %v", n, err)
	}
	// #8 has no risks, as one kamar's reviewer approved: the notes give none of it, nor any of no pull request.
	if len(n.Risks) != 1 || n.Risks[0] != (ReleaseRisk{Level: "high", What: "widgets viejos", Pull: 7}) {
		t.Errorf("risks = %+v", n.Risks)
	}
	prompt, _ := os.ReadFile(got)
	args, _ := os.ReadFile(got + ".args")
	for _, want := range []string{"release v1.1.0 of acme/api, the one after v1.0.0, on 2026-11-16", `#7 "fix(widget): sign", by ada`, "Trusts signed data only.",
		"Why: An audit.", "Risks: high: old widgets", "Its description: Adds an export.", "in español"} {
		if !strings.Contains(string(prompt), want) {
			t.Errorf("the prompt lacks %q:\n%s", want, prompt)
		}
	}
	if !strings.Contains(string(args), "--tools  ") && !strings.Contains(string(args), "--tools --") {
		t.Errorf("the notes run had tools: %s", args)
	}
	if _, err := f.ReleaseNotes(context.Background(), ReleaseInput{Repo: "acme/api", Name: "v2"}); err != ErrNoPulls {
		t.Errorf("a release without pull requests: %v", err)
	}
}

func TestAReleaseWithoutPullRequestsIsWrittenFromItsCommits(t *testing.T) {
	dir := t.TempDir()
	got := filepath.Join(dir, "prompt")
	bin := filepath.Join(dir, "claude")
	exetest.Write(t, bin, `#!/bin/sh
cat > `+got+`
echo '{"type":"result","subtype":"success","is_error":false,"result":"x","session_id":"r","num_turns":1,"structured_output":{"headline":"h","summary":"s","groups":[],"risks":[]}}'
`)
	f := Factory{Runner: agent.Runner{Binary: bin}}
	_, err := f.ReleaseNotes(context.Background(), ReleaseInput{Repo: "acme/web", Name: "v1.4.1", At: time.Now(),
		Commits: []repo.Commit{{SHA: "abc1234", Author: "ana", Subject: "feat: pricing page", Body: "With the new plans."}}})
	prompt, _ := os.ReadFile(got)
	for _, want := range []string{"These commits went out together, with no pull requests", "abc1234 feat: pricing page (ana)", "With the new plans.", "with no commit ids"} {
		if err != nil || !strings.Contains(string(prompt), want) {
			t.Errorf("the prompt lacks %q (%v):\n%s", want, err, prompt)
		}
	}
}
