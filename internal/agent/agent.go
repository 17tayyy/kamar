// Package agent runs one step of Claude Code headless and reports what it did.
package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/reason"
)

// Spec is one run of Claude Code in a working directory. Tools is the whole set the agent may use, Allowed the ones it
// uses without asking and Denied the uses it may never make, such as "Bash(git push *)"; anything else that would
// ask is denied, since nobody is there to answer. The file tools allowed bare reach only Dir and Dirs, and nothing
// reads the user's home nor kamar's data folder but there and in the dependency caches: see allowed, readDenied and
// DependencyCaches. System replaces Claude Code's system prompt and AppendSystem adds to it. Schema, a JSON schema,
// makes the agent end with an answer of that shape, in the result's Structured.
type Spec struct {
	Dir          string
	Prompt       string
	System       string
	AppendSystem string
	Tools        []string
	Allowed      []string
	Denied       []string
	Model        string
	Effort       string
	MaxTurns     int
	SessionID    string
	Resume       string
	MCPConfig    string
	Settings     string
	Schema       string
	Env          []string
	// Dirs are folders outside Dir the agent's tools may reach too.
	Dirs []string
	// Temp is the temporary folder of the run, its TMPDIR, which its tools read and change without working in it.
	Temp string
	// readOnly are folders the agent's file tools may read but not change, as Run finds them: see ClaudeProject.
	readOnly []string
	Log      io.Writer
	// Trusted says the run works on code the user chose to have kamar work on, such as the task's own worktree, and
	// so loads the project's own Claude Code settings, which that code carries, hooks and env with them. A run not
	// marked so reads code kamar did not write nor the user chose, such as someone's pull request: those settings are
	// not loaded, so its hooks and env never run. Leaving it out is the safe choice: only mark a run that needs them.
	Trusted bool
	// UserSettings loads the user's own Claude Code settings too, their skills and plugins with them, on a Trusted run.
	UserSettings bool
	// Partial has Claude Code send what it writes as it writes it, besides each whole message. The run gives it as stream
	// events of its own, joined to one each pieceEvery at most and cut between words, so that a secret of one word is
	// never in two of them.
	Partial bool
	// Inbox, when set, is asked every second while the agent works for what the user says to it meanwhile, which
	// reaches the agent without stopping it; it is not asked once the agent has given its result.
	Inbox func() []string
	// Bypass lets the agent use every tool without asking, as Claude Code with bypass permissions.
	Bypass bool
	// Writable are folders of Dir, given relative to it, where Edit and Write may also create and change files that
	// Claude Code protects, such as .claude/skills. The run then asks kamar for each permission Claude Code would ask
	// for, and kamar denies all but those and what AllowRest opens, as dontAsk would.
	Writable []string
	// AllowRest has kamar allow the uses Claude Code asks for of the tools it knows to do nothing out of the run, instead
	// of denying them: see allowsRest. Without it, only what Allowed and Writable say goes ahead.
	AllowRest bool
	// Worktrees is a folder where the run's subagents have worktrees of their own, each as open to it as Dir.
	Worktrees string
	// HookEvents puts what the hooks of the run do, and what they answer, in its stream and so in its log.
	HookEvents bool
	// Ephemeral keeps no session of the run on disk, so it cannot be resumed.
	Ephemeral bool
}

// DefaultTools, as the whole of a Spec's Tools, gives the agent every tool Claude Code gives a session by default.
const DefaultTools = "default"

// InFactory is set in the environment of the agents of kamar's tasks: the hooks of kamar's plugin, which come with the
// user's settings, are for the user's sessions and do nothing there.
const InFactory = "KAMAR_FACTORY"

// Result is how a run ended, as its last event says. CostUSD is its total_cost_usd, what the run's whole session cost
// up to its end, which counts the runs before it in the session too.
type Result struct {
	SessionID  string
	Subtype    string
	IsError    bool
	Text       string
	Turns      int
	CostUSD    float64
	Tokens     Tokens
	Denials    int
	Duration   time.Duration
	Usage      Usage
	Structured json.RawMessage
	// Limited says the run stopped because the plan's usage limit was reached, and Frees when the plan takes runs
	// again, as Claude Code said; zero when it did not say.
	Limited bool      `json:",omitempty"`
	Frees   time.Time `json:",omitzero"`
	// Agent, Phase and Round say which of kamar's agents the run was, the phase of its task it ran in, such as
	// implement or review, and the task's round, 0 outside the rounds; Model and Effort are what it ran with. They are
	// empty on the runs of before kamar kept them.
	Agent  string `json:",omitempty"`
	Phase  string `json:",omitempty"`
	Round  int    `json:",omitempty"`
	Model  string `json:",omitempty"`
	Effort string `json:",omitempty"`
	// Tools, Denied and MCP are the rest of the harness it ran with: the tools it had, as --tools named them, the
	// uses denied it and the MCP servers it reached, by name.
	Tools  []string `json:",omitempty"`
	Denied []string `json:",omitempty"`
	MCP    []string `json:",omitempty"`
	// MissingMCP are the user's MCP servers chosen for it that the computer it ran on does not have.
	MissingMCP []string `json:",omitempty"`
	// UserSettings is the folder whose settings, skills and plugins it loaded as the user's, as proc.Fold gives it, and
	// none when it loaded none; OtherSettings says they are not those of the user's own sessions there.
	UserSettings  string `json:",omitempty"`
	OtherSettings bool   `json:",omitempty"`
	// hitLimit says the result was the 429 of the plan's usage limit, and rejected that a rate limit event of the run
	// said the plan rejects it.
	hitLimit, rejected bool
	// folder is that of the configuration the run ran with, as Usage.Folder says it.
	folder string
}

