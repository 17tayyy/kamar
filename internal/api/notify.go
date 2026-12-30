package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/address"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/push"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// happening is something to tell the user about: a task that finished, work Strange proposes, the day's summary, or
// one of Strange's answers. Key names it, so that it is told once; URL is where the app shows it.
type happening struct {
	Kind string
	Key  string
	URL  string
	// Repo is the short name of the repository it is about, and Project the project it is in.
	Repo    string
	Project string
	Subject string
	Detail  string
	// Recommended is, for a task that asks with a decision, the label of the option its agent recommends.
	Recommended string
	Count       int
	// Do says which of kamar's own options of a decision Recommended is, and Instead what changing it leaves.
	Do, Instead string
	// Secret is the name of the secret a task waits for, and Why the reason a task stopped short for, as kamar keeps it,
	// with loc for the times in it.
	Secret string
	Why    string
	loc    *time.Location
	// Waits and Lines are, in a summary, how many things wait for the user and the pull requests that merged alone.
	Waits int
	Lines []string
	// Guard and Outcome are, for a guard that went off, its kind and what it did; Cause, for an errors guard, what set
	// it off. For a task that stopped, Outcome is its state, and for a pull request what kamar has left to do on it.
	Guard   string
	Outcome string
	Cause   string
	// release is, in a notice of a repository's next release, the release in short; Subject says why it tells.
	release *releaseNotice
	// Computers are, for a disk with no room, those on it, store.ServerMachine for kamar's server, and Disk what is left.
	Computers []string
	Disk      *store.AlertDisk
	// Task and Pull are the id of the task it is about and its pull request, for the channels outside the apps.
	Task string
	Pull string
}

// Kinds of happening.
const (
	hPull       = "pull"
	hDone       = "done"
	hNeedsHuman = "needs_human"
	hFailed     = "failed"
	hWaiting    = "waiting"
	hProposal   = "proposal"
	hAsk        = "ask"
	hTest       = "test"
	hSummary    = "summary"
	// hDemoted is an automatic task of the backlog that went back to manual, as a task it went after ended without
	// getting in.
	hDemoted = "demoted"
	// hScheduled is a task a scheduled task made that waits for the user's OK to start.
	hScheduled = "scheduled"
	// hGuard is a guard that went off; guardAsk is its outcome when the task it made waits for the user's OK.
	hGuard   = "guard"
	guardAsk = "ask"
	// hRelease is what the next release of a repository carries, told on its own.
	hRelease = "release"
	// hLeak is a secret kamar cut because it was on its way to a host that is not the secret's.
	hLeak = "leak"
	// hNoRoom is a computer that gets no more work as its disk has no room.
	hNoRoom = "no_room"
)

// typ is the type of notice a happening is, each with a switch of its own; empty for one that has none.
func (h happening) typ() string {
	switch h.Kind {
	case hLeak:
		return config.NoticeSerious
	case hGuard:
		if h.Guard == store.GuardErrors {
			return config.NoticeSerious
		}
		return config.NoticeGuards
	case hWaiting:
		if h.Secret != "" {
			return config.NoticeSecret
		}
		return config.NoticeQuestion
	case hPull:
		return config.NoticePull
	case hNeedsHuman, hFailed, hDemoted, hNoRoom:
		return config.NoticeFailed
	case hDone:
		return config.NoticeReport
	case hScheduled:
		return config.NoticeStart
	case hProposal, hAsk:
		return config.NotifyProposals
	case hRelease:
		return config.NotifyReleases
	}
	return ""
}

// group is the kind of notification of before a happening goes with, which the webhook and the apps still get.
func (h happening) group() string { return config.NoticeKind(h.typ()) }

func (h happening) urgent() bool {
	switch h.Kind {
	case hNeedsHuman, hWaiting, hProposal, hAsk, hScheduled, hLeak, hNoRoom:
		return true
	case hGuard:
		return h.Outcome == store.GuardTask || h.Outcome == store.GuardBilling || h.Outcome == guardAsk
	case hRelease:
		return h.Subject == releaseHigh
	}
	return false
}

