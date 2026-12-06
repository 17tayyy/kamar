package memory

import (
	"maps"
	"path"
	"slices"
	"strings"

	wongmemory "github.com/17tayyy/wong/memory"

	"github.com/17tayyy/kamar/internal/store"
)

// Reindex writes every shelf's index again from its notes, up to maxBytes, as one operation, and says how many it
// changed.
func (b Brain) Reindex(machine string, maxBytes int) (int, error) {
	sn, err := b.Snapshot()
	if err != nil {
		return 0, err
	}
	folders := map[string]bool{}
	for p := range sn.Files {
		shelf, _ := ShelfOf(p)
		if folder, err := wongmemory.Folder(shelf); err == nil && folder == path.Dir(p) && strings.HasSuffix(p, ".md") {
			folders[folder] = true
		}
	}
	var ws []store.BrainWrite
	for _, folder := range slices.Sorted(maps.Keys(folders)) {
		if w, ok := sn.reindex(folder, nil, maxBytes); ok {
			ws = append(ws, w)
		}
	}
	if len(ws) == 0 {
		return 0, nil
	}
	return len(ws), b.commit(machine, store.NewOp("reindex"), ws)
}
