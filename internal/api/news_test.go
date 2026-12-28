package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// newsKit is a kamar that already looked for news once, at now, with a phone in Spanish.
func newsKit(t *testing.T) (*kit, *pushService, time.Time) {
	t.Helper()
	isolatedHome(t)
	k := setupLists(t)
	ps := k.subscribed()
	now := time.Now().Truncate(time.Second)
	k.at(now)
	k.s.lookForNews(t.Context())
	return k, ps, now
}

// look has kamar look for news at a time and gives what the phone got.
func (k *kit) look(ps *pushService, at time.Time) []notice {
	k.t.Helper()
	k.at(at)
	k.s.lookForNews(k.t.Context())
	return ps.take()
}

// restart has kamar forget what it keeps in memory of its notices.
func (k *kit) restart() {
	k.s.news.pass.Lock()
	defer k.s.news.pass.Unlock()
	k.s.news.kept, k.s.news.looked, k.s.news.yours, k.s.news.unread = nil, time.Time{}, nil, nil
}

// green says kamar read the checks of a pull request at its commit, and all passed.
func (k *kit) green(number int) {
	k.t.Helper()
	k.flag(watch.ChecksRead("acme/api", number), `{"sha":"abc","total":1,"passed":1}`)
}

const onePage = `{"summary":"One page."}`

func (k *kit) briefed(number int, brief string) {
	k.t.Helper()
	if err := k.s.Store.SetBrief("acme/api", number, "abc", json.RawMessage(brief)); err != nil {
		k.t.Fatal(err)
	}
}

// pullOf leaves a task that ended well with its pull request open, withBrief or not, and none of its checks read.
func (k *kit) pullOf(id string, number int, at time.Time, brief string) {
	k.t.Helper()
	k.addRaw(id, store.Done, reportJSON(k.t, factory.Report{}), at.Add(-2*time.Minute), map[string]any{"pr_number": number, "pr_url": fmt.Sprintf("https://github.com/acme/api/pull/%d", number)})
	k.onGitHub(number, "me", id, nil)
	if brief != "" {
		k.briefed(number, brief)
	}
	k.flag(watch.ByKamar("acme/api", number), watch.Declined)
}

func only(t *testing.T, got []notice, typ, title, body, url string) {
	t.Helper()
	if len(got) != 1 || got[0].Type != typ || got[0].Title != title || got[0].Body != body || got[0].URL != url {
		t.Errorf("the phone got %+v\nwant one of %s: %s\n%s\n%s", got, typ, title, body, url)
	}
}

// happens makes one thing of each type happen just before at, by its type.
func (k *kit) happens(at time.Time) map[string]func() {
	started := at.Add(-2 * time.Minute)
	guard := func(kind string) store.Guard {
		g := store.Guard{Name: "The " + kind, Kind: kind, Repos: []string{listSource}, Start: store.Notify, On: true}
		if kind == store.GuardErrors {
			g.Source = "prod"
		}
		return k.guarding(g)
	}
	return map[string]func(){
		config.NoticeSerious: func() {
			k.wentOff(guard(store.GuardErrors), store.GuardRun{At: at, Repo: "api", Key: "e1", Incident: "e1", Outcome: store.GuardTold, Subject: "KeyError: 'id'"})
		},
		config.NoticeQuestion: func() { k.addRaw("000000a1", store.Waiting, `{"Question":"Which way?"}`, started, nil) },
		config.NoticeSecret: func() {
			k.addRaw("000000a2", store.Waiting, `{"Question":"To read the invoices","Secret":"BILLING_KEY"}`, started, nil)
		},
		config.NoticePull: func() { k.pullOf("000000a3", 90, at, onePage); k.green(90) },
		config.NoticeFailed: func() {
			k.addRaw("000000a4", store.Failed, `{}`, started, map[string]any{"error": "exit status 1: a long error"})
		},
		config.NoticeReport: func() {
			sc := k.scheduled("Weekly review", config.When{Kind: "week", Days: []string{"mon"}, At: "09:00"}, at)
			k.addRaw("000000a5", store.Done, `{}`, started, map[string]any{"report_only": 1})
			k.exec(`UPDATE tasks SET schedule = ?, wants_pr = 0 WHERE id = '000000a5'`, sc.ID)
			k.ran(sc, started, store.ByTime, "000000a5", "")
		},
		config.NoticeStart: func() {
			sc := k.scheduled("Monthly upgrade", config.When{Kind: "week", Days: []string{"mon"}, At: "09:00"}, at)
			k.addRaw("000000a6", store.Backlog, ``, at, nil)
			k.exec(`UPDATE tasks SET schedule = ?, start_mode = ? WHERE id = '000000a6'`, sc.ID, store.Ask)
		},
		config.NoticeGuards: func() {
			k.wentOff(guard(store.GuardCI), store.GuardRun{At: at, Repo: "api", Key: "c1", Outcome: store.GuardTold, Subject: "test"})
		},
		config.NotifyProposals: func() {
			k.s.Store.Propose(store.Proposal{Why: "Speed", Items: []store.Item{{Kind: store.ItemTask, Repo: "api", Task: "Speed it up"}}})
		},
	}
}

