package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/access"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/disk"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// The user's computers run the tasks meant for them: each asks kamar for work, sends the logs of its agents as they
// grow, and says how each task ended, through these routes, as the paired device that is kamar there.

// machineName is what a computer may call itself.
var machineName = regexp.MustCompile(`^[\pL\pN][\pL\pN ._-]{0,39}$`)

// checkMachineName says why a computer cannot be called name, if it cannot: "server" and "any" say where a task runs
// when it is not on one of the user's computers by its name.
func checkMachineName(name string) error {
	if !machineName.MatchString(name) {
		return errors.New("name the computer with letters, digits, spaces, dots, dashes or underscores, up to 40")
	}
	if strings.EqualFold(name, store.AnyMachine) || strings.EqualFold(name, store.ServerMachine) {
		return fmt.Errorf("a computer cannot be called %q, which tells tasks where to run: name it otherwise", name)
	}
	return nil
}

// stepName is what a run of a task may be called in its logs, such as implement-1 or review-2.
var stepName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// machineQuiet is how long a computer may go without saying it still runs a task before kamar marks the task failed.
const machineQuiet = 2 * time.Minute

// Claimed is what a computer gets when it asks for work: the task it is to start, if one is ready for it, with who its
// commits are by when its project says, and the ones it runs that it is to stop.
type Claimed struct {
	// GitHubAt is where the GitHub kamar works with is, which the computer clones from, pushes to and asks too.
	GitHubAt *config.GitHub `json:"github_at,omitempty"`

	Tasks []ClaimedTask `json:"tasks"`
	Stop  []string      `json:"stop"`
	// Clean are tasks the computer ran whose pull requests are merged or closed: their worktrees and branches can go.
	Clean []Cleanup `json:"clean,omitempty"`
	// Publish are tasks the computer ran whose branches it is to push, opening their pull requests, with no agent.
	Publish []ClaimedTask `json:"publish,omitempty"`
	// Checks are pull requests of tasks the computer ran to check merged into their bases, with no agent, each in one of
	// its slots; StopChecks those it runs that are no longer its to run.
	Checks     []ClaimedCheck `json:"checks,omitempty"`
	StopChecks []int64        `json:"stop_checks,omitempty"`
	// Version and Platform are this kamar's, for a computer that runs it too to update itself.
	Version  string `json:"version,omitempty"`
	Platform string `json:"platform,omitempty"`
	// Platforms are the systems the server has this version of kamar for, its own among them.
	Platforms []string `json:"platforms,omitempty"`
	// Ready, when the computer asks for it while it is free, are the repositories it keeps a worktree ready for, with
	// what readying one takes; null when it did not ask.
	Ready []factory.ReadyRepo `json:"ready"`
	// ReadyEvery is how often a free computer brings up to date the worktrees it keeps ready, as kamar's settings say.
	ReadyEvery time.Duration `json:"ready_every,omitempty"`
	// Updating says the computer gets no new tasks for now: it is to end those it runs and update kamar there.
	Updating bool `json:"updating,omitempty"`
	// Settings, when set, are how many tasks the computer runs at once and the most memory they take, as the user set
	// them in Settings, over what its worker.yaml says.
	Settings *store.MachineSettings `json:"settings,omitempty"`
	// Paused is the pause of the computer, when the user paused it: it gets no new tasks nor checks. Pausing are those of
	// Stop it stops for that, to go on there once it is resumed.
	Paused  *store.MachinePause `json:"paused,omitempty"`
	Pausing []string            `json:"pausing,omitempty"`
}

// MemoryState is how a computer holds the processes of its tasks to a memory limit: Limit is the one asked, such as
// 10G, empty for none, and Problem, when set, why they run with no limit, all or some, for the apps to say how to fix
// it.
type MemoryState struct {
	Limit   string        `json:"limit,omitempty"`
	Problem *proc.Problem `json:"problem,omitempty"`
}

// Cleanup is a task whose worktree and branch a computer can remove, with the repository they are of.
type Cleanup struct {
	ID     string `json:"id"`
	Source string `json:"source"`
}

// ClaimedCheck is a check of the pull request of a task a computer ran, merged into its base as it is now, which it runs
// with its own clone and memory limit and whose outcome it sends back by its id: what to check, with the GitHub token to
// fetch the pull request with and the repository's secrets for its setup and gates.
type ClaimedCheck struct {
	ID    int64              `json:"id"`
	Task  string             `json:"task"`
	Check factory.MergeCheck `json:"check"`
}

// ClaimedTask is a task a computer is to run, with the GitHub token for its repository, which the computer borrows to
// clone it, push its branch and open its pull request.
type ClaimedTask struct {
	Task   store.Task `json:"task"`
	GitHub string     `json:"github,omitempty"`
	// TaskSettings are what kamar.yaml says of how the task runs.
	config.TaskSettings
	// Notes is what the user's brain says for the task, and NotePaths the notes of the brain it names, by path.
	Notes     string   `json:"notes,omitempty"`
	NotePaths []string `json:"note_paths,omitempty"`
	// Brain is what a reviewer judges the notes its agent learns against: the notes of its project and those that wait
	// for the user, by path, which its agent also weighs what it learned against.
	Brain map[string]string `json:"brain,omitempty"`
	// Preferences are the user's own notes, by path, which only its learning weighs a preference against.
	Preferences map[string]string `json:"preferences,omitempty"`
	// NoteWords is what the user said of the notes they corrected on the shelves its learning weighs, by path.
	NoteWords map[string]string `json:"note_words,omitempty"`
	// Shelves are the shelves of the brain of the task's repository, whose notes in Brain reach its agent on each file
	// it reads or changes.
	Shelves []string `json:"shelves,omitempty"`
	// Decisions are the decision notes of the task's project, by path, which reach its agent and its reviewer.
	Decisions map[string]string `json:"decisions,omitempty"`
	// ShelfNotes are the notes of its repository's shelves and the user's preferences, by path, which its agent hears of on
	// each file it reads or changes and searches, whatever kamar.yaml says of learning.
	ShelfNotes map[string]memory.NoteCopy `json:"shelf_notes,omitempty"`
	// NotesRepo is the name of the folder the notes cite the files of the task's repository by.
	NotesRepo string `json:"notes_repo,omitempty"`
	// Secrets are the repository's secrets, which the task's run gets in its environment on the computer.
	Secrets map[string]string `json:"secrets,omitempty"`
	// Hosted are those with hosts, apart so that a computer whose kamar knows of no hosts gives the agent none of them.
	Hosted []secretproxy.Secret `json:"hosted_secrets,omitempty"`
	// Pull is the pull request its agent reviews, with all it is given, for a task that does only that.
	Pull *factory.PullAsk `json:"pull,omitempty"`
	// GitHubIssues says the issues its report proposes are created in its repository on GitHub.
	GitHubIssues bool `json:"github_issues,omitempty"`
	// Address is where the user opens kamar, for the task's pull request to link its page, when kamar knows one.
	Address string `json:"address,omitempty"`
}

