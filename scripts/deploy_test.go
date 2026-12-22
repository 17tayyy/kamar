package scripts

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// fakes stand in for the tools make deploy calls: ssh and scp run on this computer, in place of the server; sudo
// drops its options; install logs how it was called and leaves out the owner, which only root may give; systemctl answers for a kamar service that starts what
// $FAKE/execstart names, and its restart leaves under $FAKE/proc a process that runs that, or what $FAKE/runs names;
// go and make only say they ran, go test fails with what $FAKE/go-test holds when there is one, and make leaves a fake
// kamar that prints its version and the running tasks the test names, and makes kamar.db when there is none, as
// kamar's store does.
var fakes = map[string]string{
	"ssh": `while [ "${1#-}" != "$1" ]; do shift; done
shift
echo "ssh $*" >> "$FAKE/log"
exec sh -c "$*"`,
	"scp": `files=""
while [ $# -gt 1 ]; do
	case $1 in -*) ;; *) files="$files $1" ;; esac
	shift
done
echo "scp$files" >> "$FAKE/log"
cp -r $files "${1#*:}"`,
	"sudo": `while [ $# -gt 0 ]; do case $1 in -u) shift 2 ;; -*) shift ;; *) break ;; esac; done
exec "$@"`,
	"systemctl": `echo "systemctl $*" >> "$FAKE/log"
case "$*" in
"show -p User --value kamar") if [ -f "$FAKE/user" ]; then cat "$FAKE/user"; else id -un; fi ;;
"show -p ExecStart --value kamar") [ ! -f "$FAKE/execstart" ] || cat "$FAKE/execstart" ;;
"show -p MainPID --value kamar") if [ -d "$FAKE/proc/4242" ]; then echo 4242; else echo 0; fi ;;
"show -p Environment --value kamar") echo "KAMAR_DATA=$FAKE/data LANG=C" ;;
"is-active --quiet kamar") [ ! -f "$FAKE/inactive" ] ;;
"restart kamar")
	runs=$(cat "$FAKE/runs" 2>/dev/null || sed -n 's/^{ path=\([^ ;]*\) ;.*/\1/p' "$FAKE/execstart")
	mkdir -p "$FAKE/proc/4242"
	ln -sf "$runs" "$FAKE/proc/4242/exe"
	printf 'HOME=%s\0KAMAR_DATA=%s\0' "$FAKE" "$FAKE/data" > "$FAKE/proc/4242/environ" ;;
esac`,
	"install": `echo "install $*" >> "$FAKE/log"
n=$#
while [ "$n" -gt 0 ]; do
	a=$1; shift; n=$((n - 1))
	case $a in -o | -g) shift; n=$((n - 1)) ;; *) set -- "$@" "$a" ;; esac
done
PATH=${PATH#*:} exec install "$@"`,
	"go": `echo "go $*" >> "$FAKE/log"
if [ "$1" = test ] && [ -f "$FAKE/go-test" ]; then cat "$FAKE/go-test"; exit 1; fi
echo "ran go $*"`,
	"make": `echo "make $*" >> "$FAKE/log"
version=${2#VERSION=}
mkdir -p build/dist
printf '#!/bin/sh\ncase $1 in version) echo kamar %s ;; *) exec "$FAKE/kamar-tasks" "$@" ;; esac\n' "$version" > build/kamar-linux-amd64
chmod +x build/kamar-linux-amd64
echo mac > build/dist/kamar-darwin-arm64`,
	"kamar-tasks": `echo "kamar $* as KAMAR_DATA=$KAMAR_DATA" >> "$FAKE/log"
mkdir -p "$KAMAR_DATA" && touch "$KAMAR_DATA/kamar.db"
case "$*" in
"pause --status")
	if [ -f "$FAKE/paused" ]; then echo "paused since 2026-11-18T10:00:00+01:00"; else echo "not paused"; fi ;;
pause) touch "$FAKE/paused" ;;
resume) rm -f "$FAKE/paused" ;;
tasks*)
	if [ -s "$FAKE/running" ]; then
		head -n 1 "$FAKE/running"
		tail -n +2 "$FAKE/running" > "$FAKE/rest"
		mv "$FAKE/rest" "$FAKE/running"
	fi ;;
esac`,
}