func TestEachTypeOfNoticeHasASwitchOfItsOwn(t *testing.T) {
	var all []string
	for typ := range (&kit{}).happens(time.Now()) {
		all = append(all, typ)
	}
	slices.Sort(all)
	for _, off := range append([]string{""}, all...) {
		t.Run("without "+off, func(t *testing.T) {
			k, ps, now := newsKit(t)
			if off != "" {
				if err := k.s.Config.Update(func(c *config.Config) error { c.Notify.Off = []string{off}; return nil }); err != nil {
					t.Fatal(err)
				}
			}
			for _, happen := range k.happens(now.Add(10 * time.Second)) {
				happen()
			}
			var got, want []string
			for _, n := range k.look(ps, now.Add(20*time.Second)) {
				got = append(got, n.Type)
				if n.Kind != config.NoticeKind(n.Type) || !strings.Contains(n.Title+n.Body, "api") {
					t.Errorf("a notice that does not say its kind or where it happened: %+v", n)
				}
			}
			for _, typ := range all {
				if typ != off {
					want = append(want, typ)
				}
			}
			if slices.Sort(got); !slices.Equal(got, want) {
				t.Errorf("the phone got %v, want %v", got, want)
			}
			// Turning it on again tells nothing of what there was.
			if err := k.s.Config.Update(func(c *config.Config) error { c.Notify.Off = nil; return nil }); err != nil {
				t.Fatal(err)
			}
			if got := k.look(ps, now.Add(time.Minute)); len(got) != 0 {
				t.Errorf("told again, or of what there was: %+v", got)
			}
		})
	}
}

func TestATaskThatDidNotMakeItSaysWhy(t *testing.T) {
	k, ps, now := newsKit(t)
	at := now.Add(-2 * time.Minute)
	k.addRaw("000000b1", store.Failed, `{}`, at.Add(10*time.Second), map[string]any{"error": "exec: \"agent\": a very long error"})
	only(t, k.look(ps, now.Add(20*time.Second)), config.NoticeFailed, "No ha salido · api", "Do number b1\nFalló con un error: está en su página", "/tasks/000000b1")
	k.addRaw("000000b2", store.NeedsHuman, `{"Why":"exit status 2","Decision":{"question":"Keep it?","options":[{"label":"Keep"},{"label":"Drop"}],"recommended":1}}`,
		at.Add(20*time.Second), map[string]any{"pr_number": 8, "pr_url": "https://github.com/acme/api/pull/8"})
	k.onGitHub(8, "me", "000000b2", nil)
	k.briefed(8, onePage)
	k.green(8)
	only(t, k.look(ps, now.Add(30*time.Second)), config.NoticeFailed, "Paró a medias · api",
		"Do number b2\nTe necesita para seguir: su página dice por qué\nRecomendada: Keep", "/tasks/000000b2")
	if got := k.look(ps, now.Add(3*time.Hour)); len(got) != 0 {
		t.Errorf("its pull request told again: %+v", got)
	}
	// One that waits for no pull request to open: it tells at once, and in Spanish what kamar recommends.
	k.addRaw("000000b4", store.NeedsHuman, `{"Why":"the reviewer still finds problems after 2 rounds","Decision":{"question":"How does it go on?","options":[{"label":"Another round","do":"go_on"}],"recommended":1}}`,
		now.Add(3*time.Hour-2*time.Minute), nil)
	only(t, k.look(ps, now.Add(3*time.Hour+time.Second)), config.NoticeFailed, "Paró a medias · api",
		"Do number b4\nEl revisor sigue viendo problemas tras 2 rondas\nRecomendada: Otra ronda", "/tasks/000000b4")
	// One that failed after the user answered it recommends nothing of what it asked.
	k.addRaw("000000b5", store.Failed, `{"Question":"Which?","Decision":{"question":"Which?","options":[{"label":"This"},{"label":"That"}],"recommended":1}}`,
		now.Add(3*time.Hour-2*time.Minute), map[string]any{"error": "exit status 1"})
	only(t, k.look(ps, now.Add(3*time.Hour+2*time.Second)), config.NoticeFailed, "No ha salido · api", "Do number b5\nFalló con un error: está en su página", "/tasks/000000b5")
	k.addRaw("000000b3", store.Done, `{}`, now.Add(3*time.Hour-time.Minute), map[string]any{"error": reason.Publishing + ": exit status 1"})
	if got := k.look(ps, now.Add(3*time.Hour+2*time.Minute)); len(got) != 1 || got[0].Type != config.NoticeFailed || strings.Contains(got[0].Body, "exit status") {
		t.Errorf("a pull request that could not open told %+v", got)
	}
}

