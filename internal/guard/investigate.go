package guard

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/plugin"
)

// methodSkill is the skill of kamar's plugin with the method to investigate an error: the agents of tasks cannot load
// skills, so the task that investigates an error carries it whole.
const methodSkill = "skills/investigate-error/SKILL.md"

// Method is how to investigate an error, as the skill investigate-error of kamar's plugin says, without its
// frontmatter: the one place it is written.
func Method() string {
	data, err := plugin.Files.ReadFile(methodSkill)
	if err != nil {
		panic("kamar's plugin lacks " + methodSkill + ": " + err.Error())
	}
	text := string(data)
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		if _, body, ok := strings.Cut(rest, "\n---\n"); ok {
			text = body
		}
	}
	return strings.TrimSpace(text)
}

// fill is the issue whole, with what only the list said.
func fill(whole, listed Issue) Issue {
	if whole.Title == "" {
		whole.Title = listed.Title
	}
	if whole.URL == "" {
		whole.URL = listed.URL
	}
	if whole.FirstSeen.IsZero() {
		whole.FirstSeen = listed.FirstSeen
	}
	if whole.Count == 0 {
		whole.Count = listed.Count
	}
	if len(whole.Environments) == 0 {
		whole.Environments = listed.Environments
	}
	return whole
}

// reportTask is the task that investigates the issue is of tracker t in the repository source.
func (r *Runner) reportTask(source, machine string, t config.ErrorTracker, is Issue) (*store.Task, error) {
	cfg := r.config()
	for _, rp := range cfg.Repos {
		if rp.Source == source {
			e := tracked(t, is)
			return &store.Task{Source: rp.Source, Base: rp.Base, Text: r.errorText(t, is), ReportOnly: true,
				Machine: queue.MachineOf(r.Store, cfg, machine, rp.Source), Placed: true, Investigates: &e}, nil
		}
	}
	return nil, fix(FixGuard, fmt.Errorf("%s is no longer one of kamar's repositories", repo.Name(source)))
}

// tracked is the issue is of tracker t, as a task that investigates it keeps it.
func tracked(t config.ErrorTracker, is Issue) store.TrackedError {
	return store.TrackedError{Tracker: t.Name, Kind: cmp.Or(is.Kind, t.Kind, config.TrackerSentry), ID: is.ID, URL: is.URL,
		Title: clip(is.Title, 200), Linear: is.Linear, LinearURL: is.LinearURL}
}

// Investigate is the task that investigates the issue id of the error tracker of kamar.yaml called tracker, as kamar
// reads it now, in the repository whose source or "owner/name" is in; with in empty, the one the errors guards of that
// tracker make their tasks in, when they all name the same. The caller adds it.
func (r *Runner) Investigate(ctx context.Context, tracker, id, in string) (store.Task, error) {
	cfg := r.config()
	t, ok := cfg.Tracker(tracker)
	if !ok {
		var names []string
		for _, e := range cfg.Errors {
			names = append(names, e.Name)
		}
		return store.Task{}, fmt.Errorf("kamar.yaml has no error tracker called %q: it has %s", tracker, orNone(names))
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return store.Task{}, errors.New("say which issue of the tracker, by its id")
	}
	source, err := r.repoFor(ctx, t, in)
	if err != nil {
		return store.Task{}, err
	}
	token := ""
	if r.Secrets != nil {
		token = r.Secrets(source)[t.Token]
	}
	if token == "" {
		return store.Task{}, fmt.Errorf("the repository has no secret %s with %s's token", t.Token, t.Name)
	}
	is, err := (sentry{t: t, token: token, http: r.HTTP}).Issue(ctx, id)
	if err != nil {
		return store.Task{}, err
	}
	task, err := r.reportTask(source, "", t, is)
	if err != nil {
		return store.Task{}, err
	}
	return *task, nil
}