func (s *Server) claimWork(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	// Slots are those the computer offers now, none while it drains; Capacity those it has, when it says them.
	// Updates says it would update kamar to the server's version once free, as it does unless an update just failed.
	var in struct {
		Machine  string   `json:"machine"`
		Version  string   `json:"version"`
		Platform string   `json:"platform"`
		Slots    int      `json:"slots"`
		Capacity int      `json:"capacity"`
		Draining bool     `json:"draining"`
		Updates  bool     `json:"updates"`
		Running  []string `json:"running"`
		// Checks are the checks of pull requests it runs; nil from a kamar of before them, which runs none.
		Checks []int64 `json:"checks"`
		// Moves says it can go on with a task another computer worked on; an older kamar does not say.
		Moves bool `json:"moves"`
		// Reviews says it runs the reviews of pull requests; an older kamar does not say.
		Reviews bool `json:"reviews"`
		Wait    int  `json:"wait"`
		Ready   bool `json:"ready"`
		// Memory is how it holds its tasks to a memory limit; an older kamar does not say.
		Memory *MemoryState `json:"memory"`
		// Disk is the disk its kamar keeps its data on; an older kamar does not say.
		Disk *disk.Space `json:"disk"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := checkMachineName(in.Machine); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	began := time.Now()
	in.Slots = min(max(in.Slots, 0), 32)
	capacity := in.Slots
	if in.Capacity > 0 {
		capacity = min(in.Capacity, 32)
	}
	if err := s.Store.SetMachine(d.ID, in.Machine, capacity); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.Store.SetMachineVersion(d.ID, strings.TrimSpace(in.Version)); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	memory := ""
	if in.Memory != nil {
		data, _ := json.Marshal(in.Memory)
		memory = string(data)
	}
	if changed, err := s.Store.SetMachineMemory(d.ID, memory); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	} else if changed {
		s.Hub.Publish(Event{Type: "changed"})
	}
	if changed, err := s.keepDisk(d.ID, in.Disk); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	} else if changed {
		s.Hub.Publish(Event{Type: "changed"})
	}
	if in.Disk != nil && !in.Disk.Valid() {
		in.Disk = nil
	}
	// By what it has just said, not by what was kept, which a full disk of the server may not take.
	noRoom, changed, err := s.Store.SetRoom(in.Machine, in.Disk)
	if err != nil {
		log.Printf("the disk of %s: %v", in.Machine, err)
	}
	if changed {
		s.Hub.Publish(Event{Type: "changed"})
	}
	if changed, err := s.Store.WentBack(in.Machine); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	} else if changed {
		s.Hub.Publish(Event{Type: "changed"})
	}
	if _, err := s.Store.Lapse(machineQuiet); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	pause, paused, err := s.Store.MachinePaused(in.Machine, time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if paused {
		if _, err := s.Store.StopPaused(in.Machine, time.Now()); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	stop, err := s.Store.Renew(d.ID, in.Running)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.forgetReadied(in.Running...)
	// A computer asks once at a time, so it never got the answer that handed it a task it does not run.
	if lost, err := s.Store.Unreceived(d.ID, in.Running); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	} else if len(lost) > 0 {
		log.Printf("%s never got the answer that handed it %s, queued again", in.Machine, strings.Join(lost, ", "))
		s.Hub.Publish(Event{Type: "changed"})
	}
	stopChecks, err := s.Store.RenewMergeChecks(d.ID, in.Checks)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	// A kamar of before the checks of pull requests is handed none: the watcher says what waits for it to update. One of
	// before tasks changed computer is handed none that another computer worked on, and one of before the reviews of pull
	// requests, none of those.
	for flag, old := range map[string]bool{store.OldWorker(in.Machine): in.Checks == nil, store.StaysWorker(in.Machine): !in.Moves,
		store.NoReviewsWorker(in.Machine): !in.Reviews} {
		version := ""
		if old {
			if version = strings.TrimSpace(in.Version); version == "" {
				version = "of before"
			}
		}
		if was, _, _ := s.Store.Flag(flag); was != version {
			if err := s.Store.SetFlag(flag, version); err != nil {
				fail(w, http.StatusInternalServerError, err)
				return
			}
		}
	}
	out := Claimed{Tasks: []ClaimedTask{}, Stop: stop, StopChecks: stopChecks, Version: s.Version, Platform: platform, Platforms: s.platforms()}
	if out.Stop == nil {
		out.Stop = []string{}
	}
	if paused {
		out.Paused = &pause
		for _, id := range stop {
			if ok, err := s.Store.PauseAsked(id); err == nil && ok {
				out.Pausing = append(out.Pausing, id)
			}
		}
		if pause.Stop {
			// A check cut short is handed again, once the computer is resumed.
			stopChecks = in.Checks
			out.StopChecks = in.Checks
		}
	}
	if s.Config != nil {
		out.ReadyEvery = s.Config.Get().ReadyInterval()
	}
	_, untold, err := s.Store.GoingBack(in.Machine)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if ms, ok, err := s.Store.MachineSettingsOf(in.Machine); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	} else if ok && untold == "" {
		// What they say nothing of goes as the computer runs it now, for a kamar there of before own_slots and own_memory to
		// change nothing. How it runs now is not its own while it goes back to it: it is told that first, and the rest as it
		// asks again.
		limit := ""
		if in.Memory != nil {
			limit = in.Memory.Limit
		}
		ms = ms.Over(capacity, limit)
		out.Settings = &ms
	}
	if in.Ready && len(in.Running) == 0 && !paused && !noRoom {
		if out.Ready, err = s.ReadyRepos(r.Context(), in.Machine, true); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	// A computer that is gone takes nothing: its cleanups are handed only once, and the rest again only once its lease ends.
	if r.Context().Err() != nil {
		return
	}
	if ids, err := s.Store.TakeCleanups(in.Machine); err == nil {
		for _, id := range ids {
			if t, err := s.Store.Glance(id); err == nil {
				out.Clean = append(out.Clean, Cleanup{ID: id, Source: t.Source})
			}
		}
	}
	// The computer's checks take its slots as its tasks do.
	busy := len(in.Running) - len(stop) + len(in.Checks) - len(stopChecks)
	free := in.Slots - busy
	held, err := s.holdOutdated(d.ID, in.Version, in.Platform, in.Updates, busy)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out.Updating = held || in.Draining
	changed, err = s.Store.SetUpdating(d.ID, out.Updating)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if changed {
		s.Hub.Publish(Event{Type: "changed"})
	}
	if held || paused || noRoom {
		free = 0
	}
	deadline := time.Now().Add(time.Duration(min(max(in.Wait, 0), 25)) * time.Second)
	if held && busy <= 0 {
		// A free computer held to update does so at once, rather than once its claim stops waiting for work.
		deadline = time.Now()
	}
	if untold != "" {
		deadline = time.Now()
	}
	wait := answerWait
	if s.ReadyWait > 0 {
		wait = s.ReadyWait
	}
	for {
		// Paused or resumed while it waited: the computer asks again at once, by how it is now.
		if p, on, err := s.Store.MachinePaused(in.Machine, time.Now()); err == nil && (on != paused || p != pause) {
			break
		}
		// So is one that goes back to its own file, for Settings to say how it runs then.
		if _, now, err := s.Store.GoingBack(in.Machine); err == nil && now != untold {
			break
		}
		// A request that ended since takes no work, but is answered: when kamar stops, the computer is still there to
		// hear of the cleanups taken above.
		if r.Context().Err() != nil {
			break
		}
		ts, err := s.Store.TakePublishes(in.Machine, d.ID)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		for _, t := range ts {
			out.Publish = append(out.Publish, s.claimed(r.Context(), t))
		}
		// A check costs no agent, so it does not wait for the plan nor for the queue; it waits for a free slot, and for
		// a kamar there that runs checks.
		takes := free
		if in.Checks == nil {
			takes = 0
		}
		cs, err := s.Store.TakeMergeChecks(in.Machine, d.ID, takes)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		for _, c := range cs {
			if cc, ok := s.claimedCheck(r.Context(), d.ID, c); ok {
				out.Checks = append(out.Checks, cc)
				free--
			}
		}
		// Each answer carries one task, as readying what its agent reads takes a while: the computer has it as soon as it is
		// ready, and asks for the next at once. What is ready already does not wait for one.
		for free > 0 && len(out.Tasks)+len(out.Publish)+len(out.Checks) == 0 && !s.holdingFor(in.Machine, d.ID) {
			if s.nextIsStale(r.Context(), in.Machine, wait-time.Since(began), wait/4) {
				continue
			}
			// The computer may have stopped waiting meanwhile: a task it is handed now would not reach it.
			if r.Context().Err() != nil {
				return
			}
			t, ok, err := s.Store.HandFor(in.Machine, d.ID, in.Running...)
			if err != nil {
				fail(w, http.StatusInternalServerError, err)
				return
			}
			if !ok {
				break
			}
			t.Gates = t.GatesNow(s.Config.Get().GatesOf)
			ct, ok := s.readied(r.Context(), t, wait-time.Since(began))
			if r.Context().Err() != nil {
				return
			}
			if !ok {
				// Not handed after all: it waits in the queue as it was, and the next request that takes it finds it further on.
				log.Printf("task %s is still being readied: %s asks again meanwhile", t.ID, in.Machine)
				if _, err := s.Store.Unreceived(d.ID, in.Running); err != nil {
					fail(w, http.StatusInternalServerError, err)
					return
				}
				deadline = time.Now()
				break
			}
			out.Tasks = append(out.Tasks, ct)
			if s.OnStart != nil {
				go func(id string) {
					ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
					defer cancel()
					s.OnStart(ctx, id)
				}(t.ID)
			}
		}
		if len(out.Tasks) > 0 || len(out.Stop) > 0 || len(out.Clean) > 0 || len(out.Publish) > 0 || len(out.Checks) > 0 || len(out.StopChecks) > 0 ||
			!time.Now().Before(deadline) {
			break
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(time.Second):
		}
	}
	if len(out.Tasks) > 0 {
		s.Hub.Publish(Event{Type: "changed"})
	}
	if untold != "" && r.Context().Err() == nil {
		if err := s.Store.ToldBack(in.Machine, untold); err != nil {
			log.Printf("keeping that %s goes back to its own file: %v", in.Machine, err)
		}
	}
	at := config.GitHubNow()
	out.GitHubAt = &at
	reply(w, http.StatusOK, out)
}

// claimedCheck is a check as the computer of the paired device worker gets it, with the GitHub token and the secrets of
// its repository; one kamar cannot read ends at once, as one that could not run.
func (s *Server) claimedCheck(ctx context.Context, worker string, c store.MergeCheck) (ClaimedCheck, bool) {
	var mc factory.MergeCheck
	if err := json.Unmarshal(c.Ask, &mc); err != nil {
		_ = s.Store.EndMergeCheck(c.ID, worker, nil, "kamar could not read what to check: "+err.Error())
		return ClaimedCheck{}, false
	}
	// The check may have waited long for its computer: it passes the gates its repository has as it starts.
	if t, err := s.Store.Get(c.Task); err == nil && !t.OwnGates {
		if gs, ok := s.Config.Get().GatesOf(t.Source); ok {
			mc.Gates = gs
		}
	}
	mc.Token = s.tokenFor(ctx, mc.Source)
	mc.Secrets, mc.Hosted = s.runSecrets(mc.Source)
	return ClaimedCheck{ID: c.ID, Task: c.Task, Check: mc}, true
}

// workChecked keeps how a check of a pull request the computer was handed went: how its merge, setup and gates went,
// or why it could not run.
func (s *Server) workChecked(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusNotFound, fmt.Errorf("no check %s", r.PathValue("id")))
		return
	}
	var in struct {
		Result  *factory.MergeChecked `json:"result"`
		Failure string                `json:"failure"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	if err := dec.Decode(&in); err != nil || (in.Result == nil) == (in.Failure == "") {
		fail(w, http.StatusBadRequest, errors.New("send how the check went in result, or why it could not run in failure"))
		return
	}
	var result json.RawMessage
	if in.Result != nil {
		result, _ = json.Marshal(in.Result)
	}
	err = s.Store.EndMergeCheck(id, d.ID, result, clip(in.Failure, 4000))
	switch {
	case errors.Is(err, store.ErrNoMergeCheck):
		fail(w, http.StatusGone, err)
		return
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{})
}

// ReadyRepos are the repositories the computer called machine, or kamar's server as store.ServerMachine, keeps a
// worktree ready for: those whose tasks it takes, with a setup, that do not turn it off. Each comes with what readying
// one takes: its secrets and, with token, as a computer of the user's needs, the GitHub token to fetch it with.
func (s *Server) ReadyRepos(ctx context.Context, machine string, token bool) ([]factory.ReadyRepo, error) {
	out := []factory.ReadyRepo{}
	if s.Config == nil {
		return out, nil
	}
	takes, err := s.Store.TakenBy(machine)
	if err != nil {
		return nil, err
	}
	stopped, err := s.setupsStopped(machine)
	if err != nil {
		return nil, err
	}
	for _, rp := range s.Config.Get().Repos {
		if !rp.KeepsReady() || !takes(rp.Source) {
			continue
		}
		rr := factory.ReadyRepo{Source: rp.Source, Base: rp.Base, Setup: rp.Setup, Deps: rp.DepFiles()}
		rr.Secrets, rr.Hosted = s.runSecrets(rp.Source)
		if _, rr.Stopped = stopped[rp.Source]; rr.Stopped {
			delete(stopped, rp.Source)
		}
		if token {
			rr.Token = s.tokenFor(ctx, rp.Source)
		}
		out = append(out, rr)
	}
	// The alert of a setup that is no longer run there says nothing any more.
	for _, key := range stopped {
		if _, err := s.Store.ClearAlert(key); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// claimed is a task as a computer gets it, with what running it or pushing its branch and opening its pull request take
// alike: what kamar.yaml says of its repository, the GitHub token, and where its page is.
func (s *Server) claimed(ctx context.Context, t store.Task) ClaimedTask {
	ct := ClaimedTask{Task: t, GitHub: s.tokenFor(ctx, t.Source), Address: s.Address(), Pull: queue.PullAskOf(s.Store, t)}
	if s.Config != nil {
		c := s.Config.Get()
		ct.TaskSettings = c.TaskSettings(t.Source)
		ct.GitHubIssues = t.ReportOnly && github.IssuesFor(c.Repos, t.Source)
	}
	return ct
}

// holding says whether no task may start now: the queue is paused, or the Claude plan nears its limits.
// holdOutdated says whether a computer that runs version of kamar, older than the server's, gets no new tasks, to end
// those it runs and update: for up to the hold of the settings since it began to run it outdated, and past that each
// time it is free, as long as it would update.
func (s *Server) holdOutdated(device, version, platform string, updates bool, busy int) (bool, error) {
	if !s.outdated(version, platform) {
		return false, s.Store.Current(device)
	}
	now := s.now()
	since, err := s.Store.Outdated(device, version, now)
	if err != nil || !updates {
		return false, err
	}
	hold := config.DefaultMachineHold
	if s.Config != nil {
		hold = s.Config.Get().Update.ComputerHold()
	}
	return now.Sub(since) < hold || busy <= 0, nil
}

// outdated says whether a computer that runs version of kamar on platform could run the server's instead. When the
// server has yet to bring that one from its release, it does so meanwhile, and the computer updates once it is here.
func (s *Server) outdated(version, platform string) bool {
	version = strings.TrimSpace(version)
	if s.Version == "" || s.Version == "dev" || version == "" || version == "dev" || version == s.Version {
		return false
	}
	if slices.Contains(s.platforms(), platform) {
		return true
	}
	if s.BringProgram != nil {
		s.BringProgram(platform)
	}
	return false
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) holding() bool {
	if p, _, err := s.Store.Paused(); err == nil && p {
		return true
	}
	return s.Holding != nil && s.Holding()
}

// workTask is the task of the request's path, when the device that asks runs it.
func (s *Server) workTask(w http.ResponseWriter, r *http.Request) (store.Task, bool) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	t, err := s.Store.Get(r.PathValue("id"))
	if err != nil || t.ID != r.PathValue("id") {
		fail(w, http.StatusNotFound, fmt.Errorf("no task %s", r.PathValue("id")))
		return t, false
	}
	if t.Worker != d.ID {
		fail(w, http.StatusForbidden, fmt.Errorf("task %s runs elsewhere", t.ID))
		return t, false
	}
	if t.Handed && t.State == store.Running {
		if err := s.Store.Received(t.ID, d.ID); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return t, false
		}
		s.forgetReadied(t.ID)
	}
	return t, true
}

// stillRuns is t, a task a computer says something of a run of, as it is now: running there again when kamar had queued
// it to start anew as that computer stopped answering.
func (s *Server) stillRuns(t store.Task) (store.Task, error) {
	if t.State != store.Queued {
		return t, nil
	}
	if ok, err := s.Store.StillRuns(t.ID, t.Worker); err != nil || !ok {
		return t, err
	}
	return s.Store.Get(t.ID)
}

// appendLog adds to the log of one of a running task's runs what its agent wrote since offset, and shows it live.
func (s *Server) appendLog(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/x-ndjson" {
		fail(w, http.StatusUnsupportedMediaType, errors.New("send the log as application/x-ndjson"))
		return
	}
	step := r.URL.Query().Get("step")
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if !stepName.MatchString(step) || err != nil || offset < 0 {
		fail(w, http.StatusBadRequest, errors.New("say which run with step, and from where with offset"))
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	path := filepath.Join(s.Data, "runs", t.ID, step+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if info.Size() != offset {
		reply(w, http.StatusConflict, map[string]any{"error": "the log is at another offset", "size": info.Size()})
		return
	}
	if _, err := f.WriteAt(data, offset); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		var head struct {
			Type    string `json:"type"`
			Subtype string `json:"subtype"`
		}
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) > 0 && json.Unmarshal(line, &head) == nil {
			s.Agent(t.ID, agent.Event{Type: head.Type, Subtype: head.Subtype, Raw: append(json.RawMessage(nil), line...)})
		}
	}
	reply(w, http.StatusOK, map[string]any{"size": offset + int64(len(data))})
}

