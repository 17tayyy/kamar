package proc

import (
	"os"
	"os/exec"
	"strconv"
)

// adjustOOM gives the process pid the score SetOOMScore set, if any. Raising it needs no privilege.
func adjustOOM(pid int) {
	if score := oomScoreNow(); score > 0 {
		_ = os.WriteFile("/proc/"+strconv.Itoa(pid)+"/oom_score_adj", []byte(strconv.Itoa(score)), 0)
	}
}

// scoreFirst has cmd give itself the score SetOOMScore set, if any, before it runs what it runs: written after it
// started, the score may come too late for a command that reads it, or starts what reads it, at once.
func scoreFirst(cmd *exec.Cmd) {
	score := oomScoreNow()
	if score <= 0 || cmd.Err != nil || cmd.Path == "" || cmd.Process != nil {
		return
	}
	// A program that is not there, or cannot run, fails to start as it would with no score, and not as the shell's.
	if info, err := os.Stat(cmd.Path); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return
	}
	set := "echo " + strconv.Itoa(score) + ` > /proc/self/oom_score_adj 2>/dev/null; exec "$0" "$@"`
	cmd.Args = append([]string{"sh", "-c", set, cmd.Path}, cmd.Args[min(1, len(cmd.Args)):]...)
	cmd.Path = "/bin/sh"
}