// repoFor is the source of the repository in names, by its source or its "owner/name", or, with in empty, the one the
// errors guards of tracker t make their tasks in.
func (r *Runner) repoFor(ctx context.Context, t config.ErrorTracker, in string) (string, error) {
	cfg := r.config()
	if in = strings.TrimSpace(in); in != "" {
		for _, rp := range cfg.Repos {
			if rp.Source == in || strings.EqualFold(r.name(ctx, rp.Source), in) || strings.EqualFold(repoName(rp.Source), in) {
				return rp.Source, nil
			}
		}
		return "", fmt.Errorf("%s is not one of kamar's repositories", in)
	}
	var found []string
	if r.Store != nil {
		guards, err := r.Store.Guards()
		if err != nil {
			return "", err
		}
		for _, g := range guards {
			if g.Kind == store.GuardErrors && g.Source == t.Name && len(g.Repos) > 0 && !slices.Contains(found, g.Repos[0]) {
				found = append(found, g.Repos[0])
			}
		}
	}
	if len(found) != 1 {
		return "", fmt.Errorf("say in which repository to investigate it: no errors guard of %s says just one", t.Name)
	}
	return found[0], nil
}

func orNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// testWords are the words that mark a release or an environment as a test.
var testWords = regexp.MustCompile(`(?i)(^|[^a-z])(test|tests|testing|e2e|dummy|fake)([^a-z]|$)`)

// testTitle is what marks an error's title as a test beyond doubt: a [test] tag, or a test error, event or exception, a
// smoke, e2e or canary test, "this is a test", testing the tracker or its alerts, a dummy or fake error, as words of
// their own. A word test inside a name or a path, such as test_renew or /v1/ab-tests/, is not one: real errors carry
// them.
var testTitle = regexp.MustCompile(`(?i)(^|[\s\[(:"'])(\[test\]|test (error|exception|event|message|alert|crash)s?|` +
	`(smoke|e2e|canary) tests?|this is a test|testing (the )?(tracker|sentry|errors?|alerts?)|(dummy|fake) (error|exception|event)s?)` +
	`($|[\s\]).,:;!?"'])`)

// testEnvironments are environments that are not production.
var testEnvironments = []string{"test", "testing", "ci", "e2e", "local", "dev", "development", "staging"}

// hint is what the tracker's data already point to, before the agent looks: a class of the method, and why.
type hint struct {
	Class string
	Why   string
}

// hintsOf are the classes the tracker's data about is already point to: a test, an error already fixed, a regression or
// one that is known in Linear.
func hintsOf(is Issue, es bool) []hint {
	var out []hint
	say := func(class, en, sp string, args ...any) {
		if es {
			out = append(out, hint{class, fmt.Sprintf(sp, args...)})
		} else {
			out = append(out, hint{class, fmt.Sprintf(en, args...)})
		}
	}
	for _, env := range is.Environments {
		if slices.Contains(testEnvironments, strings.ToLower(env)) {
			say("test", "it happened in the environment %q, which is not production", "pasó en el entorno %q, que no es producción", env)
			break
		}
	}
	for _, w := range []struct {
		what, es, text string
		marks          *regexp.Regexp
	}{{"title", "título", is.Title, testTitle}, {"first release", "primera release", is.FirstRelease, testWords},
		{"last release", "última release", is.LastRelease, testWords}} {
		if !w.marks.MatchString(w.text) {
			continue
		}
		if es {
			out = append(out, hint{"test", fmt.Sprintf("su %s, %q, parece de prueba", w.es, w.text)})
		} else {
			out = append(out, hint{"test", fmt.Sprintf("its %s, %q, reads as a test", w.what, w.text)})
		}
	}
	switch {
	case is.FixedIn != "":
		say("already-fixed", "the tracker says release %s fixes it: check whether it is deployed and whether the error stopped",
			"el tracker dice que la release %s lo arregla: comprueba si está desplegada y si el error paró", is.FixedIn)
	case is.Status == "resolved" || is.Status == "resolved_next":
		// A state alone is no class: past issues are mostly resolved, fixed or not.
		say("resolved", "the tracker has it as %s, which does not make it already fixed: check whether events came after it "+
			"was resolved and whether a fix is in the release that resolved it",
			"el tracker lo tiene como %s, y eso no lo hace ya arreglado: comprueba si hubo eventos después de resolverlo y si "+
				"la release que lo resolvió trae un arreglo", is.Status)
	}
	if is.Regressed {
		when := ""
		if !is.RegressedAt.IsZero() {
			when = " " + is.RegressedAt.UTC().Format(time.RFC3339)
		}
		say("regression", "it came back after it was resolved%s: find what changed since", "volvió después de resolverse%s: busca qué cambió desde entonces", when)
	}
	if is.Linear != "" {
		say("known", "it has its Linear issue, %s: read it first", "ya tiene su issue de Linear, %s: léela primero", is.Linear)
	}
	return out
}

