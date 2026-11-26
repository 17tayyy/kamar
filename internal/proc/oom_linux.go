package proc

import (
	"os"
	"strconv"
)

// adjustOOM gives the process pid the score SetOOMScore set, if any. Raising it needs no privilege.
func adjustOOM(pid int) {
	if score := oomScoreNow(); score > 0 {
		_ = os.WriteFile("/proc/"+strconv.Itoa(pid)+"/oom_score_adj", []byte(strconv.Itoa(score)), 0)
	}
}
