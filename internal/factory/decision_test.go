package factory

import (
	"context"
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
)

const goodDecision = `{"question": "Should the farewell say adiós or hasta luego?", "context": "Both fit the greeting; the README shows one.",
 "options": [{"label": "adiós", "effect": "Short and formal, like the greeting."},
  {"label": "hasta luego", "effect": "Friendlier; the README example changes too."}], "recommended": 1}`

const secondDecision = `{"question": "Where does it go?", "options": [{"label": "First"}, {"label": "Last"}], "recommended": 2}`

func TestADecisionReadsFromTheAgentsQuestion(t *testing.T) {
	d, err := decisionOf("```json\n" + goodDecision + "\n```")
	if err != nil {
		t.Fatal(err)
	}
	if d.Question != "Should the farewell say adiós or hasta luego?" || d.Context == "" || len(d.Options) != 2 || d.Recommended != 1 ||
		d.Options[1].Label != "hasta luego" || d.Options[1].Effect == "" {
		t.Errorf("decision = %+v", d)
	}
	if bare, err := decisionOf(goodDecision); err != nil || bare.Question != d.Question {
		t.Errorf("without a fence: %+v, %v", bare, err)
	}
	flagged := `{"question": "A or B?", "options": [{"label": "A", "effect": "a"}, {"label": "B", "effect": "b", "recommended": true}]}`
	if d, err := decisionOf(flagged); err != nil || d.Recommended != 2 {
		t.Errorf("recommended on its option: %+v, %v", d, err)
	}
	text := d.Text()
	if !strings.Contains(text, "1. adiós (recommended): Short and formal") || !strings.Contains(text, "2. hasta luego: Friendlier") {
		t.Errorf("as text:\n%s", text)
	}
}

func TestABadDecisionIsRefusedAndSaysWhy(t *testing.T) {
	opt := func(n int) string {
		var o []string
		for i := range n {
			o = append(o, `{"label": "option `+string(rune('A'+i))+`", "effect": "it happens"}`)
		}
		return "[" + strings.Join(o, ",") + "]"
	}
	long := strings.Repeat("why ", 60)
	for _, tc := range []struct{ name, in, why string }{
		{"five options", `{"question": "Which?", "options": ` + opt(5) + `, "recommended": 1}`, "5 options"},
		{"one option", `{"question": "Which?", "options": ` + opt(1) + `, "recommended": 1}`, "1 options"},
		{"two recommended", `{"question": "Which?", "options": ` + opt(3) + `, "recommended": [1, 2]}`, "recommends 2 options"},
		{"two recommended, on the options", `{"question": "Which?", "options": [{"label": "A", "recommended": true}, {"label": "B", "recommended": true}]}`, "recommends 2 options"},
		{"none recommended", `{"question": "Which?", "options": ` + opt(2) + `}`, "recommends 0 options"},
		{"recommends none of them", `{"question": "Which?", "options": ` + opt(2) + `, "recommended": 3}`, "recommends option 3"},
		{"no question", `{"question": " ", "options": ` + opt(2) + `, "recommended": 1}`, "no question"},
		{"a long question", `{"question": "` + long + `", "options": ` + opt(2) + `, "recommended": 1}`, "longer than 200"},
		{"an empty label", `{"question": "Which?", "options": [{"label": "A"}, {"label": ""}], "recommended": 1}`, "option 2 has no label"},
		{"no JSON", "A or B? I would pick B.", "no JSON"},
		{"broken JSON", `{"question": "A or B?", "options": [{"label": "A"},`, "does not read"},
		{"cut before any brace closes", `{"question": "A or B?", "options": [`, "no JSON"},
		{"options in plain texts", `{"question": "Which?", "options": ["A", "B"], "recommended": 1}`, "is a string, not what kamar takes there"},
		{"JSON that does not read", `{"question": "A or B?", "options": [{"label": "A"},]}`, "does not read"},
		{"keys of its own", `{"pregunta": "A or B?", "opciones": [{"etiqueta": "A"}, {"etiqueta": "B"}], "recomendada": 1}`, "under those names"},
		{"two in a row", goodDecision + "\n" + secondDecision, "one decision at a time"},
		{"two in a list", "[" + goodDecision + ", " + secondDecision + "]", "one decision at a time"},
		{"two in single quotes", strings.ReplaceAll(goodDecision+"\n"+secondDecision, `"`, `'`), "one decision at a time"},
		{"two, the second cut halfway", goodDecision + "\n" + secondDecision[:40], "one decision at a time"},
		{"two in a fence each", "```json\n" + goodDecision + "\n```\nAnd then:\n```json\n" + secondDecision + "\n```", "one decision at a time"},
		{"two, the second in a fence", goodDecision + "\n```json\n" + secondDecision + "\n```", "one decision at a time"},
		{"two in an object", `{"decisions": [` + goodDecision + ", " + secondDecision + "]}", "more than one decision"},
		{"one inside another", strings.TrimSuffix(goodDecision, "}") + `, "then": ` + secondDecision + "}", "more than one decision"},
	} {
		d, err := decisionOf(tc.in)
		if err == nil || !strings.Contains(err.Error(), tc.why) {
			t.Errorf("%s: %+v, %v", tc.name, d, err)
		}
	}
}