// errorText is the task that investigates an error of tracker t, with the method of the skill investigate-error, and
// ends with the decision on what kamar does with it.
func (r *Runner) errorText(t config.ErrorTracker, is Issue) string {
	return r.incidentText(t, []incidentIssue{{Issue: is, Cause: store.CauseNew}})
}

// incidentText is the task that investigates the errors of an incident of tracker t, as errorText does one: it is about
// the first, says why it came, when it came back or bursts, and lists the rest, which came with it.
func (r *Runner) incidentText(t config.ErrorTracker, items []incidentIssue) string {
	head := items[0]
	is := head.Issue
	es := r.spanish()
	var b strings.Builder
	line := func(en, sp string, args ...any) {
		if es {
			fmt.Fprintf(&b, sp, args...)
		} else {
			fmt.Fprintf(&b, en, args...)
		}
	}
	switch {
	case len(items) > 1:
		line("Investigate the errors «%s» and %d more from %s, which came together, without fixing them\n\n",
			"Investiga los errores «%s» y %d más de %s, que llegaron juntos, sin arreglarlos\n\n", clip(is.Title, 120), len(items)-1, t.Name)
	case head.Cause == store.CauseRegression:
		line("Investigate the error «%s» from %s, which came back, without fixing it\n\n", "Investiga el error «%s» de %s, que ha vuelto, sin arreglarlo\n\n", clip(is.Title, 120), t.Name)
	case head.Cause == store.CauseBurst:
		line("Investigate the error «%s» from %s, which bursts, without fixing it\n\n", "Investiga el error «%s» de %s, que se ha disparado, sin arreglarlo\n\n", clip(is.Title, 120), t.Name)
	default:
		line("Investigate the error «%s» from %s, without fixing it\n\n", "Investiga el error «%s» de %s, sin arreglarlo\n\n", clip(is.Title, 120), t.Name)
	}
	line("%s saw this error:\n", "%s ha visto este error:\n", t.Name)
	line("- Error: %s\n", "- Error: %s\n", is.Title)
	if is.Culprit != "" {
		line("- Where: %s\n", "- Dónde: %s\n", is.Culprit)
	}
	if is.Project != "" {
		line("- Project: %s\n", "- Proyecto: %s\n", is.Project)
	}
	level := is.Level
	if level == "" {
		level = "?"
	}
	line("- Level %s; %s", "- Nivel %s; %s", level, count(is.Count, "event", "events", "evento", "eventos", es))
	if is.Users > 0 {
		b.WriteString(", " + count(is.Users, "user", "users", "usuario", "usuarios", es))
	}
	b.WriteString("\n")
	line("- First seen: %s", "- Primera vez: %s", stamp(is.FirstSeen))
	if !is.LastSeen.IsZero() {
		line("; last seen: %s", "; última vez: %s", stamp(is.LastSeen))
	}
	b.WriteString("\n")
	if len(is.Environments) > 0 {
		line("- Environment: %s\n", "- Entorno: %s\n", strings.Join(is.Environments, ", "))
	}
	if is.FirstRelease != "" || is.LastRelease != "" {
		line("- Releases: first %s, last %s\n", "- Releases: primera %s, última %s\n", cmp.Or(is.FirstRelease, "?"), cmp.Or(is.LastRelease, "?"))
	}
	if is.Status != "" || is.Regressed || is.FixedIn != "" {
		line("- In the tracker: %s", "- En el tracker: %s", cmp.Or(is.Status, "?"))
		if is.Regressed {
			line("; a regression", "; una regresión")
			if !is.RegressedAt.IsZero() {
				line(", last on %s", ", la última el %s", stamp(is.RegressedAt))
			}
		}
		if is.FixedIn != "" {
			line("; fixed in release %s", "; arreglado en la release %s", is.FixedIn)
		}
		b.WriteString("\n")
	}
	if is.Linear != "" {
		line("- Linked Linear issue: %s", "- Issue de Linear enlazada: %s", is.Linear)
		if is.LinearURL != "" {
			fmt.Fprintf(&b, " (%s)", is.LinearURL)
		}
		b.WriteString("\n")
	}
	if is.URL != "" {
		line("- Link: %s\n", "- Enlace: %s\n", is.URL)
	}
	switch head.Cause {
	case store.CauseRegression:
		line("\nIt is a regression: it was resolved", "\nEs una regresión: estaba resuelto")
		if is.FixedIn != "" {
			line(" in release %s", " en la release %s", is.FixedIn)
		}
		line(", and it came back", ", y ha vuelto")
		if !is.RegressedAt.IsZero() {
			line(" on %s", " el %s", stamp(is.RegressedAt))
		}
		if is.LastRelease != "" {
			line(", in release %s", ", en la release %s", is.LastRelease)
		}
		b.WriteString(".\n")
		if len(is.History) > 0 {
			line("What its history in %s says changed then:\n", "Lo que dice su historial en %s que cambió entonces:\n", t.Name)
			for _, h := range is.History {
				b.WriteString("- " + h + "\n")
			}
		} else {
			line("kamar could not read its history in %s: ask it, as below.\n", "kamar no ha podido leer su historial en %s: pídeselo como se dice abajo.\n", t.Name)
		}
	case store.CauseBurst:
		line("\nIt is open and it bursts: %s in the last hour, more than the %d of the whole day before.\n",
			"\nEstá abierto y se ha disparado: %s en la última hora, más que los %d de todo el día anterior.\n",
			count(head.LastHour, "event", "events", "evento", "eventos", es), head.DayBefore)
	}
	if len(items) > 1 {
		line("\n%s first saw these errors of the same repository close to it, each within %d minutes of another: kamar takes them "+
			"for one incident, to investigate together. Say in your report which of them share its cause:\n",
			"\n%s vio por primera vez estos errores del mismo repositorio cerca de él, cada uno a menos de %d minutos de otro: kamar "+
				"los toma por un solo incidente, para investigarlos juntos. Di en tu informe cuáles comparten su causa:\n",
			t.Name, int(IncidentWindow/time.Minute))
		for _, o := range items[1:] {
			b.WriteString(r.issueLine(o.Issue, es))
		}
	}
	if hints := hintsOf(is, es); len(hints) > 0 {
		line("\nWhat its data already point to, to check before anything else:\n", "\nA qué apuntan ya sus datos, para comprobarlo antes que nada:\n")
		for _, h := range hints {
			fmt.Fprintf(&b, "- `%s`: %s\n", h.Class, h.Why)
		}
	}
	api := strings.TrimSuffix(t.URL, "/") + "/api/0/issues/" + url.PathEscape(is.ID) + "/"
	line("\nTo ask %s for more, such as its events, tags and history: its API, with the token in the environment variable %s "+
		"(`Authorization: Bearer $%s`), never printed. The issue is %s; its events %sevents/, its tags %stags/, and its history "+
		"%shistory/ when the tracker has it. Only read it: what the user decides about the error, kamar does.\n",
		"\nPara pedirle más a %s, como sus eventos, etiquetas e historial: su API, con el token en la variable de entorno %s "+
			"(`Authorization: Bearer $%s`), sin imprimirlo nunca. El issue es %s; sus eventos %sevents/, sus etiquetas %stags/ y su "+
			"historial %shistory/ si el tracker lo tiene. Solo léelo: lo que el usuario decida sobre el error lo hace kamar.\n",
		t.Name, t.Token, t.Token, api, api, api, api)
	line("\nThis task ends with your report and fixes nothing. Follow this method, which starts with the repository's notes:\n\n",
		"\nEsta tarea acaba con tu informe y no arregla nada. Sigue este método, que empieza por las notas del repositorio:\n\n")
	b.WriteString("<method>\n" + Method() + "\n</method>\n\n")
	if is.Linear != "" {
		line("The error already has its Linear issue, %s: propose no new issue of Linear for it.\n\n",
			"El error ya tiene su issue de Linear, %s: no propongas otra issue de Linear para él.\n\n", is.Linear)
	} else {
		line("When the fix needs work, propose its issue of Linear as a draft, after ISSUES FOR LINEAR.\n\n",
			"Si el arreglo necesita trabajo, propone su issue de Linear como borrador, tras ISSUES FOR LINEAR.\n\n")
	}
	line("End your reply, after everything else, with the decision on what kamar does with the error, which kamar does once the "+
		"user picks it, never you: a line that says only QUESTION FOR THE USER, followed by a JSON object of this form: "+
		`{"question": "...", "context": "...", "options": [{"label": "...", "do": "%s"}, {"label": "...", "do": "%s"}], "recommended": 1}. `+
		"From 2 to 4 options, each with a short label and in \"do\" one of: %s (kamar makes the task that fixes it, with your report), "+
		"%s (kamar leaves your report as a comment on the error, and on its Linear issue), %s, %s or %s (kamar sets that state in the "+
		"tracker), %s. Recommend the one your verdict calls for: never %s for a test or an error already fixed; for an unknown cause, %s only "+
		"when its fix is to log what was missing, so that the next event tells the cause.\n",
		"Acaba tu respuesta, después de todo lo demás, con la decisión de qué hace kamar con el error, que hace kamar cuando el "+
			"usuario la elige, nunca tú: una línea que diga solo QUESTION FOR THE USER, seguida de un objeto JSON de esta forma: "+
			`{"question": "...", "context": "...", "options": [{"label": "...", "do": "%s"}, {"label": "...", "do": "%s"}], "recommended": 1}. `+
			"De 2 a 4 opciones, cada una con una etiqueta corta y en \"do\" una de: %s (kamar crea la tarea que lo arregla, con tu informe), "+
			"%s (kamar deja tu informe como comentario en el error y en su issue de Linear), %s, %s o %s (kamar pone ese estado en el "+
			"tracker), %s. Recomienda la que pida tu veredicto: nunca %s para una prueba o un error ya arreglado; para una causa desconocida, %s "+
			"solo si su arreglo es registrar lo que faltaba, para que el próximo evento diga la causa.\n",
		factory.DoFix, factory.DoNothing, factory.DoFix, factory.DoComment, factory.DoResolve, factory.DoResolveNext, factory.DoSilence,
		factory.DoNothing, factory.DoFix, factory.DoFix)
	return b.String()
}