// ReadyCut tells the user of the requests kamar cut while a worktree of one of its repositories was made ready.
func (s *Server) ReadyCut(source string, leaks []secretproxy.Leak) error {
	if s.Config == nil || !slices.ContainsFunc(s.Config.Get().Repos, func(r config.Repo) bool { return r.Source == source }) {
		return errors.New("kamar does not follow that repository")
	}
	if err := s.Store.RaiseReadyLeaks(source, repo.Name(source), leaks); err != nil {
		return err
	}
	s.Hub.Publish(Event{Type: "changed"})
	return nil
}

// workReadyCut takes the requests a computer cut while it made a worktree ready.
func (s *Server) workReadyCut(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string             `json:"source"`
		Leaks  []secretproxy.Leak `json:"leaks"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if ok, err := s.isMachine(r.Context().Value(deviceKey{}).(store.Device)); err != nil || !ok {
		fail(w, http.StatusForbidden, errors.New("only a computer of kamar's makes worktrees ready"))
		return
	}
	in.Leaks = in.Leaks[:min(len(in.Leaks), 100)]
	for i := range in.Leaks {
		in.Leaks[i].Name, in.Leaks[i].Host = clip(in.Leaks[i].Name, 64), clip(in.Leaks[i].Host, 300)
	}
	if err := s.ReadyCut(in.Source, in.Leaks); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{})
}

func (s *Server) workUsage(w http.ResponseWriter, r *http.Request) {
	var u agent.Usage
	if err := read(r, &u); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	machine, err := s.machineOf(r.Context().Value(deviceKey{}).(store.Device).ID)
	if err == nil {
		err = s.Store.SetUsageOf(machine, u, time.Now())
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{})
}

var endings = map[store.State]bool{store.Done: true, store.NotDone: true, store.NeedsHuman: true, store.Waiting: true, store.Failed: true,
	store.Cancelled: true}

// onPublishing says whether a computer tells how publishing what the run t ended with went, which it finds out once that
// run is over: that it could not, or that it did after it could not. Not of a run before.
func onPublishing(t store.Task, report json.RawMessage, failure string) bool {
	if t.State != store.Done && t.State != store.NeedsHuman || !bytes.Equal(beforePush(t.Report), beforePush(report)) {
		return false
	}
	if reason.PartOf(failure) == reason.PartPublish {
		return t.PRURL == "" || !reason.Is(failure, reason.Publishing)
	}
	return t.PRURL != "" && reason.PartOf(t.Error) == reason.PartPublish
}

// beforePush is a report as it was before a push of its branch that failed marked it.
func beforePush(report json.RawMessage) json.RawMessage {
	var r factory.Report
	if json.Unmarshal(report, &r) != nil || !r.Pushed() {
		return report
	}
	was, err := json.Marshal(r)
	if err != nil {
		return report
	}
	return was
}

func (s *Server) finishWork(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	var in struct {
		State   store.State     `json:"state"`
		Report  json.RawMessage `json:"report"`
		Failure string          `json:"failure"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	if err := dec.Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("the request's JSON: %v", err))
		return
	}
	if !endings[in.State] {
		fail(w, http.StatusBadRequest, fmt.Errorf("%q is not how a task ends", in.State))
		return
	}
	if in.State != store.Cancelled || reason.Is(in.Failure, reason.WorkerStopped) || reason.Is(in.Failure, reason.WorkerStoppedByHand) {
		// Its run went on while the computer was quiet, and says how it went.
		var err error
		if t, err = s.stillRuns(t); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	if t.State != store.Running && !store.HeardLate(t, in.State, in.Failure) && !onPublishing(t, in.Report, in.Failure) {
		// A run its computer ended after kamar took the task back from it, as when it stopped answering, that says
		// nothing kamar does not know, or of a task someone did something with since: kamar queued it again to go on in
		// its session or to start anew, or a person cancelled it or had it go on. The task stays as it is, and the
		// computer is told so, for it not to publish what that run did; not of an end the server has, whose answer
		// was lost, nor of a run that was stopped, which publishes nothing.
		if in.State != store.Cancelled && !(t.State == in.State && bytes.Equal(t.Report, in.Report)) {
			fail(w, http.StatusConflict, fmt.Errorf("task %s is %s now, so how that run ended was not kept", t.ID, strings.ReplaceAll(string(t.State), "_", " ")))
			return
		}
		reply(w, http.StatusOK, map[string]any{})
		return
	}
	first := t.State == store.Running
	if err := s.Store.Finish(t.ID, in.State, in.Report, clip(in.Failure, 4000)); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	if now, err := s.Store.Glance(t.ID); err == nil && now.State == store.Queued {
		// It was stopped for the user to move it: it has not ended.
		reply(w, http.StatusOK, map[string]any{})
		return
	}
	if first && s.OnFinish != nil {
		s.turns.Add(1)
		go func() {
			defer s.turns.Done()
			s.OnFinish(s.ctx, t.ID)
		}()
	}
	reply(w, http.StatusOK, map[string]any{})
}