func TestATaskWhoseWorkCannotBePublishedTellsOncePerStop(t *testing.T) {
	k, ps, now := newsKit(t)
	report := json.RawMessage(`{"NeedsHuman":true,"Why":"the reviewer still finds problems after 2 rounds","Worktree":{"Dir":"/w/1"},
		"Commits":["feat: one"],"Rounds":[{"Agent":{"SessionID":"s1"}}]}`)
	task, err := k.s.Store.Add(store.Task{Source: listSource, Text: "Add one", WantsPR: true})
	if err != nil {
		t.Fatal(err)
	}
	// It ends at at, and again half a minute later, as publishing what it left failed.
	ends := func(state store.State, why string, at time.Time) {
		t.Helper()
		if err := k.s.Store.Finish(task.ID, state, report, why); err != nil {
			t.Fatal(err)
		}
		k.exec(`UPDATE tasks SET finished_at = ? WHERE id = ?`, at.UTC().Format(time.RFC3339), task.ID)
	}
	starts := func(at time.Time) {
		t.Helper()
		if err := k.s.Store.Start(task.ID); err != nil {
			t.Fatal(err)
		}
		k.exec(`UPDATE tasks SET started_at = ? WHERE id = ?`, at.UTC().Format(time.RFC3339), task.ID)
	}
	failed := reason.Publishing.With("exit status 1: remote rejected")
	starts(now)
	ends(store.NeedsHuman, "", now.Add(time.Minute))
	only(t, k.look(ps, now.Add(61*time.Second)), config.NoticeFailed, "Paró a medias · api",
		"Add one\nEl revisor sigue viendo problemas tras 2 rondas", "/tasks/"+task.ID)
	ends(store.NeedsHuman, failed, now.Add(90*time.Second))
	for _, at := range []time.Duration{91 * time.Second, 5 * time.Minute} {
		if got := k.look(ps, now.Add(at)); len(got) != 0 {
			t.Errorf("%s in, its failed publishing told the same stop again: %+v", at, got)
		}
	}
	// It goes on and stops short again: another stop.
	if err := k.s.Store.Answer(task.ID, "Go on"); err != nil {
		t.Fatal(err)
	}
	starts(now.Add(10 * time.Minute))
	ends(store.NeedsHuman, "", now.Add(11*time.Minute))
	if got := k.look(ps, now.Add(11*time.Minute+time.Second)); len(got) != 1 || got[0].Title != "Paró a medias · api" {
		t.Errorf("stopping again told %+v", got)
	}
	// Done, with nothing to tell until its pull request cannot be updated, and then once.
	if err := k.s.Store.Answer(task.ID, "Go on"); err != nil {
		t.Fatal(err)
	}
	report = json.RawMessage(`{"Worktree":{"Dir":"/w/1"},"Commits":["feat: one"],"Rounds":[{"Agent":{"SessionID":"s1"}}]}`)
	starts(now.Add(20 * time.Minute))
	ends(store.Done, "", now.Add(21*time.Minute))
	if got := k.look(ps, now.Add(24*time.Minute)); len(got) != 0 {
		t.Errorf("done, it told %+v", got)
	}
	for i, at := range []time.Duration{25 * time.Minute, 30 * time.Minute} {
		ends(store.Done, failed, now.Add(at))
		if got := k.look(ps, now.Add(at+time.Second)); len(got) != 1-i {
			t.Errorf("the failure %d to publish it told %+v", i+1, got)
		}
	}
	// Kamar holds a done task for its pull request, with no run of its own: that is a stop too.
	ends(store.Done, "", now.Add(40*time.Minute))
	if err := k.s.Store.Hold(task.ID, reason.Conflicts.Text("n", 7, "base", "main", "times", 2)); err != nil {
		t.Fatal(err)
	}
	k.exec(`UPDATE tasks SET finished_at = ? WHERE id = ?`, now.Add(41*time.Minute).UTC().Format(time.RFC3339), task.ID)
	if got := k.look(ps, now.Add(41*time.Minute+time.Second)); len(got) != 1 || !strings.Contains(got[0].Body, "#7") {
		t.Errorf("held for its pull request, it told %+v", got)
	}
}

