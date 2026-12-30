package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/memory"
	infront "github.com/17tayyy/kamar/internal/memory/lead"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
	"github.com/17tayyy/kamar/internal/watch"
)

// pullQuestions are the questions about the decisions of a pull request, with what each answer did.
type pullQuestions struct {
	Pull      string           `json:"pull"`
	Repo      string           `json:"repo"`
	Number    int              `json:"number"`
	Title     string           `json:"title"`
	Author    string           `json:"author"`
	Task      string           `json:"task,omitempty"`
	URL       string           `json:"url,omitempty"`
	Public    bool             `json:"public"`
	Updated   time.Time        `json:"updated"`
	Questions []watch.Question `json:"questions"`
}

// questionsOf are the questions about the decisions the brief of a pull request found, of the kinds kamar asks about, as
// the user reads them: a decision they corrected that no agent wrote again yet is cited as it was, as in all the app.
func (s *Server) questionsOf(ctx context.Context, p store.Pull, answers map[string]store.PullAnswer, public bool) pullQuestions {
	notes := s.decisionNotes(ctx, p.Repo)
	for i, d := range notes {
		if was, corrected := beforeCorrected(d); corrected {
			notes[i].Description = was
		}
	}
	return s.questionsCiting(notes, p, answers, public)
}

// beforeCorrected is the description a decision had before the user corrected it, when no agent wrote it again yet: what
// they said is still in front of its note.
func beforeCorrected(d memory.DecisionNote) (string, bool) {
	if !infront.RE.MatchString(d.Content) {
		return "", false
	}
	n, err := note.Parse([]byte(d.Content))
	if err != nil {
		return "", false
	}
	was := infront.Bare(n).Description
	return was, was != n.Description
}

