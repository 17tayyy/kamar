package factory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/exetest"
)

func TestADayIsWrittenOfItsWorksAlone(t *testing.T) {
	dir := t.TempDir()
	got, bin := filepath.Join(dir, "prompt"), filepath.Join(dir, "claude")
	answer := `{"headline":"El buscador y los precios.","summary":"El buscador encuentra más.",` +
		`"projects":[{"name":"api","headline":"El buscador","summary":"Encuentra más."},{"name":"other","headline":"x","summary":"x"},{"name":"web","headline":"Precios","summary":"Una página nueva."}],` +
		`"topics":[{"name":"Buscador","works":[1,3,1,9]},{"name":"Más buscador","works":[1]},{"name":"Precios","works":[2]}],` +
		`"works":[{"n":1,"title":"El buscador entiende las tildes.","says":"También en plural."},{"n":1,"title":"Otra vez","says":""},{"n":7,"title":"No está","says":""}]}`
	exetest.Write(t, bin, "#!/bin/sh\ncat > "+got+"\necho \"$@\" > "+got+".args\n"+
		`echo '{"type":"result","subtype":"success","is_error":false,"result":"x","session_id":"r","num_turns":1,"structured_output":`+answer+"}'\n")
	f := Factory{Runner: agent.Runner{Binary: bin}, Language: func() string { return "español" }}
	day, err := f.WriteDay(context.Background(), DayInput{Day: "2026-12-30", Else: []string{"Released v2 of acme/api"}, Works: []DayWork{
		{Key: "task:1", Project: "api", Ended: "merged", Title: "feat: accents in the search", Says: "The search takes\naccents."},
		{Key: "pull:2", Project: "web", Ended: "merged", Title: "feat: prices"}, {Key: "task:3", Project: "web", Ended: "did not work out", Title: "Search of the web"}}})
	if err != nil {
		t.Fatal(err)
	}
	if day.Headline != "El buscador y los precios" || day.Summary != "El buscador encuentra más." || day.Language != "español" || day.Written.IsZero() {
		t.Errorf("it says %+v", day)
	}
	// Each topic is of one project and each work in one of them, and there is nothing of what the day does not have.
	if got, want := fmt.Sprint(day.Topics), "[{Buscador [task:1]} {Buscador [task:3]} {Precios [pull:2]}]"; got != want {
		t.Errorf("the topics are %s, not %s", got, want)
	}
	if got, want := fmt.Sprint(day.Works), "[{task:1 El buscador entiende las tildes También en plural.}]"; got != want {
		t.Errorf("the works are %s, not %s", got, want)
	}
	if got, want := fmt.Sprint(day.Projects), "[{api El buscador Encuentra más.} {web Precios Una página nueva.}]"; got != want {
		t.Errorf("the projects are %s, not %s", got, want)
	}
	prompt, _ := os.ReadFile(got)
	for _, want := range []string{"finished on 2026-12-30", "1. [api] merged: feat: accents in the search\nThe search takes accents.", "3. [web] did not work out", "- Released v2 of acme/api", "in español"} {
		if !strings.Contains(string(prompt), want) {
			t.Errorf("the prompt lacks %q:\n%s", want, prompt)
		}
	}
	if args, _ := os.ReadFile(got + ".args"); !strings.Contains(string(args), "--tools  ") && !strings.Contains(string(args), "--tools --") {
		t.Errorf("its run had tools: %s", args)
	}
	one, err := f.WriteDay(context.Background(), DayInput{Day: "2026-12-30", Works: []DayWork{{Key: "task:1", Project: "api", Ended: "merged", Title: "x"}}})
	if want := "[{api El buscador y los precios El buscador encuentra más.}]"; err != nil || fmt.Sprint(one.Projects) != want {
		t.Errorf("a day of one project says of it %v, %v", one.Projects, err)
	}
	if _, err := f.WriteDay(context.Background(), DayInput{Day: "2026-12-30"}); err == nil {
		t.Error("a day with no works was written")
	}
}