// workReport keeps the report so far of a task a computer runs, as soon as it has a worktree and each agent's session,
// for the task to go on there if the computer stops answering before it says how the task ended.
func (s *Server) workReport(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	var in struct {
		Report json.RawMessage `json:"report"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	if err := dec.Decode(&in); err != nil || len(in.Report) == 0 || in.Report[0] != '{' {
		fail(w, http.StatusBadRequest, errors.New("send the task's report so far as a JSON object in report"))
		return
	}
	t, err := s.stillRuns(t)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if t.State != store.Running {
		fail(w, http.StatusConflict, fmt.Errorf("task %s is not running", t.ID))
		return
	}
	if err := s.Store.Progress(t.ID, in.Report); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{})
}

// workLive keeps what the worktree of a task a computer runs changes now, for its Changes to show while it runs, or,
// with none, that the computer looked and found it the same. It tells no app: the Changes of a running task ask for it
// themselves.
func (s *Server) workLive(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	var in struct {
		Changes json.RawMessage `json:"changes"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*config.MaxLiveMB<<20))
	if err := dec.Decode(&in); err != nil || (len(in.Changes) > 0 && in.Changes[0] != '{' && string(in.Changes) != "null") {
		fail(w, http.StatusBadRequest, errors.New("send what the task's worktree changes as a JSON object in changes, or none when it is the same"))
		return
	}
	if err := s.Store.LiveChanges(t.ID, in.Changes); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{})
}

