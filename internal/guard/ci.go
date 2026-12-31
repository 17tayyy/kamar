package guard

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// When the CI of a repository's main branch goes red, the guard runs again once the jobs that failed. If they pass, the
// failure was flaky: it keeps that in its history, with the tests that failed when the log names them. If they fail
// again, it makes the task to fix it, with the log and the commit that broke it. When GitHub did not start the CI for
// the account's billing, main is not broken: it only tells.

// incident is what a CI guard keeps of a red main branch while it goes: Since is when it went red, as the watcher keeps
// it, Key the first red commit after the last green one, and Runs the runs it ran again.
type incident struct {
	Key       string    `json:"key"`
	Since     time.Time `json:"since"`
	Done      bool      `json:"done,omitempty"`
	Runs      []int64   `json:"runs,omitempty"`
	Workflows []string  `json:"workflows,omitempty"`
	Tests     []string  `json:"tests,omitempty"`
	SHA       string    `json:"sha,omitempty"`
	Message   string    `json:"message,omitempty"`
	Green     string    `json:"green,omitempty"`
	URL       string    `json:"url,omitempty"`
	At        time.Time `json:"at"`
}

// rerunWait is how long a guard waits for the jobs it ran again before it takes them for still failing.
const rerunWait = 6 * time.Hour

// logTail is how much of the end of a failed job's log a task carries.
const logTail = 6000

func incidentFlag(guard, name string) string { return "guard-ci:" + guard + ":" + name }