// Tokens are the tokens a run used, as its last event says: what it read anew, what it wrote, and what it wrote to
// and read from the prompt cache.
type Tokens struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheWrite int64 `json:"cache_write"`
	CacheRead  int64 `json:"cache_read"`
}

// Add is t and o together.
func (t Tokens) Add(o Tokens) Tokens {
	return Tokens{Input: t.Input + o.Input, Output: t.Output + o.Output, CacheWrite: t.CacheWrite + o.CacheWrite, CacheRead: t.CacheRead + o.CacheRead}
}

// Zero says no tokens were counted, as for a run of before kamar kept them.
func (t Tokens) Zero() bool { return t == Tokens{} }

// Usage is where the Claude plan stands, as the last rate limit event of the run said.
type Usage struct {
	Status   string
	FiveHour Window
	SevenDay Window
	// Folder is that of the Claude Code configuration and login of the run that said it, as ~/… when it is in the home
	// folder: whose account the usage is of. Empty when kamar does not know, as from a kamar of before it said so.
	Folder string `json:",omitempty"`
}

// Window is one usage window of the plan: how much of it is used, from 0 to 1, and when it starts over.
type Window struct {
	Utilization float64
	ResetsAt    time.Time
	Status      string
}

// Event is one line of the run's stream, with its type and the line as it came.
type Event struct {
	Type    string
	Subtype string
	Raw     json.RawMessage
	// Folder is that of the configuration the run that gave it started with, as Usage's.
	Folder string `json:",omitempty"`
}

// Runner starts Claude Code. OnEvent, when set, gets every event as it arrives; Grace is how long a cancelled run
// has to stop before it is killed, and Linger how long a run that gave its result may take to end before it is
// stopped, as when the agent left a command running.
type Runner struct {
	Binary  string
	OnEvent func(Event)
	Grace   time.Duration
	Linger  time.Duration
	// ConfigDir is the folder of the Claude Code configuration and login it runs with; empty for those kamar runs with.
	ConfigDir string
	// Unread, when set, hears what /usage said that kamar could not read, and says whether ReadUsage spends a run on it.
	Unread func(said string) bool
	// folder is that of the configuration a run started with, as proc.Fold gives it, for its events and its usage to
	// say whose account they are of: the account kamar's tasks go to may change while it runs.
	folder string
}

// ErrNoResult marks a run that ended without its result event.
var ErrNoResult = errors.New("claude ended without a result")

// ErrNotInstalled marks a run that could not start because Claude Code is not on kamar's PATH, and ErrSignedOut one
// that Claude Code ended at once because it has no account signed in. Neither is the task's fault, nor goes away by
// running it again: a person fixes it, as their text says.
var (
	ErrNotInstalled = errors.New(reason.NoClaude.Text("hint", "kamar cannot find claude on its PATH; install it with "+
		"curl -fsSL https://claude.ai/install.sh | bash, make sure claude is on the PATH kamar runs with, and try again"))
	ErrSignedOut = errors.New(reason.SignedOut.Text("hint", "run claude and sign in with /login, with the account whose "+
		"plan kamar's agents use, and try again"))
)

// Unavailable is ErrNotInstalled or ErrSignedOut when err is one of them, and nil otherwise: why Claude Code could not
// run at all, in words that say how to fix it.
func Unavailable(err error) error {
	for _, e := range []error{ErrNotInstalled, ErrSignedOut} {
		if errors.Is(err, e) {
			return e
		}
	}
	return nil
}

// Said says why is what ErrNotInstalled or ErrSignedOut say, or said before, as a task that stopped for one keeps it.
func Said(why string) bool {
	return reason.Is(why, reason.NoClaude) || reason.Is(why, reason.SignedOut)
}