// issueLine is an error of an incident, in a line of a list.
func (r *Runner) issueLine(is Issue, es bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "- «%s»", clip(is.Title, 200))
	if is.Culprit != "" {
		fmt.Fprintf(&b, " (%s)", clip(is.Culprit, 200))
	}
	fmt.Fprintf(&b, ", %s", count(is.Count, "event", "events", "evento", "eventos", es))
	if es {
		fmt.Fprintf(&b, ", primera vez %s", stamp(is.FirstSeen))
	} else {
		fmt.Fprintf(&b, ", first seen %s", stamp(is.FirstSeen))
	}
	if is.URL != "" {
		b.WriteString(": " + is.URL)
	}
	return b.String() + "\n"
}

// joinedText is what goes at the end of a task the user edited when another error of its incident joins it.
func (r *Runner) joinedText(is Issue) string {
	if r.spanish() {
		return "\n\nOtro error del mismo incidente, para investigarlo con los demás:\n" + r.issueLine(is, true)
	}
	return "\n\nAnother error of the same incident, to investigate with the rest:\n" + r.issueLine(is, false)
}

// toldText is what kamar tells the agent of a running task when another error of its incident comes.
func (r *Runner) toldText(is Issue) string {
	if r.spanish() {
		return "kamar: el tracker ha visto otro error del mismo incidente. Investígalo con los demás y di en tu informe si comparte su causa:\n" + r.issueLine(is, true)
	}
	return "kamar: the tracker saw another error of the same incident. Investigate it with the rest, and say in your report whether it shares their cause:\n" + r.issueLine(is, false)
}