// workPlanned makes what a task a computer runs asks the task its planner made of its issue, and tells its issue.
func (s *Server) workPlanned(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := read(r, &in); err != nil || strings.TrimSpace(in.Text) == "" {
		fail(w, http.StatusBadRequest, errors.New("send the task the planner made in text"))
		return
	}
	if _, err := s.stillRuns(t); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.Store.SetPlanned(t.ID, in.Text); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	if s.OnPlanned != nil {
		s.turns.Add(1)
		go func() {
			defer s.turns.Done()
			ctx, cancel := context.WithTimeout(s.ctx, time.Minute)
			defer cancel()
			s.OnPlanned(ctx, t.ID)
		}()
	}
	reply(w, http.StatusOK, map[string]any{})
}

func (s *Server) workPR(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	var in struct {
		Number int    `json:"number"`
		URL    string `json:"url"`
	}
	if err := read(r, &in); err != nil || in.Number <= 0 {
		fail(w, http.StatusBadRequest, errors.New("say the pull request's number and address"))
		return
	}
	if err := s.Store.SetPR(t.ID, in.Number, clip(in.URL, 300)); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{})
}

// workPRText keeps in the report of a task the computer ran what kamar wrote in its pull request outside its own
// sections, unless the task runs again.
func (s *Server) workPRText(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, errors.New("say kamar's text of the task's pull request"))
		return
	}
	if err := s.Store.SetPRText(t.ID, clip(in.Text, 64<<10)); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{})
}