type deploy struct {
	repo, fake string
	env        []string
}

func setup(t *testing.T) deploy {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("make deploy runs on a Unix shell")
	}
	// Reading the scripts makes go test's cache depend on them, since it does not see what a test runs.
	for _, f := range []string{"deploy.sh", "deploy-remote.sh"} {
		if _, err := os.ReadFile(f); err != nil {
			t.Fatal(err)
		}
	}
	d := deploy{repo: t.TempDir(), fake: t.TempDir()}
	bin := filepath.Join(d.fake, "bin")
	os.MkdirAll(bin, 0o755)
	os.MkdirAll(filepath.Join(d.fake, "data"), 0o755)
	os.WriteFile(filepath.Join(d.fake, "data", "kamar.db"), nil, 0o644)
	for name, body := range fakes {
		path := filepath.Join(bin, name)
		if name == "kamar-tasks" {
			path = filepath.Join(d.fake, name)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d.oldKamar(t, filepath.Join(d.fake, "kamar"))
	d.execStart(t, filepath.Join(d.fake, "kamar"))
	d.env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "FAKE="+d.fake, "KAMAR_DEPLOY_BIN="+filepath.Join(d.fake, "kamar"),
		"KAMAR_DEPLOY_PROC="+filepath.Join(d.fake, "proc"),
		"KAMAR_DEPLOY_SETTLE=0", "KAMAR_DEPLOY_POLL=0", "KAMAR_DEPLOY_SSH=deploy@kamar.test", "WAIT=", "FORCE=",
		"HOME="+d.fake, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir, cmd.Env = d.repo, d.env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(d.repo, ".gitignore"), []byte("/build/\n"), 0o644)
	git("add", ".")
	git("commit", "-q", "-m", "first")
	return d
}

// oldKamar leaves at path a kamar that says it is kamar old.
func (d deploy) oldKamar(t *testing.T, path string) {
	t.Helper()
	server := "#!/bin/sh\ncase $1 in version) echo kamar old ;; *) exec \"$FAKE/kamar-tasks\" \"$@\" ;; esac\n"
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(server), 0o755); err != nil {
		t.Fatal(err)
	}
}

