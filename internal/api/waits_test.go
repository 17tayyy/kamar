package api

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// The app's test reads the same file: what waits for the user is the same on both sides.
func TestWhatWaitsForTheUserIsWhatTheAppCounts(t *testing.T) {
	data, err := os.ReadFile("testdata/waits.json")
	if err != nil {
		t.Fatal(err)
	}
	var in struct {
		inboxReads
		Keys []string `json:"keys"`
	}
	if err := json.Unmarshal(data, &in); err != nil {
		t.Fatal(err)
	}
	if got := in.keys(); !slices.Equal(got, in.Keys) {
		t.Errorf("what waits is\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(in.Keys, "\n"))
	}
}

func (in inboxReads) keys() []string {
	var keys []string
	for _, w := range in.waits() {
		keys = append(keys, w.key)
	}
	return keys
}