// notice is a happening as a device shows it, in its language. Looking says whether the user is looking at kamar
// on some device, when the others keep quiet.
type notice struct {
	Kind    string `json:"kind"`
	Type    string `json:"type,omitempty"`
	Tag     string `json:"tag"`
	URL     string `json:"url"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	Looking bool   `json:"looking,omitempty"`
}

var noticeTitles = map[string]map[string]string{
	"en": {
		hPull: "A pull request waits for your OK · %s", hDone: "Report ready · %s", hNeedsHuman: "Stopped halfway · %s", hFailed: "Did not work out · %s",
		hDone + "by":   "The report of %s is ready to read",
		hPull + "open": "%d open decisions, the first: %s", hPull + "open1": "An open decision: %s",
		hPull + ":" + watch.LeftBrief: "kamar has no brief of it yet", hPull + ":" + watch.LeftChecks: "kamar could not read its checks yet",
		hPull + ":" + watch.LeftCI: "Its CI has not ended yet", hPull + ":" + watch.LeftFix: "Its CI is red",
		hPull + ":" + watch.LeftBase: "It is yet to be checked with what came into its base", hPull + ":" + watch.LeftConflict: "It clashes with its base",
		"why:" + string(store.Failed): "It failed with an error: its page has it", "why:" + string(store.NotDone): "It was left undone: its page says why",
		"why:" + string(store.NeedsHuman): "It needs you to go on: its page says why",
		hWaiting:                          "A piece of work asks you · %s", hWaiting + "rec": "Recommended: %s", "secret": "A secret is missing · %s",
		"do:" + watch.DoKeep: "Leave it as it is", "do:" + watch.DoChange: "Change it to %s", "do:" + watch.DoTalk: "Talk it over",
		"do:" + factory.DoGoOn: "Another round", "do:" + factory.DoPublish: "Open the PR as it is", "do:" + factory.DoLook: "Look at it yourself",
		hNoRoom: "No room on the disk · %s", hNoRoom + "server": "kamar's server", hNoRoom + "and": " and ",
		hNoRoom + "body": "%s of %s left: it starts no work until there are %s free", hNoRoom + "rec": "Free some room there: kamar goes on by itself",
		hLeak: "kamar cut a secret · %s", hLeak + "what": "It was going where it should not: %s", hLeak + "task": "Sent by the work «%s»",
		hLeak + "setup": "Sent by the setup of the repository", hLeak + "rec": "See what sent it and, unless you expected it, change the secret",
		hProposal: "kamar proposes a piece of work", hProposal + "s": "kamar proposes %d pieces of work", hAsk: "kamar asks for your go-ahead",
		hTest: "kamar will notify you here", hTest + "body": "This is how work and proposals will reach you.",
		hSummary + "merged": "%d changes merged on their own", hSummary + "merged1": "1 change merged on its own",
		hSummary + "waits": "%d things wait for you", hSummary + "waits1": "1 thing waits for you",
		hSummary + "more": "and %d more",
		hDemoted:          "Back to manual · %s", hDemoted + "body": "«%s», which it goes after, ended %s: it waits for you to start it",
		hScheduled: "Start it? · %s", hScheduled + "body": "%s made it, and it waits for your OK",
		hGuard + ":ci": "Main is red · %s", hGuard + ":ci:billing": "GitHub did not start the CI · %s",
		hGuard + ":errors": "New error in production · %s", hGuard + ":stale_pulls": "Pull request without activity · %s",
		hGuard + ":task": "kamar made the work to fix it", hGuard + ":looks": "kamar investigates it", hGuard + ":ask": "Its work waits for your OK",
		hGuard + ":capped": "No new work: it made as much as it makes a day", hGuard + ":by": "by %s",
		hGuard + ":errors:regression": "An error came back · %s", hGuard + ":errors:burst": "An error bursts · %s",
		hGuard + ":waiting": "It waits for the cap: kamar investigates it once the cap allows",
		"task":              "work %s",
	},
	"es": {
		hPull: "Un PR espera tu visto bueno · %s", hDone: "Informe listo · %s", hNeedsHuman: "Paró a medias · %s", hFailed: "No ha salido · %s",
		hDone + "by":   "Ya puedes leer el informe de %s",
		hPull + "open": "%d decisiones abiertas, la primera: %s", hPull + "open1": "Una decisión abierta: %s",
		hPull + ":" + watch.LeftBrief: "kamar aún no tiene su resumen", hPull + ":" + watch.LeftChecks: "kamar aún no ha podido leer sus comprobaciones",
		hPull + ":" + watch.LeftCI: "Su CI aún no ha terminado", hPull + ":" + watch.LeftFix: "Su CI está en rojo",
		hPull + ":" + watch.LeftBase: "Falta comprobarlo con lo que entró en su base", hPull + ":" + watch.LeftConflict: "Choca con su base",
		"why:" + string(store.Failed): "Falló con un error: está en su página", "why:" + string(store.NotDone): "Se quedó sin hacer: su página dice por qué",
		"why:" + string(store.NeedsHuman): "Te necesita para seguir: su página dice por qué",
		hWaiting:                          "Un trabajo te pregunta · %s", hWaiting + "rec": "Recomendada: %s", "secret": "Falta una clave · %s",
		"do:" + watch.DoKeep: "Dejarlo así", "do:" + watch.DoChange: "Cambiarlo a %s", "do:" + watch.DoTalk: "Hablarlo",
		"do:" + factory.DoGoOn: "Otra ronda", "do:" + factory.DoPublish: "Abrir el PR como está", "do:" + factory.DoLook: "Mirarlo tú",
		hNoRoom: "Sin sitio en el disco · %s", hNoRoom + "server": "Servidor de kamar", hNoRoom + "and": " y ",
		hNoRoom + "body": "Quedan %s de %s: no empieza trabajos hasta que haya %s libres", hNoRoom + "rec": "Libera sitio ahí: kamar sigue solo",
		hLeak: "kamar ha cortado una clave · %s", hLeak + "what": "Iba a donde no debía: %s", hLeak + "task": "La mandó el trabajo «%s»",
		hLeak + "setup": "La mandó la preparación del repositorio", hLeak + "rec": "Mira qué la mandó y, si no lo esperabas, cámbiala",
		hProposal: "kamar propone un trabajo", hProposal + "s": "kamar propone %d trabajos", hAsk: "kamar te pide el visto bueno",
		hTest: "kamar te avisará aquí", hTest + "body": "Así te llegarán los trabajos y las propuestas.",
		hSummary + "merged": "Entraron solos %d cambios", hSummary + "merged1": "Entró solo 1 cambio",
		hSummary + "waits": "Te esperan %d cosas", hSummary + "waits1": "Te espera 1 cosa",
		hSummary + "more": "y %d más",
		hDemoted:          "Vuelve a manual · %s", hDemoted + "body": "«%s», que iba antes, acabó %s: espera a que lo arranques",
		hScheduled: "¿Lo arranco? · %s", hScheduled + "body": "Lo ha creado %s y espera tu OK",
		hGuard + ":ci": "CI de main en rojo · %s", hGuard + ":ci:billing": "GitHub no arrancó el CI · %s",
		hGuard + ":errors": "Error nuevo en producción · %s", hGuard + ":stale_pulls": "PR sin actividad · %s",
		hGuard + ":task": "kamar ha creado el trabajo que lo arregla", hGuard + ":looks": "kamar lo investiga", hGuard + ":ask": "Su trabajo espera tu OK",
		hGuard + ":capped": "Ningún trabajo: ya creó los de hoy", hGuard + ":by": "de %s",
		hGuard + ":errors:regression": "Ha vuelto un error · %s", hGuard + ":errors:burst": "Se ha disparado un error · %s",
		hGuard + ":waiting": "Espera al tope: kamar lo investiga cuando el tope lo permita",
		"task":              "trabajo %s",
	},
}

// endedAs is how a task ended, as a notice says it in lang.
func endedAs(lang string, state string) string {
	es := map[string]string{"cancelled": "cancelado", "failed": "con fallo", "not_done": "sin hacer", "": "borrado"}
	en := map[string]string{"cancelled": "cancelled", "failed": "failed", "not_done": "not done", "": "removed"}
	words := en
	if lang == "es" {
		words = es
	}
	if w, ok := words[state]; ok {
		return w
	}
	return strings.ReplaceAll(state, "_", " ")
}

// langOf is the language of the notices for a device that reads lang, such as es-ES or español.
func langOf(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if strings.HasPrefix(l, "es") || strings.HasPrefix(l, "spa") {
		return "es"
	}
	return "en"
}

// where is the project a happening is in, or its repository when kamar knows of no project.
func (h happening) where() string {
	if h.Project != "" {
		return h.Project
	}
	return h.Repo
}

// lines are the texts that say something, one under another.
func lines(texts ...string) string {
	return strings.Join(slices.DeleteFunc(texts, func(t string) bool { return t == "" }), "\n")
}

// placed is text after the project it is in, when there is one.
func placed(project, text string) string {
	return strings.Join(slices.DeleteFunc([]string{project, text}, func(t string) bool { return t == "" }), " · ")
}

func (h happening) notice(lang string) notice {
	lang = langOf(lang)
	t := noticeTitles[lang]
	n := notice{Kind: h.group(), Type: h.typ(), Tag: h.Key, URL: h.URL, Body: h.Detail}
	recommended := h.Recommended
	if own := t["do:"+h.Do]; own != "" {
		recommended = strings.ReplaceAll(own, "%s", titleLine(h.Instead, 60))
	}
	if recommended != "" {
		recommended = fmt.Sprintf(t[hWaiting+"rec"], recommended)
	}
	switch h.Kind {
	case hWaiting:
		n.Title, n.Body = fmt.Sprintf(t[h.Kind], h.where()), lines(h.Subject, recommended)
		if h.Secret != "" {
			what := h.Secret
			if said := reason.Words(h.Subject, lang == "es", nil); said != "" {
				what += ": " + said
			} else if h.Subject != h.Secret {
				what += ": " + h.Subject
			}
			n.Title, n.Body = fmt.Sprintf(t["secret"], h.where()), what
		}
	case hDemoted:
		n.Title = fmt.Sprintf(t[h.Kind], h.where())
		n.Body = lines(h.Subject, fmt.Sprintf(t[hDemoted+"body"], h.Detail, endedAs(lang, h.Recommended)))
	case hScheduled:
		n.Title, n.Body = fmt.Sprintf(t[h.Kind], h.where()), lines(h.Subject, fmt.Sprintf(t[hScheduled+"body"], h.Detail))
	case hGuard:
		n.Title, n.Body = h.guardNotice(t)
	case hNoRoom:
		names := make([]string, len(h.Computers))
		for i, name := range h.Computers {
			if names[i] = name; name == store.ServerMachine {
				names[i] = t[hNoRoom+"server"]
			}
		}
		n.Title = fmt.Sprintf(t[hNoRoom], strings.Join(names, t[hNoRoom+"and"]))
		n.Body = lines(fmt.Sprintf(t[hNoRoom+"body"], inGB(h.Disk.Free, lang), inGB(h.Disk.Total, lang), inGB(h.Disk.Enough, lang)), t[hNoRoom+"rec"])
	case hLeak:
		sent := t[hLeak+"setup"]
		if h.Task != "" {
			sent = fmt.Sprintf(t[hLeak+"task"], firstOf(h.Subject, h.Task))
		}
		n.Title, n.Body = fmt.Sprintf(t[hLeak], h.where()), lines(fmt.Sprintf(t[hLeak+"what"], h.Detail), sent, t[hLeak+"rec"])
	case hPull:
		open := ""
		switch {
		case h.Count == 1:
			open = fmt.Sprintf(t[hPull+"open1"], h.Detail)
		case h.Count > 1:
			open = fmt.Sprintf(t[hPull+"open"], h.Count, h.Detail)
		}
		n.Title, n.Body = fmt.Sprintf(t[hPull], h.where()), lines(h.Subject, t[hPull+":"+h.Outcome], open, recommended)
	case hDone:
		n.Title, n.Body = fmt.Sprintf(t[hDone], h.where()), fmt.Sprintf(t[hDone+"by"], h.Detail)
	case hNeedsHuman, hFailed:
		n.Title, n.Body = fmt.Sprintf(t[h.Kind], h.where()), lines(h.Subject, h.why(lang), recommended)
	case hProposal:
		n.Title = t[hProposal]
		if h.Count > 1 {
			n.Title = fmt.Sprintf(t[hProposal+"s"], h.Count)
		}
		n.Title = placed(n.Title, h.Project)
	case hAsk:
		n.Title = placed(t[hAsk], h.Project)
	case hTest:
		n.Title, n.Body = t[hTest], t[hTest+"body"]
	case hSummary:
		n.Title, n.Body = h.summaryNotice(t)
	case hRelease:
		if h.release != nil {
			n.Title, n.Body = h.release.text(lang, h.Subject)
		}
	default:
		n.Title = t[h.Kind]
	}
	return n
}

// inGB is an amount of a disk in GB, as lang writes it.
func inGB(bytes int64, lang string) string {
	n := strings.TrimSuffix(strconv.FormatFloat(float64(bytes)/(1<<30), 'f', 1, 64), ".0")
	if lang == "es" {
		n = strings.Replace(n, ".", ",", 1)
	}
	return n + " GB"
}

// why is the reason a task stopped short, in lang: only what kamar says of it, as the rest may be a program's error.
func (h happening) why(lang string) string {
	said := reason.Words(h.Why, lang == "es", func(at string) string {
		if when, err := time.Parse(time.RFC3339, at); err == nil && h.loc != nil {
			return when.In(h.loc).Format("15:04")
		}
		return at
	})
	if said == "" {
		return noticeTitles[lang]["why:"+h.Outcome]
	}
	// A name stays as it is written, also at the start: kamar's and that of a computer.
	named := func(r reason.Reason) bool { return r.Args["name"] != "" && strings.HasPrefix(said, r.Args["name"]) }
	if strings.HasPrefix(said, "kamar") || slices.ContainsFunc(reason.Of(h.Why), named) {
		return clip(said, 240)
	}
	first, size := utf8.DecodeRuneInString(said)
	return clip(string(unicode.ToUpper(first))+said[size:], 240)
}

// taskNews is how a task finished, if there is anything to tell: not a task the user stopped, nor
// one whose pull request is about to open. A task that asks the user something is told with its question.
func taskNews(t store.Task, now time.Time) (happening, bool) {
	h := happening{Key: stopKey(t), URL: address.Task(t.ID), Repo: repo.Name(t.Source),
		Subject: titleLine(t.Text, 120), Task: t.ID, Pull: t.PRURL}
	switch t.State {
	case store.Waiting:
		h.Kind = hWaiting
		var r factory.Report
		if json.Unmarshal(t.Outlined(), &r) == nil && r.Question != "" {
			h.Subject = titleLine(r.Question, 160)
		}
		if d := r.Decision; d != nil && d.Recommended >= 1 && d.Recommended <= len(d.Options) {
			h.Subject, h.Recommended = titleLine(d.Question, 160), unmarked(d.Options[d.Recommended-1].Label)
		}
	case store.Done, store.NeedsHuman:
		if t.WantsPR && t.PRURL == "" && !reason.Is(t.Error, reason.Publishing) && now.Sub(t.Finished) < 2*time.Minute {
			return h, false
		}
		h.Kind = hDone
		if t.State == store.NeedsHuman {
			h.Kind = hNeedsHuman
		} else if t.PRURL != "" {
			h.Kind = hPull
		}
		if p := pullPath(t.PRURL); p != "" {
			h.URL = p
		}
	case store.Failed, store.NotDone:
		h.Kind = hFailed
	default:
		return h, false
	}
	return h, true
}

// stopKey names one stop of a task, for each to be told once. A task that ends short is told as it stops, and ends again
// later when publishing what it left fails: it is the same stop, of the same run. One kamar held for its pull request had
// no run of its own, and one it took back from a computer that went quiet is not how that run ended: the computer may
// still say it.
func stopKey(t store.Task) string {
	key := "task:" + t.ID + "@"
	short := t.State == store.NeedsHuman || t.State == store.Failed || t.State == store.NotDone || unpublished(t)
	byKamar := t.Stopped != nil && (t.Stopped.Name == store.PartPull || t.Stopped.Name == store.PartWorker)
	if !short || byKamar || t.Started.IsZero() {
		return key + t.Finished.UTC().Format(time.RFC3339)
	}
	return key + t.Started.UTC().Format(time.RFC3339) + ":short"
}

// unpublished says whether kamar could not open or update the pull request of a task that is done.
func unpublished(t store.Task) bool {
	return t.State == store.Done && (reason.Is(t.Error, reason.Publishing) || reason.Is(t.Error, reason.UpdatingPull))
}

// pullPath is where the app shows a pull request on GitHub, empty when url is not one.
func pullPath(u string) string {
	name, number, ok := pullOn(u)
	if !ok {
		return ""
	}
	return address.Pull(name, number)
}

// pullOn is the repository and the number of a pull request on GitHub, by its address there.
func pullOn(u string) (string, int, bool) {
	p, err := url.Parse(u)
	if err != nil || p.Host != config.GitHubNow().Host() {
		return "", 0, false
	}
	parts := strings.Split(strings.Trim(p.Path, "/"), "/")
	if len(parts) != 4 || parts[2] != "pull" {
		return "", 0, false
	}
	n, err := strconv.Atoi(parts[3])
	return parts[0] + "/" + parts[1], n, err == nil
}

func proposalNews(p store.Proposal) happening {
	h := happening{Kind: hProposal, Key: "proposal:" + p.ID, URL: address.Proposal(p.ID), Detail: plain(p.Why, 160)}
	for _, it := range p.Items {
		if it.Kind != store.ItemTask {
			h.Kind = hAsk
		}
	}
	h.Count = len(p.Items)
	if h.Detail == "" && len(p.Items) > 0 {
		h.Detail = titleLine(p.Items[0].Task, 160)
	}
	return h
}

// tell lets the user know: on every app that is open, and, unless they are looking at kamar somewhere, on the
// devices that take notifications.
func (s *Server) tell(ctx context.Context, h happening) {
	var want config.Notify
	if s.Config != nil {
		want = s.Config.Get().Notify
	}
	if !want.Wants(h.typ()) {
		return
	}
	s.tellChannels(ctx, h, want)
	looking := s.someoneLooking()
	s.Hub.Publish(Event{Type: "notify", Data: told{h, looking}})
	if looking || s.PushKeys == nil {
		return
	}
	subs, err := s.Store.Subscriptions("")
	if err != nil {
		log.Printf("notifications: %v", err)
		return
	}
	s.send(ctx, subs, h, want.Contact)
}

// told is a happening on its way to the apps, which each show it in their own language.
type told struct {
	h       happening
	looking bool
}

// send sends a notification to each subscription, and keeps how it went: it forgets the ones the push service no
// longer has. It returns what went wrong with each that failed.
func (s *Server) send(ctx context.Context, subs []store.Subscription, h happening, contact string) []string {
	sender := &push.Sender{Keys: s.PushKeys, Contact: contact, Client: s.PushClient}
	var mu sync.Mutex
	var failed []string
	var wg sync.WaitGroup
	for _, sub := range subs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			payload, _ := jsonBytes(h.notice(sub.Lang))
			m := push.Message{Payload: payload, TTL: 24 * time.Hour, Urgency: "normal"}
			if h.urgent() {
				m.Urgency = "high"
			}
			sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
			defer cancel()
			err := sender.Send(sctx, push.Subscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth}, m)
			switch {
			case errors.Is(err, push.ErrGone):
				_ = s.Store.Unsubscribe(sub.Endpoint, "")
			case err != nil:
				log.Printf("notifications: %v", err)
				_ = s.Store.Sent(sub.Endpoint, err.Error())
			default:
				_ = s.Store.Sent(sub.Endpoint, "")
			}
			if err != nil {
				mu.Lock()
				failed = append(failed, err.Error())
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return failed
}

// lookingFor is how long a device counts as showing kamar after it last said so; open apps say so every 20 seconds.
const lookingFor = 45 * time.Second

func (s *Server) someoneLooking() bool {
	s.news.mu.Lock()
	defer s.news.mu.Unlock()
	for id, at := range s.news.looking {
		if time.Since(at) < lookingFor {
			return true
		}
		delete(s.news.looking, id)
	}
	return false
}

// presence keeps whether the device shows kamar to the user right now.
func (s *Server) presence(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Visible bool `json:"visible"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	d := r.Context().Value(deviceKey{}).(store.Device)
	s.news.mu.Lock()
	if s.news.looking == nil {
		s.news.looking = map[string]time.Time{}
	}
	if in.Visible {
		s.news.looking[d.ID] = time.Now()
	} else {
		delete(s.news.looking, d.ID)
	}
	s.news.mu.Unlock()
	reply(w, http.StatusOK, map[string]any{"visible": in.Visible})
}

