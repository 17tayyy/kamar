package remote

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
)

// threeComputers runs a worker on each of desk, laptop and shelf, which take the tasks of any computer in that order,
// with a Claude Code that works on, saying where in seen, until free has a file named after the task's folder.
func threeComputers(t *testing.T) (st *store.Store, tools *mcp.Server, src string, data map[string]string, free func(id string)) {
	t.Helper()
	s, st, url, token := server(t)
	s.Config = config.Fixed(config.Config{})
	src = t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	freed := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > /dev/null ;; *) cat > /dev/null ;; esac
echo '{"type":"system","subtype":"init","session_id":"s-'$$'"}'
while [ ! -e "`+freed+`/$(basename "$PWD")" ]; do sleep 0.05; done
echo "$$" >> work.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"Did it.","session_id":"s-'$$'","num_turns":1}'
`)
	data = map[string]string{"desk": t.TempDir(), "laptop": t.TempDir(), "shelf": t.TempDir()}
	tokens := map[string]string{"desk": token}
	for _, name := range []string{"laptop", "shelf"} {
		_, tok, err := st.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		tokens[name] = tok
	}
	if err := st.SetMachineOrder([]string{"desk", "laptop", "shelf"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, len(data))
	for name, dir := range data {
		w := deskWorker(url, tokens[name], dir, bin)
		w.Machine = name
		go func() { done <- w.Run(ctx) }()
	}
	t.Cleanup(func() {
		cancel()
		for range data {
			<-done
		}
	})
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		on := 0
		places, _ := st.Places(time.Now())
		for _, p := range places {
			if p.Name != store.ServerMachine && p.Free() {
				on++
			}
		}
		if on == len(data) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the computers never asked for work: %+v", places)
		}
	}
	return st, &mcp.Server{Store: st, Config: s.Config}, src, data, func(id string) {
		os.WriteFile(filepath.Join(freed, id), nil, 0o644)
	}
}

func runsOn(t *testing.T, st *store.Store, id string) store.Task {
	t.Helper()
	return waitState(t, st, id, func(t store.Task) bool {
		return t.State == store.Running && strings.Contains(string(t.Report), `"SessionID":"s-`)
	})
}

func untilEnd(t *testing.T, st *store.Store, id string) store.Task {
	t.Helper()
	return waitState(t, st, id, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running })
}

func TestThreeComputersShareTheTasksOfAnyOfThem(t *testing.T) {
	st, _, src, _, free := threeComputers(t)
	if err := st.SetMachineRepos("laptop", []string{"/src/other"}); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, want := range []string{"desk", "shelf"} {
		task, err := st.Add(store.Task{Source: src, Text: "Work", Machine: store.AnyMachine})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, task.ID)
		if got := runsOn(t, st, task.ID); got.Machine != want {
			t.Fatalf("it runs on %q, %s, not on %s", got.Machine, got.State, want)
		}
	}
	for _, id := range ids {
		free(id)
		if got := untilEnd(t, st, id); got.State != store.Done {
			t.Errorf("%s ended %s: %s", id, got.State, got.Error)
		}
	}
}

