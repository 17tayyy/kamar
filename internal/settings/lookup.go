package settings

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
)

// Value is what the setting of a key is in c, defaults filled in, as JSON gives it.
func Value(c config.Config, key string) (any, error) {
	if _, ok := Find(key); !ok {
		return nil, unknown(key)
	}
	switch key {
	case "update.max_hold":
		return short(c.Update.Hold().String()), nil
	case "update.machine_hold":
		return short(c.Update.ComputerHold().String()), nil
	case "notify.webhook.secret":
		// Whether there is one, never the secret, and nothing set_setting could save back as one.
		return c.Notify.Webhook.Secret != "", nil
	}
	tree, err := treeOf(c)
	if err != nil {
		return nil, err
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
	return Value(config.Fixed(config.Config{}).Get(), key)
}

// Set changes the setting of a key to value, given as JSON, as Settings does: the block it is in goes through Save
// as it is now with that one value changed, so it passes the same checks. It says what the setting was and is.
func Set(live *config.Live, key string, value json.RawMessage, machine Machines) (before, after any, err error) {
	if _, ok := Find(key); !ok {
		return nil, nil, unknown(key)
	}
	was := live.Get()
	if before, err = Value(was, key); err != nil {
		return nil, nil, err
	}
	parts := strings.Split(key, ".")
	body := map[string]any{}
	if parts[0] == "update" {
		body["update"] = map[string]any{parts[1]: value}
	} else {
		tree, err := treeOf(was)
		if err != nil {
			return nil, nil, err
		}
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
		}
		if key == "notify.webhook.secret" && strings.TrimSpace(strings.Trim(string(value), `"`)) == "" {
			// Set on its own, an empty secret is taken away rather than kept.
			at["remove_secret"] = true
		}
		body[parts[0]] = tree[parts[0]]
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	var in Change
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, nil, fmt.Errorf("%s: %v", key, err)
	}
	if err := Save(live, in, machine); err != nil {
		return nil, nil, err
	}
	after, err = Value(live.Get(), key)
	return before, after, err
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
