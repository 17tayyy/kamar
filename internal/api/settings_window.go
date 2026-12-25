package api

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/settings"
	"github.com/17tayyy/kamar/internal/store"
)

// windowView is all that the settings of the new app show, in one answer that waits for nobody: what is slow to know
// goes as it was last known. Each section is in a file of its own.
type windowView struct {
	// Problem is what is wrong with kamar.yaml, whose last good version runs.
	Problem string `json:"problem,omitempty"`
	File    string `json:"file"`
	// FoldedChanged is how many of the settings that go folded, in all the sections, are not as kamar comes.
	FoldedChanged int          `json:"folded_changed"`
	General       generalView  `json:"general"`
	Agents        agentsView   `json:"agents"`
	Auto          autoSettings `json:"auto"`
	Projects      projectsView `json:"projects"`
	Notices       noticesView  `json:"notices"`
	Devices       devicesView  `json:"devices"`
	// Connections has whose each key is as it was last known.
	Connections connectionsView `json:"connections"`
	// Others are the settings of the sections that are not here yet, for the search to find them where they are.
	Others []settingWords `json:"others"`
}

// settingWords is a setting without its value: its section, the page of Settings that has it and its words.
type settingWords struct {
	Key     string        `json:"key"`
	Section string        `json:"section"`
	Page    string        `json:"page"`
	En      settings.Text `json:"en"`
	Es      settings.Text `json:"es"`
}

type sectionView struct {
	Settings []settingNow `json:"settings"`
	// FoldedChanged is how many of its folded settings are not as kamar comes.
	FoldedChanged int `json:"folded_changed"`
}

// settingNow is a setting with its value, what it takes and its words in each language of the apps.
type settingNow struct {
	Key    string `json:"key"`
	Folded bool   `json:"folded,omitempty"`
	settings.Takes
	Percent bool `json:"percent,omitempty"`
	Value   any  `json:"value"`
	Default any  `json:"default"`
	// Changed says it is not as kamar comes.
	Changed bool          `json:"changed,omitempty"`
	En      settings.Text `json:"en"`
	Es      settings.Text `json:"es"`
}

// settingsSeen is what the sections of the settings are made from, read once for all of them.
type settingsSeen struct {
	config   config.Config
	values   map[string]any
	defaults map[string]any
	sources  sourcesView
}

func (s *Server) settingsSeen() (settingsSeen, error) {
	seen := settingsSeen{config: s.Config.Get(), sources: s.sourcesNow()}
	var err error
	if seen.values, err = settings.Every(seen.config); err != nil {
		return seen, err
	}
	seen.defaults, err = settings.Defaults()
	return seen, err
}