// workPublished settles the publishing of a task the computer was handed: it opened its pull request, which it said
// already, or failed, and why.
func (s *Server) workPublished(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	var in struct {
		Failure string `json:"failure"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Store.Published(t.ID, clip(in.Failure, 4000)); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{})
}

func (s *Server) workStop(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	asked, err := s.Store.StopAsked(t.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	paused, err := s.Store.PauseAsked(t.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	// A kamar of before the pauses only hears that it is to stop.
	reply(w, http.StatusOK, map[string]any{"stop": asked, "paused": paused})
}

// workOverlaps is the other work on the files a computer's task touches, for the pull request it writes there: with
// public=1, for one anyone can read, the open pull requests alone.
func (s *Server) workOverlaps(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	of := watch.OverlapsOf
	if r.URL.Query().Get("public") == "1" {
		of = watch.OverlapsOpen
	}
	overlaps, err := of(s.Store, repoName(r.Context(), t.Source), t)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"overlaps": overlaps})
}

// workGates is the gates a computer's running task passes now, which it asks for as each round starts.
func (s *Server) workGates(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	reply(w, http.StatusOK, map[string]any{"gates": t.GatesNow(s.Config.Get().GatesOf)})
}

// workInbox hands a computer's running task what the user said to its agent since it last asked.
func (s *Server) workInbox(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	texts, err := s.Store.TakeMessages(t.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if texts == nil {
		texts = []string{}
	}
	if len(texts) > 0 {
		s.Hub.Publish(Event{Type: "changed"})
	}
	reply(w, http.StatusOK, map[string]any{"messages": texts})
}

type machineView struct {
	Name   string `json:"name"`
	Slots  int    `json:"slots"`
	Online bool   `json:"online"`
	// Updating says it takes no new tasks until it updates kamar; Worker that it runs a kamar worker, unlike a computer
	// connected only for Claude Code's sessions.
	Updating bool `json:"updating,omitempty"`
	Worker   bool `json:"worker"`
	// Paused is its pause, when the user paused it.
	Paused  *store.MachinePause `json:"paused,omitempty"`
	Seen    *time.Time          `json:"seen,omitempty"`
	Running int                 `json:"running"`
	Waiting int                 `json:"waiting"`
	This    bool                `json:"this,omitempty"`
	// Last is the task it ended last.
	Last *machineTask `json:"last,omitempty"`
	// Memory is how it holds its tasks to a memory limit, as it last said, and Settings what Settings say of how
	// it runs tasks, when they say anything.
	Memory   *MemoryState           `json:"memory,omitempty"`
	Settings *store.MachineSettings `json:"settings,omitempty"`
	// Disk is its disk as it last said, none when it did not say.
	Disk *diskView `json:"disk,omitempty"`
	// GoingBack says that what Settings said was forgotten and the computer has yet to say how it runs by its own file:
	// what is not in Settings is still what was forgotten.
	GoingBack bool `json:"going_back,omitempty"`
	// Chats is the Claude account its Remote Control runs with, and Accounts every Claude account it knows, with the one
	// its tasks run with.
	Chats    *chatAccountView `json:"chats,omitempty"`
	Accounts *accountsView    `json:"accounts,omitempty"`
}

type machineTask struct {
	ID    string    `json:"id"`
	Task  string    `json:"task"`
	State string    `json:"state"`
	Ended time.Time `json:"ended"`
}

// machines lists the user's computers that run tasks: whether each is on, how many tasks it runs and has waiting, and
// the task it ended last.
func (s *Server) machines(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	ms, err := s.Store.Machines()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	tasks, err := s.Store.List(500)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := []machineView{}
	now := time.Now()
	for _, m := range ms {
		v := s.machineNow(m, d, now)
		for _, t := range tasks {
			if t.Machine != m.Name {
				continue
			}
			switch t.State {
			case store.Running:
				v.Running++
			case store.Queued:
				v.Waiting++
			}
			if !t.Finished.IsZero() && t.State != store.Running && t.State != store.Queued && (v.Last == nil || t.Finished.After(v.Last.Ended)) {
				text, _, _ := strings.Cut(strings.TrimSpace(t.Text), "\n")
				v.Last = &machineTask{ID: t.ID, Task: text, State: string(t.State), Ended: t.Finished}
			}
		}
		out = append(out, v)
	}
	reply(w, http.StatusOK, out)
}

// machineNow is one of the user's computers as it is now, without its tasks, for the device that asks.
func (s *Server) machineNow(m store.Machine, asks store.Device, now time.Time) machineView {
	v := machineView{Name: m.Name, Slots: m.Slots, Online: m.Online(now), Updating: m.UpdatingNow(now), Worker: m.Worker(), This: m.Device == asks.ID,
		Disk: diskViewOf(diskSaid(m.Disk))}
	if !m.Seen.IsZero() {
		seen := m.Seen
		v.Seen = &seen
	}
	limit := ""
	if m.Memory != "" {
		var ms MemoryState
		if json.Unmarshal([]byte(m.Memory), &ms) == nil {
			v.Memory, limit = &ms, ms.Limit
		}
	}
	if ms, ok, err := s.Store.MachineSettingsOf(m.Name); err == nil && ok {
		ms = ms.Over(m.Slots, limit)
		v.Settings = &ms
	}
	v.GoingBack, _, _ = s.Store.GoingBack(m.Name)
	if p, ok, err := s.Store.MachinePaused(m.Name, now); err == nil && ok {
		v.Paused = &p
	}
	if r, err := s.Store.NoRoomOn(m.Name); err == nil && r != nil && v.Disk != nil {
		v.Disk.stops(*r)
	}
	v.Chats = s.chatAccountOf(m.Name, m.Device)
	v.Accounts = s.accountsOf(m.Name, m.Device)
	return v
}

// setMachine keeps how one of the user's computers runs tasks, as Settings say: how many at once and the most memory
// they take together, empty for no limit. One that does not come stays as it was. Its kamar worker takes them the next
// time it asks for work, with no restart.
func (s *Server) setMachine(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string  `json:"name"`
		Slots  *int    `json:"slots"`
		Memory *string `json:"memory"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	ms, err := s.Store.Machines()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	i := slices.IndexFunc(ms, func(m store.Machine) bool { return m.Name == in.Name })
	if i < 0 {
		fail(w, http.StatusNotFound, fmt.Errorf("no computer is called %q", in.Name))
		return
	}
	if in.Slots == nil && in.Memory == nil {
		fail(w, http.StatusBadRequest, errors.New("say how many tasks at once in slots, their memory in memory, or both"))
		return
	}
	if in.Slots != nil && (*in.Slots < 1 || *in.Slots > 32) {
		fail(w, http.StatusBadRequest, errors.New("slots go from 1 to 32"))
		return
	}
	if in.Memory != nil {
		memory := strings.ToUpper(strings.TrimSpace(*in.Memory))
		in.Memory = &memory
		if memory != "" {
			n, err := proc.ParseSize(memory)
			if err != nil {
				fail(w, http.StatusBadRequest, err)
				return
			}
			if n < config.MinMemory {
				fail(w, http.StatusBadRequest, errors.New("give the tasks at least 512M of memory"))
				return
			}
		}
	}
	if err := s.Store.ChangeMachineSettings(in.Name, in.Slots, in.Memory); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, s.machineNow(ms[i], r.Context().Value(deviceKey{}).(store.Device), time.Now()).Settings)
}

