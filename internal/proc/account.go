package proc

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// claudeAccountPrefixes and claudeAccountNames are the variables Claude Code reads to choose the account it bills, the
// provider it calls (Anthropic's API, Bedrock, Vertex, Foundry) or the way it runs. ui/src/work/claudeenv.ts holds the same
// list, to warn of a secret named so: the two go together.
var (
	claudeAccountPrefixes = []string{"ANTHROPIC_", "CLAUDE_CODE_", "VERTEX_REGION_"}
	claudeAccountNames    = []string{"CLAUDE_CONFIG_DIR", "AWS_BEARER_TOKEN_BEDROCK", "CLOUD_ML_REGION"}
)

// ClaudeAccountVar says whether an environment variable would change the account or the mode of the Claude Code an
// agent runs in, as an ANTHROPIC_API_KEY in a repository's secrets would have it bill the API instead of the plan.
func ClaudeAccountVar(name string) bool {
	for _, p := range claudeAccountPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	for _, n := range claudeAccountNames {
		if name == n {
			return true
		}
	}
	return false
}

// WithoutClaudeAccount is env, as NAME=value lines, without the variables ClaudeAccountVar names: what an agent's
// Claude Code gets of the environment its run is given, the repository's secrets among it. Gates and setups get env
// whole. The account Claude Code runs with is kamar's own, the one ClaudeEnv gives it; an account the user chooses
// for the agents goes there too, never through env.
func WithoutClaudeAccount(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if !ClaudeAccountVar(name) {
			out = append(out, kv)
		}
	}
	return out
}

// The variables of the accounts that are no subscription, such as an API key, by the folder of each.
var (
	paidMu   sync.RWMutex
	paidEnvs = map[string][]string{}
)

// SetClaudeAccounts has every Claude Code kamar starts from now on with the configuration in one of these folders get
// the variables of its account too, as NAME=value lines: an API key, or the provider that bills it. It takes the place
// of those set before.
func SetClaudeAccounts(envs map[string][]string) {
	paidMu.Lock()
	defer paidMu.Unlock()
	paidEnvs = make(map[string][]string, len(envs))
	for dir, env := range envs {
		paidEnvs[filepath.Clean(dir)] = slices.Clone(env)
	}
}

// accountEnv is what the account in dir adds to the environment of its Claude Code; nothing for a subscription, whose
// login is in the folder.
func accountEnv(dir string) []string {
	paidMu.RLock()
	defer paidMu.RUnlock()
	return slices.Clone(paidEnvs[filepath.Clean(dir)])
}

// PaidByUse says whether folder, as ClaudeFolder gives it, is that of an account SetClaudeAccounts was given.
func PaidByUse(folder string) bool {
	paidMu.RLock()
	defer paidMu.RUnlock()
	for dir := range paidEnvs {
		if Fold(dir) == folder {
			return true
		}
	}
	return false
}

// claudeRuns are how many Claude Code kamar runs with the configuration in each folder, as Fold gives it.
var claudeRuns = map[string]int{}

// ClaudeRuns says a Claude Code runs with the configuration in folder, as ClaudeFolder gives it, until ended is called.
func ClaudeRuns(folder string) (ended func()) {
	paidMu.Lock()
	defer paidMu.Unlock()
	claudeRuns[folder]++
	return sync.OnceFunc(func() {
		paidMu.Lock()
		defer paidMu.Unlock()
		if claudeRuns[folder]--; claudeRuns[folder] == 0 {
			delete(claudeRuns, folder)
		}
	})
}

// RunsClaude says whether some Claude Code of kamar's runs with the configuration in dir.
func RunsClaude(dir string) bool {
	paidMu.RLock()
	defer paidMu.RUnlock()
	return claudeRuns[Fold(filepath.Clean(dir))] > 0
}

// The variables of the clouds that would change whose account a Claude Code on Bedrock or Vertex signs its calls with.
var (
	awsRegionNames     = []string{"AWS_REGION", "AWS_DEFAULT_REGION"}
	awsCredentialNames = []string{"AWS_PROFILE", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN"}
	googleNames        = []string{"GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_CLOUD_PROJECT", "GCLOUD_PROJECT"}
)

// RunEnvFor is WithoutClaudeAccount for a Claude Code with the configuration in dir, the one kamar's tasks run with when
// empty: a run's environment never changes the account's own variables either, as a repository's AWS_ACCESS_KEY_ID would
// for an account on Bedrock.
func RunEnvFor(dir string, env []string) []string {
	if dir == "" {
		dir = ownClaudeDir()
	}
	var taken []string
	for _, kv := range accountEnv(dir) {
		name, _, _ := strings.Cut(kv, "=")
		taken = append(taken, name)
	}
	switch {
	case slices.Contains(taken, "CLAUDE_CODE_USE_BEDROCK"):
		taken = append(taken, awsRegionNames...)
		// The key of Bedrock goes before any other credential, so the repository keeps its own.
		if !slices.Contains(taken, "AWS_BEARER_TOKEN_BEDROCK") {
			taken = append(taken, awsCredentialNames...)
		}
	case slices.Contains(taken, "CLAUDE_CODE_USE_VERTEX"):
		taken = append(taken, googleNames...)
	}
	return slices.DeleteFunc(WithoutClaudeAccount(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(taken, name)
	})
}
