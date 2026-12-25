package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/settings"
)

func init() {
	tools = append(tools,
		tool{
			Name:  "get_settings",
			Title: "Read kamar's settings",
			Description: "kamar's own settings, those of Settings in its app and of kamar.yaml that are not a repository's: each by its key, " +
				"such as learn or prompt_notes.max, with the page of Settings it is on, what changes when it is touched, its value now " +
				"and its default. Advanced ones are those few people touch. A repository's own settings, such as its gates, are not here.",
			InputSchema: object(nil, map[string]any{
				"query": str("Only the settings whose key, name or description has all these words."),
				"page": enum("Only the settings of one page of Settings.", settings.PageFactory, settings.PageComputers, settings.PageServer,
					settings.PageChat, settings.PageBrain, settings.PageLinear, settings.PageGitHub, settings.PageErrors, settings.PageNotify, settings.PageLanguage,
					settings.PageLooks, settings.PageInbox),
			}),
			Annotations: readOnly,
			run:         getSettings,
		},
		tool{
			Name:  "set_setting",
			Title: "Change one of kamar's settings",
			Description: "Change one of kamar's settings, by its key from get_settings, as Settings in kamar's app does and with the same " +
				"checks: a value Settings would refuse is refused. Before calling it, show the user the setting, what it changes, its " +
				"value now and the new one, and change it only once they agree; never on your own. It answers with the value before " +
				"and after.",
			InputSchema: object([]string{"key", "value"}, map[string]any{
				"key":   str("The setting's key, as get_settings gives it, such as prompt_notes.max."),
				"value": map[string]any{"description": "Its new value, of the type get_settings shows: true or false, a number, a text or a list."},
			}),
			Annotations: idempotent,
			run:         setSetting,
		},
	)
}

type settingView struct {
	Key         string `json:"key"`
	Page        string `json:"page"`
	Advanced    bool   `json:"advanced,omitempty"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Value       any    `json:"value"`
	Default     any    `json:"default"`
	// DefaultIs says the default in words, where its value alone says little.
	DefaultIs string `json:"default_is,omitempty"`
	Unit      string `json:"unit,omitempty"`
	Percent   bool   `json:"percent,omitempty"`
}

func getSettings(_ context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Query string `json:"query"`
		Page  string `json:"page"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	c := s.Config.Get()
	words := strings.Fields(strings.ToLower(a.Query))
	out := []settingView{}
	for _, o := range settings.Options {
		if a.Page != "" && o.Page != a.Page {
			continue
		}
		text := strings.ToLower(strings.Join([]string{o.Key, o.En.Label, o.En.Desc, o.Es.Label, o.Es.Desc}, " "))
		if !allIn(words, text) {
			continue
		}
		value, err := settings.Value(c, o.Key)
		if err != nil {
			return nil, err
		}
		def, err := settings.Default(o.Key)
		if err != nil {
			return nil, err
		}
		out = append(out, settingView{Key: o.Key, Page: o.Page, Advanced: o.Advanced, Label: o.En.Label, Description: o.En.Desc,
			Value: value, Default: def, DefaultIs: o.En.Default, Unit: o.En.Unit, Percent: o.Percent})
	}
	if len(out) == 0 && (a.Query != "" || a.Page != "") {
		return nil, fmt.Errorf("no setting of kamar's has %q: call get_settings with no query for all of them", strings.TrimSpace(a.Query+" "+a.Page))
	}
	return map[string]any{"settings": out}, nil
}

func allIn(words []string, text string) bool {
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

func setSetting(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(a.Key)
	before, after, err := s.Settings(ctx).Set(key, a.Value)
	if err != nil {
		return nil, err
	}
	return map[string]any{"key": key, "before": before, "after": after}, nil
}

// Settings saves kamar's own settings for the apps and for set_setting, on behalf of the computer the request comes
// from, which signs the indexes of the brain it writes again.
func (s *Server) Settings(ctx context.Context) settings.Keeper {
	// What a change brings with it goes on when the request that made it is gone.
	ctx = context.WithoutCancel(ctx)
	k := settings.Keeper{Live: s.Config, Machine: s.Machine, Reindex: func(size int) {
		machine, _ := ctx.Value(machineKey{}).(string)
		if machine == "" {
			machine = "kamar"
		}
		use := s.Config.Get().NoteUse
		if _, err := (memory.Brain{Store: s.Store, Use: &use}).Reindex(machine, size); err != nil {
			log.Printf("writing the shelves' indexes again: %v", err)
		}
	}}
	if s.DecideAllAlone != nil {
		k.Decide = func() { s.DecideAllAlone(ctx) }
	}
	return k
}