// says is text as the claude double writes it inside its JSON.
func says(text string) string {
	b, _ := json.Marshal(text)
	return string(b[1 : len(b)-1])
}

func TestAnAgentAsksWithADecision(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "says-1", says("Two ways to say goodbye fit.\n\nQUESTION FOR THE USER\n```json\n"+goodDecision+"\n```"))
	f := fk.factory(t, false)
	task := Task{Source: src, Text: "Say goodbye in Spanish too"}
	r, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if r.Decision == nil || r.Decision.Recommended != 1 || len(r.Decision.Options) != 2 || r.NeedsHuman {
		t.Fatalf("report = %+v", r)
	}
	if r.Question != r.Decision.Text() || r.Rounds[0].Asked != r.Question || r.Rounds[0].Agent.Text != "Two ways to say goodbye fit." {
		t.Errorf("the question in words = %q, the round = %+v", r.Question, r.Rounds[0])
	}
	if p := fk.get(t, "prompt-1"); !strings.Contains(p, `"recommended": 1}`) || !strings.Contains(p, "One decision only") {
		t.Errorf("the agent was not told how to ask a decision:\n%s", p)
	}

	task.Prior, task.Reply = &r, r.Decision.Chosen(2, "Keep it lower case.")
	r2, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if r2.Decision != nil || r2.Question != "" || !r2.Done() {
		t.Errorf("after the choice: %+v", r2)
	}
	if p := fk.get(t, "prompt-2"); !strings.Contains(p, "The user answered your question:\n\nThe user chose: hasta luego\n\nThe user adds: Keep it lower case.") {
		t.Errorf("the agent heard:\n%s", p)
	}
}

func TestAQuestionInWordsStaysAsItIs(t *testing.T) {
	t.Parallel()
	for _, q := range []string{
		"Should the farewell say adiós or hasta luego? I would pick adiós.",
		"[1] adiós or [2] hasta luego?",
		"{id} or {name}: which should the path hold?",
		"Which should the path hold?\n{id} or {name}, as in [id]",
		"{id, name} or {id}: which should the path hold?",
		"{{name}} or {{title}}: which should the template hold?",
		"Which should the template hold?\n{{name}} or {{title}}",
		"Should the program be this?\n```c\nint main(void)\n{\n\tchar *names[] = {\"adiós\"};\n\treturn puts(names[0]);\n}\n```",
		"Should the constructor be this?\n```php\npublic function __construct()\n{\n    parent::__construct();\n    $this->names = ['adiós'];\n}\n```",
		"Should the program be this?\n```c\nint main(void)\n{\n\t// It's short: adiós.\n\treturn puts(\"adiós\");\n}\n```",
		"Should the function be this?\n```go\nfunc greet() string {\n\toptions := load(\"adiós\")\n\treturn options[0]\n}\n```",
		"Two things of the greeting, context: it is new. By name, options: adiós or hasta luego?",
		"[[greeting-in-lowercase]] says one thing and the code another: do I follow the code?",
		"Should the function be this?\n```go\nfunc id() int\n{\n\treturn 1\n}\n```",
		"Should the path hold {id}, or {name}, as in `{\"name\": \"x\"}`?",
		"Should the answer be this?\n{\"ok\": true}\nOr nothing at all? I would pick nothing.",
		"Should the answer be this?\n{\"names\": [\"adiós\"]}\nOr nothing at all? I would pick nothing.",
		"Should the answer be this?\n```json\nnull\n```\nOr nothing at all? I would pick nothing.",
	} {
		fk := newFake(t)
		fk.set(t, "says-1", says("Half of it.\nQUESTION FOR THE USER\n"+q))
		r, err := fk.factory(t, false).Run(context.Background(), Task{Source: source(t), Text: "Say goodbye"})
		if err != nil {
			t.Fatal(err)
		}
		if r.Decision != nil || r.Question != q || len(r.Rounds) != 1 || r.Rounds[0].Asked != q || r.Rounds[0].UnreadWhy != "" {
			t.Errorf("decision %+v, question %q, rounds %+v", r.Decision, r.Question, r.Rounds)
		}
	}
}