// count is n with the word for one or for many, in English or in Spanish.
func count(n int, one, many, uno, muchos string, es bool) string {
	switch {
	case es && n == 1:
		return "1 " + uno
	case es:
		return fmt.Sprintf("%d %s", n, muchos)
	case n == 1:
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	return t.UTC().Format(time.RFC3339)
}

// maxComment is the longest comment kamar leaves on an error, in characters.
const maxComment = 20000

// CloseError does on the error task investigates what the user picked of the decision its report ends with: do is
// factory.DoComment, which leaves report as a comment on the error in its tracker and on its issue of Linear, or
// factory.DoResolve, DoResolveNext or DoSilence, which set its state in the tracker. It says what it did.
//
// A task that investigates an incident of several errors does it on each, the first first; when one fails, it says what
// it did before it, with the error.
func (r *Runner) CloseError(ctx context.Context, task store.Task, report, do string) (string, error) {
	if task.Investigates == nil {
		return "", fmt.Errorf("task %s investigates no error of a tracker", task.ID)
	}
	var dids []string
	linear := map[string]bool{}
	for _, e := range task.Investigates.Each() {
		did, err := r.closeOne(ctx, task, e, report, do, linear)
		if did != "" {
			dids = append(dids, did)
		}
		if err != nil {
			return strings.Join(dids, "; "), err
		}
	}
	return strings.Join(dids, "; "), nil
}

// closeOne does on the error e of task what CloseError does; linear are the issues of Linear it already commented on,
// which it does not comment on again.
func (r *Runner) closeOne(ctx context.Context, task store.Task, e store.TrackedError, report, do string, linear map[string]bool) (string, error) {
	t, ok := r.config().Tracker(e.Tracker)
	if !ok {
		return "", fmt.Errorf("kamar.yaml no longer has the error tracker %q", e.Tracker)
	}
	token := ""
	if r.Secrets != nil {
		token = r.Secrets(task.Source)[t.Token]
	}
	if token == "" {
		return "", fmt.Errorf("the repository has no secret %s with %s's token", t.Token, t.Name)
	}
	s := sentry{t: t, token: token, http: r.HTTP}
	other := cmp.Or(e.Kind, t.Kind) == config.TrackerOther
	path := "/api/0/issues/" + url.PathEscape(e.ID) + "/"
	switch do {
	case factory.DoComment:
		body := []rune(strings.TrimSpace(report))
		if len(body) > maxComment {
			body = append(body[:maxComment-1], '…')
		}
		comment := map[string]any{"text": string(body)}
		if other {
			comment = map[string]any{"body": string(body)}
		}
		if _, err := s.send(ctx, http.MethodPost, path+"comments/", comment, "commenting on its issue "+e.ID); err != nil {
			return "", err
		}
		es := r.spanish()
		did := fmt.Sprintf("commented the report on issue %s of %s", e.ID, t.Name)
		notOn := "not on %s: %w"
		if es {
			did, notOn = fmt.Sprintf("comentó el informe en el issue %s de %s", e.ID, t.Name), "no en %s: %w"
		}
		if e.Linear == "" || linear[e.Linear] {
			return did, nil
		}
		linear[e.Linear] = true
		if r.Linear == nil {
			return did, fmt.Errorf(notOn, e.Linear, errors.New(map[bool]string{false: "kamar has no Linear key", true: "kamar no tiene clave de Linear"}[es]))
		}
		if err := r.Linear(ctx, e.Linear, string(body)); err != nil {
			return did, fmt.Errorf(notOn, e.Linear, err)
		}
		return did + map[bool]string{false: " and on ", true: " y en "}[es] + e.Linear, nil
	case factory.DoResolve, factory.DoResolveNext, factory.DoSilence:
		var err error
		if other {
			state := map[string]string{factory.DoResolve: "resolved", factory.DoResolveNext: "resolved_next", factory.DoSilence: "silenced"}[do]
			_, err = s.send(ctx, http.MethodPost, strings.TrimSuffix(path, "/")+"/status", map[string]any{"status": state}, "changing the state of its issue "+e.ID)
		} else {
			body := map[string]any{factory.DoResolve: map[string]any{"status": "resolved"},
				factory.DoResolveNext: map[string]any{"status": "resolved", "statusDetails": map[string]any{"inNextRelease": true}},
				factory.DoSilence:     map[string]any{"status": "ignored"}}[do]
			_, err = s.send(ctx, http.MethodPut, path, body, "changing the state of its issue "+e.ID)
		}
		if err != nil {
			return "", err
		}
		if r.spanish() {
			what := map[string]string{factory.DoResolve: "como resuelto", factory.DoResolveNext: "como resuelto en la próxima release", factory.DoSilence: "como silenciado"}[do]
			return fmt.Sprintf("marcó el issue %s de %s %s", e.ID, t.Name, what), nil
		}
		what := map[string]string{factory.DoResolve: "resolved", factory.DoResolveNext: "resolved in the next release", factory.DoSilence: "silenced"}[do]
		return fmt.Sprintf("marked issue %s of %s %s", e.ID, t.Name, what), nil
	}
	return "", fmt.Errorf("kamar does not do %q on an error's tracker", do)
}
