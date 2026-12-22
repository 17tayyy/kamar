package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

// What a check of kamar doctor found.
const (
	checkOK   = "ok"
	checkWarn = "warn"
	checkFail = "FAIL"
)

// checked is what one check of kamar doctor found: how it went, what it saw and, when it is not ok, how to fix it.
type checked struct {
	Name   string
	Status string
	Detail string
	Fix    string
}

// doctor checks what kamar needs on this computer. Claude is the claude binary, Listen where kamar serve listens, OS
// the system it runs on, GitHubAPI GitHub's API, and Data kamar's data folder.
type doctor struct {
	Claude    string
	Listen    string
	OS        string
	GitHubAPI string
	Data      string
}

func newDoctorCmd() *cobra.Command {
	d := doctor{OS: runtime.GOOS}
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check what kamar needs on this computer, and say how to fix what fails",
		Long: "Check what kamar needs on this computer: Claude Code, its sign-in and that claude -p reads its plan, git and who commits,\n" +
			"GitHub and its token, the service manager, kamar's data folder, kamar.yaml, the port kamar\n" +
			"serve listens on and where kamar worker keeps its log. Each check that fails says how to fix it; a warning is something\n" +
			"kamar works without. The exit status is 1 when a check fails.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			data, err := dataDir()
			if err != nil {
				return err
			}
			d.Data = data
			fs := d.check(cmd.Context())
			if failed := printChecks(cmd.OutOrStdout(), fs); failed > 0 {
				return errQuiet
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&d.Listen, "listen", "127.0.0.1:7473", "where kamar serve listens, as its --listen")
	cmd.Flags().StringVar(&d.Claude, "claude", "", "the claude binary to run")
	_ = cmd.Flags().MarkHidden("claude")
	return cmd
}

