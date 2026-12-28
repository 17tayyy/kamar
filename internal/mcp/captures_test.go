package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWithCapturesCarriesWhatIsACaptureAndSaysWhyTheRestIsNot(t *testing.T) {
	dir := t.TempDir()
	png := "\x89PNG\r\n\x1a\n"
	paths := map[string]string{}
	for name, data := range map[string]string{"a.png": png + "rest", "big.png": png + strings.Repeat("x", maxCaptures-20), "text.png": "only text"} {
		paths[name] = filepath.Join(dir, name)
		if err := os.WriteFile(paths[name], []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range captureTools {
		named, _ := json.Marshal([]string{paths["a.png"], paths["text.png"], "a.png", paths["big.png"], paths["a.png"]})
		line := WithCaptures(fmt.Appendf(nil, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":%q,"arguments":{"text":"x","captures":%s}}}`, tool, named))
		var msg struct {
			ID     int
			Params struct {
				Arguments struct {
					captureArgs
					Text string
				}
			}
		}
		if err := json.Unmarshal(line, &msg); err != nil {
			t.Fatal(err)
		}
		a := msg.Params.Arguments
		if msg.ID != 3 || a.Text != "x" || len(a.Captures) != 5 || len(a.Read) != 5 || string(a.Read[0].Data) != png+"rest" || len(a.Read[3].Data) == 0 {
			t.Fatalf("%s: the call became %.300s", tool, line)
		}
		for i, why := range map[int]string{1: "is no capture", 2: "absolute path", 4: "more than 10 MB in all"} {
			if len(a.Read[i].Data) != 0 || !strings.Contains(a.Read[i].Unread, why) {
				t.Errorf("%s: capture %d went as %.200q, want it unread as %q", tool, i, a.Read[i].Unread, why)
			}
		}
	}
	for _, line := range []string{
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"add_idea","arguments":{"text":"x"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"publish_page","arguments":{"captures":["/a.png"]}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/list"}`, `not json`,
	} {
		if got := WithCaptures([]byte(line)); !bytes.Equal(got, []byte(line)) {
			t.Errorf("%s became %s", line, got)
		}
	}
}

func TestTwoIdeasReadTheSame(t *testing.T) {
	for _, x := range []struct {
		a, b string
		same bool
	}{
		{"Exportar las facturas a PDF", "exportar facturas en PDF, por cliente", true},
		{"Dark mode", "dark MODE!", true},
		{"Dark mode", "Dark mode for the calendar", false},
		{"Dark mode for the calendar", "Dark mode for the invoices", false},
		{"Export the invoices", "Import the customers from a sheet", false},
		{"", "", false},
	} {
		if got := alike(x.a, x.b); got != x.same || alike(x.b, x.a) != got {
			t.Errorf("%q and %q read the same: %v, want %v", x.a, x.b, got, x.same)
		}
	}
}

func TestStartingAnIssueOfKamarsOwnRemindsOfKamarWatch(t *testing.T) {
	for _, x := range []struct {
		tool, text string
		reminds    bool
	}{
		{"start_issue", `{"ref":"BLO-1","task":"a1"}`, true}, {"create_issue", `{"ref":"BLO-1","task":"a1"}`, true},
		{"create_issue", `{"ref":"BLO-1"}`, false}, {"add_idea", `{"id":"a1"}`, false},
	} {
		if got := reminds(x.tool, x.text); got != x.reminds {
			t.Errorf("%s giving %s reminds of kamar watch: %v", x.tool, x.text, got)
		}
	}
}
