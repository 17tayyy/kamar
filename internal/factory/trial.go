package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"text/template"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/repo"
)

// trialSlot lets one task at a time on this computer try its change end to end: each trial may start the whole
// application, and a few at once would take more memory than the computer has, and fight over its ports.
var trialSlot = make(chan struct{}, 1)

// trialTurn waits for this computer's turn to try a change end to end, and gives what ends it.
func trialTurn(ctx context.Context) (done func(), err error) {
	select {
	case trialSlot <- struct{}{}:
		return func() { <-trialSlot }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

var trialTemplate = template.Must(template.New("trial").Parse(`Your change passes its checks. Now try it end to end, as a person would. This repository says how: {{.Verify}}

- Kamar gives this trial to one task at a time on this computer, and others wait for it: be quick, start only what the change needs, and stop everything you started before you finish, containers included.
- Do not stop or touch anything you did not start, such as the user's own copy of the application. If a port or a container name you need is taken, say you could not try it and why.
- Go through the path your change touches and look at what happens. If the trial shows a problem in your change, fix it, run the lint, the type checks and the tests of what you changed, commit, and try again.
- Say what you could not try, such as what needs a secret, a service or a device you lack.
- Leave the evidence of what you saw in the folder in the environment variable KAMAR_EVIDENCE, {{.Evidence}}, beside what you left there while working, for the user and the reviewer to look at: screenshots of each state that matters (png or jpg), a short video of the walk through when the change moves on screen (webm or mp4), and a log in log.md saying what you did step by step and what you saw, with any text files beside it if they help, such as the output of a command you ran, whatever their format (txt, log, json, jsonl, csv, yaml, diff…): kamar shows each of them as plain text, html and svg too. Other binary files are not kept, a file may take {{.FileMax}} and the task {{.TaskMax}} in all. What you leave in a subfolder is moved to the folder with its path in its name, so before/run-01.txt becomes before-run-01.txt. Do not commit them.

End your reply with a line that starts with "Verified:" and says what you ran and what you saw, or "Verified: not run" and why.
`))

func trialPrompt(verify, evidence string) (string, error) {
	return execute(trialTemplate, map[string]string{"Verify": sentence(verify), "Evidence": evidence,
		"FileMax": size(EvidenceFileMax), "TaskMax": size(EvidenceTaskMax)})
}

// evidenceNote is the part of a round's prompt that tells its agent where to leave what shows its change works.
func evidenceNote(dir string) string {
	return "\nKamar keeps what you leave in the folder in the environment variable KAMAR_EVIDENCE, " + dir + ", as evidence " +
		"for the user and the reviewer: put there, without committing them, the outputs that show your change works, such " +
		"as a test run with and without it, in text files of any format, such as txt, log or jsonl (png or jpg for screenshots, " +
		"webm or mp4 for videos; other binary files are not kept). What you leave in a subfolder is " +
		"moved to the folder with its path in its name, so before/run-01.txt becomes before-run-01.txt. The folder is this " +
		"round's only, and a file may take " + size(EvidenceFileMax) + ".\n"
}

// trial has the task's agent try its change end to end, in its session, once it is this computer's turn, and stops
// what the trial left running. It says what the agent saw, the session to go on in, and whether the change moved,
// as when the trial found a problem and the agent fixed it. The agent leaves its evidence in evidence, the round's
// folder, beside what it left there while working. With since, it tries only what changed since its change was approved.
func (f Factory) trial(ctx context.Context, t Task, id string, n int, w repo.Worktree, session, evidence string, points, todo []string, since *approved) (agent.Result, string, bool, error) {
	done, err := trialTurn(ctx)
	if err != nil {
		return agent.Result{}, "", false, err
	}
	defer done()
	defer stopLeftovers(context.WithoutCancel(ctx), w.Dir)
	prompt, err := trialPrompt(t.Verify, evidence)
	if err != nil {
		return agent.Result{}, "", false, err
	}
	if since != nil {
		prompt += since.trialNote()
	}
	if len(points) > 0 {
		prompt += proofsAsk(points)
	}
	if len(todo) > 0 {
		prompt += workAsk(todo)
	}
	prompt += f.writeIn("Write your reply in %s. Write code, comments and commit messages as the repository does, whatever language that is.")
	started, _ := w.Head(ctx)
	spec := workSpec(t, session, evidence)
	spec.Prompt = prompt
	res, log, err := f.run(ctx, t, id, runName(RunVerify, n), spec, w)
	if err != nil {
		return res, log, false, err
	}
	if _, err := f.commitLeftovers(ctx, w, t); err != nil {
		return res, log, false, err
	}
	ended, _ := w.Head(ctx)
	return res, log, started != "" && ended != started, nil
}

// stopLeftovers ends what an agent left running in a task's worktree, or in those of its subagents: the Compose projects
// started from it, with their containers and volumes, and the processes still working in it.
func stopLeftovers(ctx context.Context, dir string) {
	if dir == "" {
		return
	}
	dirs := []string{dir, subtreesDir(dir)}
	stopComposeIn(ctx, dirs...)
	for _, d := range dirs {
		stopProcessesIn(d, false)
	}
}

// stopCutRound ends what a round that was cut left working in a task's worktree, its agent among them, as when the
// kamar that ran it died and they did not, and fails when something of it still runs there.
func stopCutRound(ctx context.Context, dir string) error {
	if dir == "" {
		return nil
	}
	dirs := []string{dir, subtreesDir(dir)}
	stopComposeIn(ctx, dirs...)
	for _, d := range dirs {
		if left := stopProcessesIn(d, true); len(left) > 0 {
			return fmt.Errorf("processes of the round that was cut still run in its worktree and could not be stopped: %v", left)
		}
	}
	return nil
}

// composeEnv gives what Compose starts from the worktree at dir a project of its own, whatever name the compose file
// says: with that name it would take the project another folder has running.
func composeEnv(dir string) string {
	return "COMPOSE_PROJECT_NAME=" + strings.ToLower(filepath.Base(dir))
}

// stopComposeIn takes down the Compose projects started from any of the folders, the first of them a worktree, asking
// Docker once for all of them: it is asked each time a round or a review ends. One that was there before the worktree,
// whose name what ran in it took, stays, with its data.
func stopComposeIn(ctx context.Context, dirs ...string) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "compose", "ls", "--all", "--format", "json").Output()
	var projects []struct {
		Name        string `json:"Name"`
		ConfigFiles string `json:"ConfigFiles"`
	}
	if err != nil || json.Unmarshal(out, &projects) != nil {
		return
	}
	for _, p := range projects {
		if slices.ContainsFunc(dirs, func(dir string) bool { return strings.Contains(p.ConfigFiles, dir+"/") }) && composeSince(ctx, p.Name, dirs[0]) {
			_ = exec.CommandContext(ctx, "docker", "compose", "-p", p.Name, "down", "--volumes", "--remove-orphans").Run()
		}
	}
}

// composeSince says every volume and network of a Compose project was made after the worktree at dir, whose .git git
// writes once, as it makes it. Those outlive the containers, which another folder's start replaces. What it cannot tell
// counts as there before.
func composeSince(ctx context.Context, project, dir string) bool {
	made, err := os.Stat(filepath.Join(dir, ".git"))
	if err != nil {
		return false
	}
	for kind, field := range map[string]string{"volume": "CreatedAt", "network": "Created"} {
		ids, err := exec.CommandContext(ctx, "docker", kind, "ls", "--quiet", "--filter", "label=com.docker.compose.project="+project).Output()
		if err != nil {
			return false
		}
		if len(strings.Fields(string(ids))) == 0 {
			continue
		}
		out, err := exec.CommandContext(ctx, "docker", append([]string{kind, "inspect", "--format", "{{json ." + field + "}}"}, strings.Fields(string(ids))...)...).Output()
		if err != nil {
			return false
		}
		for _, line := range strings.Fields(string(out)) {
			var at time.Time
			// Docker gives the time of a volume in whole seconds.
			if json.Unmarshal([]byte(line), &at) != nil || at.Before(made.ModTime().Truncate(time.Second)) {
				return false
			}
		}
	}
	return true
}
