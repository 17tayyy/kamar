package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	wongmemory "github.com/17tayyy/wong/memory"
	"github.com/17tayyy/wong/memory/brain"
	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/reminder"
	"github.com/17tayyy/wong/memory/secrets"
	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/remote"
	"github.com/17tayyy/kamar/internal/store"
)

// This computer keeps a copy of the brain as files, which Claude Code reads, and syncs it with kamar's server: what
// changed there comes down, what changed here goes up, and when both changed a file, the server's copy is kept
// aside for the user to look at; or this computer's, when the server's is what the user said of a note since.

// brainState is what this computer last synced of a brain folder: where it stands in the server's changes, and the
// version of each file both sides had, and the version of each file it already said was too large for the server. Knew is
// where it stood when a pull that did not end began, all it knew of the server when its copy changed.
type brainState struct {
	Cursor   int64             `json:"cursor"`
	Knew     *int64            `json:"knew,omitempty"`
	Files    map[string]string `json:"files"`
	TooLarge map[string]string `json:"too_large,omitempty"`
}

func brainStateDir() (string, error) {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "kamar"), nil
}

// statePath is where the state of one brain folder lives, outside it, so that nothing else syncs it.
func statePath(brain string) (string, error) {
	dir, err := brainStateDir()
	if err != nil {
		return "", err
	}
	name := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(strings.Trim(brain, "/"))
	return filepath.Join(dir, "brain-"+name+".json"), nil
}

func loadBrainState(brain string) (brainState, error) {
	st := brainState{Files: map[string]string{}, TooLarge: map[string]string{}}
	p, err := statePath(brain)
	if err != nil {
		return st, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return st, fmt.Errorf("%s: %w", p, err)
	}
	if st.Files == nil {
		st.Files = map[string]string{}
	}
	if st.TooLarge == nil {
		st.TooLarge = map[string]string{}
	}
	return st, nil
}

