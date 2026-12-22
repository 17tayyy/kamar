package account

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/17tayyy/kamar/internal/filelock"
	"github.com/17tayyy/kamar/internal/proc"
)

// The kinds of a Paid account, billed by use instead of by a subscription.
const (
	APIKey  = "api_key"
	Bedrock = "bedrock"
	Vertex  = "vertex"
)

// Kinds are the kinds a Paid account may be of.
var Kinds = []string{APIKey, Bedrock, Vertex}

// Paid is a Claude account that is no subscription: an API key of Anthropic's, Amazon Bedrock or Google Vertex AI. Like
// any other it is a folder of Claude Code's configuration, which keeps its sessions; what it signs in with are its
// Secrets, by the name of their variable, which kamar's vault keeps and kamar.yaml never has.
type Paid struct {
	Folder string `yaml:"folder" json:"folder"`
	Kind   string `yaml:"kind" json:"kind"`
	// Region is that of Bedrock or Vertex, such as us-east-1 or global.
	Region string `yaml:"region,omitempty" json:"region,omitempty"`
	// Project is the Google Cloud project Vertex bills.
	Project string `yaml:"project,omitempty" json:"project,omitempty"`
	// Profile is the AWS profile of the computer to sign in to Bedrock with, instead of a secret.
	Profile string            `yaml:"profile,omitempty" json:"profile,omitempty"`
	Secrets map[string]string `yaml:"-" json:"secrets,omitempty"`
}

// The secrets of a Paid account, by the variable Claude Code or its provider's library reads; VertexKey is what a key
// file of Google Cloud's has, which kamar writes in the account's folder.
const (
	AnthropicKey = "ANTHROPIC_API_KEY"
	BedrockKey   = "AWS_BEARER_TOKEN_BEDROCK"
	AWSKeyID     = "AWS_ACCESS_KEY_ID"
	AWSSecretKey = "AWS_SECRET_ACCESS_KEY"
	VertexKey    = "GOOGLE_CREDENTIALS_JSON"
)

// vertexKeyFile is where the folder of an account on Vertex keeps its key, which Google's library only reads from a
// file.
const vertexKeyFile = "kamar-vertex-key.json"

// SecretNames are the secrets an account of kind may have.
func SecretNames(kind string) []string {
	switch kind {
	case APIKey:
		return []string{AnthropicKey}
	case Bedrock:
		return []string{BedrockKey, AWSKeyID, AWSSecretKey}
	case Vertex:
		return []string{VertexKey}
	}
	return nil
}

