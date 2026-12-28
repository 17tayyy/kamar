package factory

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// What an option of the decision that closes the investigation of an error does, which kamar does once the user picks
// it, never the agent: make the task that fixes it, leave the report as a comment on the error and on its issue of
// Linear, resolve it in the tracker, resolve it in the next release, silence it, or nothing.
const (
	DoFix         = "fix"
	DoComment     = "comment"
	DoResolve     = "resolve"
	DoResolveNext = "resolve_next"
	DoSilence     = "silence"
	DoNothing     = "nothing"
)

// ClosingDoes are what an option of the decision that closes an error's investigation may do.
var ClosingDoes = []string{DoFix, DoComment, DoResolve, DoResolveNext, DoSilence, DoNothing}

// closingEffects are what kamar does with each, as the decision tells the user, whatever the agent wrote, in English and
// in Spanish.
var closingEffects = map[string][2]string{
	DoFix: {"kamar makes the work that fixes it, with this report, in the backlog, tied to the error's Linear issue if it has one.",
		"kamar crea el trabajo que lo arregla, con este informe, en el backlog, ligado a la issue de Linear del error si la tiene."},
	DoComment: {"kamar leaves this report as a comment on the error in the tracker, and on its Linear issue if it has one.",
		"kamar deja este informe como comentario en el error del tracker, y en su issue de Linear si la tiene."},
	DoResolve:     {"kamar marks the error resolved in the tracker.", "kamar marca el error como resuelto en el tracker."},
	DoResolveNext: {"kamar marks the error resolved in the next release in the tracker.", "kamar marca el error como resuelto en la próxima release en el tracker."},
	DoSilence:     {"kamar silences the error in the tracker.", "kamar silencia el error en el tracker."},
	DoNothing:     {"kamar does nothing more: the report stays on the work.", "kamar no hace nada más: el informe se queda en el trabajo."},
}

// Spanish says whether language, as kamar's settings give it, is Spanish: the one language besides English kamar
// writes what it tells the user of an error in.
func Spanish(language string) bool {
	if wordsFor(language) == spanish {
		return true
	}
	l := strings.ToLower(strings.TrimSpace(language))
	return strings.HasPrefix(l, "es") || strings.HasPrefix(l, "spa")
}

// closingEffect is what kamar does for do, in Spanish when es says so.
func closingEffect(do string, es bool) string {
	if es {
		return closingEffects[do][1]
	}
	return closingEffects[do][0]
}

// pick is en, or sp when es says so.
func pick(es bool, en, sp string) string {
	if es {
		return sp
	}
	return en
}

// closingOf is the decision that closes an error's investigation, from an agent's question as a JSON object whose
// options each say in "do" which of ClosingDoes they are, or why the question is not one. kamar writes what each
// option does, in Spanish when es says so; an option to do nothing is added when there is room and none says it.
func closingOf(question string, es bool) (*Decision, error) {
	d, err := decisionOf(question)
	if err != nil {
		return nil, err
	}
	raw := question
	if _, after, ok := strings.Cut(raw, "```json"); ok {
		raw, _, _ = strings.Cut(after, "```")
	}
	start, end := strings.Index(raw, "{"), strings.LastIndex(raw, "}")
	var in struct {
		Options []struct {
			Do string `json:"do"`
		} `json:"options"`
	}
	if err := json.Unmarshal([]byte(raw[start:end+1]), &in); err != nil {
		return nil, err
	}
	var seen []string
	for i, o := range in.Options {
		do := strings.ToLower(strings.TrimSpace(o.Do))
		switch {
		case !slices.Contains(ClosingDoes, do):
			return nil, fmt.Errorf("option %d does %q, not one of %s", i+1, o.Do, strings.Join(ClosingDoes, ", "))
		case slices.Contains(seen, do):
			return nil, fmt.Errorf("two options do %s", do)
		}
		seen = append(seen, do)
		d.Options[i].Do, d.Options[i].Effect = do, closingEffect(do, es)
	}
	if !slices.Contains(seen, DoNothing) && len(d.Options) < 4 {
		d.Options = append(d.Options, Option{Label: pick(es, "Nothing more", "Nada más"), Effect: closingEffect(DoNothing, es), Do: DoNothing})
	}
	if err := d.Valid(); err != nil {
		return nil, err
	}
	return d, nil
}