// forgetMachine drops what Settings say of how one of the user's computers runs tasks: its kamar worker goes back to
// what its worker.yaml says the next time it asks for work, with no restart.
func (s *Server) forgetMachine(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Store.ForgetMachineSettings(in.Name); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{})
}

// serverMemory says how kamar's server holds the processes of its tasks to the memory limit its settings give, and its
// Claude accounts.
func (s *Server) serverMemory(w http.ResponseWriter, r *http.Request) {
	var ms MemoryState
	if s.Memory != nil {
		ms = s.Memory()
	}
	reply(w, http.StatusOK, map[string]any{"memory": ms, "accounts": s.accountsOf("", "")})
}

// connectMachine pairs kamar on the computer of the device that asks, such as the desktop app, so that the computer
// runs tasks without anyone pairing it at a terminal: the device that asks is paired already, and may do all the
// computer's kamar will. It replaces the token of a computer of that name it paired before.
func (s *Server) connectMachine(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if err := checkMachineName(in.Name); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	worker, token, err := s.Store.AddDevice(in.Name + " (worker)")
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.replaceMachine(worker.ID, in.Name); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	out := map[string]any{"token": token, "device": worker.ID}
	if id, ok := access.From(r.Context()); ok && id.Person() {
		if st, ok := readServiceToken(); ok {
			out["access_id"], out["access_secret"] = st.ID, st.Secret
		}
	}
	reply(w, http.StatusOK, out)
}

