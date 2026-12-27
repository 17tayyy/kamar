package store

import (
	"slices"
	"testing"

	"github.com/17tayyy/kamar/internal/reason"
)

func TestWhatARoundWasToldIsOfWhoeverSaidIt(t *testing.T) {
	ci := reason.CIFailed.Text() + " #7 failed.\n\n- test"
	stored := SecretStored + "API_KEY. It is in your environment as $API_KEY: use it through the variable and never print it. Go on with the task."
	alone := DecidedAlone + "\n\nIt decided: a"
	before := "What you were told before, which you had not finished:"
	kamar := func(text string) Voice { return Voice{ByKamar, text} }
	user := func(text string) Voice { return Voice{ByUser, text} }
	for name, tc := range map[string]struct {
		told    string
		byKamar bool
		want    []Voice
	}{
		"nothing":                            {"", true, nil},
		"the user":                           {"Use tabs.\n\nPlease.", false, []Voice{user("Use tabs.\n\nPlease.")}},
		"kamar, for the CI":                  {ci, true, []Voice{kamar(ci)}},
		"kamar, in words of no code":         {"Go on.", true, []Voice{kamar("Go on.")}},
		"the user, quoting the CI":           {ci, false, []Voice{user(ci)}},
		"the user stored the secret":         {stored, false, []Voice{kamar(stored)}},
		"the secret, and what the user adds": {stored + userAlso + "Mind the limit.\n\nIt is low." + userAlso + "Thanks.", false, []Voice{kamar(stored), user("Mind the limit.\n\nIt is low.\n\nThanks.")}},
		"moved":                              {MovedOn, false, []Voice{kamar(MovedOn)}},
		"moved, with what the user said":     {MovedOn + toldBefore + "Use tabs.", false, []Voice{kamar(MovedOn), user("Use tabs.")}},
		"moved, with what kamar said":        {MovedOn + toldBefore + ci, true, []Voice{kamar(MovedOn + "\n\n" + before + "\n\n" + ci)}},
		"moved, and a new agent told more":   {"Use tabs.\n\n" + MovedOn + "\n\nAnd spaces.", false, []Voice{user("Use tabs."), kamar(MovedOn), user("And spaces.")}},
		"cut, with what the user said":       {ComputerBack + toldBefore + "Use tabs.", true, []Voice{kamar(ComputerBack), user("Use tabs.")}},
		"moved, cut and what the user said":  {MovedOn + toldBefore + ComputerBack + toldBefore + "Use tabs.", true, []Voice{kamar(MovedOn + "\n\n" + before + "\n\n" + ComputerBack), user("Use tabs.")}},
		"paused":                             {PausedBack, true, []Voice{kamar(PausedBack)}},
		"decisions kamar changes alone":      {alone, true, []Voice{kamar(alone)}},
		"both voices":                        {alone + userAlso + "Make it green.", false, []Voice{kamar(alone), user("Make it green.")}},
		"cut, with both voices":              {ComputerBack + toldBefore + alone + userAlso + "Make it green.", true, []Voice{kamar(ComputerBack + "\n\n" + before + "\n\n" + alone), user("Make it green.")}},
		"a new agent told what was unheard":  {"Use tabs.\n\n" + ci, true, []Voice{user("Use tabs."), kamar(ci)}},
		"what the user adds to their own":    {"Use tabs." + userAlso + "And spaces.", false, []Voice{user("Use tabs." + userAlso + "And spaces.")}},
	} {
		if got := Voices(tc.told, tc.byKamar); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, not %q", name, got, tc.want)
		}
	}
}