// lockBrain keeps two syncs of a brain folder, such as a session's hook and kamar worker's, from running at once: it
// waits up to wait for the other one, and takes over the lock of a sync that died. What a session's end that was cut
// left out of remotes.yaml is put back before anything reads it.
func lockBrain(ctx context.Context, brain string, wait time.Duration) (unlock func(), err error) {
	p, err := statePath(brain)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, err
	}
	lock := p + ".lock"
	deadline := time.Now().Add(wait)
	for {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			if err := mendRemotes(brain); err != nil {
				fmt.Fprintln(os.Stderr, "kamar:", err)
			}
			return func() { os.Remove(lock) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if info, err := os.Stat(lock); err == nil && time.Since(info.ModTime()) > 6*time.Minute {
			os.Remove(lock)
			continue
		}
		if time.Now().After(deadline) {
			return nil, errors.New("another sync of the brain is running")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// conflictsDir is where a sync keeps the copy that gave way of a file that changed here and on the server.
func conflictsDir() (string, error) {
	dir, err := brainStateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "brain-conflicts"), nil
}

func (st brainState) save(brain string) error {
	p, err := statePath(brain)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", " ")
	if err != nil {
		return err
	}
	tmp := p + ".new"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// syncedFile says whether a file of the brain's folder travels to kamar's server. The reminders of the brain's core, in
// a folder another program may share with kamar, do not: kamar has none.
func syncedFile(rel string) bool {
	return wongmemory.Synced(rel) && !strings.HasPrefix(rel, reminder.Dir+"/")
}

func brainDir() (string, error) {
	if dir := os.Getenv("WONG_BRAIN"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".wong"), nil
}

type brainSync struct {
	client remote.Client
	dir    string
	say    func(string)
	// write is os.WriteFile, unless a test says otherwise.
	write func(name string, data []byte, perm os.FileMode) error
}

// pulled is what a pull did: how many files it brought down, the conflicts, which changed on both sides and stay as they
// are here, and the notes overruled, whose copy here gave way to what the user said of them on kamar.
type pulled struct {
	applied   int
	conflicts []string
	overruled []overruled
}

// overruled is a note the user corrected on kamar, or had forgotten, that had changed here without knowing it.
type overruled struct {
	path string
	gone bool
}

// pull brings down what changed on the server since the state's cursor.
func (b brainSync) pull(ctx context.Context, st *brainState) (did pulled, err error) {
	shelves := map[string]bool{}
	if st.Knew == nil {
		knew := st.Cursor
		st.Knew = &knew
	}
	// The notes that are empty here come back before any index is written again, which would leave them out.
	back, left, err := b.refill(ctx, st)
	defer func() {
		for _, rel := range back {
			b.sayBack(st, rel)
		}
	}()
	if err != nil {
		return did, err
	}
	shelvesOf(back, shelves)
	for {
		page, err := b.client.BrainChanges(ctx, st.Cursor)
		if err != nil {
			return did, err
		}
		for _, c := range page.Changes {
			if !syncedFile(c.Path) {
				continue
			}
			full := filepath.Join(b.dir, filepath.FromSlash(c.Path))
			local, rerr := os.ReadFile(full)
			here := ""
			if rerr == nil {
				here = store.Sha(local)
			} else if !errors.Is(rerr, fs.ErrNotExist) {
				return did, rerr
			}
			known := st.Files[c.Path]
			moved := ""
			if c.Said > *st.Knew && c.Sha != known && known != "" && here == "" {
				if moved, err = b.setAsideMoved(ctx, st, c.Path); err != nil {
					return did, err
				}
			}
			if _, archived := memory.ShelfOf(moved); moved != "" && archived {
				if err := b.dropArchived(moved); err != nil {
					return did, err
				}
			} else if moved != "" {
				shelves[path.Dir(moved)] = true
			}
			switch {
			case moved != "" && c.Sha == "":
				did.overruled = append(did.overruled, overruled{path: c.Path, gone: true})
				did.applied++
				delete(st.Files, c.Path)
				b.say(fmt.Sprintf("the user corrected %s, or had it forgotten, on kamar: this computer's copy, moved to %s, is kept aside", c.Path, moved))
			case here == c.Sha && c.Sha == "":
				delete(st.Files, c.Path)
			case here == c.Sha:
				st.Files[c.Path] = c.Sha
			case c.Sha == known:
			case here == known || rerr == nil && emptied(known, local):
				if err := b.take(st, c); err != nil {
					return did, err
				}
				if here != known {
					back = append(back, c.Path)
					delete(left, c.Path)
				}
				did.applied++
				if _, archived := memory.ShelfOf(c.Path); memory.IsNote(c.Path) && !archived {
					shelves[path.Dir(c.Path)] = true
				}
			case path.Base(c.Path) == memory.Index && c.Sha != "" && rerr == nil:
				// A shelf's index changed on both sides, as when a note is approved in the app while one is written
				// here: it is written again from the notes once every change has come down, keeping what a person
				// wrote here, and the next push sends it.
				st.Files[c.Path] = c.Sha
				shelves[path.Dir(c.Path)] = true
				b.say(fmt.Sprintf("%s changed here and on kamar: it is written again from the notes", c.Path))
			case c.Said > *st.Knew:
				// The user corrected the note, or had it forgotten, and this computer did not know when it changed its copy:
				// kamar's holds, and this one stays aside.
				did.overruled = append(did.overruled, overruled{path: c.Path, gone: c.Sha == ""})
				if rerr == nil {
					if err := b.keepAside(c.Path, local); err != nil {
						return did, err
					}
				}
				if err := b.take(st, c); err != nil {
					return did, err
				}
				did.applied++
				if _, archived := memory.ShelfOf(c.Path); !archived {
					shelves[path.Dir(c.Path)] = true
				}
				b.say(fmt.Sprintf("the user corrected %s, or had it forgotten, on kamar: kamar's stays, and this computer's copy is kept aside", c.Path))
			default:
				// Both changed it: this computer's copy wins, and kamar's stays aside here and in its history.
				did.conflicts = append(did.conflicts, c.Path)
				if err := b.keepAside(c.Path, c.Content); err != nil {
					return did, err
				}
				if c.Sha == "" {
					delete(st.Files, c.Path)
				} else {
					st.Files[c.Path] = c.Sha
				}
				b.say(fmt.Sprintf("%s changed here and on kamar: this copy stays, and kamar's is kept aside", c.Path))
			}
		}
		st.Cursor = page.Cursor
		if !page.More {
			// The notes that came down may leave a shelf's index behind, as one written by hand or by an older kamar.
			if err := b.reindex(shelves, left); err != nil {
				return did, err
			}
			st.Knew = nil
			return did, nil
		}
	}
}

// setAsideMoved looks for the note that was at rel when it moved here since the last sync, as when it is archived or
// renamed, and keeps that copy aside instead of leaving it to go up as a new note. It returns where it was, or none.
func (b brainSync) setAsideMoved(ctx context.Context, st *brainState, rel string) (string, error) {
	made := map[string][]byte{}
	err := filepath.WalkDir(b.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to, _ := filepath.Rel(b.dir, p)
		to = filepath.ToSlash(to)
		if d.IsDir() {
			if to != "." && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if st.Files[to] != "" || !syncedFile(to) || !memory.IsNote(to) {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if local, _ := note.KeptLocal(data); !local {
			made[to] = data
		}
		return nil
	})
	if err != nil || len(made) == 0 {
		return "", err
	}
	was, err := b.client.BrainVersion(ctx, rel, st.Files[rel])
	if err != nil {
		return "", err
	}
	at, most := "", 0.0
	for _, to := range slices.Sorted(maps.Keys(made)) {
		like := memory.Alike(to, made[to], rel, st.Files[rel], was)
		if like <= most {
			continue
		}
		if like < 1 {
			if other, err := b.likeAnother(ctx, st, to, made[to], rel, like); err != nil {
				return "", err
			} else if other {
				continue
			}
		}
		at, most = to, like
	}
	if at == "" {
		return "", nil
	}
	if err := b.keepAside(at, made[at]); err != nil {
		return "", err
	}
	return at, os.Remove(filepath.Join(b.dir, filepath.FromSlash(at)))
}

// dropArchived takes a note that is no more in a shelf's archive out of the archive's index, which is not written again
// from its notes as a shelf's is.
func (b brainSync) dropArchived(rel string) error {
	index := filepath.Join(b.dir, filepath.FromSlash(path.Dir(rel)), memory.Index)
	data, err := os.ReadFile(index)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	text := brain.WithoutIndexEntry(string(data), path.Base(rel))
	if text == "" {
		return os.Remove(index)
	}
	return b.replace(index, []byte(text))
}

// likeAnother says whether the new file at to is more like another note that went from here than like the one that was
// at rel, which it is this much like: it is that other one, moved.
func (b brainSync) likeAnother(ctx context.Context, st *brainState, to string, data []byte, rel string, like float64) (bool, error) {
	for p, sha := range st.Files {
		if p == rel || !memory.IsNote(p) {
			continue
		}
		if _, err := os.Stat(filepath.Join(b.dir, filepath.FromSlash(p))); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		was, err := b.client.BrainVersion(ctx, p, sha)
		if err != nil {
			return false, err
		}
		if memory.Alike(to, data, p, sha, was) > like {
			return true, nil
		}
	}
	return false, nil
}

// take has this computer's copy of a file be kamar's, or go when it is gone there.
func (b brainSync) take(st *brainState, c remote.BrainChange) error {
	full := filepath.Join(b.dir, filepath.FromSlash(c.Path))
	if c.Sha == "" {
		if err := os.Remove(full); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		delete(st.Files, c.Path)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	if err := b.replace(full, c.Content); err != nil {
		return err
	}
	st.Files[c.Path] = c.Sha
	return nil
}

// replace writes a file of the brain apart, and puts it in the place of the one there was only once it is whole, so that
// a full disk leaves that one as it was. What is half written starts with a dot, which no sync takes.
func (b brainSync) replace(full string, data []byte) error {
	// A link stays one, and the file it leads to changes.
	if real, err := filepath.EvalSymlinks(full); err == nil {
		full = real
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(full); err == nil {
		mode = info.Mode().Perm()
	}
	write := b.write
	if write == nil {
		write = os.WriteFile
	}
	apart := filepath.Join(filepath.Dir(full), "."+filepath.Base(full)+".new")
	_ = os.Remove(apart)
	err := write(apart, data, mode)
	if err == nil {
		err = os.Rename(apart, full)
	}
	if err != nil {
		_ = os.Remove(apart)
	}
	return err
}

// emptied says whether a file that had text at the version both sides had, known, has none here now, as a disk that
// filled up while it was written leaves it.
func emptied(known string, local []byte) bool {
	return known != "" && known != store.Sha(nil) && len(bytes.TrimSpace(local)) == 0
}

// refill brings down again kamar's copy of each file that had text and is empty here, for it not to go up empty nor
// leave its shelf's index. It returns those that came back, and those left empty, which kamar has no copy of to give.
func (b brainSync) refill(ctx context.Context, st *brainState) (back []string, left map[string]bool, err error) {
	left = map[string]bool{}
	for _, rel := range slices.Sorted(maps.Keys(st.Files)) {
		if !syncedFile(rel) {
			continue
		}
		full := filepath.Join(b.dir, filepath.FromSlash(rel))
		local, err := os.ReadFile(full)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return back, nil, err
		}
		known := st.Files[rel]
		if !emptied(known, local) || store.Sha(local) == known {
			continue
		}
		was, err := b.client.BrainVersion(ctx, rel, known)
		if err != nil {
			return back, nil, fmt.Errorf("%s had text and is empty here, and kamar's does not come down: %w", rel, err)
		}
		// What someone wrote in it while kamar's was on its way stays, and one deleted meanwhile stays deleted.
		if local, err = os.ReadFile(full); err != nil || !emptied(known, local) {
			continue
		}
		if store.Sha(was) != known {
			left[rel] = true
			continue
		}
		if len(bytes.TrimSpace(was)) == 0 {
			continue
		}
		if err := b.replace(full, was); err != nil {
			return back, nil, fmt.Errorf("%s had text and is empty here, and kamar's cannot be written: %w", rel, err)
		}
		back = append(back, rel)
	}
	return back, left, nil
}

// sayBack says what became of a file that had text and was empty here.
func (b brainSync) sayBack(st *brainState, rel string) {
	if st.Files[rel] == "" {
		b.say(fmt.Sprintf("%s had text and was empty here, and it is gone from kamar: it goes from here too", rel))
		return
	}
	b.say(fmt.Sprintf("%s had text and was empty here: it did not go up, and kamar's came down again", rel))
}

// shelvesOf adds to shelves the one of each note in notes that its index lists.
func shelvesOf(notes []string, shelves map[string]bool) {
	for _, rel := range notes {
		if _, archived := memory.ShelfOf(rel); memory.IsNote(rel) && !archived {
			shelves[path.Dir(rel)] = true
		}
	}
}

// waits says whether the index of a folder stays as it is because one of its notes is left empty here: written again
// without that note, it would lose the note on every computer.
func waits(folder string, left map[string]bool) bool {
	for rel := range left {
		if memory.IsNote(rel) && path.Dir(rel) == folder {
			return true
		}
	}
	return false
}

// reindex writes again the index of each of the shelves, but those that wait for a note left empty.
func (b brainSync) reindex(shelves, left map[string]bool) error {
	for _, folder := range slices.Sorted(maps.Keys(shelves)) {
		if waits(folder, left) {
			continue
		}
		if err := brain.Reindex(filepath.Join(b.dir, filepath.FromSlash(folder))); err != nil {
			return err
		}
	}
	return nil
}

// keepAside keeps the copy that gave way of a file that changed here and on kamar, next to the state, for the user to
// compare.
func (b brainSync) keepAside(rel string, content []byte) error {
	dir, err := conflictsDir()
	if err != nil {
		return err
	}
	p := filepath.Join(dir, filepath.FromSlash(rel)+"."+strconv.FormatInt(time.Now().Unix(), 10))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, content, 0o600)
}

// push sends up what changed here since the last sync: new and changed files over the version both last had, and
// files gone here as removed. Notes kept local, files that look like they hold a secret, and files too large for the
// server, stay here, and one that lost its text comes down again.
func (b brainSync) push(ctx context.Context, st *brainState) (sent int, err error) {
	if st.TooLarge == nil {
		st.TooLarge = map[string]string{}
	}
	back, left, err := b.refill(ctx, st)
	for _, rel := range back {
		b.sayBack(st, rel)
	}
	if err != nil {
		return 0, err
	}
	for _, rel := range slices.Sorted(maps.Keys(left)) {
		b.say(fmt.Sprintf("%s had text and is empty here: neither it nor its shelf's index goes up, and kamar has no copy of it to bring down", rel))
	}
	if err := b.reindexChanged(st, back, left); err != nil {
		return 0, err
	}
	stays := func(rel string) bool {
		return left[rel] || path.Base(rel) == memory.Index && waits(path.Dir(rel), left)
	}
	var uploads []remote.BrainUpload
	seen := map[string]bool{}
	err = filepath.WalkDir(b.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(b.dir, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !syncedFile(rel) {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		seen[rel] = true
		if stays(rel) {
			return nil
		}
		if local, _ := note.KeptLocal(data); local {
			return nil
		}
		sha := store.Sha(data)
		if len(data) > wongmemory.MaxFileSize || st.TooLarge[rel] == sha {
			b.tooLarge(st, rel, sha, len(data), fmt.Sprintf("a file of up to %d bytes", wongmemory.MaxFileSize))
			return nil
		}
		delete(st.TooLarge, rel)
		if sha == st.Files[rel] {
			return nil
		}
		if found := secrets.Scan(data); len(found) > 0 {
			b.say(fmt.Sprintf("%s stays here: it holds what looks like a secret (%s)", rel, secrets.List(found)))
			return nil
		}
		uploads = append(uploads, remote.BrainUpload{Path: rel, Base: st.Files[rel], Content: data})
		return nil
	})
	if err != nil {
		return 0, err
	}
	for rel := range st.TooLarge {
		if !seen[rel] {
			delete(st.TooLarge, rel)
		}
	}
	for rel, sha := range st.Files {
		if !seen[rel] && sha != "" && syncedFile(rel) && !stays(rel) {
			uploads = append(uploads, remote.BrainUpload{Path: rel, Base: sha, Removed: true})
		}
	}
	// Uploads go in batches of up to 100 files and about 4 MB, well within what the server takes at once.
	for start := 0; start < len(uploads); {
		end, size := start, 0
		for end < len(uploads) && end-start < 100 && (end == start || size+len(uploads[end].Content) < 4<<20) {
			size += len(uploads[end].Content)
			end++
		}
		batch := uploads[start:end]
		start = end
		results, err := b.client.BrainPush(ctx, batch)
		if err != nil {
			return sent, err
		}
		for i, res := range results {
			switch {
			case res.TooLarge && !batch[i].Removed:
				b.tooLarge(st, res.Path, store.Sha(batch[i].Content), len(batch[i].Content), res.Error)
			case res.Error != "":
				b.say(fmt.Sprintf("%s: %s", res.Path, res.Error))
			case res.Conflict:
				b.say(fmt.Sprintf("%s changed on kamar too: the next sync keeps both", res.Path))
			case batch[i].Removed:
				delete(st.Files, res.Path)
				sent++
			default:
				st.Files[res.Path] = res.Sha
				sent++
			}
		}
	}
	return sent, nil
}

// reindexChanged writes again the index of each shelf where a note changed here since the last sync, as one Claude
// Code's memory wrote, or one deleted or moved by hand, before it goes up, and of each one with a note in back, which was
// empty and has its text again. Those in left are still empty, and their shelves wait.
func (b brainSync) reindexChanged(st *brainState, back []string, left map[string]bool) error {
	folders, err := brain.Folders(b.dir)
	if err != nil {
		return err
	}
	shelves := map[string]bool{}
	shelvesOf(back, shelves)
	seen := map[string]bool{}
	for _, folder := range folders {
		paths, err := filepath.Glob(filepath.Join(b.dir, folder, "*.md"))
		if err != nil {
			return err
		}
		for _, p := range paths {
			rel := filepath.ToSlash(filepath.Join(folder, filepath.Base(p)))
			if !memory.IsNote(rel) {
				continue
			}
			seen[rel] = true
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if store.Sha(data) != st.Files[rel] {
				shelves[filepath.ToSlash(folder)] = true
			}
		}
	}
	for rel := range st.Files {
		if _, archived := memory.ShelfOf(rel); memory.IsNote(rel) && !archived && !seen[rel] {
			shelves[path.Dir(rel)] = true
		}
	}
	return b.reindex(shelves, left)
}

// tooLarge keeps a file the server takes no copy of on this computer, and says so once for each version of it.
func (b brainSync) tooLarge(st *brainState, rel, sha string, size int, limit string) {
	if st.TooLarge[rel] == sha {
		return
	}
	st.TooLarge[rel] = sha
	b.say(fmt.Sprintf("%s stays only on this computer: it is %d bytes, and kamar's server keeps %s", rel, size, limit))
}

func newBrainCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "brain",
		Short: "Keep this computer's copy of the brain in step with kamar's server, and measure its search",
	}
	var dir string
	var quiet bool
	sync := &cobra.Command{
		Use:   "sync",
		Short: "Bring down what changed in the brain on kamar, and send up what changed here",
		Long: "Bring down what changed in the brain on kamar's server, and send up what changed in this computer's\n" +
			"copy, a folder of notes Claude Code reads (~/.wong, or WONG_BRAIN, or --dir). A file that changed on\n" +
			"both sides stays as it is here and goes up, and kamar's copy is kept aside in kamar's state folder, and\n" +
			"in kamar's history of the file. But a note you corrected on kamar, or had it forget, that had changed\n" +
			"here before this computer knew stays as kamar has it, and the copy kept aside is this computer's. A file\n" +
			"that had text and is empty here, as a full disk leaves one, does not go up: kamar's comes down again. It\n" +
			"reaches the server as kamar worker does, with this computer's connection.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if dir == "" {
				var err error
				if dir, err = brainDir(); err != nil {
					return err
				}
			}
			wc, err := loadWorker()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			say := func(line string) { fmt.Fprintln(out, line) }
			b := brainSync{client: wc.client(), dir: dir, say: say}
			ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Minute)
			defer cancel()
			unlock, err := lockBrain(ctx, dir, time.Minute)
			if err != nil {
				return err
			}
			defer unlock()
			st, err := loadBrainState(dir)
			if err != nil {
				return err
			}
			did, err := b.pull(ctx, &st)
			if serr := st.save(dir); err == nil {
				err = serr
			}
			if err != nil {
				return err
			}
			sent, err := b.push(ctx, &st)
			if serr := st.save(dir); err == nil {
				err = serr
			}
			if err != nil {
				return err
			}
			if !quiet || did.applied+sent+len(did.conflicts) > 0 {
				var parts []string
				parts = append(parts, fmt.Sprintf("%d down", did.applied), fmt.Sprintf("%d up", sent))
				if len(did.conflicts) > 0 {
					parts = append(parts, fmt.Sprintf("%d changed on both sides", len(did.conflicts)))
				}
				if len(did.overruled) > 0 {
					parts = append(parts, fmt.Sprintf("%d kept as you left them on kamar", len(did.overruled)))
				}
				fmt.Fprintf(out, "brain synced with %s: %s\n", wc.Server, strings.Join(parts, ", "))
			}
			return nil
		},
	}
	sync.Flags().StringVar(&dir, "dir", "", "the brain folder (default: WONG_BRAIN, or ~/.wong)")
	sync.Flags().BoolVar(&quiet, "quiet", false, "say nothing when nothing changed")
	cmd.AddCommand(sync, newBrainEvalCmd())
	return cmd
}

func newBrainEvalCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "eval [cases]",
		Short: "Measure whether the brain's search finds the notes it should",
		Long: "Measure whether the brain's search finds the notes it should, for a file of cases: each a text, and\n" +
			"if it wants the files it is about, on a shelf, with the names of the notes it should find. It prints,\n" +
			"for each case and in total, how many of those came among the first " + strconv.Itoa(wongmemory.EvalTop) + " notes and at what place the\n" +
			"first of them came. It searches as the hook of each message does, on this computer's copy of the\n" +
			"brain (~/.wong, or WONG_BRAIN, or --dir). Without a file it reads brain-eval.yaml in kamar's config\n" +
			"folder, so that your cases, which name your notes, stay out of any repository. The format is in\n" +
			"docs/brain.md of kamar's repository, under Measuring the search.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if dir == "" {
				var err error
				if dir, err = brainDir(); err != nil {
					return err
				}
			}
			path := ""
			if len(args) == 1 {
				path = args[0]
			} else {
				conf, err := config.Dir()
				if err != nil {
					return err
				}
				path = filepath.Join(conf, "brain-eval.yaml")
			}
			cases, err := wongmemory.ReadEvalCases(path)
			if err != nil {
				return err
			}
			results, err := wongmemory.Eval(dir, cases)
			if err != nil {
				return err
			}
			printEval(cmd.OutOrStdout(), results)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "the brain folder (default: WONG_BRAIN, or ~/.wong)")
	return cmd
}

