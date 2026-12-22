package upgrade

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"time"
)

// watchedBy is the environment variable that tells a kamar serve which process watches it, by its pid.
const watchedBy = "KAMAR_WATCHED_BY"

// RunNext is the exit code with which a watched kamar serve asks its watcher to run the kamar in place now.
const RunNext = 86

// Watched says whether Watch runs this kamar, now and each time it is asked: a watcher that died no longer does. It
// takes the variable that says so out of the environment, for no program kamar runs to get it.
func Watched() func() bool {
	pid, err := strconv.Atoi(os.Getenv(watchedBy))
	os.Unsetenv(watchedBy)
	return func() bool { return err == nil && pid == os.Getppid() }
}

// Previous is the program of the kamar before the one just installed while that one has not started yet, which then has
// to Watch its first start; it is "" when the kamar in place needs no watching.
func (u *Updater) Previous() string {
	st, err := loadState(u.Data)
	if err != nil || st.Trying == nil || st.Trying.Starts > 0 || st.Trying.Served {
		return ""
	}
	prev := u.Exe + ".prev"
	if info, err := os.Stat(prev); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return prev
}

// Watch runs Exe, a version just installed, with args, the first of which is its name, and passes it the signals told.
// The kamar before that version runs it, so going back needs nothing of the new one: when it ends or is told to stop
// before it serves, or takes longer than FirstStart to, Watch puts the one before back in place. Once it serves,
// Watch only waits for it to end. It returns the code to exit with or, when next, says that whoever called it has to run the
// kamar in place now instead.
func (u *Updater) Watch(args []string, told <-chan os.Signal) (code int, next bool) {
	cmd := exec.Command(u.Exe)
	cmd.Args = args
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%d", watchedBy, os.Getpid()))
	tried, _ := os.Stat(u.Exe)
	if err := cmd.Start(); err != nil {
		return 1, u.goBack("it cannot run: " + err.Error())
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	limit := dur(u.FirstStart, 10*time.Minute)
	late := time.After(limit)
	stopped, tooLate := false, false
	for {
		select {
		case sig := <-told:
			stopped = true
			_ = cmd.Process.Signal(sig)
		case <-late:
			if !stopped && u.unproven() {
				tooLate = true
				_ = cmd.Process.Kill()
			}
		case err := <-ended:
			if !stopped && u.unproven() {
				// systemd tells every process of the service to stop at once, and the new version may end first.
				select {
				case <-told:
					stopped = true
				case <-time.After(100 * time.Millisecond):
				}
			}
			code := cmd.ProcessState.ExitCode()
			if code < 0 && !stopped {
				// A signal nobody sent through kamar, as when memory runs out, is a failure for systemd to start it again.
				code = 1
			}
			switch {
			case code == RunNext && stopped:
				return 0, false
			case code == RunNext:
				return 0, true
			case !u.unproven() || u.replaced(tried):
				return max(code, 0), false
			case stopped:
				u.putBack()
				return max(code, 0), false
			case tooLate:
				return 1, u.goBack(fmt.Sprintf("it did not serve within %s", short(limit)))
			}
			if err == nil {
				err = errors.New("exit status 0")
			}
			return max(code, 1), u.goBack("it ended before it ever served: " + err.Error())
		}
	}
}

// replaced says whether another program took the place of the one tried, as when kamar is deployed by hand meanwhile:
// there is nothing of the one tried to undo then.
func (u *Updater) replaced(tried os.FileInfo) bool {
	now, err := os.Stat(u.Exe)
	return err == nil && tried != nil && !os.SameFile(tried, now)
}

// unproven says whether the version on trial has not served yet.
func (u *Updater) unproven() bool {
	st, err := loadState(u.Data)
	return err != nil || st.Trying != nil && !st.Trying.Served
}

// goBack is rollBack for Watch: it says whether the version before is in place.
func (u *Updater) goBack(why string) bool { return errors.Is(u.rollBack(why), ErrRolledBack) }

// putBack puts the version before back in place when kamar is told to stop before the new one has served, so that no
// start finds a program nobody has seen serve. The new one did not fail: kamar installs it again later.
func (u *Updater) putBack() {
	u.mu.Lock()
	defer u.mu.Unlock()
	st, err := loadState(u.Data)
	if err != nil || st.Trying == nil {
		return
	}
	a := st.Trying
	if err := os.Rename(u.Exe+".prev", u.Exe); err != nil {
		u.say(fmt.Sprintf("kamar cannot go back to %s: %v", a.Previous, err))
		return
	}
	if err := u.restoreDist(); err != nil {
		u.say("putting back the programs for the user's computers: " + err.Error())
	}
	st.Trying = nil
	if err := saveState(u.Data, st); err != nil {
		u.say("noting that kamar is back to " + a.Previous + ": " + err.Error())
	}
	u.say(fmt.Sprintf("kamar was told to stop before %s served: %s is back in place, and installs it again later", a.Version, a.Previous))
}