// notFound says err is that the program at path, or by its name on the PATH, does not exist; not that the folder the
// run starts in is gone, which starting it says in the same words.
func notFound(err error, path string) bool {
	if errors.Is(err, exec.ErrNotFound) {
		return true
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	_, serr := os.Stat(path)
	return errors.Is(serr, fs.ErrNotExist)
}

// signedOutText is what Claude Code answers, as an error result, when it has no account to run with, such as "Not
// logged in · Please run /login" or "Invalid API key · Please run /login".
var signedOutText = regexp.MustCompile(`(?i)^\s*(not logged in|invalid api key)\b|please run /login\s*$`)

// Run runs the spec until Claude Code ends or ctx does. A run that ends with an error result, such as running out of
// turns, returns that result and no error; a run cut short before its result returns ctx's error, with the session it
// started, to go on in.
func (r Runner) Run(ctx context.Context, s Spec) (Result, error) {
	bin := r.Binary
	if bin == "" {
		bin = "claude"
	}
	// All of the run goes by the folder it starts with: the tasks may move to another account while it works.
	env := append(proc.ClaudeEnvIn(r.ConfigDir), proc.WithoutClaudeAccount(s.Env)...)
	config := proc.ClaudeConfigIn(env)
	r.folder = proc.Fold(config)
	var settings string
	var otherSettings bool
	if s.Trusted && s.UserSettings {
		settings, otherSettings = r.folder, !proc.SharesClaudeConfig(config, proc.UserClaudeConfig())
	}
	s.readOnly = append(s.readOnly, ClaudeReadable(config, s.Dir)...)
	s, removeSettings, err := s.withReadDenied()
	if err != nil {
		return Result{}, err
	}
	defer removeSettings()
	cmd := proc.Command(bin, s.args()...)
	cmd.Dir = s.Dir
	cmd.Env = env
	var stdin io.WriteCloser
	if s.Inbox == nil && !s.asks() {
		cmd.Stdin = strings.NewReader(s.Prompt)
	} else {
		pipe, err := cmd.StdinPipe()
		if err != nil {
			return Result{}, err
		}
		stdin = pipe
	}
	log := &lockedWriter{w: s.Log}
	var stderr tail
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	proc.OwnGroup(cmd)
	start := time.Now()
	if err := proc.Start(cmd); err != nil {
		if notFound(err, cmd.Path) {
			return Result{}, fmt.Errorf("%w (%v)", ErrNotInstalled, err)
		}
		return Result{}, err
	}
	stopped, resulted := make(chan struct{}), make(chan struct{})
	inbox := newInbox(stdin, log)
	if stdin != nil {
		inbox.say(s.Prompt, false)
		go inbox.listen(s.Inbox, stopped)
	}
	var cut, early atomic.Bool
	go func() {
		stop := func(wait time.Duration) {
			select {
			case <-stopped:
				return
			case <-time.After(wait):
			case <-ctx.Done():
			}
			proc.Terminate(cmd)
			select {
			case <-stopped:
			case <-time.After(r.grace()):
				proc.Kill(cmd)
			}
		}
		select {
		case <-ctx.Done():
			cut.Store(true)
			stop(0)
		case <-resulted:
			stop(r.linger())
		case <-stopped:
		}
	}()
	var answer func([]byte)
	if s.asks() {
		answer = func(line []byte) {
			if reply := s.answer(line); reply != nil && inbox.send(reply) {
				log.Write(append(reply, '\n'))
			}
		}
	}
	res, found, readErr := r.read(stdout, log, func() {
		early.Store(!cut.Load())
		inbox.close()
		close(resulted)
	}, answer)
	inbox.close()
	waitErr := cmd.Wait()
	close(stopped)
	res.Duration = time.Since(start)
	res.limited(found, time.Now())
	res.folder, res.UserSettings, res.OtherSettings = r.folder, settings, otherSettings
	if res.Usage.Status != "" {
		res.Usage.Folder = r.folder
	}
	switch {
	case found && res.IsError && !res.Limited && signedOutText.MatchString(res.Text):
		return res, ErrSignedOut
	case found && early.Load():
		return res, nil
	case cut.Load():
		return res, ctx.Err()
	case found:
		return res, nil
	case readErr != nil:
		return res, readErr
	case !found && waitErr != nil:
		return res, fmt.Errorf("%w: %v: %s", ErrNoResult, waitErr, stderr.String())
	case !found:
		return res, ErrNoResult
	}
	return res, nil
}

func (r Runner) linger() time.Duration {
	if r.Linger > 0 {
		return r.Linger
	}
	return 30 * time.Second
}

func (r Runner) grace() time.Duration {
	if r.Grace > 0 {
		return r.Grace
	}
	return 10 * time.Second
}

func (s Spec) args() []string {
	sources := "user"
	switch {
	case s.Trusted && s.UserSettings:
		sources = "user,project"
	case s.Trusted:
		sources = "project"
	}
	mode := "dontAsk"
	switch {
	case s.Bypass:
		mode = "bypassPermissions"
	case s.asks():
		mode = "default"
	}
	a := []string{"-p", "--output-format", "stream-json", "--verbose", "--setting-sources", sources, "--strict-mcp-config",
		"--permission-mode", mode, "--tools", strings.Join(s.Tools, ",")}
	if s.Inbox != nil || s.asks() {
		a = append(a, "--input-format", "stream-json")
	}
	if s.asks() {
		a = append(a, "--permission-prompt-tool", "stdio")
	}
	if s.Partial {
		a = append(a, "--include-partial-messages")
	}
	if s.HookEvents {
		a = append(a, "--include-hook-events")
	}
	if s.Ephemeral {
		a = append(a, "--no-session-persistence")
	}
	if allowed := s.allowed(); len(allowed) > 0 {
		a = append(a, "--allowedTools", strings.Join(allowed, ","))
	}
	if len(s.Denied) > 0 {
		a = append(a, "--disallowedTools", strings.Join(s.Denied, ","))
	}
	for _, f := range []struct{ flag, value string }{
		{"--mcp-config", s.MCPConfig}, {"--settings", s.Settings}, {"--model", s.Model}, {"--effort", s.Effort},
		{"--session-id", s.SessionID}, {"--resume", s.Resume}, {"--system-prompt", s.System}, {"--append-system-prompt", s.AppendSystem},
		{"--json-schema", s.Schema},
	} {
		if f.value != "" {
			a = append(a, f.flag, f.value)
		}
	}
	for _, d := range s.Dirs {
		a = append(a, "--add-dir", d)
	}
	if s.Worktrees != "" {
		a = append(a, "--add-dir", s.Worktrees)
	}
	if s.MaxTurns > 0 {
		a = append(a, "--max-turns", strconv.Itoa(s.MaxTurns))
	}
	return a
}

// allowed is Allowed with the file tools given bare, which would reach any file the user may, such as their keys or
// another task's log, turned into rules on the folders the run works in, Dir and Dirs: Read, Grep and Glob read only
// there, and Edit and Write change files only there. A use outside them is not allowed: it is denied in dontAsk, and
// asked for otherwise, which answer denies but for Edit and Write in the Writable folders. The rules name each folder
// by its absolute path, as Claude Code writes one from the root of the file system: //home/user/work/**. Read, Grep
// and Glob read the dependency caches too, to know the code of a library the repository uses.
func (s Spec) allowed() []string {
	folders := s.folders()
	var readable []string
	rules := func(tool string, folders []string) []string {
		out := make([]string, len(folders))
		for i, f := range folders {
			out[i] = tool + "(/" + filepath.ToSlash(f) + "/**)"
		}
		return out
	}
	var out []string
	add := func(rules ...string) {
		for _, r := range rules {
			if !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
	}
	for _, a := range s.Allowed {
		switch a {
		case "Read", "Grep", "Glob":
			if readable == nil {
				readable = s.readable()
			}
			add(rules("Read", slices.Concat(folders, readable))...)
		case "Edit", "Write":
			add(rules("Edit", folders)...)
		default:
			add(a)
		}
	}
	return out
}

// readable are the folders the run reads but does not work in: its readOnly ones and the dependency caches. None is
// the home or kamar's data folder, nor holds them, whatever found it: such a one would let all they hold be read.
func (s Spec) readable() []string {
	private := privateFolders()
	return slices.DeleteFunc(slices.Concat(s.readOnly, DependencyCaches(s.Dir)), func(f string) bool {
		return slices.ContainsFunc(private, func(p string) bool { return p == f || strings.HasPrefix(p, f+string(filepath.Separator)) })
	})
}

// folders are the folders the run works in, Dir, Dirs and Worktrees, and its Temp, by their absolute paths, once each.
func (s Spec) folders() []string {
	var folders []string
	for _, d := range append([]string{s.Dir, s.Worktrees, s.Temp}, s.Dirs...) {
		if d == "" {
			continue
		}
		if abs, err := filepath.Abs(d); err == nil && !slices.Contains(folders, abs) {
			folders = append(folders, abs)
		}
	}
	return folders
}

// readDenied are the rules that deny Read, for a run whose tools read files, on what the user's home and kamar's
// data folder hold but for the run's own folders, Dir and Dirs: the user's keys and settings, and other tasks'
// worktrees, logs and evidence. A rule that denies wins over every rule that allows, and none can allow back a folder
// inside one it denies, so the rules deny each entry of those folders that is not one of the run's own nor holds one,
// down to them, as the folders are when the run starts. Claude Code holds a Read rule against the commands of Bash
// that read a file too, such as cat. allowed already keeps the file tools in the run's folders; this holds even where
// a use outside them would be allowed, as by Bash(cat *). The dependency caches stay readable, as the run's folders
// do. A run with bypass permissions is the user's own, and has none.
func (s Spec) readDenied() []string {
	var out []string
	if s.Bypass || !slices.ContainsFunc(s.Tools, func(t string) bool { return slices.Contains([]string{"Read", "Grep", "Glob", "Bash", DefaultTools}, t) }) {
		return out
	}
	folders, roots := slices.Concat(s.folders(), s.readable()), privateFolders()
	for _, root := range roots {
		if slices.ContainsFunc(roots, func(r string) bool { return strings.HasPrefix(root, r+string(filepath.Separator)) }) {
			// The other holds it, and its rules deny what this one holds already.
			continue
		}
		for _, r := range outside(root, folders) {
			if !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
	}
	return out
}

// withReadDenied is s with the rules of readDenied in the permissions.deny of its settings, which go in a file of the
// run's own, and what removes that file once the run ends. There is a rule for each task kamar keeps evidence of, so
// on the command line they would outgrow what one argument may hold. Settings is JSON, or the path of a file of it.
func (s Spec) withReadDenied() (Spec, func(), error) {
	rules := s.readDenied()
	if len(rules) == 0 {
		return s, func() {}, nil
	}
	settings := map[string]any{}
	if raw := strings.TrimSpace(s.Settings); raw != "" {
		data := []byte(raw)
		if !strings.HasPrefix(raw, "{") {
			var err error
			if data, err = os.ReadFile(raw); err != nil {
				return s, nil, fmt.Errorf("the run's settings: %w", err)
			}
		}
		if err := json.Unmarshal(data, &settings); err != nil {
			return s, nil, fmt.Errorf("the run's settings: %w", err)
		}
	}
	permissions, _ := settings["permissions"].(map[string]any)
	if permissions == nil {
		permissions = map[string]any{}
	}
	deny, _ := permissions["deny"].([]any)
	for _, r := range rules {
		deny = append(deny, r)
	}
	permissions["deny"], settings["permissions"] = deny, permissions
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(settings); err != nil {
		return s, nil, err
	}
	f, err := os.CreateTemp("", "kamar-settings-*.json")
	if err != nil {
		return s, nil, err
	}
	remove := func() { _ = os.Remove(f.Name()) }
	if _, err := f.Write(bytes.TrimSpace(data.Bytes())); err != nil {
		_ = f.Close()
		remove()
		return s, nil, err
	}
	if err := f.Close(); err != nil {
		remove()
		return s, nil, err
	}
	s.Settings = f.Name()
	return s, remove, nil
}

// DependencyCaches are the folders, of those that are there, where the toolchains keep the code of the dependencies
// they fetch, and no credential: Go's module cache, Cargo's registry and git dependencies, Maven's repository and
// Gradle's caches; and the standard libraries of the toolchains installed in the home: Go's, rustup's and the Pythons
// of uv. The credentials beside them, such as Cargo's credentials.toml or Gradle's gradle.properties, stay out. Go
// answers as it would in dir, the run's folder, where a version manager may pin another version of it.
func DependencyCaches(dir string) []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	goMod := GoEnv(dir, "GOMODCACHE")
	if goMod == "" {
		gopath := filepath.Join(home, "go")
		if p := filepath.SplitList(os.Getenv("GOPATH")); len(p) > 0 && p[0] != "" {
			gopath = p[0]
		}
		goMod = filepath.Join(gopath, "pkg", "mod")
	}
	inHome := func(env string, under ...string) string {
		if v := os.Getenv(env); v != "" {
			return v
		}
		return filepath.Join(append([]string{home}, under...)...)
	}
	cargo, rustup, gradle := inHome("CARGO_HOME", ".cargo"), inHome("RUSTUP_HOME", ".rustup"), inHome("GRADLE_USER_HOME", ".gradle")
	folders := []string{goMod, filepath.Join(cargo, "registry"), filepath.Join(cargo, "git"), filepath.Join(home, ".m2", "repository"),
		filepath.Join(gradle, "caches")}
	// A toolchain outside the home is not denied, and only one inside it needs its library let back.
	if root := goRoot(dir); root != "" && strings.HasPrefix(root, home+string(filepath.Separator)) {
		folders = append(folders, root)
	}
	folders = append(folders, filepath.Join(rustup, "toolchains"), inHome("UV_PYTHON_INSTALL_DIR", ".local", "share", "uv", "python"))
	var out []string
	for _, d := range folders {
		abs, err := filepath.Abs(d)
		if err != nil || slices.Contains(out, abs) {
			continue
		}
		if info, err := os.Stat(abs); err == nil && info.IsDir() {
			out = append(out, abs)
		}
	}
	return out
}

// ClaudeProject is the folder where Claude Code, with its configuration in configDir, or else where its environment
// says, keeps the sessions of a run in dir: an output too long to show goes in a file there, which the agent reads
// with Read. It holds only the sessions run in dir, the task's own, and none of the configuration's credentials.
func ClaudeProject(configDir, dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return filepath.Join(claudeConfig(configDir), "projects", notAlphanumeric.ReplaceAllString(dir, "-"))
}

// ClaudeReadable are the folders of Claude Code's configuration that a run in dir reads as a session does: its
// project, see ClaudeProject, and the skills and plugins whose files a skill has it read, of those that are there.
// The rest, the login with it, stays denied.
func ClaudeReadable(configDir, dir string) []string {
	out := []string{ClaudeProject(configDir, dir)}
	add := func(p string) {
		if isDir(p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	skills := filepath.Join(claudeConfig(configDir), "skills")
	add(skills)
	// A skill linked from another folder is read where it is, which Claude Code checks too.
	if real, err := filepath.EvalSymlinks(skills); err == nil {
		add(real)
	}
	entries, _ := os.ReadDir(skills)
	for _, e := range entries {
		if real, err := filepath.EvalSymlinks(filepath.Join(skills, e.Name())); err == nil {
			add(real)
		}
	}
	// The plugins' code, and not their data, where they keep their state; where a link leads to it too, as the skills.
	for _, d := range []string{"cache", "marketplaces"} {
		code := filepath.Join(claudeConfig(configDir), "plugins", d)
		add(code)
		if real, err := filepath.EvalSymlinks(code); err == nil {
			add(real)
		}
	}
	return out
}

// claudeConfig is the folder of Claude Code's configuration: configDir, or else where its environment says.
func claudeConfig(configDir string) string {
	if configDir == "" {
		configDir = os.Getenv("CLAUDE_CONFIG_DIR")
	}
	if configDir == "" {
		home, _ := os.UserHomeDir()
		configDir = filepath.Join(home, ".claude")
	}
	if abs, err := filepath.Abs(configDir); err == nil {
		configDir = abs
	}
	return configDir
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

var notAlphanumeric = regexp.MustCompile(`[^a-zA-Z0-9]`)

// goRoot is where the Go on PATH lives: GOROOT, or else the folder that holds its bin/go, or else what go env says,
// for a go that is a shim of a version manager or a script, as it says in dir. Only a folder with Go's sources counts.
func goRoot(dir string) string {
	isRoot := func(root string) bool { return root != "" && isDir(filepath.Join(root, "src", "runtime")) }
	if root := os.Getenv("GOROOT"); root != "" {
		if isRoot(root) {
			return root
		}
		return ""
	}
	bin, err := exec.LookPath("go")
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(bin); err == nil {
		bin = real
	}
	if abs, err := filepath.Abs(bin); err == nil {
		bin = abs
	}
	if root := filepath.Dir(filepath.Dir(bin)); isRoot(root) {
		return root
	}
	if root := GoEnv(dir, "GOROOT"); isRoot(root) {
		return root
	}
	return ""
}

// GoEnv is the variable as the environment has it, or else what go env says of it in dir, which also holds what go
// env -w set.
func GoEnv(dir, name string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "env", name)
	// The Go there answers itself, and fetches no other toolchain a go.mod asks for.
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOTOOLCHAIN=local")
	out, _ := cmd.Output()
	return strings.TrimSpace(string(out))
}

// privateFolders are the folders whose files no agent reads but for its own: the user's home and kamar's data folder,
// KAMAR_DATA, or kamar in the user's data folder, as kamar finds it.
func privateFolders() []string {
	var out []string
	home, err := os.UserHomeDir()
	if err == nil {
		out = append(out, home)
	}
	switch {
	case os.Getenv("KAMAR_DATA") != "":
		out = append(out, os.Getenv("KAMAR_DATA"))
	case os.Getenv("XDG_DATA_HOME") != "":
		out = append(out, filepath.Join(os.Getenv("XDG_DATA_HOME"), "kamar"))
	case err == nil:
		out = append(out, filepath.Join(home, ".local", "share", "kamar"))
	}
	for i, f := range out {
		if abs, err := filepath.Abs(f); err == nil {
			out[i] = abs
		}
	}
	return out
}

// outside are the rules that deny Read of what root holds but for the folders kept and what is inside them: root
// whole, when it holds none of them; otherwise each of its entries that is not one of them, and, in each entry that
// holds one, the same, down to them. A root that is one of the folders kept, or inside one, or that cannot be read
// while it holds one, gives none.
func outside(root string, kept []string) []string {
	var inside []string
	for _, k := range kept {
		if k == root || strings.HasPrefix(root, k+string(filepath.Separator)) {
			return nil
		}
		if strings.HasPrefix(k, root+string(filepath.Separator)) {
			inside = append(inside, k)
		}
	}
	rule := func(p string, dir bool) string {
		if dir {
			return "Read(/" + filepath.ToSlash(p) + "/**)"
		}
		return "Read(/" + filepath.ToSlash(p) + ")"
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil
	}
	if len(inside) == 0 {
		return []string{rule(root, info.IsDir())}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		p := filepath.Join(root, e.Name())
		if slices.ContainsFunc(inside, func(k string) bool { return k == p || strings.HasPrefix(k, p+string(filepath.Separator)) }) {
			out = append(out, outside(p, inside)...)
			continue
		}
		out = append(out, rule(p, e.IsDir()))
	}
	return out
}

// inbox writes to a run's input: its prompt, and what the user says while the agent works, until the agent gives its
// result. What the user says goes into the run's log too, in order, as kamar_user lines.
type inbox struct {
	mu     sync.Mutex
	stdin  io.WriteCloser
	log    io.Writer
	closed bool
}

func newInbox(stdin io.WriteCloser, log io.Writer) *inbox { return &inbox{stdin: stdin, log: log} }

func (b *inbox) say(text string, logged bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sayLocked(text, logged)
}

func (b *inbox) sayLocked(text string, logged bool) bool {
	if b.closed || b.stdin == nil {
		return false
	}
	msg, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []map[string]string{{"type": "text", "text": text}}}})
	if _, err := b.stdin.Write(append(msg, '\n')); err != nil {
		return false
	}
	if logged && b.log != nil {
		line, _ := json.Marshal(map[string]any{"type": "kamar_user", "text": text, "at": time.Now().UTC().Format(time.RFC3339)})
		b.log.Write(append(line, '\n'))
	}
	return true
}

// send writes line to the agent as it is, such as the answer to what it asked.
func (b *inbox) send(line []byte) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.stdin == nil {
		return false
	}
	_, err := b.stdin.Write(append(line, '\n'))
	return err == nil
}

