package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/wong/memory/check"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/strange"
)

func (k brainKit) health() brainHealth {
	k.t.Helper()
	code, body := k.do("GET", "/api/brain/health", "")
	var v brainHealth
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("how the brain stands = %d %s", code, body)
	}
	return v
}

// until asks how the brain stands until it is as wanted.
func (k brainKit) until(what string, is func(brainHealth) bool) brainHealth {
	k.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		v := k.health()
		if is(v) {
			return v
		}
		if time.Now().After(deadline) {
			k.t.Fatalf("%s: never, and it stands %+v", what, v)
		}
	}
}

func (k brainKit) keepCheck(bc strange.BrainCheck) {
	k.t.Helper()
	data, _ := json.Marshal(bc)
	if err := k.s.Store.SetFlag("brain_check", string(data)); err != nil {
		k.t.Fatal(err)
	}
}

func TestHowTheBrainStands(t *testing.T) {
	k := setupBrain(t)
	if v := k.health(); v.At != nil || v.Notes != 0 || v.Sound != 0 || v.Off || v.Checking || v.Fixed == nil || v.Skills == nil || v.Librarian.Runs == nil || v.IdleWeeks != 8 {
		t.Errorf("with nothing in it, it stands %+v", v)
	}
	at := historyNow.AddDate(0, 0, -30)
	k.file("me/pnpm.md", brainNote("pnpm", "Use pnpm", "preference", "Always.", ""), "app", "", at)
	k.file("projects/backend/limit.md", brainNote("limit", "The limit is 20", "pitfall", "It was 10.", ""), "app", "", at)
	k.file("projects/backend/stale.md", brainNote("stale", "The old way", "decision", "No longer.", ""), "app", "", at)
	k.file("skills/skills-lock.json", `{"skills":{"find-docs":{"source":"acme/skills","sourceType":"github"}}}`, "desk", "", at)
	k.file("skills/release/SKILL.md", "---\nname: release\ndescription: Prepares a release\n---\nHow.\n", "desk", "", at)
	k.keepCheck(strange.BrainCheck{At: historyNow.Add(-time.Hour), Notes: 3,
		Findings: []check.Finding{{Note: "projects/backend/stale.md", Severity: check.Stale, Ref: "file:a.go", Message: "gone"}, {Note: "projects/backend/stale.md", Ref: "file:b.go", Message: "gone"}},
		Fixed: []strange.Fixed{
			{Finding: check.Finding{Note: "me/pnpm.md", Ref: "old", Message: "gone"}, At: historyNow.AddDate(0, 0, -8)},
			{Finding: check.Finding{Note: "me/pnpm.md", Ref: "[[x]]", Message: "links to a note that does not exist"}, At: historyNow.AddDate(0, 0, -3)},
			{Finding: check.Finding{Note: "projects/backend/limit.md", Ref: "file:c.go", Message: "gone"}, At: historyNow.AddDate(0, 0, -2)},
			{Finding: check.Finding{Note: "projects/backend/limit.md", Ref: "file:d.go", Message: "gone"}, At: historyNow.AddDate(0, 0, -1)},
			{Finding: check.Finding{Note: "projects/backend/forgotten.md", Ref: "file:e.go", Message: "gone"}, At: historyNow.AddDate(0, 0, -4)},
		}})
	v := k.health()
	if v.Notes != 3 || v.Sound != 2 || v.At == nil || !v.At.Equal(historyNow.Add(-time.Hour)) {
		t.Errorf("%d of %d agree, as of %v", v.Sound, v.Notes, v.At)
	}
	var fixed []string
	for _, f := range v.Fixed {
		fixed = append(fixed, f.Title+" "+f.Place+" "+f.Kind+" "+strings.Repeat("+", len(f.Was)))
	}
	if want := "The limit is 20 project pitfall ++, Use pnpm me preference +, forgotten project  +"; strings.Join(fixed, ", ") != want {
		t.Errorf("kamar put right %s, not %s", strings.Join(fixed, ", "), want)
	}
	if len(v.Skills) != 2 || v.Skills[0].Name != "find-docs" || v.Skills[0].Path != "" || v.Skills[1].Path != "skills/release/SKILL.md" || v.Skills[1].Description != "Prepares a release" {
		t.Errorf("the skills are %+v", v.Skills)
	}
	if err := k.s.Config.Update(func(c *config.Config) error { c.Brain.Off, c.Librarian.IdleWeeks = true, 12; return nil }); err != nil {
		t.Fatal(err)
	}
	// What it said before it was turned off is still so.
	if v := k.health(); !v.Off || v.Librarian.On || v.At == nil || v.Sound != 2 || v.IdleWeeks != 12 {
		t.Errorf("once off, it stands %+v", v)
	}
	k.exec(`ALTER TABLE brain_files RENAME TO gone`)
	k.s.brainKept.now = nil
	if code, body := k.do("GET", "/api/brain/health", ""); code != http.StatusInternalServerError || !strings.Contains(body, `"error"`) {
		t.Errorf("when it cannot be read: %d %s", code, body)
	}
}

