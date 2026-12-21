package proc

import "strings"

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
