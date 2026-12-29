// Package workerfile reads and writes kamar worker's worker.yaml when the app connects this computer.
package workerfile

import (
	"errors"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Connection is what connecting sets in worker.yaml.
type Connection struct {
	Server, Machine, Token string
	Slots                  int
	// KeepSlots leaves the slots worker.yaml has, when it has them.
	KeepSlots              bool
	AccessID, AccessSecret string
}

// Machine is the name this computer has in the server's list by the worker.yaml data, or nothing when it is of another
// server, or of none.
func Machine(data []byte, server string) string {
	var is struct{ Server, Machine string }
	if yaml.Unmarshal(data, &is) != nil || !strings.EqualFold(strings.TrimRight(is.Server, "/"), strings.TrimRight(server, "/")) {
		return ""
	}
	return is.Machine
}

// Merge sets c in the worker.yaml old, empty when there is none, leaving its other keys, such as memory and
// remote_control, as they were; the Access keys go when c has none.
func Merge(old []byte, c Connection) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(old, &doc); err != nil {
		return nil, err
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	m := doc.Content[0]
	if m.Kind != yaml.MappingNode {
		return nil, errors.New("it is not a list of settings")
	}
	has := func(key string) bool {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == key {
				return true
			}
		}
		return false
	}
	set := func(key string, value any) error {
		var v yaml.Node
		if err := v.Encode(value); err != nil {
			return err
		}
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == key {
				m.Content[i+1] = &v
				return nil
			}
		}
		m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &v)
		return nil
	}
	drop := func(key string) {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == key {
				m.Content = slices.Delete(m.Content, i, i+2)
				return
			}
		}
	}
	for _, kv := range []struct {
		key   string
		value any
	}{{"server", c.Server}, {"machine", c.Machine}, {"slots", c.Slots}, {"token", c.Token}} {
		if kv.key == "slots" && c.KeepSlots && has("slots") {
			continue
		}
		if err := set(kv.key, kv.value); err != nil {
			return nil, err
		}
	}
	if c.AccessID == "" {
		drop("access_id")
		drop("access_secret")
	} else {
		if err := set("access_id", c.AccessID); err != nil {
			return nil, err
		}
		if err := set("access_secret", c.AccessSecret); err != nil {
			return nil, err
		}
	}
	return yaml.Marshal(&doc)
}