func (s *Server) settingsWindow(w http.ResponseWriter, r *http.Request) {
	seen, err := s.settingsSeen()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	v := windowView{File: shown(s.Config.Path()), General: s.generalSection(seen), Agents: seen.agents(), Auto: s.autoSection(seen),
		Projects: s.projectsSection(seen), Others: []settingWords{}}
	if v.Notices, err = s.noticesSection(seen, r.Context().Value(deviceKey{}).(store.Device)); err == nil {
		if v.Devices, err = s.devicesSection(r); err == nil {
			v.Connections, err = s.connectionsSection(seen)
		}
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.Config.Err(); err != nil {
		v.Problem = err.Error()
	}
	for _, o := range settings.Options {
		if o.Folded && seen.changed(o.Key) {
			v.FoldedChanged++
		}
		switch o.Section {
		case "", settings.SectionGeneral, settings.SectionNotices, settings.SectionAgents, settings.SectionAuto, settings.SectionConnections:
		default:
			v.Others = append(v.Others, settingWords{Key: o.Key, Section: o.Section, Page: o.Page, En: o.En, Es: o.Es})
		}
	}
	reply(w, http.StatusOK, v)
}

// saveSetting changes one setting, as set_setting does, and answers how it is now or, when kamar does not take it, why,
// with a code for the app to say it in its own language.
func (s *Server) saveSetting(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	_, _, err := s.keeper(r).Set(in.Key, renamedIn(in.Key, in.Value))
	if s.refused(w, err) {
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	seen, err := s.settingsSeen()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	o, _ := settings.Find(in.Key)
	reply(w, http.StatusOK, seen.setting(o))
}

// section is the settings of one section, in the order of the catalog, without those it shows in another way.
func (seen settingsSeen) section(name string, without ...string) sectionView {
	v := sectionView{Settings: []settingNow{}}
	for _, o := range settings.Options {
		if o.Section != name || slices.Contains(without, o.Key) {
			continue
		}
		now := seen.setting(o)
		if now.Folded && now.Changed {
			v.FoldedChanged++
		}
		v.Settings = append(v.Settings, now)
	}
	return v
}

func (seen settingsSeen) setting(o settings.Option) settingNow {
	return settingNow{Key: o.Key, Folded: o.Folded, Takes: o.Takes, Percent: o.Percent, Value: shownValue(o.Key, seen.values[o.Key]),
		Default: seen.defaults[o.Key], Changed: seen.changed(o.Key), En: o.En, Es: o.Es}
}

func (seen settingsSeen) changed(key string) bool {
	return !reflect.DeepEqual(seen.values[key], seen.defaults[key])
}

// trackerSecret is what the new app calls the name of the secret an error tracker reads with, its token everywhere
// else: the copy the app keeps on the device leaves out whatever is called a token.
const trackerSecret = "secret_name"

// shownValue is the value of a setting as the new app gets it, with nothing in it that has to stay in kamar.
func shownValue(key string, value any) any {
	if address, ok := value.(string); ok && key == "notify.webhook.url" {
		return webhookHost(address)
	}
	return renamed(key, value, "token", trackerSecret)
}

func renamedIn(key string, value json.RawMessage) json.RawMessage {
	var list any
	if key != "error_trackers" || json.Unmarshal(value, &list) != nil {
		return value
	}
	out, err := json.Marshal(renamed(key, list, trackerSecret, "token"))
	if err != nil {
		return value
	}
	return out
}

func renamed(key string, value any, from, to string) any {
	list, ok := value.([]any)
	if key != "error_trackers" || !ok {
		return value
	}
	out := make([]any, len(list))
	for i, item := range list {
		out[i] = item
		tracker, ok := item.(map[string]any)
		if !ok {
			continue
		}
		as := make(map[string]any, len(tracker))
		for k, v := range tracker {
			if k == from {
				k = to
			}
			as[k] = v
		}
		out[i] = as
	}
	return out
}

// sourcesView is whether kamar reaches where issues come from, which the settings about them do nothing without.
type sourcesView struct {
	GitHub sourceView `json:"github"`
	Linear sourceView `json:"linear"`
}

// sourceView is GitHub or Linear as kamar last knew it. State is that of its key, as Settings says it, or "unknown" when
// kamar has not heard from it yet with the key it has now; At is when it last answered whose the key is, Who, and Problem
// what went wrong since.
type sourceView struct {
	State   string     `json:"state"`
	Who     string     `json:"who,omitempty"`
	At      *time.Time `json:"at,omitempty"`
	Problem string     `json:"problem,omitempty"`
}

const sourceUnknown = "unknown"

func (s *Server) sourcesNow() sourcesView {
	keys := s.allKeys()
	v := sourcesView{GitHub: s.sourceNow("github", keys), Linear: s.sourceNow("linear", keys)}
	if v.GitHub.State != "missing" {
		return v
	}
	if u, ok := github.ReadUser(); ok {
		// Connected with the user's own account, it needs no key.
		v.GitHub = sourceView{State: "saved", Who: u.Login}
		return v
	}
	// With tokens only for some owners, it is as the first that works, or else as the first that once did, or the first.
	for i, name := range ownerKeyNames(keys) {
		if owner := s.sourceNow(name, keys); i == 0 || owner.works() > v.GitHub.works() {
			v.GitHub = owner
		}
	}
	return v
}

// works is 2 for a key that works, 1 for one that did until something went wrong, as when it expires, and 0 for the rest.
func (v sourceView) works() int {
	switch {
	case v.State != "saved":
		return 0
	case v.Problem != "":
		return 1
	}
	return 2
}

func (s *Server) sourceNow(name string, keys map[string]Key) sourceView {
	k, ok := keys[name]
	if !ok {
		return sourceView{State: "missing"}
	}
	key, stamp, not := readKeyFile(k)
	if not != nil {
		return sourceView{State: not.State, Problem: not.Problem}
	}
	of := name + ":" + stamp
	kept, ok, err := s.lastKept("whose:"+of, 10*time.Minute, func(ctx context.Context) ([]byte, error) {
		who, err := k.Who(ctx, key)
		if err != nil {
			return nil, err
		}
		return s.heard(of, who)
	})
	v := sourceView{State: sourceUnknown}
	if err != nil || !ok {
		return v
	}
	v.Problem = kept.Error
	var last whose
	if json.Unmarshal(kept.Value, &last) != nil {
		return v
	}
	v.State, v.Who = "saved", last.Who
	if heard, ok, err := s.Store.Cached("heard:" + of); err == nil && ok {
		v.At = &heard.At
	}
	return v
}

// whose is what is kept of a key that answered.
type whose struct {
	Who string `json:"who"`
}

// heard keeps when a key answered whose it is, and gives what to keep of it. The time goes apart: the apps are told when
// what is kept changes, and the time always does.
func (s *Server) heard(of, who string) ([]byte, error) {
	if err := s.Store.SetCached("heard:"+of, store.Cached{Value: []byte{}, At: time.Now().UTC()}); err != nil {
		return nil, err
	}
	return json.Marshal(whose{Who: who})
}

// keepWhose keeps whose a key just saved is, which saving it already asked.
func (s *Server) keepWhose(name string, k Key, who string) {
	_, stamp, not := readKeyFile(k)
	if not != nil {
		return
	}
	of := name + ":" + stamp
	if kept, err := s.heard(of, who); err == nil {
		_ = s.Store.SetCached("whose:"+of, store.Cached{Value: kept, At: time.Now().UTC()})
	}
}
