// The variables Claude Code reads to choose the account it bills, the provider it calls (Anthropic's API, Bedrock,
// Vertex, Foundry) or the way it runs. kamar never gives them to an agent's Claude Code, only to the repository's checks
// and setup. internal/proc/account.go holds the same list: the two go together.
const prefixes = ["ANTHROPIC_", "CLAUDE_CODE_", "VERTEX_REGION_"];
const names = ["CLAUDE_CONFIG_DIR", "AWS_BEARER_TOKEN_BEDROCK", "CLOUD_ML_REGION"];

// hiddenFromAgent says whether a secret named so never reaches the agent, as an ANTHROPIC_API_KEY would have it bill
// the API instead of the plan.
export function hiddenFromAgent(name: string): boolean {
  return prefixes.some((p) => name.startsWith(p)) || names.includes(name);
}

// agentName is a name for the same secret that the agent does get: TRIAL_ANTHROPIC_API_KEY for ANTHROPIC_API_KEY.
export function agentName(name: string): string {
  return "TRIAL_" + name;
}
