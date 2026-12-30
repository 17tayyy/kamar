package factory

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// composeEnv gives what Compose starts from the worktree at dir a project of its own, whatever name the compose file
// says: with that name it would take the project another folder has running.
func composeEnv(dir string) string { return "COMPOSE_PROJECT_NAME=" + composeName(dir) }

var notInComposeName = regexp.MustCompile(`[^a-z0-9_-]`)

// composeName is the name Compose gives by itself to a project started from dir.
func composeName(dir string) string {
	return strings.TrimLeft(notInComposeName.ReplaceAllString(strings.ToLower(filepath.Base(dir)), ""), "_-")
}

// composeSeen is what kamar knows of the Compose projects around a worktree. It is kept with what git has of the
// worktree, out of its files, and goes with it.
type composeSeen struct {
	// Others says how each project that was there was before what last ran in the worktree. A compose file may fix its
	// project's name, and what is started from the worktree then takes one of them over.
	Others map[string]string `json:"others"`
	// Ended says stopComposeIn left them so and nothing ran in the worktree since: what runs of them now, someone else
	// started, even with containers made from the worktree.
	Ended bool `json:"ended,omitempty"`
	// Idle says nothing of kamar's runs in the worktree, so what it shares with another one may go when that one ends.
	Idle bool `json:"idle,omitempty"`
	// Unsure says Docker did not answer before something ran, so there may be others.
	Unsure bool `json:"unsure,omitempty"`
}

// How a Compose project was: with something running, with its containers stopped, or with no more than its volumes and
// networks.
const (
	composeRunning  = "running"
	composeStopped  = "stopped"
	composeDataOnly = "data"
)

// composeFile is where the composeSeen of the worktree at dir is, or nothing when it is no worktree.
func composeFile(dir string) string {
	git := filepath.Join(dir, ".git")
	if info, err := os.Stat(git); err != nil {
		return ""
	} else if !info.IsDir() {
		raw, err := os.ReadFile(git)
		to, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir: ")
		if err != nil || !ok {
			return ""
		}
		if git = to; !filepath.IsAbs(git) {
			git = filepath.Join(dir, git)
		}
	}
	return filepath.Join(git, "kamar-compose.json")
}

// seenCompose is what noteCompose kept of the worktree at dir, if it did: unsure when it cannot be read.
func seenCompose(dir string) (seen composeSeen, kept bool) {
	raw, err := os.ReadFile(composeFile(dir))
	if err != nil || json.Unmarshal(raw, &seen) != nil {
		seen = composeSeen{Unsure: true}
	}
	return seen, err == nil
}

// keep writes it for the worktree whose composeFile is file.
func (s composeSeen) keep(file string) {
	if raw, err := json.Marshal(s); err == nil {
		_ = os.WriteFile(file, raw, 0o600)
	}
}