func (b *inbox) listen(next func() []string, stopped <-chan struct{}) {
	if next == nil {
		return
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-stopped:
			return
		case <-tick.C:
		}
		// The messages are taken only while the agent can still read them: closing waits for this round.
		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			return
		}
		for _, text := range next() {
			b.sayLocked(text, true)
		}
		b.mu.Unlock()
	}
}

func (b *inbox) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	if b.stdin != nil {
		b.stdin.Close()
	}
}

// lockedWriter lets the run's output and what the user says share its log.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	if l.w == nil {
		return len(p), nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// stamped is a line of the run's events with when it came, which Claude Code does not say, as kamar_at.
func stamped(line []byte, at time.Time) []byte {
	rest, ok := bytes.CutPrefix(bytes.TrimLeft(line, " \t"), []byte("{"))
	if !ok || !json.Valid(line) {
		return line
	}
	head := `{"kamar_at":"` + at.UTC().Format("2006-01-02T15:04:05.000Z07:00") + `"`
	if !bytes.HasPrefix(bytes.TrimLeft(rest, " \t"), []byte("}")) {
		head += ","
	}
	return append([]byte(head), rest...)
}

// pieceEvery is how often, at most, a run gives what its agent is writing.
const pieceEvery = 500 * time.Millisecond

// pieces joins what Claude Code writes, which it sends a few letters at a time, each in an event many times its size.
type pieces struct {
	kind, text string
	given      time.Time
}

