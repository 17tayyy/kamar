package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/secretproxy"
)

// withProxy is the task with the proxy of its secrets with hosts running, when it has any, and what stops it. noted
// adds to a report which secrets the task's agent could read, which it only had a marker of, and the requests the proxy
// cut; Progress hears of each as soon as it is cut.
func (f Factory) withProxy(t Task) (_ Task, noted func(Report) Report, stop func(), err error) {
	var prior Report
	if t.Prior != nil {
		prior = *t.Prior
	}
	// What the agent read in an earlier run it may still have, whatever the secret has now.
	reads := slices.Concat(prior.ReadSecrets, secretNames(t.Secrets))
	slices.Sort(reads)
	reads = slices.Compact(reads)
	var hosted []string
	for _, s := range t.Hosted {
		if !slices.Contains(reads, s.Name) {
			hosted = append(hosted, s.Name)
		}
	}
	noted = func(r Report) Report {
		r.ReadSecrets, r.HostedSecrets, r.Leaks = reads, hosted, slices.Concat(prior.Leaks, t.proxy.Leaks())
		return r
	}
	var mu sync.Mutex
	var last *Report
	progress := t.Progress
	if progress != nil {
		t.Progress = func(r Report) {
			mu.Lock()
			defer mu.Unlock()
			last = &r
			progress(noted(r))
		}
	}
	if len(t.Hosted) == 0 {
		return t, noted, func() {}, nil
	}
	opts := f.proxyOptions
	opts.Direct = append(modelHosts(), opts.Direct...)
	opts.OnLeak = func(secretproxy.Leak) {
		mu.Lock()
		defer mu.Unlock()
		if last != nil {
			progress(noted(*last))
		}
	}
	t.proxy, err = secretproxy.Start(filepath.Join(f.Data, "proxy"), t.ID, t.Hosted, opts)
	if err != nil {
		return t, noted, func() {}, fmt.Errorf("starting the proxy of its secrets: %w", err)
	}
	if prior.Worktree.Dir != "" {
		if err := t.proxy.Also(filepath.Base(prior.Worktree.Dir)); err != nil {
			t.proxy.Close()
			return t, noted, func() {}, err
		}
	}
	return t, noted, t.proxy.Close, nil
}

// secretEnv is what a run of the task gets of its secrets in its environment.
func (t Task) secretEnv() []string { return slices.Concat(secretEnv(t.Secrets), t.proxy.Env()) }

// given are the task's secrets as its runs have them, name to value or, for those with hosts, to marker.
func (t Task) given() map[string]string {
	out := map[string]string{}
	maps.Copy(out, t.Secrets)
	maps.Copy(out, t.proxy.Markers())
	return out
}

// Hidden are the values of all the task's secrets and of what the user's MCP servers it has carry, which its logs and
// reports hide.
func (t Task) Hidden() map[string]string {
	out := map[string]string{}
	maps.Copy(out, t.Secrets)
	for _, s := range t.Hosted {
		out[s.Name] = s.Value
	}
	maps.Copy(out, userMCPSecrets(t.userMCP))
	return out
}

// newlyHosted are the secrets with hosts the agent of a task that goes on was not told of as such.
func newlyHosted(t Task) []secretproxy.Secret {
	return slices.DeleteFunc(slices.Clone(t.Hosted), func(s secretproxy.Secret) bool { return slices.Contains(t.Prior.HostedSecrets, s.Name) })
}

// hostedNote tells the task's agent how to use the secrets it only has a marker of.
func hostedNote(hosted []secretproxy.Secret) string {
	if len(hosted) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nThe variables of these secrets hold a marker, not the value: kamar's proxy, which your environment names, puts " +
		"the value in as the request leaves, only in the header and to the hosts below. Send the variable there as you would the value, " +
		"and leave the proxy and its certificates as they are. A request with a marker to any other host is cut, and the user hears of it.\n")
	for _, s := range hosted {
		header := s.Header
		if header == "" {
			header = secretproxy.DefaultHeader
		}
		fmt.Fprintf(&b, "- %s: in the header %q, to %s\n", s.Name, header, strings.Join(s.Hosts, ", "))
	}
	return b.String()
}

// modelHosts are the gateways the user's Claude Code reaches its model through, when its settings name any.
func modelHosts() []string {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		dir = filepath.Join(home, ".claude")
	}
	data, _ := os.ReadFile(filepath.Join(dir, "settings.json"))
	return gateways(data)
}

// baseModelHosts are the gateways the settings of the project name in the task's base, which its agent runs with. Those
// of the worktree may be the agent's own change, which is not to choose what goes unread.
func baseModelHosts(ctx context.Context, w repo.Worktree) []string {
	data, _ := exec.CommandContext(ctx, "git", "-C", w.Dir, "show", w.Base+":.claude/settings.json").Output()
	return gateways(data)
}

// letModelBy has the task's proxy leave alone the gateways its base names, once it has its worktree.
func (t Task) letModelBy(ctx context.Context, w repo.Worktree) {
	if t.proxy != nil && w.Dir != "" && w.Base != "" {
		t.proxy.Direct(baseModelHosts(ctx, w)...)
	}
}

// gateways are the hosts the settings of Claude Code in data reach the model through, if any.
func gateways(data []byte) []string {
	var s struct {
		Env map[string]string `json:"env"`
	}
	if json.Unmarshal(data, &s) != nil {
		return nil
	}
	var out []string
	for _, k := range []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_BEDROCK_BASE_URL", "ANTHROPIC_VERTEX_BASE_URL"} {
		if u, err := url.Parse(s.Env[k]); err == nil && u.Host != "" {
			out = append(out, u.Scheme+"://"+u.Host)
		}
	}
	return out
}