// The two decisions kamar gave the user as raw JSON on 2026-12-08, by what was wrong with each: an effect of 228
// characters and a label of 69.
func tooLong() (effect, label string) {
	long := strings.Repeat("It changes how each page asks for its data. ", 6)[:227] + "."
	name := strings.Repeat("Keep both interfaces ", 4)[:68] + "s"
	return `{"question": "Which one goes first?", "context": "Both are ready.", "options": [{"label": "The list", "effect": "` + long +
			`"}, {"label": "The page", "effect": "It waits."}], "recommended": 1}`,
		`{"question": "Which one stays?", "options": [{"label": "The new one", "effect": "The old one goes."}, {"label": "` + name +
			`", "effect": "Nothing goes yet."}], "recommended": 2}`
}

// noJSON fails when what the user reads of a question still has its JSON.
func noJSON(t *testing.T, name, text string) {
	t.Helper()
	if strings.TrimSpace(text) == "" || strings.ContainsAny(text, "{}[]") || strings.Contains(text, `":`) || strings.Contains(text, "```") {
		t.Errorf("%s: the user reads:\n%s", name, text)
	}
}

func TestADecisionOverItsLimitsIsWrittenAgain(t *testing.T) {
	effect, label := tooLong()
	for _, reportOnly := range []bool{false, true} {
		for bad, why := range map[string]string{effect: "the effect of option 1 is longer than 200", label: "the label of option 2 is longer than 60"} {
			fk := newFake(t)
			fk.set(t, "implementer", "true")
			fk.set(t, "says-1", says("Half of it.\nQUESTION FOR THE USER\n"+bad))
			fk.set(t, "says-2", says("QUESTION FOR THE USER\n"+goodDecision))
			r, err := fk.factory(t, false).Run(context.Background(), Task{Source: source(t), Text: "Say goodbye", ReportOnly: reportOnly})
			if err != nil {
				t.Fatal(err)
			}
			if r.Decision == nil || r.Question != r.Decision.Text() || len(r.Rounds) != 2 || r.Rounds[1].Asked != r.Question || r.Rounds[1].UnreadWhy != "" {
				t.Fatalf("%s: decision %+v, question %q, rounds %+v", why, r.Decision, r.Question, r.Rounds)
			}
			if rd := r.Rounds[0]; !strings.Contains(rd.UnreadWhy, why) || rd.Asked != "" || rd.Agent.Text != "Half of it." {
				t.Errorf("the round kamar sent back = %+v", rd)
			}
			if p := fk.get(t, "prompt-1"); !strings.Contains(p, "a label of at most 60 characters") || !strings.Contains(p, "an effect of at most 200") {
				t.Errorf("the agent was not told the limits:\n%s", p)
			}
			if p := fk.get(t, "prompt-2"); !strings.Contains(p, why) || !strings.Contains(p, "at most 60") || !strings.Contains(fk.get(t, "args-2"), "--resume") {
				t.Errorf("the agent was sent back with:\n%s", p)
			}
		}
	}
}