// execStart makes the service start kamar from path, as systemctl show -p ExecStart says it.
func (d deploy) execStart(t *testing.T, path string) {
	t.Helper()
	line := "{ path=" + path + " ; argv[]=" + path + " serve --listen 127.0.0.1:7473 ; ignore_errors=no ; start_time=[n/a] ; stop_time=[n/a] ; pid=0 ; code=(null) ; status=0/0 }\n"
	if err := os.WriteFile(filepath.Join(d.fake, "execstart"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (d deploy) run(t *testing.T, env ...string) (string, error) {
	t.Helper()
	script, err := filepath.Abs("deploy.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", script)
	cmd.Dir, cmd.Env = d.repo, append(d.env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (d deploy) log() string {
	b, _ := os.ReadFile(filepath.Join(d.fake, "log"))
	return string(b)
}

func (d deploy) running(t *testing.T, lines ...string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d.fake, "running"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (d deploy) version(t *testing.T) string {
	t.Helper()
	return versionOf(t, filepath.Join(d.fake, "kamar"))
}

func versionOf(t *testing.T, path string) string {
	t.Helper()
	out, err := exec.Command(path, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestDeployNeedsTheServer(t *testing.T) {
	d := setup(t)
	out, err := d.run(t, "KAMAR_DEPLOY_SSH=")
	if err == nil || !strings.Contains(out, "KAMAR_DEPLOY_SSH is not set") || d.log() != "" {
		t.Errorf("without KAMAR_DEPLOY_SSH: %v\n%s\nlog:\n%s", err, out, d.log())
	}
}

func TestDeployRefusesAnUncommittedTree(t *testing.T) {
	d := setup(t)
	os.WriteFile(filepath.Join(d.repo, "new.go"), []byte("package x\n"), 0o644)
	out, err := d.run(t)
	if err == nil || !strings.Contains(out, "uncommitted changes") || !strings.Contains(out, "failed at: checking the tree is committed") || d.log() != "" {
		t.Errorf("with a dirty tree: %v\n%s\nlog:\n%s", err, out, d.log())
	}
}

func TestDeployRefusesWhileTasksRun(t *testing.T) {
	d := setup(t)
	d.running(t, "ab12cd34 on desktop, since 5m: Fix the pager")
	out, err := d.run(t)
	if err == nil || !strings.Contains(out, "ab12cd34 on desktop, since 5m: Fix the pager") || !strings.Contains(out, "tasks are running") {
		t.Errorf("with a task running: %v\n%s", err, out)
	}
	log := d.log()
	if !strings.Contains(log, "go vet ./...") || !strings.Contains(log, "go test ./...") || strings.Contains(log, "make") || strings.Contains(log, "restart") {
		t.Errorf("it checked the code and then built or restarted anyway:\n%s", log)
	}
	if d.version(t) != "kamar old" {
		t.Error("it installed kamar")
	}
}

func TestDeployInstallsAndChecksTheVersion(t *testing.T) {
	d := setup(t)
	out, err := d.run(t)
	if err != nil || !strings.Contains(out, "deployed kamar") {
		t.Fatalf("deploy: %v\n%s", err, out)
	}
	head, _ := exec.Command("git", "-C", d.repo, "rev-parse", "--short", "HEAD").Output()
	want := "kamar " + strings.TrimSpace(string(head))
	if got := d.version(t); got != want {
		t.Errorf("installed %q, want %q", got, want)
	}
	if b, err := os.ReadFile(filepath.Join(d.fake, "data", "dist", "kamar-darwin-arm64")); err != nil || string(b) != "mac\n" {
		t.Errorf("dist in the data folder: %q, %v", b, err)
	}
	log := d.log()
	for _, want := range []string{"kamar tasks --running as KAMAR_DATA=" + d.fake + "/data", "make server VERSION=", "systemctl restart kamar", "systemctl is-active --quiet kamar"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "kamar pause as") || strings.Contains(log, "kamar resume") {
		t.Errorf("it paused or resumed the queue without WAIT:\n%s", log)
	}
	if strings.Index(log, "go test") > strings.Index(log, "tasks --running") || strings.Index(log, "tasks --running") > strings.Index(log, "make server") {
		t.Errorf("the steps ran out of order:\n%s", log)
	}
}

func TestDeployWaitsForTheRunningTasks(t *testing.T) {
	d := setup(t)
	d.running(t, "ab12cd34 on desktop, since 5m: Fix the pager", "ab12cd34 on desktop, since 6m: Fix the pager")
	out, err := d.run(t, "WAIT=1")
	if err != nil || !strings.Contains(out, "waiting for:\nab12cd34 on desktop") || !strings.Contains(out, "deployed kamar") {
		t.Fatalf("deploy with WAIT=1: %v\n%s", err, out)
	}
	log := d.log()
	pause, restart, resume := strings.Index(log, "kamar pause as"), strings.Index(log, "restart kamar"), strings.Index(log, "kamar resume")
	if pause < 0 || restart < pause || resume < restart {
		t.Errorf("it did not pause, deploy and resume, in that order:\n%s", log)
	}
}

func TestDeployResumesTheQueueWhenItFails(t *testing.T) {
	d := setup(t)
	os.WriteFile(filepath.Join(d.fake, "inactive"), nil, 0o644)
	out, err := d.run(t, "WAIT=1")
	if err == nil || !strings.Contains(out, "kamar is not active after the restart") || !strings.Contains(out, "failed at: installing and restarting kamar") {
		t.Errorf("with the service down after the restart: %v\n%s", err, out)
	}
	if !strings.Contains(d.log(), "kamar resume") {
		t.Errorf("the queue stayed paused:\n%s", d.log())
	}
}

func TestDeployForcedDoesNotLookAtTheTasks(t *testing.T) {
	d := setup(t)
	d.running(t, "ab12cd34 on desktop, since 5m: Fix the pager")
	out, err := d.run(t, "FORCE=1")
	if err != nil || !strings.Contains(out, "deployed kamar") || strings.Contains(d.log(), "tasks --running") {
		t.Errorf("deploy with FORCE=1: %v\n%s\nlog:\n%s", err, out, d.log())
	}
}

func TestDeployLooksAgainBeforeRestarting(t *testing.T) {
	d := setup(t)
	d.running(t, "", "ef56ab78 on kamar's server, since 1m: Started during the build")
	out, err := d.run(t)
	if err == nil || !strings.Contains(out, "ef56ab78 on kamar's server") || !strings.Contains(out, "tasks are running") ||
		!strings.Contains(out, "failed at: installing and restarting kamar") {
		t.Errorf("with a task started during the build: %v\n%s", err, out)
	}
	if strings.Contains(d.log(), "restart") || d.version(t) != "kamar old" {
		t.Errorf("it installed or restarted anyway:\n%s", d.log())
	}
	if _, err := os.Stat(filepath.Join(d.fake, "data", "dist")); err == nil {
		t.Error("it installed the binaries of dist")
	}
}

func TestDeployLeavesAPausedQueuePaused(t *testing.T) {
	d := setup(t)
	os.WriteFile(filepath.Join(d.fake, "paused"), nil, 0o644)
	d.running(t, "ab12cd34 on desktop, since 5m: Fix the pager")
	out, err := d.run(t, "WAIT=1")
	if err != nil || !strings.Contains(out, "stays paused after the deploy") || !strings.Contains(out, "deployed kamar") {
		t.Fatalf("deploy with WAIT=1 and the queue paused: %v\n%s", err, out)
	}
	if log := d.log(); strings.Contains(log, "kamar resume") || strings.Contains(log, "kamar pause as") {
		t.Errorf("it paused or resumed a queue it had not paused:\n%s", log)
	}
	if _, err := os.Stat(filepath.Join(d.fake, "paused")); err != nil {
		t.Error("the queue is no longer paused")
	}
}

func TestDeployRefusesADataFolderWithoutTheDatabase(t *testing.T) {
	for _, mode := range []string{"", "WAIT=1", "FORCE=1"} {
		t.Run("with "+mode, func(t *testing.T) {
			d := setup(t)
			db := filepath.Join(d.fake, "data", "kamar.db")
			os.Remove(db)
			out, err := d.run(t, mode)
			if err == nil || !strings.Contains(out, "came out as "+filepath.Join(d.fake, "data")+", which has no kamar.db") {
				t.Errorf("without kamar.db: %v\n%s", err, out)
			}
			if log := d.log(); strings.Contains(log, " as KAMAR_DATA=") || strings.Contains(log, "restart") || d.version(t) != "kamar old" {
				t.Errorf("it ran kamar, installed or restarted anyway:\n%s", log)
			}
			if _, err := os.Stat(db); err == nil {
				t.Error("something made an empty kamar.db")
			}
		})
	}
}

func TestDeploySaysWhichTestsFailedAndKeepsTheirOutput(t *testing.T) {
	d := setup(t)
	output := "ok  \tgithub.com/17tayyy/kamar/internal/agent\t0.2s\n" +
		"--- FAIL: TestThePager (0.01s)\n    pager_test.go:12: page 2 is empty\n" +
		"--- FAIL: TestTheQueue (0.02s)\n    --- FAIL: TestTheQueue/paused (0.00s)\n" +
		"FAIL\n" + "FAIL\tgithub.com/17tayyy/kamar/internal/pager\t0.3s\n" + strings.Repeat("noise\n", 500)
	os.WriteFile(filepath.Join(d.fake, "go-test"), []byte(output), 0o644)
	out, err := d.run(t)
	if err == nil || !strings.Contains(out, "failed at: go test ./...") {
		t.Fatalf("with a failing test: %v\n%s", err, out)
	}
	at := strings.LastIndex(out, "deploy: go test ./... failed:")
	if at < 0 {
		t.Fatalf("it does not say which tests failed:\n%s", out)
	}
	tail := out[at:]
	for _, want := range []string{"--- FAIL: TestThePager (0.01s)", "--- FAIL: TestTheQueue (0.02s)", "    --- FAIL: TestTheQueue/paused"} {
		if !strings.Contains(tail, want) {
			t.Errorf("the end of the output lacks %q:\n%s", want, tail)
		}
	}
	if strings.Contains(tail, "noise") {
		t.Errorf("the end of the output repeats the whole run:\n%s", tail)
	}
	files, _ := filepath.Glob(filepath.Join(d.repo, "build", "deploy", "checks-*.log"))
	if len(files) != 1 || !strings.Contains(tail, "its whole output is in "+files[0]) {
		t.Fatalf("the output's files %v, and the end of the output:\n%s", files, tail)
	}
	saved, _ := os.ReadFile(files[0])
	if !strings.Contains(string(saved), "ran go vet ./...") || !strings.Contains(string(saved), output) {
		t.Errorf("the file lacks the whole output:\n%s", saved)
	}
	if strings.Contains(d.log(), "make") || strings.Contains(d.log(), "ssh") {
		t.Errorf("it went on after the tests failed:\n%s", d.log())
	}
	if status, _ := exec.Command("git", "-C", d.repo, "status", "--porcelain").Output(); len(status) != 0 {
		t.Errorf("the file is not ignored by git: %s", status)
	}
}

func TestDeployKeepsTheOutputOfChecksThatPass(t *testing.T) {
	d := setup(t)
	if out, err := d.run(t); err != nil {
		t.Fatalf("deploy: %v\n%s", err, out)
	}
	files, _ := filepath.Glob(filepath.Join(d.repo, "build", "deploy", "checks-*.log"))
	if len(files) != 1 {
		t.Fatalf("the output's files: %v", files)
	}
	saved, _ := os.ReadFile(files[0])
	if !strings.Contains(string(saved), "ran go vet ./...") || !strings.Contains(string(saved), "ran go test ./...") {
		t.Errorf("the file:\n%s", saved)
	}
}

func (d deploy) head(t *testing.T) string {
	t.Helper()
	head, err := exec.Command("git", "-C", d.repo, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(head))
}

func TestDeployInstallsWhereTheServiceStartsKamar(t *testing.T) {
	d := setup(t)
	path := filepath.Join(d.fake, "home", "kamar", ".local", "bin", "kamar")
	d.oldKamar(t, path)
	d.execStart(t, path)
	out, err := d.run(t, "KAMAR_DEPLOY_BIN=")
	if err != nil || !strings.Contains(out, "deployed kamar") {
		t.Fatalf("deploy with the service on %s: %v\n%s", path, err, out)
	}
	want := "kamar " + d.head(t)
	if got := versionOf(t, path); got != want {
		t.Errorf("%s says %q, want %q", path, got, want)
	}
	if d.version(t) != "kamar old" {
		t.Error("it installed kamar where the service does not start it from")
	}
	if log := d.log(); strings.Contains(log, "/usr/local/bin/kamar") || !strings.Contains(log, "kamar tasks --running as KAMAR_DATA=") {
		t.Errorf("it did not run the kamar of the service:\n%s", log)
	}
}

func TestDeployFailsWithoutTheServicesExecStart(t *testing.T) {
	for name, line := range map[string]string{"empty": "", "without a path": "{ argv[]=kamar serve ; ignore_errors=no }\n"} {
		t.Run(name, func(t *testing.T) {
			d := setup(t)
			os.WriteFile(filepath.Join(d.fake, "execstart"), []byte(line), 0o644)
			out, err := d.run(t, "KAMAR_DEPLOY_BIN=", "FORCE=1")
			if err == nil || !strings.Contains(out, "cannot tell where kamar starts kamar from") || !strings.Contains(out, "systemctl cat kamar") {
				t.Errorf("without a readable ExecStart: %v\n%s", err, out)
			}
			if log := d.log(); strings.Contains(log, "restart") || strings.Contains(log, "\ninstall ") {
				t.Errorf("it installed or restarted anyway:\n%s", log)
			}
		})
	}
}

func TestDeployFailsWhenTheServiceRunsTheOldVersion(t *testing.T) {
	d := setup(t)
	stale := filepath.Join(d.fake, "elsewhere", "kamar")
	d.oldKamar(t, stale)
	os.WriteFile(filepath.Join(d.fake, "runs"), []byte(stale), 0o644)
	out, err := d.run(t)
	want := "kamar runs kamar old from " + stale + ", not kamar " + d.head(t)
	if err == nil || !strings.Contains(out, want) || strings.Contains(out, "deployed kamar") {
		t.Errorf("with the service still on kamar old: %v\n%s\nwant %q", err, out, want)
	}
}

func TestDeployInstallsKamarOwnedByTheServicesUser(t *testing.T) {
	d := setup(t)
	if out, err := d.run(t); err != nil {
		t.Fatalf("deploy: %v\n%s", err, out)
	}
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	g, err := user.LookupGroupId(u.Gid)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(d.fake, "kamar")
	want := "install -o " + u.Username + " -g " + g.Name + " -m 755 "
	found := false
	for _, line := range strings.Split(d.log(), "\n") {
		if strings.HasPrefix(line, want) && strings.HasSuffix(line, "/kamar-linux-amd64 "+bin) {
			found = true
		}
	}
	if !found {
		t.Errorf("kamar was not installed as %q...kamar-linux-amd64 %s:\n%s", want, bin, d.log())
	}
	info, err := os.Stat(bin)
	if err != nil {
		t.Fatal(err)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || strconv.Itoa(int(st.Uid)) != u.Uid || strconv.Itoa(int(st.Gid)) != u.Gid {
		t.Errorf("%s is owned by %v", bin, info.Sys())
	}
}

func TestDeployReplacesOnlyKamar(t *testing.T) {
	d := setup(t)
	d.execStart(t, "/usr/bin/env")
	out, err := d.run(t, "KAMAR_DEPLOY_BIN=", "FORCE=1")
	if err == nil || !strings.Contains(out, "/usr/bin/env is not kamar, so it is not replaced") {
		t.Errorf("with the service started by /usr/bin/env: %v\n%s", err, out)
	}
	if log := d.log(); strings.Contains(log, "restart") || strings.Contains(log, "\ninstall ") {
		t.Errorf("it installed or restarted anyway:\n%s", log)
	}
}

func TestDeployLeavesKamarRootsInAFolderNotOfTheService(t *testing.T) {
	d := setup(t)
	if u, err := user.Lookup("nobody"); err != nil {
		t.Skip("no user nobody")
	} else if cur, _ := user.Current(); cur.Uid == u.Uid {
		t.Skip("running as nobody")
	}
	os.WriteFile(filepath.Join(d.fake, "user"), []byte("nobody\n"), 0o644)
	out, err := d.run(t)
	if err != nil || !strings.Contains(out, "deployed kamar") {
		t.Fatalf("deploy: %v\n%s", err, out)
	}
	bin := filepath.Join(d.fake, "kamar")
	if !strings.Contains(out, bin+" stays root's, since its folder is not nobody's") {
		t.Errorf("it does not say kamar stays root's:\n%s", out)
	}
	found := false
	for _, line := range strings.Split(d.log(), "\n") {
		if strings.HasSuffix(line, "/kamar-linux-amd64 "+bin) {
			found = strings.HasPrefix(line, "install -m 755 ")
		}
	}
	if !found {
		t.Errorf("kamar was not installed as root's:\n%s", d.log())
	}
}