type subscriptionView struct {
	Endpoint string     `json:"endpoint"`
	Service  string     `json:"service"`
	Created  time.Time  `json:"created"`
	Sent     *time.Time `json:"sent,omitempty"`
	Error    string     `json:"error,omitempty"`
}

// pushState says what the device needs to take notifications: the server's key, and the subscriptions it has.
func (s *Server) pushState(w http.ResponseWriter, r *http.Request) {
	out, err := s.pushOf(r.Context().Value(deviceKey{}).(store.Device))
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, out)
}

// pushView is the key a device subscribes with, none when this kamar cannot push, and the subscriptions it has.
type pushView struct {
	Ready         bool               `json:"ready"`
	Key           string             `json:"key,omitempty"`
	Subscriptions []subscriptionView `json:"subscriptions"`
}

func (s *Server) pushOf(d store.Device) (pushView, error) {
	out := pushView{Ready: s.PushKeys != nil, Subscriptions: []subscriptionView{}}
	if s.PushKeys == nil {
		return out, nil
	}
	out.Key = s.PushKeys.Public()
	subs, err := s.Store.Subscriptions(d.ID)
	if err != nil {
		return out, err
	}
	for _, sub := range subs {
		v := subscriptionView{Endpoint: sub.Endpoint, Created: sub.Created, Error: sub.Error}
		if u, err := url.Parse(sub.Endpoint); err == nil {
			v.Service = u.Host
		}
		if !sub.Sent.IsZero() {
			at := sub.Sent
			v.Sent = &at
		}
		out.Subscriptions = append(out.Subscriptions, v)
	}
	return out, nil
}

