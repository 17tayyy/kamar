package chat

import (
	"encoding/json"
	"testing"

	"github.com/17tayyy/kamar/internal/everyfield"
	"github.com/17tayyy/kamar/internal/sessionlog"
)

// A field added to the events of a session has to reach those of the conversation, under the same name.
func TestAConversationKeepsEachFieldOfAnEventOfItsSession(t *testing.T) {
	for field, e := range everyfield.Changed(sessionlog.Event{Kind: sessionlog.Text}) {
		want, _ := json.Marshal(e)
		if got, _ := json.Marshal(ofSession(e)); string(got) != string(want) {
			t.Errorf("%s: the conversation has %s, not %s", field, got, want)
		}
	}
}