// noteCompose keeps how the Compose projects that are not the worktree's own are, for stopComposeIn to leave them so. It
// goes before each thing that may start one there: its setup, an agent and its gates.
func noteCompose(ctx context.Context, dir string) {
	file := composeFile(dir)
	if file == "" {
		return
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	before, kept := seenCompose(dir)
	if !kept {
		before.Unsure = false
	}
	projects, err := composeProjects(ctx)
	names := slices.Sorted(maps.Keys(projects))
	// A project that is down has its data still, and Compose does not list it.
	for _, kind := range []string{"volume", "network"} {
		out, lerr := exec.CommandContext(ctx, "docker", kind, "ls", "--format", `{{.Label "com.docker.compose.project"}}`).Output()
		err = errors.Join(err, lerr)
		names = append(names, strings.Fields(string(out))...)
	}
	seen := composeSeen{Others: map[string]string{}, Unsure: before.Unsure || err != nil}
	for _, name := range names {
		p, listed := projects[name]
		was, known := before.Others[name]
		switch {
		case name == composeName(dir):
		case !listed:
			seen.Others[name] = composeDataOnly
		case known && p.any(dir) && !before.Ended:
			// What ran in the worktree took it over, or a part of it, and may have it running still.
			seen.Others[name] = was
		default:
			// One that is only kamar's, the worktree's own or that of another task, is not noted: it goes with the last of
			// them to end.
			others, all := p.beside(dir)
			first, taken := takenOver(others, name)
			if known || taken || !all {
				seen.Others[name] = cmp.Or(first, p.state)
			}
		}
	}
	seen.keep(file)
}

// composeProject is a Compose project with containers: the compose files they come from, and whether one runs.
type composeProject struct {
	files []string
	state string
}

// beside is what kamar knows of the other worktrees that containers of the project were started from, which are those
// of other tasks beside the one at dir. all says every container was started from dir or from one of them.
func (p composeProject) beside(dir string) (others []composeSeen, all bool) {
	at := filepath.Dir(dir)
	all = true
	for _, file := range p.files {
		if inWorktree(dir, file) {
			continue
		}
		_, in, _ := strings.Cut(file, at+"/")
		name, _, _ := strings.Cut(in, "/")
		// Only a worktree of kamar's has what noteCompose keeps.
		seen, kept := seenCompose(filepath.Join(at, strings.TrimSuffix(name, subtreesDir(""))))
		if kept {
			others = append(others, seen)
		}
		all = all && kept && !seen.Unsure
	}
	return others, all
}

// takenOver says whether what ran in one of those worktrees took the project over from someone else, and how it was
// before, or nothing when it was left so since.
func takenOver(others []composeSeen, name string) (was string, taken bool) {
	for _, o := range others {
		if state, ok := o.Others[name]; ok {
			taken = true
			if !o.Ended {
				was = state
			}
		}
	}
	return was, taken
}

// any says a container of the project was started from the worktree at dir or from those of its subagents: Compose makes
// anew only those that differ.
func (p composeProject) any(dir string) bool {
	return slices.ContainsFunc(p.files, func(file string) bool { return inWorktree(dir, file) })
}

// inWorktree says a file is in the worktree at dir or in those of its subagents.
func inWorktree(dir, file string) bool {
	return strings.Contains(file, dir+"/") || strings.Contains(file, subtreesDir(dir)+"/")
}

// composeNotRunning is the status Docker gives a project none of whose containers runs, such as exited(2).
var composeNotRunning = regexp.MustCompile(`^(?:(?:exited|created|dead)\(\d+\)(?:, )?)+$`)

// composeProjects are the Compose projects of this computer that have containers, by name.
func composeProjects(ctx context.Context) (map[string]composeProject, error) {
	out, err := exec.CommandContext(ctx, "docker", "compose", "ls", "--all", "--format", "json").Output()
	if err != nil {
		return nil, err
	}
	var listed []struct {
		Name        string `json:"Name"`
		Status      string `json:"Status"`
		ConfigFiles string `json:"ConfigFiles"`
	}
	if err := json.Unmarshal(out, &listed); err != nil {
		return nil, err
	}
	projects := map[string]composeProject{}
	for _, p := range listed {
		state := composeRunning
		if composeNotRunning.MatchString(p.Status) {
			state = composeStopped
		}
		projects[p.Name] = composeProject{files: strings.Split(p.ConfigFiles, ","), state: state}
	}
	return projects, nil
}

// stopComposeIn takes down the Compose projects started from the worktree at dir or from those of its subagents, asking
// Docker once for all of them: it is asked each time an agent, the gates, a review or a task ends. One that was there
// before what ran in the worktree took it over is left as it was, and never loses its data. One with containers of
// someone else's too, who started it meanwhile, stays, and so does one kamar cannot tell of. One that another task
// works with waits for that task to end.
func stopComposeIn(ctx context.Context, dir string) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	seen, kept := seenCompose(dir)
	if kept {
		// Said before it looks at the others: of two that end at once, the last to say it sees both are idle.
		seen.Idle = true
		seen.keep(composeFile(dir))
	}
	projects, err := composeProjects(ctx)
	if err != nil {
		return
	}
	ended := seen.Ended
	seen.Ended = true
	for _, name := range slices.Sorted(maps.Keys(projects)) {
		p := projects[name]
		if !p.any(dir) {
			continue
		}
		was, other := seen.Others[name]
		others, all := p.beside(dir)
		if !other {
			was, other = takenOver(others, name)
		}
		busy := slices.ContainsFunc(others, func(o composeSeen) bool { return !o.Idle })
		var end []string
		switch {
		// What has the name Compose gives by itself to one started from the worktree is of nothing else.
		case name == composeName(dir), !other && !seen.Unsure && all && !busy:
			end = []string{"down", "--volumes", "--remove-orphans"}
		// What runs since they were left as they were is someone else's.
		case seen.Unsure, ended:
		case other && busy:
			seen.Ended = false
		case was == composeDataOnly && all:
			end = []string{"down", "--remove-orphans"}
		case was == composeStopped && p.state == composeRunning:
			end = []string{"stop"}
		}
		if end != nil && exec.CommandContext(ctx, "docker", append([]string{"compose", "-p", name}, end...)...).Run() != nil {
			seen.Ended = false
		}
	}
	if len(seen.Others) > 0 {
		seen.keep(composeFile(dir))
	}
}