// replaceMachine has the paired device take the place of those that were the computer called name before, if any. It takes
// the name before they go, so that the computer is one of the user's all along and what kamar stopped on it stays so.
func (s *Server) replaceMachine(device, name string) error {
	ms, err := s.Store.Machines()
	if err != nil {
		return err
	}
	old := slices.DeleteFunc(ms, func(m store.Machine) bool { return !strings.EqualFold(m.Name, name) || m.Device == device })
	if len(old) == 0 {
		return nil
	}
	if err := s.Store.SetMachine(device, name, 0); err != nil {
		return err
	}
	for _, m := range old {
		_ = s.Store.RemoveDevice(m.Device)
	}
	return nil
}

// serviceToken is the Cloudflare Access service token of the user's computers. kamar keeps it once one of them runs
// with it, to hand it to the next computer the user connects from the desktop app, who then need not paste it again.
type serviceToken struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

func serviceTokenFile() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "access-service.json"), nil
}

func readServiceToken() (serviceToken, bool) {
	var st serviceToken
	path, err := serviceTokenFile()
	if err != nil {
		return st, false
	}
	raw, err := github.ReadToken(path)
	if err != nil || json.Unmarshal([]byte(raw), &st) != nil || st.ID == "" || st.Secret == "" {
		return serviceToken{}, false
	}
	return st, true
}

// keepServiceToken keeps the service token a computer runs with, when Access let that computer in with it.
func (s *Server) keepServiceToken(w http.ResponseWriter, r *http.Request) {
	var in serviceToken
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	in.ID, in.Secret = strings.TrimSpace(in.ID), strings.TrimSpace(in.Secret)
	id, ok := access.From(r.Context())
	if s.Access == nil || !ok || id.Service == "" || id.Service != in.ID || in.Secret == "" {
		fail(w, http.StatusForbidden, errors.New("only a computer Access let in with this service token may give it"))
		return
	}
	if sent := r.Header.Get("CF-Access-Client-Secret"); sent != "" && sent != in.Secret {
		fail(w, http.StatusForbidden, errors.New("this is not the service token Access let this computer in with"))
		return
	}
	if have, ok := readServiceToken(); ok && have == in {
		reply(w, http.StatusOK, map[string]any{"kept": true})
		return
	}
	path, err := serviceTokenFile()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	data, _ := json.Marshal(in)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := writePrivate(path, data); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"kept": true})
}

// writePrivate writes a file only its owner may read, whole or not at all.
func writePrivate(path string, data []byte) error {
	tmp := path + ".new"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// platform is what this kamar runs on, as GOOS/GOARCH.
const platform = runtime.GOOS + "/" + runtime.GOARCH

// workerBinary gives a computer the kamar for its platform, this kamar's own program when it runs the same one: kamar
// on Linux serves it to kamar in WSL, and kamar for macOS from its dist folder or its release, so that none needs updating
// by hand.
func (s *Server) workerBinary(w http.ResponseWriter, r *http.Request) {
	if status, err := s.serveKamar(w, r); err != nil {
		fail(w, status, err)
	}
}

// workGitHub is a fresh GitHub token for the repository of a task the computer that asks runs, which it asks for
// each time it reaches GitHub, since kamar's own tokens last hours, not as long as a task may take.
func (s *Server) workGitHub(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	reply(w, http.StatusOK, map[string]any{"token": s.tokenFor(r.Context(), t.Source)})
}

// tokenFor is the GitHub token for the repository at source: its owner's, when kamar keeps one; the one that acts as
// the user through kamar's app, when the app is installed on the owner's account; or kamar's own token.
func (s *Server) tokenFor(ctx context.Context, source string) string {
	owner := ""
	if r, err := github.Upstream(ctx, source); err == nil {
		owner = r.Owner
		if t := s.readKey("github:" + strings.ToLower(owner)); t != "" {
			return t
		}
	}
	app, err := github.AppToken(ctx)
	if err == nil && owner != "" && github.Reaches(ctx, app, owner) {
		return app
	}
	if t := s.githubToken(); t != "" {
		return t
	}
	return app
}