// join is the line to take instead of line: itself, but for the stream events, of which it gives only those with what
// the agent wrote since the last, once it is time for them, and nothing otherwise.
func (p *pieces) join(line []byte, now time.Time) []byte {
	var e struct {
		Type   string `json:"type"`
		Parent string `json:"parent_tool_use_id"`
		Event  struct {
			Type  string `json:"type"`
			Delta struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Thinking string `json:"thinking"`
			} `json:"delta"`
		} `json:"event"`
	}
	stream := bytes.Contains(line, []byte(`"stream_event"`))
	if !stream && p.text == "" || json.Unmarshal(line, &e) != nil {
		return line
	}
	if e.Type != "stream_event" {
		if e.Type == "assistant" && e.Parent == "" {
			// The message, whole, has what was left to give.
			p.text = ""
		}
		return line
	}
	d := e.Event.Delta
	if e.Parent != "" || e.Event.Type != "content_block_delta" || (d.Type != "text_delta" && d.Type != "thinking_delta") {
		return nil
	}
	if d.Type != p.kind {
		p.kind, p.text = d.Type, ""
	}
	p.text += d.Text + d.Thinking
	cut := strings.LastIndexAny(p.text, " \t\n") + 1
	if cut == 0 || now.Sub(p.given) < pieceEvery {
		return nil
	}
	said := p.text[:cut]
	p.text, p.given = p.text[cut:], now
	field := strings.TrimSuffix(p.kind, "_delta")
	// A secret is looked for in the line as it is, so its &, < and > stay as Claude Code writes them.
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]any{"type": "stream_event", "event": map[string]any{"type": "content_block_delta",
		"delta": map[string]string{"type": p.kind, field: said}}})
	return out.Bytes()
}