// Closes says whether an option is one of those that close an error's investigation, which kamar does itself.
func (o Option) Closes() bool { return slices.Contains(ClosingDoes, o.Do) }

// defaultClosing is the decision of a report on an error whose agent gave none: every way kamar closes it but those in
// the tracker, which only the report can tell apart, and nothing as the one to pick; in Spanish when es says so.
func defaultClosing(es bool) *Decision {
	opt := func(en, sp, do string) Option {
		return Option{Label: pick(es, en, sp), Effect: closingEffect(do, es), Do: do}
	}
	return &Decision{
		Question: pick(es, "What does kamar do with this error?", "¿Qué hace kamar con este error?"),
		Context:  pick(es, "The report did not say; read it before you pick.", "El informe no lo dijo; léelo antes de elegir."),
		Options: []Option{opt("Make the work that fixes it", "Crear el trabajo que lo arregla", DoFix),
			opt("Comment the report on the error", "Comentar el informe en el error", DoComment),
			opt("Nothing more", "Nada más", DoNothing)},
		Recommended: 3,
	}
}

// closingUnread is what an agent is told when kamar could not read the decision its report ends with, why, to write it
// again.
func closingUnread(why error) string {
	return "kamar could not read the decision on what kamar does with the error that your report ends with: " + why.Error() +
		". Each option's \"do\" must be one of " + strings.Join(ClosingDoes, ", ") + ", written just so, and no two options may do " +
		"the same. Do not turn it into a question of yours: it is that decision, which kamar asks the user once the report is approved.\n"
}

// closingAsk is what an agent that investigates an error is told again when it writes its report anew.
const closingAsk = "\nAs before, end your reply, after everything else, with the decision on what kamar does with the error: a line " +
	"that says only QUESTION FOR THE USER, followed by its JSON object, each option with its \"do\".\n"

// FixText is the task that fixes an error from the report that investigated it, in Spanish when es says so. When the
// report found the cause, the task fixes it at its root; when the cause stayed unknown and the report proposes to log
// what was missing, the task adds that logging and changes nothing else.
func FixText(title, url, report string, es bool) string {
	var b strings.Builder
	title = clipRunes(strings.TrimSpace(title), 120)
	if es {
		fmt.Fprintf(&b, "Arregla el error «%s»\n\n", title)
		if url != "" {
			fmt.Fprintf(&b, "El error en su tracker: %s\n\n", url)
		}
		b.WriteString("Una investigación que no cambió nada lo estudió; su informe va debajo. Haz lo que propone su arreglo:\n" +
			"- Si encontró la causa, arréglala en su raíz, con un test que falle sin el arreglo, y registra mejor lo que el informe " +
			"dice que faltaba.\n" +
			"- Si la causa quedó desconocida y propone registrar lo que faltaba, añade solo ese registro (el log, el campo o el " +
			"motivo que pide, sin secretos ni datos personales), con un test que compruebe que sale con lo que el informe pide, y no " +
			"cambies nada más: la causa la dirá el próximo evento.\n" +
			"Si lo que encuentres en el código dice que el informe se equivoca, para y di por qué.\n\n<report>\n")
	} else {
		fmt.Fprintf(&b, "Fix the error «%s»\n\n", title)
		if url != "" {
			fmt.Fprintf(&b, "The error in its tracker: %s\n\n", url)
		}
		b.WriteString("An investigation that changed nothing looked into it; its report follows. Do what its fix proposes:\n" +
			"- If it found the cause, fix it at its root, with a test that fails without the fix, and log better what the report " +
			"says was missing.\n" +
			"- If the cause stayed unknown and it proposes to log what was missing, add that logging alone (the log, field or " +
			"reason it asks for, with no secret or personal data), with a test that checks it comes out with what the report asks " +
			"for, and change nothing else: the next event will tell the cause.\n" +
			"If what you find in the code says the report is wrong, stop and say why instead.\n\n<report>\n")
	}
	b.WriteString(strings.TrimSpace(report))
	b.WriteString("\n</report>\n")
	return b.String()
}