func TestADecisionWrittenWrongTwiceStillReachesTheUserWithoutItsJSON(t *testing.T) {
	t.Parallel()
	effect, label := tooLong()
	for _, tc := range []struct {
		name, q string
		decides bool
		want    []string
	}{
		{"a long effect", effect, true, []string{"Which one goes first?", "1. The list (recommended): It changes", "2. The page: It waits."}},
		{"a long label", label, true, []string{"1. The new one: The old one goes.", "2. Keep both interfaces"}},
		{"five options", `{"question": "Which?", "options": [{"label": "A"}, {"label": "B"}, {"label": "C"}, {"label": "D"}, {"label": "E"}], "recommended": 1}`,
			false, []string{"Which?", "1. A (recommended)", "5. E"}},
		{"cut halfway", "Which farewell?\n{\"question\": \"adiós or \\\"hasta luego\\\"?\", \"options\": [{\"label\": \"adiós\"}, {\"label\": \"hasta lu",
			false, []string{"Which farewell?", `adiós or "hasta luego"?`, "1. adiós", "2. hasta lu"}},
		{"a brace short, in a fence", "```json\n{\"question\": \"Which?\", \"options\": [{\"label\": \"A\", \"effect\": \"a\"}, {\"label\": \"B\"}], \"recommended\": 2\n```\nI would wait.",
			false, []string{"Which?", "1. A: a", "2. B (recommended)", "I would wait."}},
		{"cut halfway, in a fence", "```json\n{\"question\": \"Which?\", \"options\": [{\"label\": \"A\", \"effect\": \"a\"}, {\"label\": \"B\", \"effect\": \"It gre\n```",
			false, []string{"Which?", "1. A: a", "2. B: It gre"}},
		{"options in plain texts", `{"question": "Which?", "options": ["Keep \"it\"", "Drop it"], "recommended": 2}`,
			false, []string{"Which?", `1. Keep "it"`, "2. Drop it (recommended)"}},
		{"options with keys of their own", `{"question": "Which?", "options": [{"name": "Keep it", "what": "Nothing changes."}, {"name": "Drop it", "tags": ["x"]}], "recommended": 1}`,
			false, []string{"1. Keep it (recommended): Nothing changes.", "2. Drop it: x"}},
		{"options by their names", `{"question": "Which?", "options": {"Keep it": "Nothing changes.", "Drop it": {"then": "It goes."}}, "context": "Both work.", "recommended": 1}`,
			false, []string{"Which?\nBoth work.", "1. Keep it (recommended): Nothing changes.", "2. Drop it: It goes."}},
		{"an option of kamar's form and a plain text", `{"question": "Which?", "options": [{"label": "Keep it", "effect": "Nothing changes."}, "Drop it"], "recommended": 2}`,
			false, []string{"1. Keep it: Nothing changes.", "2. Drop it (recommended)"}},
		{"options with different keys", `{"question": "Which?", "options": [{"effect": "Nothing changes.", "label": "Keep it"}, {"name": "Drop it", "what": "It goes."}], "recommended": 1}`,
			false, []string{"1. Keep it (recommended): Nothing changes.", "2. Drop it: It goes."}},
		{"effects before their labels", `{"question": "Which?", "options": [{"effect": "a", "label": "A"}, {"effect": "b", "label": "B"}], "recommended": 1`,
			false, []string{"1. A (recommended): a\n2. B: b"}},
		{"options never closed", `{"question": "Which?", "options": [{"label": "Keep it"}, {"label": "Drop it"}, "recommended": 1, "context": "Both work."}`,
			false, []string{"Which?\nBoth work.\n\n1. Keep it (recommended)\n2. Drop it"}},
		{"plain texts cut halfway", `{"question": "Which?", "options": ["Keep it", "Drop i`, false, []string{"1. Keep it", "2. Drop i"}},
		{"options kamar cannot read", `{"question": "Which?", "options": [1, 2], "recommended": 1}`, false, []string{"Which?", "could not read any options", "in its session"}},
		{"no words in it", `{"options": []}`, false, []string{"its session has it"}},
		{"keys of its own", `{"pregunta": "Which?", "opciones": [{"etiqueta": "A", "efecto": "a"}, {"etiqueta": "B"}], "recomendada": 1}`,
			false, []string{"Which?\n\n1. A: a\n2. B"}},
		{"keys of its own, in a fence", "```json\n{\"pregunta\": \"Which?\", \"opciones\": [\"A\", \"B\"]}\n```\nI would wait.",
			false, []string{"Which?\n\n1. A\n2. B\n\nI would wait."}},
		{"keys of its own, after some words", "Which farewell?\n\n{\"pregunta\": \"Which?\", \"opciones\": [\"A\", \"B\"]}",
			false, []string{"Which farewell?\n\nWhich?\n\n1. A\n2. B"}},
		{"keys of its own, cut halfway", `{"pregunta": "Which?", "opciones": [{"etiqueta": "A"}, {"etiqueta": "B`, false, []string{"Which?\n\n1. A\n2. B"}},
		{"a list of them", `[{"opcion": "A"}, {"opcion": "B"}]`, false, []string{"1. A\n2. B"}},
		{"a list of them, after some words", "Which farewell?\n[{\"opcion\": \"A\"}, {\"opcion\": \"B\"}]", false, []string{"Which farewell?\n\n1. A\n2. B"}},
		{"a list of texts in a fence, after some words", "Which farewell?\n```json\n[\"A\", \"B\"]\n```", false, []string{"Which farewell?\n\n1. A\n2. B"}},
		{"keys without quotes, after some words", "Which farewell?\n```\n{question: \"Which?\", options: [{label: \"A\"}, {label: \"B\"}]}\n```",
			false, []string{"Which farewell?\n\nWhich?\n\n1. A\n2. B"}},
		{"keys without quotes in a fence between words", "Which farewell?\n```json\n{question: \"Which?\", options: [{label: \"A\"}, {label: \"B\"}]}\n```\nI would wait.",
			false, []string{"Which farewell?\n\nWhich?\n\n1. A\n2. B\n\nI would wait."}},
		{"curly quotes, after some words in its line", `Which farewell? {“question”: “Which?”, “options”: [{“label”: “A”}, {“label”: “B”}]}`,
			false, []string{"Which farewell?\n\nWhich?\n\n1. A\n2. B"}},
		{"a fence that starts with a comment", "```json\n// The two that fit.\n{pregunta: \"Which?\", opciones: [\"A\", \"B\"]}\n```", false, []string{"Which?\n\n1. A\n2. B"}},
		{"a comment after its brace, after some words", "Which farewell?\n{ // It's one of two.\n  /* By name. */\n  pregunta: \"Which?\", opciones: [\"A\", \"B\"]}",
			false, []string{"Which farewell?\n\nWhich?\n\n1. A\n2. B"}},
		{"a fence with a list of lists", "```json\n[[\"A\", \"a\"], [\"B\", \"b\"]]\n```", false, []string{"1. A: a\n2. B: b"}},
		{"keys of its own, cut halfway after some words", "Which farewell?\n{\"pregunta\": \"Which?\", \"opciones\": [{\"etiqueta\": \"A\"}, {\"etiqueta\": \"B",
			false, []string{"Which farewell?\n\nWhich?\n\n1. A\n2. B"}},
		{"a list with words after it", `["A", "B"], by {name} or not`, false, []string{"1. A\n2. B"}},
		{"a fence with no keys", "```json\n{A, B}\n```", false, []string{"its session has it"}},
		{"an empty object", "{}", false, []string{"its session has it"}},
		{"keys in single quotes", `{'question': 'Which?', 'options': [{'label': 'A'}, {'label': 'B'}]}`, false, []string{"Which?\n\n1. A\n2. B"}},
		{"keys of its own, between words", "Which farewell?\n{\"pregunta\": \"Which?\", \"contexto\": \"Both fit.\", \"opciones\": [{\"etiqueta\": \"A\"}, {\"etiqueta\": \"B\"}]}\nI would wait.",
			false, []string{"Which farewell?\n\nWhich?\nBoth fit.\n\n1. A\n2. B\n\nI would wait."}},
		{"keys of its own with no list", `{"pregunta": "A or B?"}`, false, []string{"A or B?", "could not read any options", "in its session"}},
		{"single quotes and an apostrophe, none recommended", `{'question': 'Say "it's" or not?', 'options': [{'label': 'It's', 'effect': 'As we say it.'}, {'label': 'It is'}]}`,
			false, []string{"Say \"it's\" or not?\n\n1. It's: As we say it.\n2. It is"}},
		{"single quotes, over a limit", strings.ReplaceAll(effect, `"`, `'`), true, []string{"Which one goes first?", "1. The list (recommended): It changes", "2. The page: It waits."}},
		{"two decisions in a row", goodDecision + "\n" + secondDecision, false, []string{"Should the farewell say adiós or hasta luego?\nBoth fit the greeting; the README shows one.\n\n1. adiós (recommended): Short and formal, like the greeting.\n2. hasta luego: Friendlier; the README example changes too.\n\nWhere does it go?\n\n1. First\n2. Last (recommended)"}},
		{"two decisions in a list", "[" + goodDecision + ", " + secondDecision + "]", false, []string{"Should the farewell say adiós or hasta luego?\nBoth fit the greeting; the README shows one.\n\n1. adiós (recommended): Short and formal, like the greeting.\n2. hasta luego: Friendlier; the README example changes too.\n\nWhere does it go?\n\n1. First\n2. Last (recommended)"}},
		{"two decisions in a fence each, with words between them", "```json\n" + goodDecision + "\n```\nIt's for later:\n```json\n" + secondDecision + "\n```\nI would wait.",
			false, []string{"Should the farewell say adiós or hasta luego?\nBoth fit the greeting; the README shows one.\n\n1. adiós (recommended): Short and formal, like the greeting.\n2. hasta luego: Friendlier; the README example changes too.\n\nWhere does it go?\n\n1. First\n2. Last (recommended)", "does not show all of it", "in its session", "I would wait."}},
		{"keys of its own, asking after the options", `{"opciones": ["A", "B"], "pregunta": "Which?", "contexto": "Both fit."}`, false, []string{"Which?\nBoth fit.\n\n1. A\n2. B"}},
		{"keys of its own and another list", `{"pregunta": "Which?", "ficheros": ["a.go", "b.go"], "opciones": [{"etiqueta": "A"}, {"etiqueta": "B"}]}`,
			false, []string{"Which?\n\n1. A\n2. B\n\nkamar does not show all of it", "in its session"}},
		{"keys of its own and another list, both of texts", `{"pregunta": "Which?", "ficheros": ["a.go", "b.go"], "opciones": ["A", "B"]}`,
			false, []string{"Which?", "does not show all of it", "in its session"}},
		{"keys of its own that recommend one", `{"pregunta": "Which?", "opciones": ["A", "B"], "recomendada": 2}`, false, []string{"1. A\n2. B\n\nkamar does not show all of it"}},
		{"two decisions with keys of their own", `{"pregunta": "Which?", "opciones": ["A", "B"]}` + "\n" + `{"pregunta": "Where?", "opciones": ["C", "D"]}`,
			false, []string{"Which?\nWhere?\n\n1. A\n2. B\n\nkamar does not show all of it"}},
		{"keys in capitals, over a limit", strings.NewReplacer("question", "Question", "label", "LABEL", "effect", "Effect", "options", "OPTIONS").Replace(effect),
			true, []string{"Which one goes first?", "1. The list (recommended): It changes", "2. The page: It waits."}},
		{"keys in capitals, a brace short", `{"Question": "Which?", "Options": [{"Effect": "a", "Label": "A"}, {"Label": "B"}], "Recommended": 2`,
			false, []string{"Which?", "1. A: a", "2. B (recommended)"}},
	} {
		fk := newFake(t)
		fk.set(t, "says-1", says("Half of it.\nQUESTION FOR THE USER\n"+tc.q))
		fk.set(t, "says-2", says("QUESTION FOR THE USER\n"+tc.q))
		r, err := fk.factory(t, false).Run(context.Background(), Task{Source: source(t), Text: "Say goodbye"})
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Rounds) != 2 || r.Rounds[1].UnreadWhy == "" || r.Rounds[1].Asked != r.Question || (r.Decision != nil) != tc.decides {
			t.Errorf("%s: decision %+v, rounds %+v", tc.name, r.Decision, r.Rounds)
		}
		noJSON(t, tc.name, r.Question)
		if tc.name == "keys of its own, asking after the options" && strings.Contains(r.Question, "its session") {
			t.Errorf("%s: it says something is missing:\n%s", tc.name, r.Question)
		}
		if strings.Contains(r.Question, "3. ") && tc.name != "five options" {
			t.Errorf("%s: it has an option nobody wrote:\n%s", tc.name, r.Question)
		}
		for _, w := range tc.want {
			if !strings.Contains(r.Question, w) {
				t.Errorf("%s: %q is not in:\n%s", tc.name, w, r.Question)
			}
		}
		if d := r.Decision; d != nil {
			if err := d.Valid(); err != nil || len(d.Options) != 2 {
				t.Errorf("%s: the decision given, %+v, is not good: %v", tc.name, d, err)
			}
		}
	}
}