// read takes the run's events until its output ends, calling resulted once when the run is over, as ending tells, and
// answer, when set, with each control request.
func (r Runner) read(stdout io.Reader, log io.Writer, resulted func(), answer func([]byte)) (Result, bool, error) {
	var res Result
	found := false
	if resulted == nil {
		resulted = func() {}
	}
	end := ending{wait: r.linger(), over: sync.OnceFunc(resulted), log: func(line string) {
		if log != nil {
			io.WriteString(log, line+"\n")
		}
	}}
	defer end.stop()
	br := bufio.NewReaderSize(stdout, 1<<16)
	var writing pieces
	for {
		line, err := br.ReadBytes('\n')
		now := time.Now()
		if line = writing.join(line, now); len(bytes.TrimSpace(line)) > 0 {
			if log != nil {
				if _, werr := log.Write(stamped(line, now)); werr != nil {
					return res, found, werr
				}
			}
			result := r.handle(bytes.TrimSpace(line), &res, &found)
			end.saw(line, result, res.IsError)
			if answer != nil && bytes.Contains(line, []byte(`"control_request"`)) {
				answer(bytes.TrimSpace(line))
			}
		}
		if errors.Is(err, io.EOF) {
			return res, found, nil
		}
		if err != nil {
			return res, found, err
		}
	}
}

