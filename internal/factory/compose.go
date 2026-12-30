package factory

import (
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
// worktree, out of its files, and goes and moves with it.
type composeSeen struct {
	// Dirs are the folders the worktree has been at, since what its setup started may name the one it was made in.
	Dirs []string `json:"dirs"`
	// Others are the projects that were there, running or only with their data, before something ran in the worktree. A
	// compose file may fix its project's name, and what is started from the worktree then takes one of them over.
	Others []string `json:"others"`
	// Unsure says Docker did not answer before something ran, so there may be others.
	Unsure bool `json:"unsure,omitempty"`
}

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

// seenCompose is what noteCompose kept of the worktree at dir: unsure when it kept nothing.
func seenCompose(dir string) composeSeen {
	var seen composeSeen
	if raw, err := os.ReadFile(composeFile(dir)); err != nil || json.Unmarshal(raw, &seen) != nil {
		return composeSeen{Unsure: true}
	}
	return seen
}

// noteCompose keeps which Compose projects are not the worktree's own, for stopComposeIn to leave them alone. It goes
// before each thing that may start one there: its setup, an agent and its gates.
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
	var seen composeSeen
	if _, err := os.Stat(file); err == nil {
		seen = seenCompose(dir)
	}
	for _, d := range []string{dir, subtreesDir(dir)} {
		if !slices.Contains(seen.Dirs, d) {
			seen.Dirs = append(seen.Dirs, d)
		}
	}
	projects, err := composeProjects(ctx)
	names := slices.Sorted(maps.Keys(projects))
	// A project that is down has its data still, and Compose does not list it.
	for _, kind := range []string{"volume", "network"} {
		out, lerr := exec.CommandContext(ctx, "docker", kind, "ls", "--format", `{{.Label "com.docker.compose.project"}}`).Output()
		err = errors.Join(err, lerr)
		names = append(names, strings.Fields(string(out))...)
	}
	for _, name := range names {
		if !seen.owns(name) && !seen.startedIn(projects[name], true) && !slices.Contains(seen.Others, name) {
			seen.Others = append(seen.Others, name)
		}
	}
	seen.Unsure = seen.Unsure || err != nil
	if raw, err := json.Marshal(seen); err == nil {
		_ = os.WriteFile(file, raw, 0o600)
	}
}

// owns says a project has the name Compose gives by itself to one started from the worktree, which nothing else has.
func (c composeSeen) owns(name string) bool {
	return slices.ContainsFunc(c.Dirs, func(dir string) bool { return composeName(dir) == name })
}

// startedIn says some of a project's files, or with all every one, are in the worktree or in those of its subagents.
func (c composeSeen) startedIn(files []string, all bool) bool {
	in := func(file string) bool {
		return slices.ContainsFunc(c.Dirs, func(dir string) bool { return strings.Contains(file, dir+"/") })
	}
	if all {
		return len(files) > 0 && !slices.ContainsFunc(files, func(file string) bool { return !in(file) })
	}
	return slices.ContainsFunc(files, in)
}

// composeProjects are the Compose projects of this computer that have containers, by name, with their files.
func composeProjects(ctx context.Context) (map[string][]string, error) {
	out, err := exec.CommandContext(ctx, "docker", "compose", "ls", "--all", "--format", "json").Output()
	if err != nil {
		return nil, err
	}
	var listed []struct {
		Name        string `json:"Name"`
		ConfigFiles string `json:"ConfigFiles"`
	}
	if err := json.Unmarshal(out, &listed); err != nil {
		return nil, err
	}
	projects := map[string][]string{}
	for _, p := range listed {
		projects[p.Name] = strings.Split(p.ConfigFiles, ",")
	}
	return projects, nil
}

// stopComposeIn takes down the Compose projects started from the worktree at dir or from those of its subagents, asking
// Docker once for all of them: it is asked each time a round or a review ends. One that was there before what ran in the
// worktree took it over stays, with its data, and so does one kamar cannot tell of.
func stopComposeIn(ctx context.Context, dir string) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	projects, err := composeProjects(ctx)
	if err != nil {
		return
	}
	seen := seenCompose(dir)
	seen.Dirs = append(seen.Dirs, dir, subtreesDir(dir))
	for _, name := range slices.Sorted(maps.Keys(projects)) {
		if seen.startedIn(projects[name], false) && (seen.owns(name) || !seen.Unsure && !slices.Contains(seen.Others, name)) {
			_ = exec.CommandContext(ctx, "docker", "compose", "-p", name, "down", "--volumes", "--remove-orphans").Run()
		}
	}
}