func TestARunningTaskGoesOnOnTheComputerTheUserMovesItTo(t *testing.T) {
	st, tools, src, data, free := threeComputers(t)
	task, _ := st.Add(store.Task{Source: src, Text: "Work", Machine: "desk"})
	if got := runsOn(t, st, task.ID); got.Machine != "desk" {
		t.Fatalf("it runs on %q, %s", got.Machine, got.State)
	}
	if _, err := tools.Call(context.Background(), "set_machine", json.RawMessage(`{"id":"`+task.ID+`","machine":"shelf","stop":false}`)); !errors.Is(err, store.ErrBusy) {
		t.Fatalf("set_machine without a stop, while it runs = %v", err)
	}
	if out, err := tools.Call(context.Background(), "set_machine", json.RawMessage(`{"id":"`+task.ID+`","machine":"shelf"}`)); err != nil ||
		!strings.Contains(mustJSON(out), "being stopped") {
		t.Fatalf("set_machine = %v, %v", out, err)
	}
	moved := waitState(t, st, task.ID, func(t store.Task) bool { return t.Machine == "shelf" && t.State == store.Running && !t.Moved() })
	if moved.Machine != "shelf" || moved.State != store.Running {
		t.Fatalf("it did not go on on the shelf: %s on %q", moved.State, moved.Machine)
	}
	free(task.ID)
	got := untilEnd(t, st, task.ID)
	var r factory.Report
	json.Unmarshal(got.Report, &r)
	if got.State != store.Done || got.Machine != "shelf" || !strings.HasPrefix(r.Worktree.Dir, data["shelf"]) || len(r.Rounds) != 2 ||
		!strings.HasPrefix(r.Rounds[1].Told, store.MovedOn) {
		t.Fatalf("it ended %s on %q: %s %s", got.State, got.Machine, got.Error, got.Report)
	}
	if !strings.HasPrefix(store.MovedOn, factory.MovedOn) {
		t.Error("the factory does not know kamar's reply for a task the user moved")
	}

	// Done, what the user says next runs where they say.
	if _, err := tools.Call(context.Background(), "set_machine", json.RawMessage(`{"id":"`+task.ID+`","machine":"laptop"}`)); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Get(task.ID); got.Machine != "shelf" || got.Next != "laptop" {
		t.Errorf("before its next round it is on %q, next %q", got.Machine, got.Next)
	}
	if _, err := tools.Call(context.Background(), "answer_task", json.RawMessage(`{"id":"`+task.ID+`","answer":"One more."}`)); err != nil {
		t.Fatal(err)
	}
	got = untilEnd(t, st, task.ID)
	json.Unmarshal(got.Report, &r)
	if got.State != store.Done || got.Machine != "laptop" || !strings.HasPrefix(r.Worktree.Dir, data["laptop"]) || r.Last().Told != "One more." {
		t.Errorf("its next round ended %s on %q: %s", got.State, got.Machine, got.Error)
	}
}

func TestATaskWhoseComputerWentOffBeforeItsFirstReportGoesOnOnAnother(t *testing.T) {
	st, tools, src, data, free := threeComputers(t)
	attic, _, err := st.AddDevice("attic")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMachine(attic.ID, "attic", 1); err != nil {
		t.Fatal(err)
	}
	task, _ := st.Add(store.Task{Source: src, Text: "Work", Machine: "attic"})
	// Its computer goes off twice before its agent starts: kamar has it start anew there only once.
	for range 2 {
		if _, ok, err := st.ClaimFor("attic", attic.ID); !ok || err != nil {
			t.Fatalf("the attic took nothing: %v", err)
		}
		if n, err := st.Lapse(-time.Minute); n != 1 || err != nil {
			t.Fatalf("Lapse = %d, %v", n, err)
		}
	}
	// Its agent never started, so kamar has nothing to have it go on from, and it started anew already: it waits for a person.
	if got, _ := st.Get(task.ID); got.State != store.NeedsHuman || !strings.Contains(string(got.Report), `"do":"look"`) {
		t.Fatalf("with its computer off it is %s with %s", got.State, got.Report)
	}
	free(task.ID)
	for _, call := range [][2]string{{"set_machine", `{"id":"` + task.ID + `","machine":"laptop"}`}, {"answer_task", `{"id":"` + task.ID + `","answer":"Go on there."}`}} {
		if _, err := tools.Call(context.Background(), call[0], json.RawMessage(call[1])); err != nil {
			t.Fatalf("%s: %v", call[0], err)
		}
	}
	got := untilEnd(t, st, task.ID)
	var r factory.Report
	json.Unmarshal(got.Report, &r)
	if got.State != store.Done || got.Machine != "laptop" || !strings.HasPrefix(r.Worktree.Dir, data["laptop"]) || len(r.Rounds) != 1 || r.Rounds[0].Told != "Go on there." {
		t.Fatalf("it ended %s on %q: %s %s", got.State, got.Machine, got.Error, got.Report)
	}
}