func (r *Runner) ci(ctx context.Context, g store.Guard, now time.Time) error {
	var errs []string
	for _, rp := range r.repos(g) {
		if r.GitHub == nil {
			break
		}
		gr, client, err := r.GitHub(ctx, rp.Source)
		if err != nil {
			continue
		}
		if err := r.ciOf(ctx, g, rp.Source, gr, client, now); err != nil {
			errs = append(errs, gr.String()+": "+err.Error())
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

func (r *Runner) ciOf(ctx context.Context, g store.Guard, source string, gr github.Repo, client github.Client, now time.Time) error {
	name := gr.String()
	ci, ok, err := r.Store.BranchCIOf(name)
	if err != nil {
		return err
	}
	flag := incidentFlag(g.ID, name)
	var inc incident
	if raw, _, err := r.Store.Flag(flag); err != nil {
		return err
	} else if raw != "" {
		_ = json.Unmarshal([]byte(raw), &inc)
	}
	failing := ok && ci.State == "failing"
	switch {
	case inc.Key != "" && !inc.Done:
		// A commit after the one that broke it passing means main is green again, whatever the old runs say.
		fixed := ok && ci.State == "passing" && ci.Green != "" && ci.Green != inc.Green
		return r.afterRerun(ctx, g, source, name, gr, client, &inc, fixed, now)
	case inc.Key != "" && failing && ci.Since.Equal(inc.Since):
		return nil
	case !failing:
		if inc.Key != "" {
			return r.Store.SetFlag(flag, "")
		}
		return nil
	}
	runs, err := client.Runs(ctx, gr, ci.Branch)
	if err != nil {
		return err
	}
	failed := latestFailed(runs, ci.Branch)
	if len(failed) == 0 {
		return nil
	}
	first := firstRed(runs, ci.Branch, ci.Green)
	inc = incident{Key: "ci:" + name + ":" + first.SHA, Since: ci.Since, SHA: first.SHA, Message: firstLine(first.HeadCommit.Message),
		Green: ci.Green, URL: failed[0].URL, At: now}
	for _, f := range failed {
		inc.Runs, inc.Workflows = append(inc.Runs, f.ID), append(inc.Workflows, f.Workflow)
	}
	if seen, err := r.Store.GuardSaw(g.ID, inc.Key); err != nil {
		return err
	} else if seen {
		inc.Done = true
		return r.keep(flag, inc)
	}
	jobs, logs := r.failedJobs(ctx, client, gr, failed)
	if why := notStarted(ctx, client, gr, jobs); why != "" {
		inc.Done = true
		_, _, err := r.fire(g, store.GuardRun{Repo: name, Key: inc.Key, Outcome: store.GuardBilling, Subject: strings.Join(inc.Workflows, ", "),
			Detail: why, URL: inc.URL}, nil, now)
		if err != nil {
			return err
		}
		return r.keep(flag, inc)
	}
	inc.Tests = failedTests(strings.Join(logs, "\n"))
	if g.Start == store.Notify {
		inc.Done = true
		_, _, err := r.fire(g, store.GuardRun{Repo: name, Key: inc.Key, Outcome: store.GuardTold, Subject: strings.Join(inc.Workflows, ", "),
			Detail: strings.Join(inc.Tests, ", "), URL: inc.URL}, nil, now)
		if err != nil {
			return err
		}
		return r.keep(flag, inc)
	}
	// Only the runs GitHub ran again are waited for: none runs again twice, nor are its logs read again each pass.
	var rerun []int64
	var rerr error
	for _, f := range failed {
		if rerr = client.RerunFailed(ctx, gr, f.ID); rerr != nil {
			break
		}
		rerun = append(rerun, f.ID)
	}
	inc.Runs = rerun
	if len(rerun) == 0 {
		inc.Done = true
		if _, _, err := r.fire(g, store.GuardRun{Repo: name, Key: inc.Key, Outcome: store.GuardTold, Subject: strings.Join(inc.Workflows, ", "),
			Detail: strings.Join(inc.Tests, ", "), URL: inc.URL}, nil, now); err != nil {
			return err
		}
	} else {
		r.say("guard %s: the CI of %s on %s failed; it runs again the jobs that failed", g.Name, ci.Branch, name)
	}
	if err := r.keep(flag, inc); err != nil {
		return err
	}
	return rerr
}

func (r *Runner) keep(flag string, inc incident) error {
	data, err := json.Marshal(inc)
	if err != nil {
		return err
	}
	return r.Store.SetFlag(flag, string(data))
}

// afterRerun looks at the runs a guard ran again: flaky when they all passed, a task to fix when one failed again. One
// that another push cancelled says nothing: how main goes is up to the newer runs, once one of them ends.
func (r *Runner) afterRerun(ctx context.Context, g store.Guard, source, name string, gr github.Repo, client github.Client, inc *incident, fixed bool, now time.Time) error {
	flag := incidentFlag(g.ID, name)
	var again []github.Run
	replaced := 0
	for _, id := range inc.Runs {
		run, err := client.Run(ctx, gr, id)
		if err != nil {
			return err
		}
		if run.Status != "completed" {
			if now.Sub(inc.At) < rerunWait {
				return nil
			}
			again = append(again, run)
			continue
		}
		if run.Conclusion == "cancelled" {
			runs, err := client.Runs(ctx, gr, run.Branch)
			if err != nil {
				return err
			}
			newer := slices.DeleteFunc(github.Counted(runs, run.Branch), func(r github.Run) bool {
				return r.Workflow != run.Workflow || !r.Created.After(run.Created)
			})
			if slices.ContainsFunc(newer, func(r github.Run) bool { return r.Status == "completed" }) {
				replaced++
				continue
			}
			if len(newer) > 0 && now.Sub(inc.At) < rerunWait {
				return nil
			}
		}
		if !run.Green() && run.Conclusion != "skipped" && run.Conclusion != "neutral" {
			again = append(again, run)
		}
	}
	if replaced == len(inc.Runs) {
		r.say("guard %s: another push cancelled what it ran again on %s: how main goes is up to the newer runs", g.Name, name)
		return r.Store.SetFlag(flag, "")
	}
	if len(again) == 0 {
		inc.Done = true
		_, _, err := r.fire(g, store.GuardRun{Repo: name, Key: inc.Key, Outcome: store.GuardFlaky, Subject: strings.Join(inc.Workflows, ", "),
			Detail: strings.Join(inc.Tests, ", "), URL: inc.URL}, nil, now)
		if err != nil {
			return err
		}
		return r.keep(flag, *inc)
	}
	if fixed {
		inc.Done = true
		r.say("guard %s: %s is green again before its failed jobs ran again: no task", g.Name, name)
		return r.keep(flag, *inc)
	}
	if why := r.held(now); why != "" {
		return nil
	}
	jobs, logs := r.failedJobs(ctx, client, gr, again)
	if tests := failedTests(strings.Join(logs, "\n")); len(tests) > 0 {
		inc.Tests = tests
	}
	task, err := r.task(g, source, r.fixText(name, inc, again, jobs, logs))
	if err != nil {
		return err
	}
	if _, _, err := r.fire(g, store.GuardRun{Repo: name, Key: inc.Key, Subject: strings.Join(inc.Workflows, ", "),
		Detail: strings.Join(inc.Tests, ", "), URL: again[0].URL}, task, now); err != nil {
		return err
	}
	inc.Done = true
	return r.keep(flag, *inc)
}

// failedJobs are the jobs that failed in runs, in their latest attempt, and the end of their logs.
func (r *Runner) failedJobs(ctx context.Context, client github.Client, gr github.Repo, runs []github.Run) ([]github.Job, []string) {
	var jobs []github.Job
	var logs []string
	for _, run := range runs {
		list, err := client.Jobs(ctx, gr, run.ID, 0)
		if err != nil {
			continue
		}
		for _, j := range list {
			if !j.Failed() {
				continue
			}
			jobs = append(jobs, j)
			if len(logs) < 3 {
				if text, err := client.JobLog(ctx, gr, j.ID, 64<<10); err == nil {
					logs = append(logs, text)
				}
			}
		}
	}
	return jobs, logs
}

// notStarted is GitHub's line saying it did not start the failed jobs for the account's billing, when it did not
// start any of them; "" when one ran, and its failure is the code's.
func notStarted(ctx context.Context, client github.Client, gr github.Repo, jobs []github.Job) string {
	why := ""
	for _, j := range jobs {
		notes, _ := client.Annotations(ctx, gr, j.ID)
		line := watch.NotStarted(github.Check{Name: j.Name}, notes)
		if line == "" {
			return ""
		}
		if why == "" {
			why = line
		}
	}
	return why
}

// latestFailed are the latest completed runs of each workflow on pushes to branch that failed, from runs the newest
// first.
func latestFailed(runs []github.Run, branch string) []github.Run {
	seen := map[string]bool{}
	var out []github.Run
	for _, r := range github.Counted(runs, branch) {
		if r.Status != "completed" || seen[r.Workflow] {
			continue
		}
		seen[r.Workflow] = true
		if !passed(r.Conclusion) {
			out = append(out, r)
		}
	}
	return out
}

// firstRed is the oldest failed run of a push to branch after green, the last green commit, from runs the newest
// first: the commit that broke it. Without green, it is the oldest failure of the failing workflows in a row.
func firstRed(runs []github.Run, branch, green string) github.Run {
	var first github.Run
	stopped := map[string]bool{}
	for _, r := range github.Counted(runs, branch) {
		if green != "" && r.SHA == green {
			break
		}
		if r.Status != "completed" || stopped[r.Workflow] {
			continue
		}
		if passed(r.Conclusion) {
			stopped[r.Workflow] = true
			continue
		}
		first = r
	}
	return first
}

func passed(conclusion string) bool {
	return conclusion == "success" || conclusion == "skipped" || conclusion == "neutral"
}

// testPatterns find a failed test's name in a log: Go's, pytest's, cargo's, and Jest's and Vitest's.
var testPatterns = []*regexp.Regexp{
	regexp.MustCompile(`--- FAIL: (\S+)`),
	regexp.MustCompile(`FAILED (\S+::\S+)`),
	regexp.MustCompile(`test (\S+) \.\.\. FAILED`),
	regexp.MustCompile(`(?m)[✕×] (.+?)(?: \(\d+(?:\.\d+)? ?m?s\))?\s*$`),
}

// failedTests are the names of the tests a log says failed, five at most.
func failedTests(log string) []string {
	var out []string
	for _, line := range strings.Split(log, "\n") {
		for _, re := range testPatterns {
			if m := re.FindStringSubmatch(line); m != nil {
				name := strings.TrimSpace(m[1])
				if name != "" && !slices.Contains(out, name) {
					out = append(out, name)
				}
				break
			}
		}
		if len(out) == 5 {
			break
		}
	}
	return out
}

// fixText is the task that fixes a red main branch: what fails, the commit that broke it and the end of the log.
func (r *Runner) fixText(name string, inc *incident, runs []github.Run, jobs []github.Job, logs []string) string {
	branch := runs[0].Branch
	var b strings.Builder
	commit := short(inc.SHA)
	if inc.Message != "" {
		commit += " (" + inc.Message + ")"
	}
	if r.spanish() {
		fmt.Fprintf(&b, "Arregla el CI de `%s` en %s\n\n", branch, name)
		fmt.Fprintf(&b, "El CI de `%s` falla desde el commit %s, el primero en rojo después del último verde", branch, commit)
		if inc.Green != "" {
			fmt.Fprintf(&b, " (%s)", short(inc.Green))
		}
		b.WriteString(". Kamar relanzó una vez los jobs que fallaron y siguen fallando.\n\nQué falla:\n")
	} else {
		fmt.Fprintf(&b, "Fix the CI of `%s` in %s\n\n", branch, name)
		fmt.Fprintf(&b, "The CI of `%s` fails since commit %s, the first red one after the last green", branch, commit)
		if inc.Green != "" {
			fmt.Fprintf(&b, " (%s)", short(inc.Green))
		}
		b.WriteString(". Kamar ran the failed jobs again once and they still fail.\n\nWhat fails:\n")
	}
	for _, run := range runs {
		fmt.Fprintf(&b, "- %s: %s\n", run.Workflow, run.URL)
	}
	for i, j := range jobs {
		if i == 10 {
			break
		}
		fmt.Fprintf(&b, "  - %s (%s) %s\n", j.Name, j.Conclusion, j.URL)
	}
	if len(inc.Tests) > 0 {
		if r.spanish() {
			b.WriteString("\nTests que fallan: ")
		} else {
			b.WriteString("\nFailing tests: ")
		}
		b.WriteString(strings.Join(inc.Tests, ", ") + "\n")
	}
	for i, l := range logs {
		if i == 2 {
			break
		}
		if r.spanish() {
			b.WriteString("\nEl final del log del fallo:\n")
		} else {
			b.WriteString("\nThe end of the failure's log:\n")
		}
		b.WriteString("```\n" + strings.TrimSpace(tail(l, logTail)) + "\n```\n")
	}
	if r.spanish() {
		fmt.Fprintf(&b, "\nHecho cuando el CI de `%s` vuelve a verde con el arreglo, sin saltarse ni desactivar tests. Si el fallo no es del código "+
			"(un servicio de fuera, un secreto que falta), no cambies nada y explica por qué.\n", branch)
	} else {
		fmt.Fprintf(&b, "\nDone when the CI of `%s` is green again with the fix, without skipping or turning off tests. If the failure is not the "+
			"code's (a service outside, a missing secret), change nothing and say why.\n", branch)
	}
	return b.String()
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[len(s)-n:]
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return s
}