var plainName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$`)

// Check says what is wrong with p as kamar.yaml has it, without its secrets.
func (p Paid) Check() error {
	dir, err := Dir(p.Folder)
	if err != nil {
		return err
	}
	if proc.OwnClaudeConfig(dir) {
		return errors.New("~/.claude is Claude Code's own folder: give the account another, such as ~/.claude-api")
	}
	if !slices.Contains(Kinds, p.Kind) {
		return fmt.Errorf("an account paid by use is of kind %s, not %q", strings.Join(Kinds, ", "), p.Kind)
	}
	for _, f := range []struct{ what, value string }{{"region", p.Region}, {"project", p.Project}, {"profile", p.Profile}} {
		if f.value != "" && !plainName.MatchString(f.value) {
			return fmt.Errorf("%q is no %s", f.value, f.what)
		}
	}
	switch {
	case p.Kind != APIKey && p.Region == "":
		return fmt.Errorf("an account on %s needs its region", p.Kind)
	case p.Kind == Vertex && p.Project == "":
		return errors.New("an account on vertex needs its project of Google Cloud")
	}
	return nil
}

// Missing says what p lacks to sign in, empty when it has it all. Bedrock with a profile and Vertex go without a secret
// too: they sign in as the computer does.
func (p Paid) Missing() string {
	switch p.Kind {
	case APIKey:
		if p.Secrets[AnthropicKey] == "" {
			return "its API key"
		}
	case Bedrock:
		if p.Profile == "" && p.Secrets[BedrockKey] == "" && (p.Secrets[AWSKeyID] == "" || p.Secrets[AWSSecretKey] == "") {
			return "its Bedrock API key, an AWS access key with its secret, or an AWS profile"
		}
	case Vertex:
		if key := p.Secrets[VertexKey]; key != "" && !json.Valid([]byte(key)) {
			return "a key of Google Cloud in JSON"
		}
	}
	return ""
}

// env is what the Claude Code of p, in dir, gets besides its folder.
func (p Paid) env(dir string) []string {
	var env []string
	add := func(name, value string) {
		if value != "" {
			env = append(env, name+"="+value)
		}
	}
	switch p.Kind {
	case APIKey:
		add(AnthropicKey, p.Secrets[AnthropicKey])
	case Bedrock:
		add("CLAUDE_CODE_USE_BEDROCK", "1")
		add("AWS_REGION", p.Region)
		// One way to sign in alone, so that none left from before goes over the one the user gave.
		switch {
		case p.Profile != "":
			add("AWS_PROFILE", p.Profile)
		case p.Secrets[BedrockKey] != "":
			add(BedrockKey, p.Secrets[BedrockKey])
		case p.Secrets[AWSKeyID] != "":
			add(AWSKeyID, p.Secrets[AWSKeyID])
			add(AWSSecretKey, p.Secrets[AWSSecretKey])
		}
	case Vertex:
		add("CLAUDE_CODE_USE_VERTEX", "1")
		add("CLOUD_ML_REGION", p.Region)
		add("ANTHROPIC_VERTEX_PROJECT_ID", p.Project)
		if p.Secrets[VertexKey] != "" {
			add("GOOGLE_APPLICATION_CREDENTIALS", filepath.Join(dir, vertexKeyFile))
		}
	}
	return env
}

var (
	paidMu    sync.RWMutex
	paid      = map[string]Paid{}
	sweepKeys sync.Once
	// oldKeys are the folders with a key of Vertex their account no longer has here.
	oldKeys = map[string]bool{}
	// keyLocks let go, by folder, the lock this kamar shares with the others of the computer while it runs with the key
	// of Vertex there, for none to remove it.
	keyLocks = map[string]func(){}
	// hidden are the secrets of every account given here so far, by the name that stands for each: what ran with one may
	// still say it once the account is gone.
	hidden = map[string]string{}
)

// dropKeys removes the keys of Vertex kamar wrote for accounts that no longer have them here, each once nothing runs with
// it, in this kamar or another: Claude Code reads it again as it goes.
func dropKeys() {
	paidMu.Lock()
	defer paidMu.Unlock()
	for dir := range oldKeys {
		if proc.RunsClaude(dir) {
			continue
		}
		if done := keyLocks[dir]; done != nil {
			done()
			delete(keyLocks, dir)
		}
		filelock.Unshared(dir, func() {
			if err := os.Remove(filepath.Join(dir, vertexKeyFile)); err == nil || errors.Is(err, os.ErrNotExist) {
				delete(oldKeys, dir)
			}
		})
	}
}

// LeaveKeys has UsePaid not look, in this process, for the keys a kamar before left: another kamar here may run with them.
func LeaveKeys() { sweepKeys.Do(func() {}) }

// SameDir says a and b are the same folder, as the user writes them.
func SameDir(a, b string) bool {
	if a == b {
		return true
	}
	x, xerr := Dir(a)
	y, yerr := Dir(b)
	return xerr == nil && yerr == nil && x == y
}

// UsePaid has the Claude Code kamar starts here in the folder of each of ps sign in as that account, from the next run
// on, in place of those given before. An account that cannot is left out, and the error says why.
func UsePaid(ps []Paid) error {
	envs, now := map[string][]string{}, map[string]Paid{}
	var errs []error
	paidMu.Lock()
	for _, p := range ps {
		err := p.Check()
		var dir string
		if err == nil {
			dir, _ = Dir(p.Folder)
			if lacks := p.Missing(); lacks != "" {
				// What runs there all the same ends for want of a key, not of a sign-in.
				envs[dir] = nil
				err = errors.New("it has not " + lacks + ": give it in Settings › Computers")
			} else {
				err = p.ready(dir)
			}
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("the Claude account in %s: %w", p.Folder, err))
			continue
		}
		envs[dir], now[dir] = p.env(dir), p
	}
	for dir, p := range paid {
		if p.Secrets[VertexKey] != "" {
			oldKeys[dir] = true
		}
	}
	sweepKeys.Do(func() {
		// The kamar before may have left some.
		if home, err := os.UserHomeDir(); err == nil {
			left, _ := filepath.Glob(filepath.Join(globEscape(home), "*", vertexKeyFile))
			for _, f := range left {
				oldKeys[filepath.Dir(f)] = true
			}
		}
	})
	for dir, p := range now {
		if p.Secrets[VertexKey] != "" {
			delete(oldKeys, dir)
		}
		p.keepHidden()
	}
	paid = now
	proc.SetClaudeAccounts(envs)
	paidMu.Unlock()
	dropKeys()
	return errors.Join(errs...)
}

// Hide is secrets, those of a run by name, with those of the accounts paid by use besides, for all that is kept of the
// run to hide them too: Claude Code has them in its environment, where an agent may print them.
func Hide(secrets map[string]string) map[string]string {
	paidMu.RLock()
	defer paidMu.RUnlock()
	if len(hidden) == 0 {
		return secrets
	}
	out := maps.Clone(hidden)
	maps.Copy(out, secrets)
	return out
}

// keepHidden has Hide give the secrets of p from now on; the caller holds paidMu.
func (p Paid) keepHidden() {
	for name, value := range p.Secrets {
		values := []string{value}
		if name == VertexKey {
			values = append(values, keyLines(value)...)
		}
		for _, v := range values {
			as := name + " of the Claude account"
			for n := 2; hidden[as] != "" && hidden[as] != v; n++ {
				as = fmt.Sprintf("%s of the Claude account, %d", name, n)
			}
			hidden[as] = v
		}
	}
}

// keyLines are the lines of the private key in a key of Google Cloud's, which a log has escaped in more than one way.
func keyLines(key string) []string {
	var k struct {
		PrivateKey string `json:"private_key"`
	}
	if json.Unmarshal([]byte(key), &k) != nil {
		return nil
	}
	var lines []string
	for line := range strings.Lines(k.PrivateKey) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "-----") {
			lines = append(lines, line)
		}
	}
	return lines
}

// ready makes the folder of p, with the key of Vertex in it when it has one; the caller holds paidMu.
func (p Paid) ready(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	key := p.Secrets[VertexKey]
	if p.Kind != Vertex || key == "" {
		return nil
	}
	if keyLocks[dir] == nil {
		// A folder that takes no lock has the account all the same.
		if done, err := filelock.Share(dir); err == nil {
			keyLocks[dir] = done
		}
	}
	path := filepath.Join(dir, vertexKeyFile)
	if had, err := os.ReadFile(path); err == nil && string(had) == key {
		return nil
	}
	if err := os.WriteFile(path+".new", []byte(key), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// paidIn is the account paid by use in dir, of those UsePaid was given.
func paidIn(dir string) (Paid, bool) {
	paidMu.RLock()
	defer paidMu.RUnlock()
	p, ok := paid[filepath.Clean(dir)]
	return p, ok
}

// paidDirs are the folders of the accounts UsePaid was given.
func paidDirs() []string {
	paidMu.RLock()
	defer paidMu.RUnlock()
	dirs := make([]string, 0, len(paid))
	for d := range paid {
		dirs = append(dirs, d)
	}
	slices.Sort(dirs)
	return dirs
}