func TestTheUserReadsAllThatADecisionSaysOrThatSomethingIsMissing(t *testing.T) {
	const which, where = `{"question": "Which?", "options": [{"label": "A", "effect": "a"}, {"label": "B"}], "recommended": 1}`,
		`{"question": "Where?", "options": [{"label": "C"}, {"label": "D"}], "recommended": 2}`
	const both, missing = "Which?\n\n1. A (recommended): a\n2. B\n\nWhere?\n\n1. C\n2. D (recommended)",
		"\n\nkamar does not show all of it here: what the agent wrote, whole, is in its session."
	for _, tc := range []struct{ name, q, want string }{
		{"a question with a key of its own", `{"pregunta": "Which?", "options": [{"label": "A"}, {"label": "B"}]}`, "Which?\n\n1. A\n2. B"},
		{"a question with a key of its own, after the options", `{"options": [{"label": "A"}, {"label": "B"}], "recommended": 2, "pregunta": "Which?", "contexto": "Both fit."}`,
			"Which?\nBoth fit.\n\n1. A\n2. B (recommended)"},
		{"no question at all", `{"options": [{"label": "A"}, {"label": "B"}]}`, "1. A\n2. B"},
		{"another text", `{"question": "Which?", "note": "It is urgent.", "options": ["A", "B"]}`, "Which?\nIt is urgent.\n\n1. A\n2. B"},
		{"a context in an option", `{"question": "Which?", "context": "Both fit.", "options": [{"label": "A", "context": "Shorter."}, {"label": "B"}]}`,
			"Which?\nBoth fit.\n\n1. A: Shorter.\n2. B"},
		{"nothing else but empty keys", `{"question": "Which?", "context": null, "files": [], "note": "", "options": ["A", "B"]}`, "Which?\n\n1. A\n2. B"},
		{"another list", `{"question": "Which?", "options": ["A", "B"], "files": ["a.go", "b.go"]}`, "Which?\n\n1. A\n2. B" + missing},
		{"a number in an option", `{"question": "Which?", "options": [{"label": "A", "days": 3}, {"label": "B"}]}`, "Which?\n\n1. A\n2. B" + missing},
		{"one recommended by its label", `{"question": "Which?", "options": ["A", "B"], "recommended": "B"}`, "Which?\n\n1. A\n2. B (recommended)"},
		{"one recommended that is none of them", `{"question": "Which?", "options": ["A", "B"], "recommended": 12}`, "Which?\n\n1. A\n2. B" + missing},
		{"two recommended", `{"question": "Which?", "options": ["A", "B"], "recommended": [1, 2]}`, "Which?\n\n1. A (recommended)\n2. B" + missing},
		{"labels in a list of its own key", `{"question": "Which?", "choices": [{"label": "A", "effect": "a"}, {"name": "B"}]}`, "Which?\n\n1. A: a\n2. B"},
		{"labels with no list", `{"question": "Which?", "one": {"label": "A", "effect": "a"}, "other": {"label": "B"}}`, "Which?\n\n1. A: a\n2. B"},
		{"two decisions in an object", `{"decisions": [` + which + ", " + where + "]}", both},
		{"two decisions in an object, cut halfway", `{"decisions": [` + which + ", " + where[:strings.Index(where, "}")], "Which?\n\n1. A (recommended): a\n2. B\n\nWhere?\n\n1. C"},
		{"two decisions under a key each", `{"first": ` + which + `, "second": ` + where + "}", both},
		{"one decision inside another", strings.TrimSuffix(which, "}") + `, "then": ` + where + "}", both},
		{"two decisions in an object that says more", `{"title": "Two things", "decisions": [` + which + ", " + where + "]}", both + missing},
		{"two decisions in a list with words", "[" + which + `, "It is for later", ` + where + "]", both + missing},
		{"two decisions in an object, with questions in a key of its own", strings.ReplaceAll(`{"decisions": [`+which+", "+where+"]}", "question", "pregunta"), both},
		{"two decisions in an object, with words around it", "Two things.\n```json\n{\"decisions\": [" + which + ", " + where + "]}\n```\nI would wait.", "Two things.\n\n" + both + "\n\nI would wait."},
		{"one decision in an object", `{"decision": ` + which + "}", "Which?\n\n1. A (recommended): a\n2. B"},
	} {
		if d, said := salvaged(tc.q); d != nil || said != tc.want {
			t.Errorf("%s: decision %+v, and the user reads:\n%s\n\nnot:\n%s", tc.name, d, said, tc.want)
		}
	}
}

