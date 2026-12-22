package config

import (
	"strings"
	"testing"
)

func TestTheAPIOfGitHubFollowsFromItsAddress(t *testing.T) {
	for _, c := range []struct{ in, want GitHub }{
		{GitHub{}, GitHub{Web: "https://github.com", API: "https://api.github.com"}},
		{GitHub{Web: "https://github.com/"}, GitHub{Web: "https://github.com", API: "https://api.github.com"}},
		{GitHub{Web: "https://github.example.com/"}, GitHub{Web: "https://github.example.com", API: "https://github.example.com/api/v3"}},
		{GitHub{Web: "https://acme.ghe.com"}, GitHub{Web: "https://acme.ghe.com", API: "https://api.acme.ghe.com"}},
		{GitHub{Web: "HTTPS://GitHub.Example.com/"}, GitHub{Web: "https://github.example.com", API: "https://github.example.com/api/v3"}},
		{GitHub{Web: "https://GitHub.com"}, GitHub{Web: "https://github.com", API: "https://api.github.com"}},
		{GitHub{Web: "https://Acme.GHE.com"}, GitHub{Web: "https://acme.ghe.com", API: "https://api.acme.ghe.com"}},
		{GitHub{Web: "https://github.example.com", API: "https://API.Example.com/GitHub/v3"}, GitHub{Web: "https://github.example.com", API: "https://api.example.com/GitHub/v3"}},
		{GitHub{Web: "https://github.example.com", API: "https://api.example.com/"}, GitHub{Web: "https://github.example.com", API: "https://api.example.com"}},
	} {
		if got := c.in.Filled(); got != c.want {
			t.Errorf("%+v is %+v, not %+v", c.in, got, c.want)
		}
	}
}

func TestKamarYAMLSaysWhereGitHubIs(t *testing.T) {
	c, err := LoadFile(write(t, "github:\n  web: https://github.example.com\n"))
	if err != nil || c.GitHub.Filled().API != "https://github.example.com/api/v3" || c.GitHub.Public() {
		t.Errorf("github = %+v, %v", c.GitHub, err)
	}
	for _, web := range []string{"http://127.0.0.1:8080", "http://localhost:8080"} {
		if _, err := LoadFile(write(t, "github:\n  web: "+web+"\n")); err != nil {
			t.Errorf("%s, on this computer: %v", web, err)
		}
	}
	for yaml, says := range map[string]string{
		"web: github.example.com":                                 "starting with https://",
		"web: ftp://github.example.com":                           "starting with https://",
		"web: https://someone:secret@github.example.com":          "starting with https://",
		"web: https://github.example.com/acme":                    "with no path",
		"web: http://github.example.com":                          "kamar's token goes there",
		"api: http://github.example.com/api/v3":                   "github.api",
		"{web: 'https://github.example.com', api: 'example.com'}": "github.api",
	} {
		in := "github:\n  " + yaml + "\n"
		if strings.HasPrefix(yaml, "{") {
			in = "github: " + yaml + "\n"
		}
		if _, err := LoadFile(write(t, in)); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, which does not say %q", yaml, err, says)
		}
	}
}

func TestOnChangeIsToldOfEachChange(t *testing.T) {
	l, err := Open(write(t, "github:\n  web: https://one.example.com\n"))
	if err != nil {
		t.Fatal(err)
	}
	var told []string
	l.OnChange(func(c Config) { told = append(told, c.GitHub.Web) })
	if err := l.Update(func(c *Config) error { c.GitHub.Web = "https://two.example.com"; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(l.Path(), []byte("github:\n  web: https://three.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l.Get()
	if got := strings.Join(told, " "); got != "https://one.example.com https://two.example.com https://three.example.com" {
		t.Errorf("told of %s", got)
	}
}