func (s *Server) subscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
		Lang string `json:"lang"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if s.PushKeys == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("this kamar cannot send notifications: it has no keys to sign them"))
		return
	}
	u, err := url.Parse(in.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || len(in.Endpoint) > 2048 || in.Keys.P256dh == "" || in.Keys.Auth == "" {
		fail(w, http.StatusBadRequest, errors.New("give the subscription as the browser gives it: an https endpoint and its keys"))
		return
	}
	d := r.Context().Value(deviceKey{}).(store.Device)
	sub := store.Subscription{Endpoint: in.Endpoint, Device: d.ID, P256dh: in.Keys.P256dh, Auth: in.Keys.Auth, Lang: clip(in.Lang, 20)}
	if err := s.Store.Subscribe(sub); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusCreated, map[string]any{"subscribed": true})
}

func (s *Server) unsubscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	d := r.Context().Value(deviceKey{}).(store.Device)
	if err := s.Store.Unsubscribe(in.Endpoint, d.ID); err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"subscribed": false})
}

// testPush sends a notification to the device that asks, and says how it went.
func (s *Server) testPush(w http.ResponseWriter, r *http.Request) {
	if s.PushKeys == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("this kamar cannot send notifications: it has no keys to sign them"))
		return
	}
	d := r.Context().Value(deviceKey{}).(store.Device)
	subs, err := s.Store.Subscriptions(d.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if len(subs) == 0 {
		fail(w, http.StatusConflict, errors.New("this device takes no notifications yet: turn them on first"))
		return
	}
	var contact string
	if s.Config != nil {
		contact = s.Config.Get().Notify.Contact
	}
	failed := s.send(r.Context(), subs, happening{Kind: hTest, Key: "test", URL: address.Notices()}, contact)
	if len(failed) == len(subs) {
		fail(w, http.StatusBadGateway, errors.New(failed[0]))
		return
	}
	reply(w, http.StatusOK, map[string]any{"sent": len(subs) - len(failed), "failed": failed})
}

var (
	mdLink  = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	mdLeads = regexp.MustCompile(`(?m)^\s{0,3}(#{1,6}\s+|[-*+]\s+|>\s?|\d+\.\s+)`)
	mdTitle = regexp.MustCompile(`^\s*(?:(?:#{1,6}|>|\*)\s+)+`)
	mdCode  = regexp.MustCompile("```+([^`]+)```+|``([^`]+)``|`([^`]+)`")
	spaces  = regexp.MustCompile(`\s+`)
)

