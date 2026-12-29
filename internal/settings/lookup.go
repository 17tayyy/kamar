package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
)

// Value is what the setting of a key is in c, defaults filled in, as JSON gives it.
func Value(c config.Config, key string) (any, error) {
	if _, ok := Find(key); !ok {
		return nil, unknown(key)
	}
	tree, err := treeOf(c)
	if err != nil {
		return nil, err
	}
	return valueIn(c, tree, key)
}

// Every is what each setting is in c, by its key, as Value gives it.
func Every(c config.Config) (map[string]any, error) {
	tree, err := treeOf(c)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(Options))
	for _, o := range Options {
		if out[o.Key], err = valueIn(c, tree, o.Key); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func valueIn(c config.Config, tree map[string]any, key string) (any, error) {
	switch key {
	case "update.max_hold":
		return short(c.Update.Hold().String()), nil
	case "update.machine_hold":
		return short(c.Update.ComputerHold().String()), nil
	case "notify.webhook.secret":
		// Whether there is one, never the secret, and nothing set_setting could save back as one.
		return c.Notify.Webhook.Secret != "", nil
	}
	var at any = tree
	for _, part := range strings.Split(key, ".") {
		m, ok := at.(map[string]any)
		if !ok {
			return nil, unknown(key)
		}
		if at, ok = m[part]; !ok {
			return nil, unknown(key)
		}
	}
	return at, nil
}

// Default is what the setting of a key is when kamar.yaml says nothing of it.
func Default(key string) (any, error) {
	return Value(factory(), key)
}

// Defaults is what every setting is when kamar.yaml says nothing of it, by its key.
func Defaults() (map[string]any, error) { return Every(factory()) }

func factory() config.Config { return config.Fixed(config.Config{}).Get() }

// errMoved is why a change made over what kamar.yaml had is made again: it has something else now.
var errMoved = errors.New("the settings changed meanwhile")

// Set changes the setting of a key to value, given as JSON, as Settings does: the block it is in passes the same checks
// with that one value changed, over what kamar.yaml has at that moment, and only what that value changes is written. It
// says what the setting was and is, and answers a Refusal when kamar does not take the value.
func Set(live *config.Live, key string, value json.RawMessage, machine Machines) (before, after any, err error) {
	o, ok := Find(key)
	if !ok {
		return nil, nil, &Refusal{Code: RefusedUnknown, err: unknown(key)}
	}
	if v := strings.TrimSpace(string(value)); v == "" || v == "null" {
		return nil, nil, &Refusal{Code: RefusedMissing, err: errors.New("say the setting's new value")}
	}
	for {
		was := live.Get()
		if before, err = Value(was, key); err != nil {
			return nil, nil, err
		}
		in, err := changeOf(was, key, value)
		if err != nil {
			return nil, nil, refusal(o, value, err)
		}
		// The same block with nothing changed, to tell what the value changes from what a block writes of itself, such as
		// a default nobody set.
		same, err := changeOf(was, key, nil)
		if err != nil {
			return nil, nil, err
		}
		already := same.check(was, machine)
		err = in.check(was, machine)
		if err != nil && already != nil {
			// Another setting of the block was wrong before, such as a computer that is no longer paired: that is not for
			// this change to say, so its value is checked with the rest of the block as kamar comes.
			alone, wrong := changeOf(factory(), key, value)
			if err = wrong; err == nil {
				err = alone.check(was, machine)
			}
		}
		if err != nil {
			return nil, nil, refusal(o, value, err)
		}
		// The computers are looked up in the store, so the change is checked before Update holds kamar.yaml, and
		// made again when it is no longer over what kamar.yaml has.
		err = live.Update(func(c *config.Config) error {
			if !reflect.DeepEqual(Of(*c), Of(was)) {
				return errMoved
			}
			without, with := *c, *c
			same.apply(&without)
			in.apply(&with)
			keepChanged(reflect.ValueOf(c).Elem(), reflect.ValueOf(without), reflect.ValueOf(with))
			shows := func(c config.Config) any {
				v, _ := Value(c, key)
				return v
			}
			if !reflect.DeepEqual(shows(*c), shows(with)) {
				keepShown(reflect.ValueOf(c).Elem(), reflect.ValueOf(with), func() any { return shows(*c) })
			}
			return nil
		})
		if errors.Is(err, errMoved) {
			continue
		}
		if err != nil {
			return nil, nil, refusal(o, value, err)
		}
		after, err = Value(live.Get(), key)
		return before, after, err
	}
}

// keepChanged writes in to what differs between without and with, and leaves the rest of it alone.
func keepChanged(to, without, with reflect.Value) {
	if to.Kind() != reflect.Struct {
		if !reflect.DeepEqual(without.Interface(), with.Interface()) {
			to.Set(with)
		}
		return
	}
	for i := range to.NumField() {
		if to.Field(i).CanSet() {
			keepChanged(to.Field(i), without.Field(i), with.Field(i))
		}
	}
}

// keepShown writes in to each field with has otherwise, but only when shows, what the setting saved reads as, changes with
// it. What was written by hand may say a setting in a way kamar does not write, which without leaves out as with does: the
// decisions of pull requests are off with mode: off, and kamar writes off: true.
func keepShown(to, with reflect.Value, shows func() any) {
	if to.Kind() == reflect.Struct {
		for i := range to.NumField() {
			if to.Field(i).CanSet() {
				keepShown(to.Field(i), with.Field(i), shows)
			}
		}
		return
	}
	if reflect.DeepEqual(to.Interface(), with.Interface()) {
		return
	}
	before, was := shows(), reflect.New(to.Type()).Elem()
	was.Set(to)
	if to.Set(with); reflect.DeepEqual(shows(), before) {
		to.Set(was)
	}
}

// changeOf is the change that gives the setting of a key its new value: the block it is in as was has it, with that one
// value changed, or none when value is nil.
func changeOf(was config.Config, key string, value json.RawMessage) (Change, error) {
	var in Change
	parts := strings.Split(key, ".")
	body := map[string]any{}
	if parts[0] == "update" {
		hold := map[string]any{}
		if value != nil {
			hold[parts[1]] = value
		}
		body["update"] = hold
	} else {
		tree, err := treeOf(was)
		if err != nil {
			return in, err
		}
		if value != nil {
			at := tree
			for _, part := range parts[:len(parts)-1] {
				at = at[part].(map[string]any)
			}
			at[parts[len(parts)-1]] = value
			switch key {
			case "pull_decisions.on":
				// Turned on or off on its own, it is the mode that follows.
				delete(at, "mode")
			case "pull_decisions.mode":
				at["on"] = strings.Trim(string(value), `" `) != config.DecideOff
			case "notify.off":
				// Its types follow it.
				delete(at, "on")
			case "notify.webhook.secret":
				// Set on its own, an empty secret is taken away rather than kept.
				if strings.TrimSpace(strings.Trim(string(value), `"`)) == "" {
					at["remove_secret"] = true
				}
			}
		}
		body[parts[0]] = tree[parts[0]]
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return in, &Refusal{Code: RefusedType, err: err}
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return in, &Refusal{Code: RefusedType, err: fmt.Errorf("%s: %v", key, err)}
	}
	return in, nil
}

func treeOf(c config.Config) (map[string]any, error) {
	raw, err := json.Marshal(Of(c))
	if err != nil {
		return nil, err
	}
	var tree map[string]any
	err = json.Unmarshal(raw, &tree)
	return tree, err
}

func unknown(key string) error {
	return fmt.Errorf("kamar has no setting %q: get_settings lists them", key)
}

// short writes a duration without its zero units, as 15m for 15m0s.
func short(d string) string {
	if strings.HasSuffix(d, "m0s") {
		d = strings.TrimSuffix(d, "0s")
	}
	if strings.HasSuffix(d, "h0m") {
		d = strings.TrimSuffix(d, "0m")
	}
	return d
}