func TestACheckOfTheBrainGoesOnWhoeverLooks(t *testing.T) {
	k := setupBrain(t)
	k.file("me/pnpm.md", brainNote("pnpm", "Use pnpm", "preference", "Always.", ""), "app", "", time.Now())
	started, goOn := make(chan struct{}, 9), make(chan struct{})
	k.s.Strange.LinearKey = func() (string, error) {
		started <- struct{}{}
		<-goOn
		return "", nil
	}
	// It answers with the check still under way, and the request that asked for it is over by then.
	if code, body := k.do("POST", "/api/brain/health/check", `{}`); code != http.StatusOK || !strings.Contains(body, `"checking":true`) {
		t.Fatalf("checking = %d %s", code, body)
	}
	<-started
	if v := k.health(); !v.Checking || v.At != nil {
		t.Errorf("while it checks, it stands %+v", v)
	}
	// Asked for again, it is the same one.
	k.do("POST", "/api/brain/health/check", `{}`)
	close(goOn)
	v := k.until("the check ends", func(v brainHealth) bool { return !v.Checking })
	if v.At == nil || v.Sound != 1 || v.Failed != "" || len(started) != 0 {
		t.Errorf("once checked, it stands %+v, with %d checks more", v, len(started))
	}

	data := k.s.Strange.Data
	file := t.TempDir() + "/file"
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	k.s.Strange.Data = file
	k.do("POST", "/api/brain/health/check", `{}`)
	if v := k.until("the check fails", func(v brainHealth) bool { return !v.Checking }); v.Failed == "" || v.At == nil {
		t.Errorf("after one that failed, it stands %+v", v)
	}
	// The page of before waits for its own check, and hears of it when it fails.
	if code, body := k.do("POST", "/api/brain/check", `{}`); code != http.StatusInternalServerError || !strings.Contains(body, `"error"`) {
		t.Errorf("a check of the page of before that fails = %d %s", code, body)
	}
	k.s.Strange.Data = data
	k.do("POST", "/api/brain/health/check", `{}`)
	if v := k.until("the check goes well again", func(v brainHealth) bool { return !v.Checking }); v.Failed != "" {
		t.Errorf("after one that went well, it stands %+v", v)
	}

	// One that went well since, whoever asked for it, leaves the failure behind.
	k.s.Strange.Data = file
	k.do("POST", "/api/brain/health/check", `{}`)
	failed := k.until("the check fails again", func(v brainHealth) bool { return !v.Checking })
	if failed.Failed == "" {
		t.Errorf("after one that failed again, it stands %+v", failed)
	}
	k.s.Strange.Data = data
	if code, body := k.do("POST", "/api/brain/check", `{}`); code != http.StatusOK {
		t.Fatalf("a check of the page of before = %d %s", code, body)
	}
	if v := k.health(); v.Failed != "" || v.At == nil || !v.At.After(*failed.At) {
		t.Errorf("after one of the page of before that went well, it stands %+v", v)
	}
	k.s.Settle()
}
