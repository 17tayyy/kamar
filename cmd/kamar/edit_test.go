package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

const notBacklog = "the task is running or queued: only a task of the backlog can be edited"

func TestEditRewritesATaskOfTheBacklog(t *testing.T) {
	src := source(t)
	t.Setenv("KAMAR_DATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ids := map[string]string{}
	for _, name := range []string{"backlog", "queued", "running", "done"} {
		args := []string{"add", "--repo", src, "--task", "Make it " + name}
		if name == "backlog" {
			args = append(args, "--backlog")
		}
		out, err := execute(t, args...)
		if err != nil {
			t.Fatalf("add = %q, %v", out, err)
		}
		fields := strings.Fields(out)
		ids[name] = fields[1]
	}
	k, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	k.store.Start(ids["running"])
	k.store.Start(ids["done"])
	k.store.Finish(ids["done"], store.Done, nil, "")

	if out, err := execute(t, "edit", ids["backlog"][:5], "--task", "  Make it fast  "); err != nil || out != "edited "+ids["backlog"]+"\n" {
		t.Errorf("edit = %q, %v", out, err)
	}
	if task, _ := k.store.Get(ids["backlog"]); task.Text != "Make it fast" || task.State != store.Backlog {
		t.Errorf("the edited task = %q, %s", task.Text, task.State)
	}
	file := filepath.Join(t.TempDir(), "task.md")
	os.WriteFile(file, []byte("Make it faster\nwith a cache\n"), 0o600)
	if out, err := execute(t, "edit", ids["backlog"], "--task-file", file); err != nil || out != "edited "+ids["backlog"]+"\n" {
		t.Errorf("edit --task-file = %q, %v", out, err)
	}
	if task, _ := k.store.Get(ids["backlog"]); task.Text != "Make it faster\nwith a cache" {
		t.Errorf("the task from the file = %q", task.Text)
	}
	if _, err := execute(t, "edit", ids["backlog"]); err == nil || !strings.Contains(err.Error(), "--task or --task-file") {
		t.Errorf("edit without a text: %v", err)
	}
	for _, name := range []string{"queued", "running", "done"} {
		if _, err := execute(t, "edit", ids[name], "--task", "Something else"); err == nil || err.Error() != notBacklog {
			t.Errorf("editing a %s task: %v", name, err)
		}
		if task, _ := k.store.Get(ids[name]); task.Text != "Make it "+name {
			t.Errorf("the %s task now asks %q", name, task.Text)
		}
	}
}

func TestAConnectedComputerEditsTheServersTask(t *testing.T) {
	server, here := connectedToAServer(t)
	there, _ := server.Add(store.Task{Source: "/code/api", Text: "Fix the pager", State: store.Backlog})
	queued, _ := server.Add(store.Task{Source: "/code/api", Text: "Bump the logger"})
	local, _ := here.Add(store.Task{Source: "/code/api", Text: "Only on this computer", State: store.Backlog})

	if out, err := execute(t, "edit", there.ID[:5], "--task", "Fix the pager twice"); err != nil || out != "edited "+there.ID+"\n" {
		t.Errorf("edit = %q, %v", out, err)
	}
	if task, _ := server.Get(there.ID); task.Text != "Fix the pager twice" {
		t.Errorf("the server's task = %q", task.Text)
	}
	if _, err := execute(t, "edit", queued.ID, "--task", "Something else"); err == nil || !strings.Contains(err.Error(), notBacklog) {
		t.Errorf("editing a queued task of the server: %v", err)
	}
	if out, err := execute(t, "edit", "--local", local.ID, "--task", "Only here, edited"); err != nil || out != "edited "+local.ID+"\n" {
		t.Errorf("edit --local = %q, %v", out, err)
	}
	if task, _ := here.Get(local.ID); task.Text != "Only here, edited" {
		t.Errorf("this computer's task = %q", task.Text)
	}
}