func TestADecisionReadsWhateverQuotesItIsWrittenIn(t *testing.T) {
	want, err := decisionOf(goodDecision)
	if err != nil {
		t.Fatal(err)
	}
	for quotes, written := range inOtherQuotes(goodDecision) {
		for _, q := range []string{written, "Which farewell? " + written + " I would wait.", "Which farewell?\n```json\n" + written + "\n```\nI would wait."} {
			if d, err := decisionOf(q); err != nil || !reflect.DeepEqual(d, want) {
				t.Errorf("with %s quotes: %+v, %v, from:\n%s", quotes, d, err, q)
			}
		}
	}
	spoken := `{'question': 'Say "it's" or it\'s not?', 'options': [{'label': 'It's', 'effect': 'a, b'}, {'label': 'No'}], 'recommended': 1}`
	if d, err := decisionOf(spoken); err != nil || d.Question != `Say "it's" or it's not?` || d.Options[0].Label != "It's" || d.Options[0].Effect != "a, b" {
		t.Errorf("with apostrophes in single quotes: %+v, %v", d, err)
	}
}

// inOtherQuotes is js as an agent may write it, by the quotes it has.
func inOtherQuotes(js string) map[string]string {
	return map[string]string{
		"straight": js,
		"escaped":  strings.ReplaceAll(js, `"`, `\"`),
		"a text":   `"` + says(js) + `"`,
		"curly":    regexp.MustCompile(`"([^"]*)"`).ReplaceAllString(js, "“$1”"),
		"single":   strings.ReplaceAll(js, `"`, `'`),
		"no":       regexp.MustCompile(`"(\w+)":`).ReplaceAllString(js, "$1:"),
	}
}

