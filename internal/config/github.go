package config

import (
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync/atomic"
)

// Where GitHub is unless kamar.yaml says otherwise, and where kamar's own builds always are.
const (
	PublicGitHubWeb = "https://github.com"
	PublicGitHubAPI = "https://api.github.com"
)

// GitHub is the GitHub kamar works with: the address of its web, such as https://github.example.com for a GitHub
// Enterprise Server, and of its API, which follows from the web's unless set.
type GitHub struct {
	Web string `yaml:"web,omitempty" json:"web"`
	API string `yaml:"api,omitempty" json:"api"`
}

// OnGitHub is what kamar.yaml says of GitHub: where it is, and how kamar takes the issues that are there.
type OnGitHub struct {
	GitHub `yaml:",inline"`
	Linear `yaml:",inline"`
}

// Filled is g with both addresses, without a slash at the end and with the host in lower case: github.com when it says nothing, and the API where each
// kind of GitHub has it, at api. of github.com and of the ghe.com ones and under /api/v3 of a GitHub Enterprise Server.
func (g GitHub) Filled() GitHub {
	web, api := trimAddress(g.Web), trimAddress(g.API)
	if web == "" {
		web = PublicGitHubWeb
	}
	if api == "" {
		u, err := url.Parse(web)
		switch {
		case web == PublicGitHubWeb:
			api = PublicGitHubAPI
		case err == nil && strings.HasSuffix(u.Hostname(), ".ghe.com"):
			api = u.Scheme + "://api." + u.Host
		default:
			api = web + "/api/v3"
		}
	}
	return GitHub{Web: web, API: api}
}

// Public says whether it is github.com.
func (g GitHub) Public() bool { return g.Filled().Web == PublicGitHubWeb }

// Host is the host of its web, with its port when it has one.
func (g GitHub) Host() string {
	u, err := url.Parse(g.Filled().Web)
	if err != nil {
		return ""
	}
	return u.Host
}

// Remotes are what the address of a repository on it starts with, before owner/name: over https and over ssh.
func (g GitHub) Remotes() []string {
	host := g.Host()
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return []string{g.Filled().Web + "/", "git@" + host + ":", "ssh://git@" + host + "/"}
}

// trimAddress is an address as GitHub writes its own: with no slash at the end, and its scheme and host in lower case.
func trimAddress(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	_, rest, ok := strings.Cut(s, "://")
	if !ok {
		return s
	}
	host, _, _ := strings.Cut(rest, "/")
	end := len(s) - len(rest) + len(host)
	return strings.ToLower(s[:end]) + s[end:]
}

// Check says what makes an address one kamar cannot send its token to.
func (g GitHub) Check() error {
	if err := checkAddress("github.web", g.Web, "https://github.example.com"); err != nil {
		return err
	}
	if u, err := url.Parse(trimAddress(g.Web)); err == nil && u.Path != "" {
		return fmt.Errorf("github.web %q: give the address alone, with no path, such as https://github.example.com", g.Web)
	}
	return checkAddress("github.api", g.API, "https://github.example.com/api/v3")
}

func checkAddress(key, address, example string) error {
	if address = trimAddress(address); address == "" {
		return nil
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("%s %q: give an address starting with https://, such as %s", key, address, example)
	}
	if ip := net.ParseIP(u.Hostname()); u.Scheme == "http" && u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("%s %q: kamar's token goes there, so it has to start with https://; http:// is only for this computer", key, address)
	}
	return nil
}

var gitHubNow atomic.Pointer[GitHub]

// GitHubNow is the GitHub this kamar works with, both addresses filled in: github.com until UseGitHub says another.
func GitHubNow() GitHub {
	if g := gitHubNow.Load(); g != nil {
		return *g
	}
	return GitHub{}.Filled()
}

// UseGitHub makes g the GitHub this kamar works with, and says whether it was another.
func UseGitHub(g GitHub) (changed bool) {
	g = g.Filled()
	was := gitHubNow.Swap(&g)
	return was == nil && g != GitHub{}.Filled() || was != nil && *was != g
}