// printFindings prints each checked, with its fix when it is not ok, and a last line, and says how many failed.
func printChecks(out io.Writer, fs []checked) (failed int) {
	warned := 0
	for _, f := range fs {
		fmt.Fprintf(out, "%-4s  %s: %s\n", f.Status, f.Name, f.Detail)
		if f.Status != checkOK && f.Fix != "" {
			fmt.Fprintf(out, "      fix: %s\n", strings.ReplaceAll(f.Fix, "\n", "\n           "))
		}
		switch f.Status {
		case checkFail:
			failed++
		case checkWarn:
			warned++
		}
	}
	switch {
	case failed > 0:
		fmt.Fprintf(out, "\n%d %s to fix before kamar can run here.\n", failed, plural(failed, "thing", "things"))
	case warned > 0:
		fmt.Fprintf(out, "\nkamar can run here; %d %s it works without.\n", warned, plural(warned, "warning is something", "warnings are things"))
	default:
		fmt.Fprintln(out, "\nkamar has all it needs here.")
	}
	return failed
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// check runs every check, in order.
func (d doctor) check(ctx context.Context) []checked {
	var fs []checked
	claude, found := d.claudeFound(ctx)
	fs = append(fs, found)
	if claude != "" {
		session := d.claudeSession(ctx, claude)
		fs = append(fs, session)
		if session.Status == checkOK {
			fs = append(fs, d.claudePlan(ctx, claude))
		}
	}
	git, found := gitFound(ctx)
	fs = append(fs, found)
	if git {
		fs = append(fs, gitIdentity(ctx))
	}
	fs = append(fs, d.gitHub(ctx), ghFound(ctx), d.service(ctx), d.dataFolder(), configFile(), d.port(ctx), workerLogKeptAt())
	return fs
}

// output runs a command for at most 30 seconds and gives what it printed.
func output(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return strings.TrimSpace(string(out)), err
}

func (d doctor) claudeFound(ctx context.Context) (string, checked) {
	f := checked{Name: "Claude Code"}
	bin := d.Claude
	if bin == "" {
		bin = "claude"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		f.Status, f.Detail = checkFail, "kamar cannot find "+bin+": its agents are Claude Code"
		f.Fix = "install it with curl -fsSL https://claude.ai/install.sh | bash, and make sure claude is on your PATH"
		return "", f
	}
	version, err := output(ctx, path, "--version")
	if err != nil || version == "" {
		f.Status, f.Detail = checkFail, path+" does not run: "+errText(err)
		f.Fix = "install it again with curl -fsSL https://claude.ai/install.sh | bash"
		return "", f
	}
	f.Status, f.Detail = checkOK, firstLine(version)+" at "+path
	return path, f
}

func (d doctor) claudeSession(ctx context.Context, claude string) checked {
	f := checked{Name: "Claude Code's sign-in"}
	out, err := output(ctx, claude, "auth", "status", "--json")
	var status struct {
		LoggedIn   *bool  `json:"loggedIn"`
		AuthMethod string `json:"authMethod"`
	}
	if jerr := json.Unmarshal([]byte(out), &status); jerr != nil || status.LoggedIn == nil {
		f.Status, f.Detail = checkWarn, "kamar could not tell whether it is signed in: "+errText(errors.Join(err, jerr))
		f.Fix = "update it with claude update, and run claude to sign in if it asks"
		return f
	}
	if !*status.LoggedIn {
		if c, err := config.Load(); err == nil && len(c.ClaudeAccounts) > 0 {
			f.Status, f.Detail = checkWarn, "not signed in: its agents run only with the accounts paid by use of kamar.yaml"
			f.Fix = "choose one of them in Settings › Computers; or, to use a subscription, run claude and sign in with /login"
			return f
		}
		if _, err := loadWorker(); err == nil {
			f.Status, f.Detail = checkWarn, "not signed in: the tasks of kamar's server run here only with an account paid by use"
			f.Fix = "choose one for this computer in Settings › Computers; or, to use a subscription, run claude and sign in with /login"
			return f
		}
		f.Status, f.Detail = checkFail, "not signed in: its agents cannot run"
		f.Fix = "run claude and sign in with /login, with the account whose plan kamar's agents use"
		return f
	}
	f.Status, f.Detail = checkOK, "signed in"
	if status.AuthMethod != "" {
		f.Detail += " (" + status.AuthMethod + ")"
	}
	return f
}

// claudePlan checks that claude -p, which runs kamar's agents, reads the subscription Claude Code is signed in to: its
// bare mode takes only an API key. It asks /usage, which spends nothing.
func (d doctor) claudePlan(ctx context.Context, claude string) checked {
	f := checked{Name: "Claude Code's plan"}
	who, err := account.Identify(ctx, claude, "")
	if err != nil || !who.SignedIn {
		f.Status, f.Detail = checkWarn, "kamar could not tell whose plan it is: "+errText(err)
		f.Fix = "run claude and sign in with /login, with the account whose plan kamar's agents use"
		return f
	}
	if who.Plan == "" {
		f.Status, f.Detail = checkOK, "no subscription: its agents are paid by use"
		return f
	}
	dir, err := os.MkdirTemp("", "kamar-doctor-")
	if err != nil {
		f.Status, f.Detail = checkWarn, "kamar could not ask for it: "+err.Error()
		return f
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	u, _, err := agent.Runner{Binary: claude}.AskUsage(ctx, dir)
	switch {
	case err == nil:
		f.Status, f.Detail = checkOK, "claude -p reads the "+who.Plan+" subscription: "+u.String()
	case agent.Unread(err):
		f.Status, f.Detail = checkFail, "claude -p does not read the "+who.Plan+" subscription, as in its bare mode: kamar's agents cannot run with it"
		f.Fix = "run claude and sign in again with /login, in case the session is over;\n" +
			"or go back to a Claude Code that reads it, with claude install <version>, or update kamar;\n" +
			"or choose an account with an API key, Bedrock or Vertex in Settings › Computers"
	default:
		f.Status, f.Detail = checkWarn, "claude -p says nothing kamar can read of the plan: "+errText(err)
		f.Fix = "run claude -p /usage to see what it says, and update kamar"
	}
	return f
}

func gitFound(ctx context.Context) (bool, checked) {
	f := checked{Name: "git"}
	path, err := exec.LookPath("git")
	if err != nil {
		f.Status, f.Detail = checkFail, "kamar cannot find git: it keeps each task in a git worktree"
		f.Fix = "install git with your system's package manager, such as apt install git or brew install git"
		return false, f
	}
	version, err := output(ctx, path, "--version")
	if err != nil {
		f.Status, f.Detail = checkFail, path+" does not run: "+errText(err)
		f.Fix = "install git again with your system's package manager"
		return false, f
	}
	f.Status, f.Detail = checkOK, version
	return true, f
}

func gitIdentity(ctx context.Context) checked {
	f := checked{Name: "who commits"}
	name, _ := output(ctx, "git", "config", "--global", "--get", "user.name")
	email, _ := output(ctx, "git", "config", "--global", "--get", "user.email")
	if name == "" || email == "" {
		f.Status, f.Detail = checkFail, "git has no user.name or user.email: kamar run and kamar serve commit as them"
		f.Fix = "git config --global user.name \"Your Name\" and git config --global user.email you@example.com,\n" +
			"or give kamar run and kamar serve --author \"Name <email>\""
		return f
	}
	f.Status, f.Detail = checkOK, "the agents' commits are by "+name+" <"+email+">"
	return f
}

func (d doctor) gitHub(ctx context.Context) checked {
	f := checked{Name: "GitHub"}
	path, err := github.TokenFile()
	if err != nil {
		f.Status, f.Detail = checkWarn, err.Error()
		return f
	}
	howTo := "connect GitHub in the app's Settings, or save a fine-grained token with Contents and Pull requests\n" +
		"set to read and write in " + path + ", readable only by you (chmod 600)"
	if _, err := os.Stat(path); err == nil {
		token, err := github.ReadToken(path)
		if err != nil {
			f.Status, f.Detail, f.Fix = checkFail, "its token: "+err.Error(), howTo
			return f
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		who, err := (github.Client{Token: token, API: d.GitHubAPI}).User(ctx)
		if err != nil {
			f.Status, f.Detail = checkFail, "GitHub does not take the token in "+path+": "+err.Error()
			f.Fix = "make a new one and save it there: " + howTo
			return f
		}
		f.Status, f.Detail = checkOK, "the token in "+path+" is "+who+"'s"
		return f
	}
	if github.Connected() {
		f.Status, f.Detail = checkOK, "connected through kamar's app"
		return f
	}
	f.Status, f.Detail, f.Fix = checkWarn, "not connected: kamar works on local repositories without it, but opens no pull requests on GitHub", howTo
	return f
}

func ghFound(ctx context.Context) checked {
	f := checked{Name: "gh"}
	path, err := exec.LookPath("gh")
	if err != nil {
		f.Status, f.Detail = checkOK, "not installed, which kamar does not need: it reaches GitHub with its own token"
		return f
	}
	if _, err := output(ctx, path, "auth", "status"); err != nil {
		f.Status, f.Detail = checkWarn, "installed but not signed in: kamar does not need it, but your repository's scripts may"
		f.Fix = "gh auth login"
		return f
	}
	f.Status, f.Detail = checkOK, "signed in"
	return f
}

func (d doctor) service(ctx context.Context) checked {
	f := checked{Name: "service manager"}
	switch d.OS {
	case "linux":
		path, err := exec.LookPath("systemctl")
		if err == nil {
			_, err = output(ctx, path, "--user", "show-environment")
		}
		if err != nil {
			f.Status, f.Detail = checkWarn, "no systemd for your user: kamar runs, but cannot hold its tasks to a memory limit nor run as a service"
			f.Fix = "run kamar where systemd's user manager runs, as in a login session; on a server, loginctl enable-linger " + userName() +
				"\nkeeps it running when you are not logged in"
			return f
		}
		f.Status, f.Detail = checkOK, "systemd runs for your user: kamar serve can run as a user service, and its tasks get memory limits"
	case "darwin":
		if _, err := exec.LookPath("launchctl"); err != nil {
			f.Status, f.Detail, f.Fix = checkWarn, "no launchctl: kamar worker cannot keep itself running", "run kamar worker by hand"
			return f
		}
		f.Status, f.Detail = checkOK, "launchd keeps kamar worker running once it starts"
	default:
		f.Status, f.Detail = checkOK, "nothing to check on "+d.OS
	}
	return f
}

func userName() string {
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	return "$USER"
}

func (d doctor) dataFolder() checked {
	f := checked{Name: "data folder"}
	fix := "make it yours (chown -R " + userName() + " " + d.Data + "), or set KAMAR_DATA to a folder you can write"
	info, err := os.Stat(d.Data)
	switch {
	case err == nil && !info.IsDir():
		f.Status, f.Detail, f.Fix = checkFail, d.Data+" is a file, not a folder", "move it away, or set KAMAR_DATA to another folder"
		return f
	case err == nil:
		if err := writable(d.Data); err != nil {
			f.Status, f.Detail, f.Fix = checkFail, "kamar cannot write in "+d.Data+": "+err.Error(), fix
			return f
		}
		f.Status, f.Detail = checkOK, d.Data
		return f
	case !errors.Is(err, os.ErrNotExist):
		f.Status, f.Detail, f.Fix = checkFail, err.Error(), fix
		return f
	}
	parent := filepath.Dir(d.Data)
	for {
		if _, err := os.Stat(parent); err == nil || filepath.Dir(parent) == parent {
			break
		}
		parent = filepath.Dir(parent)
	}
	if err := writable(parent); err != nil {
		f.Status, f.Detail, f.Fix = checkFail, "kamar cannot make "+d.Data+": "+err.Error(), fix
		return f
	}
	f.Status, f.Detail = checkOK, d.Data+", which kamar makes the first time it runs"
	return f
}

// workerLogKeptAt says where kamar worker keeps its log on this computer, and when it last wrote in it.
func workerLogKeptAt() checked {
	f := checked{Name: "kamar worker's log", Status: checkOK}
	path, err := workerLogFile()
	if err != nil {
		f.Status, f.Detail = checkWarn, err.Error()
		return f
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		f.Detail = "none yet: kamar worker keeps it in " + path + " once it runs here"
	case err != nil:
		f.Status, f.Detail, f.Fix = checkWarn, err.Error(), "make its folder yours: chown -R "+userName()+" "+filepath.Dir(path)
	default:
		f.Detail = fmt.Sprintf("%s, last written %s; the ones before it are beside it, as worker.log.1", path, info.ModTime().Format("2006-01-02 15:04"))
	}
	return f
}

// writable says why kamar cannot write in dir, if it cannot.
func writable(dir string) error {
	file, err := os.CreateTemp(dir, ".kamar-doctor-*")
	if err != nil {
		return errors.Unwrap(err)
	}
	file.Close()
	return os.Remove(file.Name())
}

func configFile() checked {
	f := checked{Name: "kamar.yaml"}
	dir, err := config.Dir()
	if err != nil {
		f.Status, f.Detail = checkFail, err.Error()
		return f
	}
	path := filepath.Join(dir, "kamar.yaml")
	c, err := config.LoadFile(path)
	if err != nil {
		f.Status, f.Detail = checkFail, err.Error()
		f.Fix = "fix what it names by hand, or move " + path + " away to start again"
		return f
	}
	if _, err := os.Stat(path); err != nil {
		f.Status, f.Detail = checkOK, "none yet at "+path+": kamar init adds a repository to it"
		return f
	}
	f.Status, f.Detail = checkOK, fmt.Sprintf("%s, with %d %s", path, len(c.Repos), plural(len(c.Repos), "repository", "repositories"))
	return f
}

func (d doctor) port(ctx context.Context) checked {
	f := checked{Name: "port"}
	ln, err := net.Listen("tcp", d.Listen)
	if err == nil {
		ln.Close()
		f.Status, f.Detail = checkOK, d.Listen+" is free for kamar serve"
		return f
	}
	if kamarAt(ctx, d.Listen) {
		f.Status, f.Detail = checkOK, "kamar serve runs at "+d.Listen+" already"
		return f
	}
	f.Status, f.Detail = checkFail, d.Listen+" is taken by another program: "+errText(errors.Unwrap(err))
	f.Fix = "stop what holds it, or start kamar serve with --listen at another address, such as 127.0.0.1:7474"
	return f
}

// kamarProbe is a path of kamar's API no route has, which kamar serve answers, with no pairing, with its own error.
const kamarProbe = "/api/kamar-doctor"

// kamarAt says whether what listens at addr is a kamar serve: it answers kamarProbe as kamar answers a path it lacks.
func kamarAt(ctx context.Context, addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+kamarProbe, nil)
	if err != nil {
		return false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var body struct {
		Error string `json:"error"`
	}
	return res.StatusCode == http.StatusNotFound && json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&body) == nil &&
		body.Error == "no such endpoint: GET "+kamarProbe
}

func errText(err error) string {
	if err == nil {
		return "it printed nothing"
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return firstLine(string(exit.Stderr))
	}
	return err.Error()
}