func TestNoJSONOfAQuestionReachesTheUserHoweverItIsWritten(t *testing.T) {
	own := `{"pregunta": "Which?", "opciones": [{"etiqueta": "A", "efecto": "a"}, {"etiqueta": "B", "efecto": "b"}], "recomendada": 1}`
	for _, js := range []string{goodDecision, own, "[" + own + "]", `[{"opcion": "A"}, {"opcion": "B"}]`, `["A", "B"]`, `[["A", "a"], ["B", "b"]]`} {
		for quotes, written := range inOtherQuotes(js) {
			cut := string([]rune(written)[:len([]rune(written))*2/3])
			var anywhere []string
			if js == goodDecision {
				// With kamar's keys it is a decision wherever it is.
				anywhere = []string{"Which farewell? " + written, "Which farewell? " + written + " I would wait.", "Which farewell? " + cut,
					"Which farewell?\n" + written + " I would wait."}
			}
			for _, q := range append(anywhere,
				written, "```json\n"+written+"\n```", "```\n"+written+"\n```", "```json5\n// The two that fit.\n"+written+"\n```",
				"json\n"+written+"\n```", "Which farewell?\n"+written, "Which farewell?\n\n```json\n"+written+"\n```\n",
				written+"\nI would wait.", "Which farewell?\n"+written+"\nI would wait.", "Which farewell?\n```json\n"+written+"\n```\nI would wait.", cut, "Which farewell?\n"+cut) {
				if !meantDecision(q) {
					t.Errorf("with %s quotes, taken as words:\n%s", quotes, q)
				}
				said := inWords(q)
				noJSON(t, "with "+quotes+" quotes, "+q, said)
				if strings.Contains(q, written) && !strings.Contains(said, "\n2. ") && !strings.HasPrefix(said, "1. ") {
					t.Errorf("with %s quotes, its options are lost:\n%s\nfrom:\n%s", quotes, said, q)
				}
			}
		}
	}
}