func TestHowATaskTakenBackFromItsComputerReallyEndedIsTold(t *testing.T) {
	k, ps, now := newsKit(t)
	c := k.slow(k.chats())
	if err := k.s.Store.SetChatSession(c.ID, "sess-follows", ""); err != nil {
		t.Fatal(err)
	}
	task, err := k.s.Store.Add(store.Task{Source: listSource, Text: "Add one", Machine: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.Follow("sess-follows", store.FollowTask, task.ID); err != nil {
		t.Fatal(err)
	}
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var desk struct{ Token string }
	json.Unmarshal([]byte(body), &desk)
	person := k.token
	asDesk := func(path, body string) {
		t.Helper()
		k.token = desk.Token
		defer func() { k.token = person }()
		if code, got := k.do("POST", path, body); code != 200 {
			t.Fatalf("%s = %d %s", path, code, got)
		}
	}
	ended := func(at time.Time) {
		t.Helper()
		k.exec(`UPDATE tasks SET started_at = ?, finished_at = ? WHERE id = ?`, now.UTC().Format(time.RFC3339), at.UTC().Format(time.RFC3339), task.ID)
	}
	// Its computer goes quiet twice before its agent starts: the first time it starts anew, the second it waits for a person.
	for range 2 {
		asDesk("/api/worker/claim", `{"machine":"desk","slots":1}`)
		asDesk("/api/worker/claim", `{"machine":"desk","slots":1,"running":["`+task.ID+`"]}`)
		if n, err := k.s.Store.Lapse(-time.Second); err != nil || n != 1 {
			t.Fatalf("taking the task back = %d, %v", n, err)
		}
	}
	ended(now.Add(time.Minute))
	got := k.look(ps, now.Add(61*time.Second))
	if len(got) != 1 || got[0].Title != "Paró a medias · api" || !strings.Contains(got[0].Body, "\ndesk no responde desde") {
		t.Fatalf("taken back from its computer, it told %+v", got)
	}

	// The run went on there, and the computer says how it ended once it answers again.
	report := `{"NeedsHuman":true,"Why":"the reviewer still finds problems after 2 rounds","Worktree":{"Dir":"/w/1"},"Commits":["feat: one"],"Rounds":[{"Agent":{"SessionID":"s1"}}]}`
	asDesk("/api/worker/tasks/"+task.ID+"/finish", `{"state":"needs_human","report":`+report+`}`)
	ended(now.Add(10 * time.Minute))
	only(t, k.look(ps, now.Add(10*time.Minute+time.Second)), config.NoticeFailed, "Paró a medias · api",
		"Add one\nEl revisor sigue viendo problemas tras 2 rondas", "/tasks/"+task.ID)
	if heard := k.viewOf(c.ID).queued(); strings.Count(heard, noticeTag) != 2 {
		t.Errorf("the conversation that follows it heard %q, want both", heard)
	}

	// That is the stop of the run now: publishing what it left fails and tells nothing more.
	if err := k.s.Store.Finish(task.ID, store.NeedsHuman, json.RawMessage(report), reason.Publishing.With("exit status 1")); err != nil {
		t.Fatal(err)
	}
	ended(now.Add(11 * time.Minute))
	if got := k.look(ps, now.Add(11*time.Minute+time.Second)); len(got) != 0 {
		t.Errorf("its failed publishing told the same stop again: %+v", got)
	}
}

func TestWhatEndsWellTellsNothing(t *testing.T) {
	k, ps, now := newsKit(t)
	started := now.Add(-110 * time.Second)
	k.addRaw("000000c1", store.Done, `{}`, started, nil)
	k.exec(`UPDATE tasks SET wants_pr = 0 WHERE id = '000000c1'`)
	// A report of a scheduled task the user ran by hand.
	sc := k.scheduled("Weekly review", config.When{Kind: "week", Days: []string{"mon"}, At: "09:00"}, now)
	k.addRaw("000000c2", store.Done, `{}`, started, map[string]any{"report_only": 1})
	k.exec(`UPDATE tasks SET schedule = ? WHERE id = '000000c2'`, sc.ID)
	k.ran(sc, started, store.ByHand, "000000c2", "")
	// A CI that passed run again, and errors that joined an incident, one of them while it waits for the cap.
	ci := k.guarding(store.Guard{Name: "CI", Kind: store.GuardCI, Repos: []string{listSource}, Start: store.Notify, On: true})
	errs := k.guarding(store.Guard{Name: "Errors", Kind: store.GuardErrors, Source: "prod", Repos: []string{listSource}, Start: store.Notify, On: true})
	k.wentOff(ci, store.GuardRun{At: now, Repo: "api", Key: "f1", Outcome: store.GuardFlaky, Subject: "test"})
	k.wentOff(errs, store.GuardRun{At: now, Repo: "api", Key: "e2", Incident: "e1", Outcome: store.GuardAdded, Subject: "KeyError"})
	k.wentOff(errs, store.GuardRun{At: now, Repo: "api", Key: "e3", Incident: "e1", Outcome: store.GuardWaiting, Subject: "KeyError"})
	// Pull requests that are not of a task: the user's and someone else's.
	k.onGitHub(20, "me", "", nil)
	k.briefed(20, onePage)
	k.onGitHub(21, "ana", "", nil)
	k.briefed(21, onePage)
	// One that went in.
	k.addRaw("000000c4", store.Done, `{}`, started, map[string]any{"pr_number": 22, "pr_url": "https://github.com/acme/api/pull/22"})
	k.onGitHub(22, "me", "000000c4", merged(now))
	for _, at := range []time.Duration{20 * time.Second, 5 * time.Minute, 2 * time.Hour} {
		if got := k.look(ps, now.Add(at)); len(got) != 0 {
			t.Errorf("after %s the phone got %+v", at, got)
		}
	}
}

func TestAReportAskedForOnItsOwnTellsOnceWithItsTitle(t *testing.T) {
	k, ps, now := newsKit(t)
	k.addRaw("000000c3", store.Done, `{}`, now.Add(-110*time.Second), map[string]any{"report_only": 1})
	k.exec(`UPDATE tasks SET wants_pr = 0 WHERE id = '000000c3'`)
	only(t, k.look(ps, now.Add(20*time.Second)), config.NoticeReport, "Informe listo · api", "Ya puedes leer el informe de «Do number c3»", "/tasks/000000c3")
	if got := k.look(ps, now.Add(time.Minute)); len(got) != 0 {
		t.Errorf("told again: %+v", got)
	}
	k.restart()
	if got := k.look(ps, now.Add(2*time.Minute)); len(got) != 0 {
		t.Errorf("told again after a restart: %+v", got)
	}
}

func TestAnInvestigationAskedForByHandTellsItsQuestionAndNoReport(t *testing.T) {
	k, ps, now := newsKit(t)
	k.addRaw("000000c5", store.Waiting, `{"Question":"What does kamar do with this error?"}`, now.Add(-110*time.Second), map[string]any{"report_only": 1})
	k.exec(`UPDATE tasks SET wants_pr = 0, investigates = '{"tracker":"prod","id":"17"}' WHERE id = '000000c5'`)
	if got := k.look(ps, now.Add(20*time.Second)); len(got) != 1 || got[0].Type != config.NoticeQuestion {
		t.Fatalf("waiting for its decision, it told %+v", got)
	}
	// The user decides, and kamar closes it.
	at := now.Add(5 * time.Minute)
	k.exec(`UPDATE tasks SET state = 'done', finished_at = ? WHERE id = '000000c5'`, at.UTC().Format(time.RFC3339))
	for _, after := range []time.Duration{time.Second, time.Minute} {
		if got := k.look(ps, at.Add(after)); len(got) != 0 {
			t.Errorf("once decided, it told %+v", got)
		}
	}
}

func TestAPullRequestTellsOnceKamarHasNothingLeftToDo(t *testing.T) {
	k, ps, now := newsKit(t)
	title := "Un PR espera tu visto bueno · api"
	tell := func(what string, number int, at time.Duration, body string) {
		t.Helper()
		t.Log(what)
		only(t, k.look(ps, now.Add(at)), config.NoticePull, title, body, fmt.Sprintf("/pulls/acme/api/%d", number))
	}
	quiet := func(what string, at time.Duration) {
		t.Helper()
		if got := k.look(ps, now.Add(at)); len(got) != 0 {
			t.Errorf("%s: the phone got %+v", what, got)
		}
	}
	if err := k.s.Store.SetVisibility("acme/api", false); err != nil {
		t.Fatal(err)
	}

	k.pullOf("000000d1", 31, now, "")
	quiet("with neither its brief nor its checks", time.Minute)
	k.briefed(31, onePage)
	quiet("with its checks unread", 2*time.Minute)
	k.flag(watch.ChecksRead("acme/api", 31), `{"sha":"abc","total":2,"pending":1,"passed":1}`)
	quiet("with its CI running", 3*time.Minute)
	k.green(31)
	tell("ready", 31, 4*time.Minute, "#31 Number 31")
	quiet("told already", 5*time.Minute)

	// The user has its task go on: it tells again once it waits for them.
	k.exec(`INSERT INTO task_replies (task, after, by, at, round) VALUES ('000000d1', 'done', 'user', ?, 1)`, now.UTC().Format(time.RFC3339))
	tell("gone on by the user", 31, 6*time.Minute, "#31 Number 31")
	k.exec(`INSERT INTO task_replies (task, after, by, at, round) VALUES ('000000d1', 'done', 'kamar', ?, 1)`, now.UTC().Format(time.RFC3339))
	quiet("gone on by kamar", 7*time.Minute)

	// A red CI kamar goes on to fix, until it has no tries left.
	k.pullOf("000000d2", 32, now, onePage)
	k.exec(`UPDATE tasks SET report = ? WHERE id = '000000d2'`, `{"Worktree":{"Dir":"/w/2"}}`)
	k.flag(watch.ChecksRead("acme/api", 32), `{"sha":"abc","total":1,"failed":1}`)
	quiet("with a red CI kamar fixes", 8*time.Minute)
	k.flag("cifix:000000d2", "1 abc")
	tell("with a red CI kamar could not fix", 32, 9*time.Minute, "#32 Number 32\nSu CI está en rojo")

	// One kamar fixed and pushed, which it has yet to read: it still has the red commit of before.
	k.pullOf("000000d5", 36, now, onePage)
	k.exec(`UPDATE tasks SET report = ? WHERE id = '000000d5'`, `{"Worktree":{"Dir":"/w/5"},"Log":[{"sha":"abc"},{"sha":"def"}]}`)
	k.flag(watch.ChecksRead("acme/api", 36), `{"sha":"abc","total":1,"failed":1}`)
	k.flag("cifix:000000d5", "1 abc")
	quiet("with a red CI kamar fixed and has yet to read", 9*time.Minute+30*time.Second)
	k.exec(`UPDATE pulls SET pull = json_set(pull, '$.state', 'closed') WHERE number = 36`)

	// One that stays short of something tells after an hour all the same.
	k.pullOf("000000d3", 33, now.Add(10*time.Minute), "")
	quiet("with no brief", 10*time.Minute)
	quiet("with no brief, just before the hour", 69*time.Minute)
	tell("with no brief after an hour", 33, 71*time.Minute, "#33 Number 33\nkamar aún no tiene su resumen")

	// One that goes in on its own says nothing, however long it takes.
	k.pullOf("000000d4", 34, now, onePage)
	k.green(34)
	k.flag(watch.AutoMerge("acme/api", 34), "squash")
	quiet("one that goes in alone", 72*time.Minute)
	quiet("one that goes in alone, later", 4*time.Hour)

	// One that undoes another is the user's to look at.
	k.onGitHub(35, "me", "", nil)
	k.briefed(35, onePage)
	k.flag(watch.RevertOf("acme/api", 35), "31")
	tell("one that undoes another", 35, 4*time.Hour+time.Minute, "#35 Number 35")
}

func TestAPullRequestToldAlreadySaysNothingOfADecisionKamarChangesAlone(t *testing.T) {
	k, ps, now := newsKit(t)
	note := strings.ReplaceAll(lowercaseNote, "project:web", "project:api")
	if _, err := k.s.Store.PutBrain("projects/api/greetings-in-lowercase.md", []byte(note), "", "test", "push"); err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.SetVisibility("acme/api", false); err != nil {
		t.Fatal(err)
	}
	k.pullOf("000000e2", 42, now, "")
	report := `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1","Text":"Done."}}]}`
	k.exec(`UPDATE tasks SET report = ? WHERE id = '000000e2'`, report)
	k.green(42)
	again := func() {
		t.Helper()
		if err := k.s.Store.Start("000000e2"); err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.Finish("000000e2", store.Done, json.RawMessage(report), ""); err != nil {
			t.Fatal(err)
		}
	}
	const url = "/pulls/acme/api/42"
	if got := k.look(ps, now.Add(30*time.Second)); len(got) != 0 {
		t.Errorf("with no brief it told %+v", got)
	}
	only(t, k.look(ps, now.Add(61*time.Minute)), config.NoticePull, "Un PR espera tu visto bueno · api", "#42 Number 42\nkamar aún no tiene su resumen", url)

	// Its brief comes, and kamar changes a decision of it with nobody asking.
	k.briefed(42, `{"summary":"Greets in uppercase.","decisions":[{"what":"The greeting is in uppercase.","instead":"lowercase","kind":"product","files":["greet.sh"],"against":"greetings-in-lowercase"}]}`)
	k.s.DecideAlone(t.Context(), "acme/api", 42)
	if replies, _ := k.s.Store.RepliesOf("000000e2"); len(replies) != 1 || replies[0].By != store.ByKamar {
		t.Fatalf("the task went on %+v, want once, by kamar", replies)
	}
	again()
	for _, at := range []time.Duration{65 * time.Minute, 3 * time.Hour} {
		if got := k.look(ps, now.Add(at)); len(got) != 0 {
			t.Errorf("after a round of kamar's own it told %+v", got)
		}
	}
	if err := k.s.Store.Answer("000000e2", "Greet in Basque too"); err != nil {
		t.Fatal(err)
	}
	again()
	only(t, k.look(ps, now.Add(4*time.Hour)), config.NoticePull, "Un PR espera tu visto bueno · api", "#42 Number 42", url)
}

func TestAnErrorItsInvestigationNeverReadTellsOnceItHasItsOwn(t *testing.T) {
	for _, limit := range []int{5, 1} {
		t.Run(fmt.Sprintf("with a cap of %d", limit), func(t *testing.T) {
			k, ps, now := newsKit(t)
			st, day := k.s.Store, now.Add(-24*time.Hour)
			g := k.guarding(store.Guard{Name: "Errors", Kind: store.GuardErrors, Source: "prod", Repos: []string{listSource}, Start: store.Auto, Cap: limit, On: true})
			looks := store.Task{Source: listSource, Text: "Look into it", ReportOnly: true}
			run := func(n int, at time.Time) store.GuardRun {
				return store.GuardRun{At: at, Repo: "api", Key: fmt.Sprintf("error:prod:%d", n), Issue: fmt.Sprintf("prod:%d", n), Cause: store.CauseNew, Seen: at, Subject: fmt.Sprintf("Error %d", n)}
			}
			head, _, err := st.OpenIncident(g, run(1, now.Add(time.Minute)), &looks, day)
			if err != nil {
				t.Fatal(err)
			}
			if got := k.look(ps, now.Add(2*time.Minute)); len(got) != 1 || got[0].Type != config.NoticeSerious {
				t.Fatalf("the first told %+v", got)
			}
			joined, _, err := st.JoinIncident(g, run(2, now.Add(3*time.Minute)), head)
			if err != nil || joined.Outcome != store.GuardAdded {
				t.Fatalf("the second is %+v, %v", joined, err)
			}
			for _, at := range []time.Duration{4 * time.Minute, 38 * time.Minute} {
				if got := k.look(ps, now.Add(at)); len(got) != 0 {
					t.Errorf("one that joined the investigation told %+v", got)
				}
			}
			own, err := st.ReopenIncident(g, joined, looks, now.Add(40*time.Minute), day, "{}")
			if err != nil {
				t.Fatal(err)
			}
			want, address, body := store.GuardTask, "/tasks/"+own.Task, "Error 2 · kamar lo investiga"
			if limit == 1 {
				want, address, body = store.GuardWaiting, "/guards?open="+g.ID, "Error 2 · Espera al tope: kamar lo investiga cuando el tope lo permita"
			}
			if own.Outcome != want {
				t.Fatalf("its own incident is %+v, want %s", own, want)
			}
			got := k.look(ps, now.Add(41*time.Minute))
			if len(got) != 1 || got[0].Type != config.NoticeSerious || got[0].Title != "Error nuevo en producción · api" || got[0].Body != body || got[0].URL != address {
				t.Errorf("with an incident of its own it told %+v", got)
			}
			if limit == 1 {
				if _, made, err := st.StartIncident(g, own, looks, now.Add(42*time.Minute), now.Add(30*time.Minute)); err != nil || !made {
					t.Fatalf("starting it: %v, %v", made, err)
				}
			}
			k.restart()
			if got := k.look(ps, now.Add(43*time.Minute)); len(got) != 0 {
				t.Errorf("told twice: %+v", got)
			}
		})
	}
}

func TestTheNoticesWriteKamarInLowerCase(t *testing.T) {
	for lang, texts := range noticeTitles {
		for key, text := range texts {
			if strings.Contains(text, "Kamar") {
				t.Errorf("%s in %s says %q", key, lang, text)
			}
		}
	}
	stopped := happening{Kind: hNeedsHuman, Why: "kamar stopped while it ran"}
	for _, lang := range []string{"en", "es"} {
		if got := stopped.why(lang); !strings.HasPrefix(got, "kamar ") {
			t.Errorf("what stopped it, in %s, is %q", lang, got)
		}
	}
}

func TestAPullRequestSaysItsOpenDecisions(t *testing.T) {
	k, ps, now := newsKit(t)
	k.pullOf("000000e1", 41, now, `{"summary":"One page.","decisions":[{"what":"The old key works for a week.","instead":"none","kind":"product"}]}`)
	k.green(41)
	only(t, k.look(ps, now.Add(time.Minute)), config.NoticePull, "Un PR espera tu visto bueno · api",
		"#41 Number 41\nUna decisión abierta: The old key works for a week.\nRecomendada: Dejarlo así", "/pulls/acme/api/41")
}

func TestNothingIsToldTwiceAcrossRestarts(t *testing.T) {
	k, ps, now := newsKit(t)
	for _, happen := range k.happens(now.Add(10 * time.Second)) {
		happen()
	}
	if err := k.s.Store.RaiseLeaks("000000a1", []secretproxy.Leak{{Name: "BILLING_KEY", Host: "paste.example.org", At: now}}); err != nil {
		t.Fatal(err)
	}
	if got := k.look(ps, now.Add(20*time.Second)); len(got) != 10 {
		t.Fatalf("the phone got %d notices, want 10: %+v", len(got), got)
	}
	k.restart()
	if got := k.look(ps, now.Add(30*time.Second)); len(got) != 0 {
		t.Errorf("told again after a restart: %+v", got)
	}
	// What happens while kamar is off is told when it comes back, for a day.
	k.addRaw("000000f1", store.Failed, `{}`, now.Add(time.Hour), nil)
	k.restart()
	if got := k.look(ps, now.Add(5*time.Hour)); len(got) != 1 || got[0].URL != "/tasks/000000f1" {
		t.Errorf("after it was off, the phone got %+v", got)
	}
	k.addRaw("000000f2", store.Failed, `{}`, now.Add(6*time.Hour), nil)
	k.restart()
	if got := k.look(ps, now.Add(40*time.Hour)); len(got) != 0 {
		t.Errorf("told of what happened more than a day ago: %+v", got)
	}
}

func TestTheFirstTimeWhatWaitsAlreadyIsNotNews(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	ps := k.subscribed()
	now := time.Now().Truncate(time.Second)
	for _, happen := range k.happens(now.Add(-time.Minute)) {
		happen()
	}
	if err := k.s.Store.RaiseReadyLeaks(listSource, "api", []secretproxy.Leak{{Name: "BILLING_KEY", Host: "paste.example.org", At: now}}); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Duration{0, time.Minute, 2 * time.Hour} {
		if got := k.look(ps, now.Add(at)); len(got) != 0 {
			t.Errorf("%s after the first look, told %+v", at, got)
		}
	}
}

func TestNoMoreMergingAloneTellsNothingOfWhatThereWas(t *testing.T) {
	k, ps, now := newsKit(t)
	k.pullOf("00000101", 51, now, onePage)
	k.exec(`DELETE FROM flags WHERE name = ?`, watch.ByKamar("acme/api", 51))
	if got := k.look(ps, now.Add(time.Minute)); len(got) != 0 {
		t.Fatalf("told of one that was to go in alone: %+v", got)
	}
	k.s.Config.Update(func(c *config.Config) error { c.Repos[0].AutoMerge = ""; return nil })
	k.green(51)
	if got := k.look(ps, now.Add(2*time.Minute)); len(got) != 0 {
		t.Errorf("told of what there was: %+v", got)
	}
	k.pullOf("00000102", 52, now, onePage)
	k.green(52)
	if got := k.look(ps, now.Add(3*time.Minute)); len(got) != 1 || got[0].URL != "/pulls/acme/api/52" {
		t.Errorf("of the next one, told %+v", got)
	}
}

func TestASecretKamarCutIsToldOnceUntilTheUserTakesItOff(t *testing.T) {
	k, ps, now := newsKit(t)
	k.addRaw("00000201", store.Running, `{}`, now, nil)
	cut := func(at time.Time) {
		t.Helper()
		if err := k.s.Store.RaiseLeaks("00000201", []secretproxy.Leak{{Name: "BILLING_KEY", Host: "paste.example.org", At: at}}); err != nil {
			t.Fatal(err)
		}
	}
	cut(now)
	only(t, k.look(ps, now.Add(time.Minute)), config.NoticeSerious, "kamar ha cortado una clave · api",
		"Iba a donde no debía: BILLING_KEY → paste.example.org\nLa mandó el trabajo «Do number 201»\nMira qué la mandó y, si no lo esperabas, cámbiala", "/tasks/00000201")
	cut(now.Add(2 * time.Minute))
	if got := k.look(ps, now.Add(3*time.Minute)); len(got) != 0 {
		t.Errorf("told of each try: %+v", got)
	}
	if _, err := k.s.Store.ClearAlert(store.AlertSecretLeak + ":00000201"); err != nil {
		t.Fatal(err)
	}
	k.look(ps, now.Add(4*time.Minute))
	cut(now.Add(5 * time.Minute))
	if got := k.look(ps, now.Add(6*time.Minute)); len(got) != 1 {
		t.Errorf("another after the user took it off told %+v", got)
	}
	if err := k.s.Store.RaiseReadyLeaks(listSource, "api", []secretproxy.Leak{{Name: "BILLING_KEY", Host: "paste.example.org", At: now}}); err != nil {
		t.Fatal(err)
	}
	if got := k.look(ps, now.Add(7*time.Minute)); len(got) != 1 || got[0].URL != "/?settings=projects&settings-repo="+url.QueryEscape(listSource)+"#opt-keys" || !strings.Contains(got[0].Body, "La mandó la preparación del repositorio") {
		t.Errorf("one the setup sent told %+v", got)
	}
	// Another of the same name is told by its own address, as the name alone says neither.
	if err := k.s.Store.RaiseReadyLeaks("https://github.com/other/api", "api", []secretproxy.Leak{{Name: "BILLING_KEY", Host: "paste.example.org", At: now}}); err != nil {
		t.Fatal(err)
	}
	if got := k.look(ps, now.Add(8*time.Minute)); len(got) != 1 || got[0].URL != "/?settings=projects&settings-repo=https%3A%2F%2Fgithub.com%2Fother%2Fapi#opt-keys" {
		t.Errorf("one of another repository of that name told %+v", got)
	}
}

func TestLookingWithNothingNewWritesNothing(t *testing.T) {
	k, ps, now := newsKit(t)
	k.pullOf("00000301", 61, now, "")
	k.look(ps, now.Add(time.Minute))
	before, err := k.s.Store.Version()
	if err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		if got := k.look(ps, now.Add(time.Duration(2+i)*time.Minute)); len(got) != 0 {
			t.Fatalf("told %+v", got)
		}
	}
	if after, _ := k.s.Store.Version(); after != before {
		t.Errorf("looking moved the version from %v to %v: the open apps would read again", before, after)
	}
}

func TestTheWebhookGetsEachTypeButTheOneThatIsOff(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	srv, calls := newHookReceiver(t)
	now := time.Now().Truncate(time.Second)
	k.at(now)
	k.s.lookForNews(t.Context())
	if code, body := k.do("POST", "/api/settings", `{"notify":{"on":{"report":false},"webhook":{"url":"`+srv.URL+`"}}}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	happens := k.happens(now.Add(10 * time.Second))
	six := []string{config.NoticeFailed, config.NoticePull, config.NoticeQuestion, config.NoticeReport, config.NoticeSecret, config.NoticeSerious}
	for _, typ := range six {
		happens[typ]()
	}
	k.at(now.Add(20 * time.Second))
	k.s.lookForNews(t.Context())
	k.s.news.out.Wait()
	kinds := map[string]string{}
	for _, c := range calls() {
		var h struct{ Kind, Group, Type string }
		if err := json.Unmarshal(c.body, &h); err != nil {
			t.Fatal(err)
		}
		kinds[h.Type] = h.Kind + " " + h.Group
	}
	want := map[string]string{config.NoticeFailed: "failed tasks", config.NoticePull: hPull + " tasks", config.NoticeQuestion: hWaiting + " tasks",
		config.NoticeSecret: hWaiting + " tasks", config.NoticeSerious: hGuard + " guards"}
	if !maps.Equal(kinds, want) {
		t.Errorf("the webhook got %v, want %v", kinds, want)
	}
}

func TestTheSwitchesOfBeforeLeaveTheTypesAsTheyAre(t *testing.T) {
	k := setupLists(t)
	save := func(notify string) config.Notify {
		t.Helper()
		if code, body := k.do("POST", "/api/settings", `{"notify":`+notify+`}`); code != 200 {
			t.Fatalf("saving %s: %d %s", notify, code, body)
		}
		return k.s.Config.Get().Notify
	}
	wants := func(n config.Notify) (on []string) {
		for _, typ := range config.NoticeTypes {
			if n.Wants(typ) {
				on = append(on, typ)
			}
		}
		return on
	}
	without := func(off ...string) []string {
		return slices.DeleteFunc(slices.Clone(config.NoticeTypes), func(typ string) bool { return slices.Contains(off, typ) })
	}
	tasks := []string{config.NoticeQuestion, config.NoticeSecret, config.NoticePull, config.NoticeFailed, config.NoticeReport, config.NoticeStart}
	for _, c := range []struct {
		what, notify string
		want         []string
	}{
		{"one type off", `{"on":{"report":false}}`, without(config.NoticeReport)},
		{"another switch of the earlier app", `{"off":["proposals"]}`, without(config.NoticeReport, config.NotifyProposals)},
		{"its tasks off", `{"off":["proposals","tasks"]}`, without(append(tasks, config.NotifyProposals)...)},
		{"its tasks on again", `{"off":["proposals"]}`, without(config.NotifyProposals)},
		{"its guards off", `{"off":["guards"]}`, without(config.NoticeSerious, config.NoticeGuards)},
		{"all on", `{"off":[]}`, without()},
	} {
		if got := wants(save(c.notify)); !slices.Equal(got, c.want) {
			t.Errorf("%s: on are %v, want %v", c.what, got, c.want)
		}
	}
}

func TestAConversationHearsOnceOfATaskWhoseNoticeIsOff(t *testing.T) {
	k, ps, now := newsKit(t)
	c := k.slow(k.chats())
	if err := k.s.Store.SetChatSession(c.ID, "sess-follows", ""); err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.Follow("sess-follows", store.FollowTask, "00000401"); err != nil {
		t.Fatal(err)
	}
	k.s.Config.Update(func(c *config.Config) error { c.Notify.Off = []string{config.NoticePull}; return nil })
	k.pullOf("00000401", 71, now, onePage)
	k.look(ps, now.Add(10*time.Second))
	k.green(71)
	k.look(ps, now.Add(time.Minute))
	k.restart()
	if got := k.look(ps, now.Add(2*time.Hour)); len(got) != 0 {
		t.Errorf("with its type off, the phone got %+v", got)
	}
	if got := k.viewOf(c.ID).queued(); strings.Count(got, noticeTag) != 1 || !strings.Contains(got, `<kamar-notice task="00000401" kind="pull">`) {
		t.Errorf("the conversation heard %q", got)
	}
}

func TestTheSummaryIsOffUntilAskedFor(t *testing.T) {
	k, ps := summaryKit(t)
	k.s.Config.Update(func(c *config.Config) error { c.Notify.Summary = ""; return nil })
	mergedAlone(t, k.s.Store, "t1", "o/api#7", inMadrid(26, 8, 0))
	if k.s.summarize(t.Context(), inMadrid(26, 9, 0)) || len(ps.take()) != 0 {
		t.Error("a summary nobody asked for")
	}
	if code, body := k.do("GET", "/api/settings", ""); code != 200 || !strings.Contains(body, `"summary":"off"`) {
		t.Errorf("the settings do not show it off: %d %s", code, body)
	}
}