// mdWords are words between marks that make them bold, italic or struck: not the marks inside a word or a name, as in
// task_replies.
var mdWords = func() []*regexp.Regexp {
	var all []*regexp.Regexp
	for _, mark := range []string{"***", "**", "*", "___", "__", "_", "~~"} {
		m := regexp.QuoteMeta(mark)
		all = append(all, regexp.MustCompile(`(^|[^\p{L}\p{N}*_~])`+m+`([^\s*_~]|[^\s*_~].*?[^\s*_~])`+m+`($|[^\p{L}\p{N}*_~])`))
	}
	return all
}()

// unmarked is text written in Markdown without its links' addresses and the marks around its words. What is between
// backticks stays as it is written.
func unmarked(text string) string {
	text = mdLink.ReplaceAllString(text, "$1")
	var code []string
	// Each piece of code is a character of its own meanwhile, which no mark is part of.
	const held = '\uE000'
	text = mdCode.ReplaceAllStringFunc(text, func(span string) string {
		if len(code) >= 1000 {
			return span
		}
		code = append(code, strings.TrimSpace(strings.Trim(span, "`")))
		return string(held + rune(len(code)-1))
	})
	for _, re := range mdWords {
		for was := ""; was != text; {
			was, text = text, re.ReplaceAllString(text, "$1$2$3")
		}
	}
	for i, c := range code {
		text = strings.Replace(text, string(held+rune(i)), c, 1)
	}
	return text
}