func TestAReviewerThatStillFindsProblemsStopsWithADecision(t *testing.T) {
	t.Parallel()
	src := source(t)
	fk := newFake(t)
	fk.set(t, "verdict-1", "major")
	fk.set(t, "verdict-2", "major")
	f := fk.factory(t, true)
	task := Task{Source: src, Text: "Add work.txt"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.NeedsHuman || r.Decision == nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	d := *r.Decision
	var labels, does []string
	for _, o := range d.Options {
		labels, does = append(labels, o.Label), append(does, o.Do)
	}
	if strings.Join(labels, "|") != "Another round with what the reviewer asks|Open the PR as it is|I'll look at it myself|Cancel the work" ||
		strings.Join(does, "|") != "go_on|publish|look|cancel" || d.Recommended != 1 || d.Valid() != nil {
		t.Fatalf("decision = %+v", d)
	}
	if r.Question != "" {
		t.Errorf("a stop of kamar's has a question in words: %q", r.Question)
	}

	task.Prior, task.Reply = &r, d.Chosen(1, "")
	r2, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r2.Done() || r2.Decision != nil || len(r2.Rounds) != 3 {
		t.Fatalf("after another round: %+v", r2)
	}
	// Two rounds with their reviews and the pull request's title and description ran before it.
	p := fk.get(t, "prompt-6")
	if !strings.Contains(p, "The user chose: Another round with what the reviewer asks") || !strings.Contains(p, "the major problem") {
		t.Errorf("the next round's agent heard:\n%s", p)
	}
}

func TestGatesThatStillFailStopWithADecision(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	f := fk.factory(t, false)
	task := Task{Source: src, Text: "Add work.txt", Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}, {Name: "lint", Command: "echo bad style; false"}}}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.NeedsHuman || r.Decision == nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	d := *r.Decision
	var labels []string
	for _, o := range d.Options {
		labels = append(labels, o.Label)
	}
	if strings.Join(labels, "|") != "Another round to fix lint|I'll look at it myself|Cancel the work" || d.Recommended != 1 || d.Valid() != nil {
		t.Fatalf("decision = %+v", d)
	}
	if say := d.Chosen(1, ""); !strings.Contains(say, "- lint (`echo bad style; false`), exit 1") || !strings.Contains(say, "bad style") || strings.Contains(say, "- file") {
		t.Errorf("another round tells the agent:\n%s", say)
	}
}