// handle takes one event into res, and says whether it is a result.
func (r Runner) handle(line []byte, res *Result, found *bool) bool {
	var head struct {
		Type    string `json:"type"`
		Subtype string `json:"subtype"`
	}
	if json.Unmarshal(line, &head) != nil {
		return false
	}
	if r.OnEvent != nil {
		r.OnEvent(Event{Type: head.Type, Subtype: head.Subtype, Raw: append(json.RawMessage(nil), line...), Folder: r.folder})
	}
	switch head.Type {
	case "system":
		var e struct {
			SessionID string `json:"session_id"`
		}
		if head.Subtype == "init" && json.Unmarshal(line, &e) == nil && !*found {
			res.SessionID = e.SessionID
		}
	case "rate_limit_event":
		var e rateLimitEvent
		if json.Unmarshal(line, &e) == nil {
			res.Usage = e.usage()
			if e.Info.Status == "rejected" {
				res.rejected, res.Frees = true, e.frees()
			}
		}
	case "result":
		var e resultEvent
		if json.Unmarshal(line, &e) == nil {
			*found = true
			res.SessionID, res.Subtype, res.IsError, res.Text = e.SessionID, e.Subtype, e.IsError, e.Result
			res.hitLimit = e.APIErrorStatus == 429 && e.APIError == "usage_limit_reached"
			// A run that left something in the background gives a result for each turn: each counts its own, and the
			// cost of the whole session.
			res.CostUSD = e.TotalCostUSD
			res.Turns += e.NumTurns
			res.Denials += len(e.PermissionDenials)
			res.Tokens.Input += e.Usage.Input
			res.Tokens.Output += e.Usage.Output
			res.Tokens.CacheWrite += e.Usage.CacheWrite
			res.Tokens.CacheRead += e.Usage.CacheRead
			if len(e.Structured) > 0 && string(e.Structured) != "null" {
				res.Structured = e.Structured
			}
			return true
		}
	}
	return false
}