// plain is text written in Markdown as a notification shows it: without its marks, on one line, at most n
// characters long.
func plain(text string, n int) string {
	return clip(strings.TrimSpace(spaces.ReplaceAllString(unmarked(mdLeads.ReplaceAllString(text, "")), " ")), n)
}

// titleLine is the first line of a task, a question or a title as a notification shows it: without its marks, which go
// before it is cut to n characters.
func titleLine(text string, n int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return clip(strings.TrimSpace(unmarked(mdTitle.ReplaceAllString(line, ""))), n)
}

func firstLine(text string, n int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return clip(strings.TrimSpace(line), n)
}

// guardNews is what to tell of a time a guard went off: where it shows, the task it made, its pull request or the guard.
// An error that joined an incident already told says nothing, waiting for the cap or not, nor a CI that passed run again.
func (s *Server) guardNews(r store.GuardRun) (happening, bool) {
	g, err := s.Store.GetGuard(r.Guard)
	if err != nil {
		return happening{}, false
	}
	if r.Outcome == store.GuardAdded || r.Outcome == store.GuardFlaky || r.Incident != "" && r.Key != r.Incident {
		return happening{}, false
	}
	h := happening{Kind: hGuard, Key: fmt.Sprintf("guard:%d", r.Seq), URL: address.Guard(g.ID), Repo: r.Repo, Project: s.projectOf(r.Repo), Subject: unmarked(r.Subject), Detail: r.Detail,
		Guard: g.Kind, Outcome: r.Outcome, Cause: r.Cause, Recommended: r.Who}
	switch {
	case r.Task != "":
		h.URL, h.Task = address.Task(r.Task), r.Task
		if g.Start == store.Ask {
			h.Outcome = guardAsk
		}
	case g.Kind == store.GuardStale:
		if p := pullPath(r.URL); p != "" {
			h.URL = p
		}
	}
	return h, true
}

