package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
)

// reviewFlag keeps the last review of the inbox, with the key of what the inbox held when it was made.
const reviewFlag = "inbox-review"

// keptReview is a review of the inbox as kamar keeps it.
type keptReview struct {
	Key    string              `json:"key"`
	Review factory.InboxReview `json:"review"`
}

// reviewInbox gives the review of what the inbox holds, as the page sends it: the one kept when the inbox held the
// same, or else it has an agent prepare one, away from the request, which the page hears of once it is kept. Again
// has it prepared anew though one is kept; while one is prepared, it says so, though an older one is kept.
func (s *Server) reviewInbox(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items   []factory.ReviewItem   `json:"items"`
		Notices []factory.ReviewNotice `json:"notices"`
		Again   bool                   `json:"again"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	set := config.InboxReview{}.Filled()
	if s.Config != nil {
		set = s.Config.Get().Review.Filled()
	}
	left := 0
	if len(in.Items) > set.Max {
		left = len(in.Items) - set.Max
		in.Items = in.Items[:set.Max]
	}
	if len(in.Notices) > set.Notices {
		in.Notices = in.Notices[:set.Notices]
	}
	input := factory.ReviewInput{Items: in.Items, Notices: in.Notices, Batch: set.Batch, Small: set.Small}
	if input.Items == nil {
		input.Items = []factory.ReviewItem{}
	}
	if input.Notices == nil {
		input.Notices = []factory.ReviewNotice{}
	}
	key := reviewKey(input)
	if s.reviewing.is(key) {
		reply(w, http.StatusOK, map[string]any{"state": "preparing", "key": key, "left": left})
		return
	}
	kept, at := s.keptReview()
	if kept.Key == key && !in.Again {
		reply(w, http.StatusOK, map[string]any{"state": "ready", "key": key, "left": left, "review": kept.Review, "at": at})
		return
	}
	if len(input.Items) == 0 && len(input.Notices) == 0 {
		reply(w, http.StatusOK, map[string]any{"state": "ready", "key": key, "left": left, "review": factory.InboxReview{Decisions: []factory.ReviewDecision{}, Aside: []factory.ReviewAside{}}})
		return
	}
	if s.Review == nil {
		fail(w, http.StatusNotImplemented, errors.New("this kamar cannot review the inbox"))
		return
	}
	if !s.reviewing.start(key) {
		reply(w, http.StatusOK, map[string]any{"state": "preparing", "key": key, "left": left})
		return
	}
	s.withBriefs(input.Items)
	base := s.ctx
	if base == nil {
		base = context.Background()
	}
	done := s.Work.Start(busy.Summary)
	go func() {
		defer done()
		defer s.reviewing.done(key)
		ctx, cancel := context.WithTimeout(base, 10*time.Minute)
		defer cancel()
		review, err := s.Review(ctx, input)
		if err != nil {
			review = factory.InboxReview{Decisions: []factory.ReviewDecision{}, Aside: []factory.ReviewAside{}, Error: err.Error(), Written: time.Now().UTC()}
		}
		if data, err := json.Marshal(keptReview{Key: key, Review: review}); err == nil {
			if err := s.Store.SetFlag(reviewFlag, string(data)); err != nil {
				log.Printf("inbox review: %v", err)
			}
		}
		s.Hub.Publish(Event{Type: "inbox-review", Data: key})
	}()
	reply(w, http.StatusOK, map[string]any{"state": "preparing", "key": key, "left": left})
}

func (s *Server) keptReview() (keptReview, time.Time) {
	var k keptReview
	raw, at, err := s.Store.Flag(reviewFlag)
	if err != nil || raw == "" {
		return k, at
	}
	_ = json.Unmarshal([]byte(raw), &k)
	return k, at
}

// reviewKey says what the inbox held, by the keys of its waits and notices, and how the review was to put it
// together: the same key, the same review. How long ago each thing came does not count, nor what else the page says
// of it.
func reviewKey(in factory.ReviewInput) string {
	what := []string{fmt.Sprintf("batch:%d:%d", in.Batch, in.Small)}
	for _, it := range in.Items {
		what = append(what, "wait:"+it.ID)
	}
	for _, n := range in.Notices {
		key := n.Key
		if key == "" {
			key = n.Kind + ":" + n.Text
		}
		what = append(what, "notice:"+key)
	}
	data, _ := json.Marshal(what)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:12])
}

// withBriefs adds to each pull request what kamar's brief of it says the page does not send: the choices it made
// nobody asked for, and its high risks.
func (s *Server) withBriefs(items []factory.ReviewItem) {
	for i := range items {
		it := &items[i]
		if it.Kind != "pull" {
			continue
		}
		name, number, ok := pullOfKey(it.ID)
		if !ok {
			continue
		}
		p, err := s.Store.GetPull(name, number)
		if err != nil || len(p.Brief) == 0 {
			continue
		}
		var b factory.Brief
		if json.Unmarshal(p.Brief, &b) != nil || !b.Good() {
			continue
		}
		for _, d := range b.Decisions {
			if len(it.Unasked) == 5 {
				break
			}
			what := strings.TrimSpace(d.What)
			if d.Instead != "" {
				what += " (instead of " + strings.TrimSpace(d.Instead) + ")"
			}
			it.Unasked = append(it.Unasked, clip(what, 200))
		}
		if len(it.HighRisks) == 0 {
			for _, rk := range b.Risks {
				if rk.Level == "high" {
					it.HighRisks = append(it.HighRisks, clip(rk.What, 200))
				}
			}
		}
	}
}

// pullOfKey is the pull request an inbox key of one names, as pull:owner/name#12:adds:dels:state.
func pullOfKey(key string) (string, int, bool) {
	rest, ok := strings.CutPrefix(key, "pull:")
	if !ok {
		return "", 0, false
	}
	pull, _, _ := strings.Cut(rest, ":")
	name, num, ok := strings.Cut(pull, "#")
	n, err := strconv.Atoi(num)
	if !ok || err != nil || n <= 0 {
		return "", 0, false
	}
	return name, n, true
}
