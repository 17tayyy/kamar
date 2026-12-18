package mcp

import (
	"context"
	"encoding/json"
	"testing"
)

func TestShow(t *testing.T) {
	ok := []struct {
		args string
		want Shown
	}{
		{`{"view":"task","id":"abc"}`, Shown{View: "task", ID: "abc", Place: "panel"}},
		{`{"view":"pull","id":"o/r#3","place":"main"}`, Shown{View: "pull", ID: "o/r#3", Place: "main"}},
		{`{"view":"section","id":"pulls"}`, Shown{View: "section", ID: "pulls", Place: "panel"}},
		{`{"html":"<b>hi</b>","title":"Plan"}`, Shown{HTML: true, Title: "Plan"}},
	}
	for _, c := range ok {
		got, err := show(context.Background(), nil, json.RawMessage(c.args))
		if err != nil || got != c.want {
			t.Errorf("show(%s) = %+v, %v; want %+v", c.args, got, err, c.want)
		}
	}
	for _, args := range []string{`{}`, `{"view":"task"}`, `{"view":"section","id":"brain"}`, `{"view":"pull","id":"o/r/3"}`, `{"view":"task","id":"a","html":"x"}`, `{"open":"x"}`} {
		if _, err := show(context.Background(), nil, json.RawMessage(args)); err == nil {
			t.Errorf("show(%s) took it", args)
		}
	}
}