// guardNotice is the title and body of a guard that went off, in the words of t.
func (h happening) guardNotice(t map[string]string) (string, string) {
	title := t[hGuard+":"+h.Guard+":"+h.Outcome]
	if title == "" && h.Cause != "" {
		title = t[hGuard+":"+h.Guard+":"+h.Cause]
	}
	if title == "" {
		title = t[hGuard+":"+h.Guard]
	}
	title = fmt.Sprintf(title, h.where())
	var body []string
	switch h.Guard {
	case store.GuardStale:
		body = append(body, h.Subject)
		if h.Recommended != "" {
			body = append(body, fmt.Sprintf(t[hGuard+":by"], h.Recommended))
		}
		if h.Detail != "" {
			body = append(body, h.Detail)
		}
		return title, strings.Join(body, " · ")
	case store.GuardErrors:
		// Who is the tracker that has it.
		body = append(body, h.Subject)
		if h.Recommended != "" {
			body = append(body, h.Recommended)
		}
		if h.Outcome == store.GuardTask {
			// Its task investigates the error and fixes nothing.
			return title, strings.Join(append(body, t[hGuard+":looks"]), " · ")
		}
	default:
		if h.Outcome == store.GuardBilling {
			return title, h.Detail
		}
		what := h.Detail
		if what == "" {
			what = h.Subject
		}
		body = append(body, what)
	}
	if what := t[hGuard+":"+h.Outcome]; what != "" {
		body = append(body, what)
	}
	return title, strings.Join(body, " · ")
}
