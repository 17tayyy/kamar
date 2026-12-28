package mcp

import (
	"encoding/json"
	"regexp"
	"testing"
)

// ofBefore are the names the app of before gave its pages, and the one its agent had.
var ofBefore = regexp.MustCompile(`(?i)bandeja|\binbox\b|(trust|confianza|factory|fábrica) ›|(settings|ajustes)( ›|,) (repositor)|\bstrange\b`)

// What the tools say to the agents, which repeat it to the user, names the pages there are.
func TestNoToolNamesAPageOfBefore(t *testing.T) {
	all := (&Server{}).tools()
	if len(all) < 30 {
		t.Fatalf("it read %d tools", len(all))
	}
	for _, tool := range all {
		schema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		for _, says := range []string{tool.Title, tool.Description, string(schema)} {
			if m := ofBefore.FindString(says); m != "" {
				t.Errorf("%s names %q: %s", tool.Name, m, says)
			}
		}
	}
}