func printEval(out io.Writer, results []wongmemory.EvalResult) {
	fmt.Fprintf(out, "%-4s %-7s %-5s %s\n", "case", "top "+strconv.Itoa(wongmemory.EvalTop), "first", "text")
	for i, r := range results {
		first := "-"
		if r.First > 0 {
			first = strconv.Itoa(r.First)
		}
		fmt.Fprintf(out, "%-4d %-7s %-5s %s\n", i+1, fmt.Sprintf("%d/%d", r.Found, min(len(r.Case.Want), wongmemory.EvalTop)), first,
			shorten(strings.Join(strings.Fields(r.Case.Text+" "+strings.Join(r.Case.Paths, " ")), " "), 90))
		if r.Found < min(len(r.Case.Want), wongmemory.EvalTop) {
			fmt.Fprintf(out, "     wanted %s; came %s\n", strings.Join(r.Case.Want, ", "), strings.Join(r.Top, ", "))
		}
	}
	t := wongmemory.Total(results)
	fmt.Fprintf(out, "\ntotal: %d/%d of the notes wanted among the first %d (%.0f%%), at least one in %d/%d cases, mean 1/first %.2f\n",
		t.Found, t.Wanted, wongmemory.EvalTop, 100*float64(t.Found)/float64(max(t.Wanted, 1)), t.AnyFound, t.Cases, t.MRR)
}
