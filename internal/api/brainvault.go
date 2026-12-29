package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"
)

// brainVault is all the brain in one answer, for its page to draw the folders and the graph: every live note, short
// enough for thousands of them, with the links between them.
type brainVault struct {
	// Vault tells this answer from the others of the page.
	Vault  bool   `json:"vault"`
	Today  string `json:"today"`
	Learns bool   `json:"learns,omitempty"`
	Notes  int    `json:"notes"`
	Used   int    `json:"used"`
	Since  string `json:"since,omitempty"`
	// Cards are the folders, in their order, and Kinds how many notes there are of each type.
	Cards []brainCard `json:"cards"`
	Kinds brainKinds  `json:"kinds"`
	// Items are the notes, the latest first, and Links the pairs of them that are tied, whichever links to the other, by
	// their places in Items.
	Items []vaultNote `json:"items"`
	Links [][2]int    `json:"links"`
}

type vaultNote struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	Short string `json:"short,omitempty"`
	Kind  string `json:"kind"`
	Used  int    `json:"used,omitempty"`
	// In are the places in Cards of the folders it is in: one of several projects is in each.
	In []int `json:"in"`
}

func (s *Server) getBrainVault(w http.ResponseWriter, r *http.Request) {
	v, err := s.vaultOf(r.Context(), r.URL.Query().Get("project"))
	switch {
	case errors.Is(err, errNoProject):
		fail(w, http.StatusBadRequest, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, v)
	}
}

func (s *Server) vaultOf(ctx context.Context, project string) (brainVault, error) {
	r, err := s.brainReads(ctx)
	if err != nil {
		return brainVault{}, err
	}
	if project != "" && !slices.Contains(r.names, project) {
		return brainVault{}, fmt.Errorf("%w: %q", errNoProject, project)
	}
	notes := r.pick(brainAsk{Project: project}, r.live.notes)
	page := brainView{Cards: []brainCard{}}
	r.cards(&page, project, notes)
	v := brainVault{Vault: true, Today: dateOf(s.now(), r.loc).Format(time.DateOnly), Learns: s.Config.Get().Learns(), Notes: len(notes),
		Cards: page.Cards, Items: make([]vaultNote, len(notes)), Links: [][2]int{}}
	if !r.uses.since.IsZero() {
		v.Since = dateOf(r.uses.since, r.loc).Format(time.DateOnly)
	}
	folder := map[brainPlace]int{}
	for i, c := range v.Cards {
		folder[c.brainPlace] = i
	}
	at := make(map[string]int, len(notes))
	for i, k := range notes {
		n := vaultNote{Path: k.path, Title: k.title, Short: r.short[k.path].Name, Kind: k.kind, Used: r.used(k)}
		for _, p := range r.placesOf(k, project) {
			n.In = append(n.In, folder[p])
		}
		v.Items[i], at[k.path] = n, i
		v.Used += n.Used
		v.Kinds.add(k.kind)
	}
	seen := map[[2]int]bool{}
	for i, k := range notes {
		e := r.lib[k.path]
		for _, p := range slices.Concat(e.Links, e.Supersedes) {
			j, ok := at[p]
			if tie := [2]int{min(i, j), max(i, j)}; ok && i != j && !seen[tie] {
				seen[tie], v.Links = true, append(v.Links, tie)
			}
		}
	}
	return v, nil
}
