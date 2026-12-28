package api

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// What the app's one button to merge did.
const (
	landMerged = "merged"
	// landWaits says it is merged on its own once its checks pass.
	landWaits = "waits"
	// landNext says it goes next to catch up with its base, and is merged on its own once it is ready.
	landNext = "next"
	// landFirst says it goes next too, and waits for the user then: a check failed on the commit they saw.
	landFirst = "first"
)

// refusal is why a pull request is not merged, by its code for the app to say it: conflicts, review, closed, moved, when
// another commit came since, or sure, when the user has to say yes first, with Red and High. Nothing changed.
type refusal struct {
	code string
	text string
	red  []string
	high bool
}

func (r *refusal) Error() string { return r.text }

// landing is what the user asks for as they press the button.
type landing struct {
	method string
	// sha is the commit they saw, and sure that they know its risk is high or some checks are red.
	sha  string
	sure bool
}

// land merges a pull request, a draft too: it marks it ready and merges it in one go. While its checks run it leaves it
// to be merged once they pass, and one that waits for its turn to catch up with its base goes next and is left so too,
// at the commit the round to bring it up to date pushes, unless a check failed.
// What cannot be merged stays as it was, with why.
func (s *Server) land(ctx context.Context, c github.Client, repo github.Repo, number int, in landing) (string, error) {
	st, err := c.PullState(ctx, repo, number)
	if err != nil {
		return "", err
	}
	p, err := s.Store.GetPull(repo.String(), number)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	waits := err == nil && watch.WaitsTurn(s.Store, p) != nil
	switch {
	case st.Merged:
		return landMerged, nil
	case st.State != "open":
		return "", &refusal{code: "closed", text: "it is closed: reopen it first"}
	case in.sha != "" && in.sha != st.HeadSHA:
		return "", &refusal{code: "moved", text: "another commit came since you opened it: look at it again"}
	case !waits && (st.Mergeable != nil && !*st.Mergeable || st.MergeableState == "dirty"):
		return "", &refusal{code: "conflicts", text: "it conflicts with its base"}
	}
	// Without an answer, GitHub says it as it refuses the merge.
	if review, err := c.ReviewDecision(ctx, st.NodeID); err == nil && (review == "REVIEW_REQUIRED" || review == "CHANGES_REQUESTED") {
		return "", &refusal{code: "review", text: "GitHub asks for a review that approves it first"}
	}
	checks, err := c.Checks(ctx, repo, st.HeadSHA)
	if err != nil && !strings.Contains(err.Error(), ": 403 ") {
		return "", err
	}
	read := watch.CheckedOf(st.HeadSHA, checks)
	if err == nil {
		if err := watch.KeepChecks(s.Store, repo.String(), number, read); err != nil {
			return "", err
		}
	}
	if !in.sure {
		if why := s.sureOf(repo, number, checks); why != nil {
			return "", why
		}
	}
	if waits {
		if next, err := watch.GoFirst(s.Store, repo.String(), number); err != nil || next {
			if err != nil || read.Failed > 0 {
				return landFirst, err
			}
			return landNext, errors.Join(s.whenReady(repo, number, in.method, st.HeadSHA), s.Store.SetFlag(watch.AskedInTurn(repo.String(), number), st.HeadSHA))
		}
	}
	if read.Pending > 0 && read.Failed == 0 {
		return landWaits, s.whenReady(repo, number, in.method, st.HeadSHA)
	}
	defer s.Work.Start(busy.Merge)()
	if st.Draft {
		if err := c.Ready(ctx, repo, number); err != nil {
			return "", err
		}
	}
	if err := c.Merge(ctx, repo, number, in.method, st.HeadSHA); err != nil {
		if !st.Draft {
			return "", err
		}
		// Being ready may have started other checks, which GitHub waits for some seconds before it lists them.
		if checks, cerr := c.Checks(ctx, repo, st.HeadSHA); cerr == nil {
			readied := ""
			switch now := watch.CheckedOf(st.HeadSHA, checks); {
			case now.Failed > 0:
			case now.Pending > 0:
				readied = "yes"
			case awaitsChecks(err):
				readied = watch.ReadiedAwaits
			}
			if readied != "" {
				return landWaits, errors.Join(s.whenReady(repo, number, in.method, st.HeadSHA), s.Store.SetFlag(watch.Readied(repo.String(), number), readied))
			}
		}
		if back := c.Draft(ctx, repo, number, st.NodeID); back != nil {
			err = fmt.Errorf("%w; and it stays marked ready: %v", err, back)
		}
		return "", err
	}
	return landMerged, errors.Join(watch.Unasked(s.Store, repo.String(), number), s.Store.SetFlag(watch.ByKamar(repo.String(), number), ""))
}

// awaited is how GitHub refuses a merge while it waits for a check it requires: «Required status check "ci" is expected»,
// «2 of 2 required status checks are pending».
var awaited = regexp.MustCompile(`(?i)required status checks?\b.*\b(expected|pending|queued|in progress)\b`)

// awaitsChecks says GitHub refuses a merge only until checks it requires pass, and none of them failed.
func awaitsChecks(err error) bool {
	return awaited.MatchString(err.Error()) && !strings.Contains(strings.ToLower(err.Error()), "fail")
}

// sureOf says why to ask before merging, when there is a reason: its brief found a high risk, or some checks are red,
// kamar's or GitHub's.
func (s *Server) sureOf(repo github.Repo, number int, checks []github.Check) *refusal {
	why := &refusal{code: "sure", text: "its risk is high or some of its checks are red: say that you want it merged"}
	if p, err := s.Store.GetPull(repo.String(), number); err == nil {
		why.high = riskOf(p) == "high"
		if t, err := s.Store.Glance(p.TaskID); err == nil {
			rounds := outlineOf(t).Rounds
			for i := len(rounds) - 1; i >= 0; i-- {
				if len(rounds[i].Gates) == 0 {
					continue
				}
				for _, g := range rounds[i].Gates {
					if !g.OK && g.Skipped == "" {
						why.red = append(why.red, g.Gate.Name)
					}
				}
				break
			}
		}
	}
	for _, c := range checks {
		if c.Status == "completed" && c.Failed() && !slices.Contains(why.red, c.Name) {
			why.red = append(why.red, c.Name)
		}
	}
	if !why.high && len(why.red) == 0 {
		return nil
	}
	return why
}

// whenReady leaves a pull request to be merged once its checks pass, as the user asked, at the commit they saw. One kamar
// marked ready the time before is still to be a draft again if it does not go in.
func (s *Server) whenReady(repo github.Repo, number int, method, sha string) error {
	return errors.Join(s.Store.SetFlag(watch.Stayed(repo.String(), number), ""), s.Store.SetFlag(watch.ByKamar(repo.String(), number), ""),
		s.Store.SetFlag(watch.AskedAt(repo.String(), number), sha), s.Store.SetFlag(watch.AutoMerge(repo.String(), number), method))
}

// hold takes a pull request off what is merged on its own. One of a task stays off, as kamar would put it there again, and
// one kamar marked ready for it is a draft again.
func (s *Server) hold(ctx context.Context, c github.Client, repo github.Repo, number int) error {
	mark := ""
	if p, err := s.Store.GetPull(repo.String(), number); err == nil && p.TaskID != "" {
		mark = watch.Declined
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err := watch.DraftAgain(ctx, s.Store, c, repo, number); err != nil {
		return err
	}
	return errors.Join(watch.Unasked(s.Store, repo.String(), number), s.Store.SetFlag(watch.ByKamar(repo.String(), number), mark),
		s.Store.SetFlag(watch.BaseFirst(repo.String(), number), ""))
}