// questionsCiting are those of questionsOf with these notes as the decisions of the brain.
func (s *Server) questionsCiting(notes []memory.DecisionNote, p store.Pull, answers map[string]store.PullAnswer, public bool) pullQuestions {
	out := pullQuestions{Pull: fmt.Sprintf("%s#%d", p.Repo, p.Pull.Number), Repo: p.Repo, Number: p.Pull.Number, Title: p.Pull.Title,
		Author: p.Pull.Author, Task: p.TaskID, URL: p.Pull.URL, Public: public, Questions: []watch.Question{}}
	var b factory.Brief
	kinds := s.Config.Get().PullDecisions.Asked()
	if len(p.Brief) == 0 || json.Unmarshal(p.Brief, &b) != nil || !b.Good() || len(kinds) == 0 {
		b = factory.Brief{}
	}
	if qs := watch.Questions(b, kinds, notes, answers, p.TaskID != ""); qs != nil {
		out.Questions = qs
	}
	// When the task can never go on, nobody can have it change a decision: neither kamar nor the user.
	if p.TaskID != "" && s.Tools != nil && len(out.Questions) > 0 {
		if t, err := s.Store.Glance(p.TaskID); err == nil {
			if why := s.Tools.NewTaskWhy(t); why != "" {
				for i, q := range out.Questions {
					if q.Answer == nil || q.Answer.Choice == store.AnswerTalk {
						out.Questions[i].Stuck = why
					}
				}
			}
		}
	}
	for _, a := range answers {
		out.Updated = later(out.Updated, a.At)
	}
	return out
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func (s *Server) decisionNotes(ctx context.Context, repo string) []memory.DecisionNote {
	if s.Strange == nil {
		return nil
	}
	return s.Strange.DecisionNotes(ctx, repo)
}

// publicFor says, by "owner/name", whether the draft of a comment on a pull request of a repository is for anyone to
// read, as factory.WritesPublic decides: when kamar.yaml marks the repository public, or else unless kamar read that it
// is private on GitHub.
func (s *Server) publicFor(ctx context.Context) func(repo string) bool {
	seen, _ := s.Store.Visibilities()
	marked := map[string]bool{}
	if s.Config != nil {
		for _, rp := range s.Config.Get().Repos {
			if !rp.Public {
				continue
			}
			if u, err := github.Upstream(ctx, rp.Source); err == nil {
				marked[u.String()] = true
			}
		}
	}
	return func(repo string) bool {
		return factory.WritesPublic(marked[repo], func() (bool, error) {
			if v, ok := seen[repo]; ok {
				return v == "public", nil
			}
			return false, errors.New("kamar has not read its visibility from GitHub")
		})
	}
}

// pullDecisions are the questions about the decisions of a pull request.
func (s *Server) pullDecisions(w http.ResponseWriter, r *http.Request) {
	repo, number, err := pullOf(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	p, err := s.Store.GetPull(repo.String(), number)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	answers, err := s.Store.PullAnswers(p.Repo, number)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, s.questionsOf(r.Context(), p, answers[fmt.Sprintf("%s#%d", p.Repo, number)], s.publicFor(r.Context())(p.Repo)))
}

// openDecisions are the pull requests with decisions that wait for the user, for the inbox: open pull requests with
// questions nobody answered or left to talk over, and any with a review comment that waits for the user's OK.
func (s *Server) openDecisions(w http.ResponseWriter, r *http.Request) {
	out, err := s.decisionsWaiting(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, out)
}

// decisionsKey is the key of the inbox's row of a pull request's decisions that wait, as the inbox makes it: a new
// decision makes it a new row, and an answer that leaves it waiting does not.
func decisionsKey(pq pullQuestions) string {
	var ids []string
	for _, q := range pq.Questions {
		ids = append(ids, q.ID)
	}
	return "decisions:" + pq.Pull + ":" + strings.Join(ids, ",")
}

func (s *Server) decisionsWaiting(ctx context.Context) ([]pullQuestions, error) {
	pulls, err := s.Store.Pulls("", false, 500)
	if err != nil {
		return nil, err
	}
	return s.decisionsOf(ctx, pulls, false)
}

// decisionsOf are those of decisionsWaiting among pulls and, when more says so, among the closed ones pulls lacks that
// have a review comment waiting.
func (s *Server) decisionsOf(ctx context.Context, pulls []store.Pull, more bool) ([]pullQuestions, error) {
	answers, err := s.Store.PullAnswers("", 0)
	if err != nil {
		return nil, err
	}
	if more {
		if pulls, err = s.withDrafts(pulls, answers); err != nil {
			return nil, err
		}
	}
	public := s.publicFor(ctx)
	out := []pullQuestions{}
	for _, p := range pulls {
		k := fmt.Sprintf("%s#%d", p.Repo, p.Pull.Number)
		if !p.Pull.Open() && len(answers[k]) == 0 {
			continue
		}
		pq := s.questionsOf(ctx, p, answers[k], public(p.Repo))
		var open []watch.Question
		for _, q := range pq.Questions {
			if q.Open() && (p.Pull.Open() || q.Answer != nil && q.Answer.Drafted()) {
				open = append(open, q)
			}
		}
		if len(open) == 0 {
			continue
		}
		pq.Questions = open
		pq.Updated = later(pq.Updated, p.Pull.Updated)
		out = append(out, pq)
	}
	return out, nil
}

// withDrafts are pulls and those they lack with a review comment that waits for the user's OK, the latest updated first.
func (s *Server) withDrafts(pulls []store.Pull, answers map[string]map[string]store.PullAnswer) ([]store.Pull, error) {
	has := map[string]bool{}
	for _, p := range pulls {
		has[pullKeyOf(p.Repo, p.Pull.Number)] = true
	}
	out := slices.Clone(pulls)
	for key, of := range answers {
		for _, a := range of {
			if has[key] || !a.Drafted() {
				continue
			}
			has[key] = true
			p, err := s.Store.GetPull(a.Repo, a.Number)
			if errors.Is(err, store.ErrNotFound) {
				continue
			} else if err != nil {
				return nil, err
			}
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(a, b store.Pull) int { return b.Pull.Updated.Compare(a.Pull.Updated) })
	return out, nil
}

// answerError is why a decision of a pull request could not be answered, with the HTTP status that says so.
type answerError struct {
	status int
	err    error
}

func (e answerError) Error() string { return e.err.Error() }
func (e answerError) Unwrap() error { return e.err }

// answerPullDecision does what the user answered to a decision of a pull request, as AnswerPull does it.
func (s *Server) answerPullDecision(w http.ResponseWriter, r *http.Request) {
	repo, number, err := pullOf(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var in struct {
		Option int    `json:"option"`
		Note   string `json:"note"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	a, err := s.AnswerPull(r.Context(), repo.String(), number, r.PathValue("id"), in.Option, in.Note)
	if err != nil {
		status := http.StatusInternalServerError
		var ae answerError
		if errors.As(err, &ae) {
			status = ae.status
		}
		fail(w, status, err)
		return
	}
	reply(w, http.StatusOK, a)
}

// PullQuestions are the questions about the decisions of a pull request's brief, with what the user answered, as the
// web asks them.
func (s *Server) PullQuestions(ctx context.Context, p store.Pull) ([]watch.Question, error) {
	answers, err := s.Store.PullAnswers(p.Repo, p.Pull.Number)
	if err != nil {
		return nil, err
	}
	return s.questionsOf(ctx, p, answers[fmt.Sprintf("%s#%d", p.Repo, p.Pull.Number)], s.publicFor(ctx)(p.Repo)).Questions, nil
}

// AnswerPull does what the user answered to the decision id of the pull request number of repo, "owner/name". Leaving
// it or changing it proposes what they decided as a note of their brain; changing it also has the agent of the pull
// request's task change it, or, on someone else's pull request, drafts a review comment that goes to GitHub only once
// they say so. Talking it over leaves it open.
func (s *Server) AnswerPull(ctx context.Context, repo string, number int, id string, option int, note string) (store.PullAnswer, error) {
	return s.answerPull(ctx, repo, number, id, option, note, false, "")
}

// DecideAlone answers each decision of the brief of the pull request number of repo, "owner/name", that nobody
// answered with its recommended option, as AnswerPull does, when kamar.yaml says kamar decides them alone. Those
// answers stay marked as kamar's, and the user may still change them.
func (s *Server) DecideAlone(ctx context.Context, repo string, number int) {
	if s.Config == nil || s.Config.Get().PullDecisions.Decide() != config.DecideRecommended {
		return
	}
	p, err := s.Store.GetPull(repo, number)
	if err != nil || !p.Pull.Open() {
		return
	}
	answers, err := s.Store.PullAnswers(p.Repo, number)
	if err != nil {
		log.Printf("deciding alone on %s#%d: %v", repo, number, err)
		return
	}
	mine := answers[fmt.Sprintf("%s#%d", p.Repo, number)]
	// kamar has a task go on with another round once for each decision of the brain its change goes against: one that
	// comes back on a note that had its round waits for the user, so that no round follows another with nobody to
	// stop them.
	rounded := map[string]bool{}
	for _, a := range mine {
		if a.Task != "" && a.Cites != "" {
			rounded[strings.ToLower(a.Cites)] = true
		}
	}
	var changes []watch.Question
	// The task's agent reads the user's words too.
	for _, q := range s.questionsCiting(s.decisionNotes(ctx, p.Repo), p, mine, s.publicFor(ctx)(p.Repo)).Questions {
		if q.Answer != nil || q.Ask.Recommended == watch.OptionTalk {
			continue
		}
		if q.Ask.Recommended == watch.OptionChange && p.TaskID != "" {
			if q.Cites == nil || !rounded[strings.ToLower(q.Cites.Name)] {
				changes = append(changes, q)
			}
			continue
		}
		if _, err := s.answerPull(ctx, p.Repo, number, q.ID, q.Ask.Recommended, "", true, ""); err != nil {
			log.Printf("deciding alone %s of %s#%d: %v", q.ID, repo, number, err)
		}
	}
	if len(changes) == 0 {
		return
	}
	// The decisions of one brief to change go to the task's agent together, in one round.
	say := store.DecidedAlone
	for _, q := range changes {
		d := q.Decision
		say += "\n\nIt decided: " + d.What + "\nChange it to: " + d.Instead
		if q.Cites != nil {
			say += "\nIt goes against: " + q.Cites.Name + ": " + q.Cites.Description
		}
		if len(d.Files) > 0 {
			say += "\nIt lives in: " + strings.Join(d.Files, ", ")
		}
	}
	say += "\n\nChange those, and leave the rest of the change as it is."
	key := fmt.Sprintf("%s#%d", p.Repo, number)
	if err := s.tellForKamar(ctx, p.TaskID, say); err != nil {
		// They stay unanswered, for DecideAllAlone to try again, as when the task is queued to fix its CI; when no
		// waiting fixes it, their questions say why.
		if last, _ := s.untold.Swap(key, err.Error()); last != err.Error() {
			log.Printf("deciding alone on %s: the task cannot change it: %v", key, err)
		}
		return
	}
	s.untold.Delete(key)
	for _, q := range changes {
		if _, err := s.answerPull(ctx, p.Repo, number, q.ID, watch.OptionChange, "", true, p.TaskID); err != nil {
			log.Printf("deciding alone %s of %s#%d: %v", q.ID, repo, number, err)
		}
	}
}

// DecideAllAlone does what DecideAlone does on every open pull request with a brief: those briefed before kamar decided
// alone or by kamar sync, and those whose task could not take the change when they were briefed.
func (s *Server) DecideAllAlone(ctx context.Context) {
	if s.Config == nil || s.Config.Get().PullDecisions.Decide() != config.DecideRecommended {
		return
	}
	pulls, err := s.Store.Pulls("", false, 500)
	if err != nil {
		log.Printf("deciding alone: %v", err)
		return
	}
	for _, p := range pulls {
		if ctx.Err() != nil {
			return
		}
		if p.Pull.Open() && len(p.Brief) > 0 {
			s.DecideAlone(ctx, p.Repo, p.Pull.Number)
		}
	}
}

// tellTask has the agent of a task go on with what the user says. Several changes of one pull request go in one round:
// the first queues the task, and the rest are added to what it was told, or told to its agent if it already runs.
func (s *Server) tellTask(ctx context.Context, id, say string) error {
	args, _ := json.Marshal(map[string]string{"id": id, "answer": say})
	var err error
	// Twice, as another change may queue the task, or the task may start, between one and the other.
	for range 2 {
		if added, aerr := s.Store.AddToAnswer(id, say); aerr != nil || added {
			return aerr
		}
		if _, err = s.Tools.Call(ctx, "answer_task", args); err == nil {
			return nil
		}
	}
	return err
}

// tellForKamar tells a task what kamar itself wants of it, which does not count as the user's.
func (s *Server) tellForKamar(ctx context.Context, id, say string) error {
	args, _ := json.Marshal(map[string]string{"id": id, "answer": say})
	_, err := s.Tools.Call(mcp.AsKamar(ctx), "answer_task", args)
	return err
}

// answerPull is AnswerPull, by kamar alone when byKamar; told is the task kamar already told to change it, if any.
func (s *Server) answerPull(ctx context.Context, repo string, number int, id string, option int, note string, byKamar bool, told string) (store.PullAnswer, error) {
	note = strings.TrimSpace(note)
	switch {
	case option < watch.OptionKeep || option > watch.OptionTalk:
		return store.PullAnswer{}, answerError{http.StatusBadRequest, fmt.Errorf("option %d is not one of the question's: 1 leaves it, 2 changes it, 3 talks it over", option)}
	case len(note) > 4000:
		return store.PullAnswer{}, answerError{http.StatusBadRequest, errors.New("say why in at most 4000 characters")}
	}
	p, err := s.Store.GetPull(repo, number)
	if err != nil {
		return store.PullAnswer{}, answerError{http.StatusNotFound, err}
	}
	k := fmt.Sprintf("%s#%d", p.Repo, number)
	answers, err := s.Store.PullAnswers(p.Repo, number)
	if err != nil {
		return store.PullAnswer{}, err
	}
	public := s.publicFor(ctx)(p.Repo)
	var q *watch.Question
	for _, x := range s.questionsOf(ctx, p, answers[k], public).Questions {
		if x.ID == id {
			q = &x
			break
		}
	}
	switch {
	case q == nil:
		return store.PullAnswer{}, answerError{http.StatusNotFound, fmt.Errorf("%w: %s has no decision %s to ask about", store.ErrNotFound, k, id)}
	case q.Answer != nil && q.Answer.Choice != store.AnswerTalk && (byKamar || !q.Answer.ByKamar):
		return store.PullAnswer{}, answerError{http.StatusConflict, fmt.Errorf("you already answered this decision of %s", k)}
	}
	d := q.Decision
	a := store.PullAnswer{Repo: p.Repo, Number: number, ID: q.ID, What: d.What, Instead: d.Instead, Kind: d.Kind, Note: note,
		ByKamar: byKamar, At: time.Now().UTC().Truncate(time.Second)}
	if q.Cites != nil {
		a.Cites = q.Cites.Name
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	// kamar had the task change it alone: its answer says so, or the user's talking it over, which keeps the task.
	prior := q.Answer
	kamarChanged := prior != nil && prior.Task != "" &&
		(prior.ByKamar && prior.Choice == store.AnswerChange || prior.Choice == store.AnswerTalk)
	switch option {
	case watch.OptionTalk:
		a.Choice = store.AnswerTalk
		if kamarChanged {
			a.Task = prior.Task
		}
	case watch.OptionKeep:
		a.Choice = store.AnswerKeep
	case watch.OptionChange:
		a.Choice = store.AnswerChange
		if told != "" {
			a.Task = told
		} else if kamarChanged {
			// The task already had a round to change it.
			a.Task = prior.Task
		} else if p.TaskID != "" {
			what := "\n" + store.ItDecided + d.What + "\n" + store.ChangeItTo + d.Instead
			say := store.WantsChanged + what
			if byKamar {
				say = reason.DecisionsAgainst.Text() + "a decision it made goes against a decision of the project, and wants it changed." + what
			}
			if note != "" {
				say += "\n" + store.Because + note
			}
			if len(d.Files) > 0 {
				say += "\nIt lives in: " + strings.Join(d.Files, ", ")
			}
			say += "\nChange that, and leave the rest of the change as it is."
			tell := s.tellTask
			if byKamar {
				tell = s.tellForKamar
			}
			if err := tell(ctx, p.TaskID, say); err != nil {
				return store.PullAnswer{}, answerError{http.StatusBadRequest, fmt.Errorf("the task of %s cannot change it: %w", k, err)}
			}
			a.Task = p.TaskID
		} else {
			why := q.Cites
			if why != nil {
				if _, corrected := beforeCorrected(*why); corrected {
					// The user said that it is not so: it is no reason to give the author.
					why = nil
				}
			}
			a.Draft = watch.DraftComment(d, note, why, public, s.Strange != nil && s.Strange.SpeaksSpanish())
		}
	}
	if kamarChanged && a.Choice == store.AnswerKeep {
		say := store.WantsKept + "\n" + store.ItDecided + d.What + "\nkamar asked to change it to: " + d.Instead
		if note != "" {
			say += "\n" + store.Because + note
		}
		say += "\nLeave it, or put it back, as it was before kamar asked, and leave the rest of the change as it is."
		args, _ := json.Marshal(map[string]string{"id": prior.Task, "answer": say})
		if _, err := s.Tools.Call(ctx, "answer_task", args); err != nil {
			if t, gerr := s.Store.Get(prior.Task); gerr == nil && (t.State == store.Queued || t.State == store.Running) {
				return store.PullAnswer{}, answerError{http.StatusConflict, fmt.Errorf("the round kamar had the task of %s go on with to change it has not ended: answer again once it does", k)}
			}
			return store.PullAnswer{}, answerError{http.StatusBadRequest, fmt.Errorf("the task of %s cannot put it back: %w", k, err)}
		}
		a.Task = prior.Task
	}
	if err := s.Store.AnswerPull(a); err != nil {
		if errors.Is(err, store.ErrAnswered) {
			return store.PullAnswer{}, answerError{http.StatusConflict, err}
		}
		return store.PullAnswer{}, err
	}
	if a.Choice != store.AnswerTalk && s.Strange != nil {
		kept, rejected := d.What, d.Instead
		if a.Choice == store.AnswerChange {
			kept, rejected = d.Instead, d.What
		}
		id, err := s.Strange.ProposeDecision(ctx, strange.Decided{Pull: p, Subject: d.What, Kept: kept, Rejected: rejected,
			Changed: a.Choice == store.AnswerChange, Why: note, Files: d.Files, Cites: q.Cites, Against: q.Against, ByKamar: byKamar})
		if err != nil {
			log.Printf("proposing the note of the decision %s of %s: %v", q.ID, k, err)
		} else if a.Proposal = id; s.Store.SetPullAnswerDone(p.Repo, number, q.ID, a.Proposal, a.Task) != nil {
			log.Printf("keeping the proposal of the decision %s of %s", q.ID, k)
		}
	}
	// What kamar proposed for the brain no longer holds once the user answers otherwise: the user's proposal takes its
	// place when it is about the same note, and it is withdrawn when it still waits, as when they talk it over.
	if prior != nil && prior.ByKamar && prior.Proposal != "" {
		if old, err := s.Store.GetProposal(prior.Proposal); err == nil && old.State == store.Pending {
			if err := s.Store.Decide(prior.Proposal, store.Rejected); err != nil && !errors.Is(err, store.ErrDecided) {
				log.Printf("withdrawing kamar's proposal of the decision %s of %s: %v", q.ID, k, err)
			}
		}
	}
	s.Hub.Publish(Event{Type: "changed"})
	return a, nil
}

// pullDraft sends to GitHub the review comment kamar drafted for a decision of someone else's pull request, as the
// user leaves it, once they say so; or drops it.
func (s *Server) pullDraft(w http.ResponseWriter, r *http.Request) {
	repo, number, err := pullOf(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var in struct {
		Action string `json:"action"`
		Body   string `json:"body"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	answers, err := s.Store.PullAnswers(repo.String(), number)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	a, ok := answers[fmt.Sprintf("%s#%d", repo, number)][id]
	if !ok || !a.Drafted() {
		fail(w, http.StatusNotFound, fmt.Errorf("%w: the decision %s of %s#%d has no review comment that waits", store.ErrNotFound, id, repo, number))
		return
	}
	switch in.Action {
	case "drop":
		if err := s.Store.DropDraft(a.Repo, a.Number, a.ID); err != nil {
			fail(w, http.StatusConflict, err)
			return
		}
	case "publish":
		body := strings.TrimSpace(in.Body)
		if body == "" {
			body = a.Draft
		}
		if len(body) > 20000 {
			fail(w, http.StatusBadRequest, errors.New("keep the comment under 20000 characters"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		c := github.Client{Token: s.tokenFor(ctx, repo.CloneURL()), API: s.GitHubAPI}
		if c.Token == "" {
			fail(w, http.StatusBadGateway, github.ErrNotConnected)
			return
		}
		if err := c.ReviewPull(ctx, repo, number, "COMMENT", body); err != nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
		if err := s.Store.PostedDraft(a.Repo, a.Number, a.ID, body, time.Now()); err != nil {
			fail(w, http.StatusConflict, err)
			return
		}
		if s.WakeWatcher != nil {
			s.WakeWatcher()
		}
	default:
		fail(w, http.StatusBadRequest, errors.New("say publish to send the comment to GitHub, or drop to leave it"))
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"done": in.Action})
}
