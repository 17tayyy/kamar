package api

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// workFrom is the issue a pull request comes from: its source, its reference and, once kamar read it there, its title and
// its address. One of kamar's own has no address: it is in the app.
type workFrom struct {
	Kind  string `json:"kind"`
	Ref   string `json:"ref"`
	Title string `json:"title,omitempty"`
	URL   string `json:"url,omitempty"`
}

// fromFresh is how long the title and the address of an issue are given before they are read again.
const fromFresh = time.Hour

// comesFrom fills in the issue a pull request comes from, why it was asked and what it does, as far as kamar knows. That of
// a task is the one it carries out; anyone else's only seems to name it, so it is given once it is known to be one.
func (s *Server) comesFrom(v *workView, p store.Pull) {
	if p.TaskID != "" {
		// A task the user deleted leaves its pull request behind.
		if t, err := s.Store.Glance(p.TaskID); err == nil {
			said := s.texts.of(t.Text, true)
			v.Why = said.reason()
			// What was asked is what was done only when it worked out.
			if !slices.Contains([]store.State{store.NeedsHuman, store.NotDone, store.Failed, store.Cancelled}, t.State) {
				v.Does = said.change()
			}
			if v.Does == "" {
				v.Does = s.texts.openingSays(p.Pull.Body)
			}
			if ref := t.IssueRef(); ref != "" {
				from, _ := s.issueAt(t.IssueKind(), ref)
				v.From = &from
			}
			return
		}
	}
	for _, ref := range watch.MayBeFor(p) {
		kind := kindLinear
		if strings.Contains(ref, "#") {
			kind = kindGitHub
		} else if s.Store.IsOwn(ref) {
			kind = kindOwn
		}
		if from, ok := s.issueAt(kind, ref); ok {
			v.From = &from
			return
		}
	}
}

// issueAt is an issue by its source and its reference, and whether kamar knows it. One of outside is read in the background
// and given as it was the last time: whoever asks does not wait for it.
func (s *Server) issueAt(kind, ref string) (workFrom, bool) {
	from := workFrom{Kind: kind, Ref: ref}
	if kind == kindOwn {
		i, err := s.Store.GetOwnIssue(ref)
		from.Title = i.Title
		return from, err == nil
	}
	if l, ok := s.Sources["linear"].(LinearIssues); kind == kindLinear && (!ok || !l.Ready()) {
		return from, false
	}
	kept, _, err := s.lastKept("issue:"+kind+":"+ref, fromFresh, func(ctx context.Context) ([]byte, error) {
		now := workFrom{Kind: kind, Ref: ref}
		if kind == kindLinear {
			_, i, err := s.linearIssue(ctx, ref)
			if err != nil {
				return nil, err
			}
			now.Title, now.URL = i.Title, i.URL
		} else {
			on, err := s.gitHubIssue(ctx, ref)
			if err != nil {
				return nil, err
			}
			now.Title, now.URL = on.issue.Title, on.issue.URL
		}
		return json.Marshal(now)
	})
	if err != nil || len(kept.Value) == 0 || json.Unmarshal(kept.Value, &from) != nil {
		return workFrom{Kind: kind, Ref: ref}, false
	}
	return from, true
}
