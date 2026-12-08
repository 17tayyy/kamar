package mcp

import "testing"

// TestEveryToolSaysWhetherItWrites fails for a tool that says nothing of whether it writes: its readOnlyHint is what
// decides whether a call to it tells the apps and kamar watch that something changed.
func TestEveryToolSaysWhetherItWrites(t *testing.T) {
	s := &Server{}
	for _, tool := range s.tools() {
		if _, said := declaresWrites(tool); !said {
			t.Errorf("tool %s does not say whether it writes: give it annotations with readOnlyHint true or false, such as readOnly or writes", tool.Name)
		}
	}
}

func TestAToolThatSaysNothingCountsAsWriting(t *testing.T) {
	for _, c := range []struct {
		annotations map[string]any
		writes      bool
	}{
		{readOnly, false}, {writes, true}, {stops, true}, {nil, true}, {map[string]any{"openWorldHint": false}, true},
		{map[string]any{"readOnlyHint": "true"}, true},
	} {
		saved := tools
		tools = []tool{{Name: "probe", Annotations: c.annotations}}
		got := (&Server{}).Writes("probe")
		tools = saved
		if got != c.writes {
			t.Errorf("a tool with %v writes %v, want %v", c.annotations, got, c.writes)
		}
	}
	if (&Server{}).Writes("no_such_tool") {
		t.Error("a tool kamar does not offer writes")
	}
}