type resultEvent struct {
	Subtype      string  `json:"subtype"`
	IsError      bool    `json:"is_error"`
	Result       string  `json:"result"`
	SessionID    string  `json:"session_id"`
	NumTurns     int     `json:"num_turns"`
	TotalCostUSD float64 `json:"total_cost_usd"`
	Usage        struct {
		Input      int64 `json:"input_tokens"`
		Output     int64 `json:"output_tokens"`
		CacheWrite int64 `json:"cache_creation_input_tokens"`
		CacheRead  int64 `json:"cache_read_input_tokens"`
	} `json:"usage"`
	PermissionDenials []json.RawMessage `json:"permission_denials"`
	Structured        json.RawMessage   `json:"structured_output"`
	APIErrorStatus    int               `json:"api_error_status"`
	APIError          string            `json:"api_error"`
}

type rateLimitEvent struct {
	Info struct {
		Status   string `json:"status"`
		ResetsAt int64  `json:"resetsAt"`
		Windows  map[string]struct {
			Utilization float64 `json:"utilization"`
			ResetsAt    int64   `json:"resetsAt"`
			Status      string  `json:"status"`
		} `json:"unifiedWindows"`
	} `json:"rate_limit_info"`
}

// UsageOf is the plan's usage a rate_limit_event of a run says, as the run goes; false for any other event.
func UsageOf(e Event) (Usage, bool) {
	if e.Type != "rate_limit_event" {
		return Usage{}, false
	}
	var r rateLimitEvent
	if json.Unmarshal(e.Raw, &r) != nil || r.Info.Status == "" {
		return Usage{}, false
	}
	u := r.usage()
	u.Folder = e.Folder
	return u, true
}

func (e rateLimitEvent) usage() Usage {
	u := Usage{Status: e.Info.Status}
	window := func(name string) Window {
		w, ok := e.Info.Windows[name]
		if !ok {
			return Window{}
		}
		return Window{Utilization: w.Utilization, ResetsAt: time.Unix(w.ResetsAt, 0), Status: w.Status}
	}
	u.FiveHour, u.SevenDay = window("five_hour"), window("seven_day")
	return u
}

// frees is when a rejected event says the plan takes runs again: its own resetsAt, or that of the latest window it
// rejects.
func (e rateLimitEvent) frees() time.Time {
	at := e.Info.ResetsAt
	for _, w := range e.Info.Windows {
		if w.Status == "rejected" && w.ResetsAt > at {
			at = w.ResetsAt
		}
	}
	if at == 0 {
		return time.Time{}
	}
	return time.Unix(at, 0)
}

// limitText is what Claude Code says when the plan's limit stops a run, such as "You've hit your 5-hour limit · resets
// 3pm (Europe/Madrid)".
var limitText = regexp.MustCompile(`(?i)hit your (5-hour|weekly|session)? ?limit\s*·\s*resets\s+([^(\n]+?)\s*(?:\(([^)\n]+)\))?\s*$`)

// limited marks a run the plan's limit stopped, now being when it ended: one whose result is the 429 of the usage
// limit, or that ended in error, or without a result, after the plan rejected it. When no event said when the plan
// frees, its result's text may, and its usage, when no event rejected it, says the window the limit names is full
// until then, or until a time nobody said.
func (res *Result) limited(found bool, now time.Time) {
	res.Limited = res.hitLimit || (res.rejected && (!found || res.IsError))
	if !res.Limited {
		res.Frees = time.Time{}
		return
	}
	var weekly bool
	if m := limitText.FindStringSubmatch(strings.TrimSpace(res.Text)); m != nil {
		weekly = strings.EqualFold(m[1], "weekly")
		if at, ok := resetTime(m[2], m[3], now); ok && res.Frees.IsZero() {
			res.Frees = at
		}
	}
	if res.Usage.Status == "rejected" {
		return
	}
	// Only the window the limit names is known full; the other stays as the run said it, or unknown.
	full := Window{Utilization: 1, ResetsAt: res.Frees, Status: "rejected"}
	res.Usage.Status = "rejected"
	if weekly {
		res.Usage.SevenDay = full
	} else {
		res.Usage.FiveHour = full
	}
}

// tail keeps the last few KB written to it, enough to say why a process failed.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - 4096; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}
