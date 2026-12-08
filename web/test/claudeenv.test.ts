import assert from "node:assert/strict";
import { test } from "node:test";
import { agentName, hiddenFromAgent } from "../src/claudeenv.ts";

test("the secrets that would change the account of the agent's Claude Code never reach it", () => {
  for (const name of [
    "ANTHROPIC_API_KEY",
    "ANTHROPIC_BASE_URL",
    "CLAUDE_CODE_USE_BEDROCK",
    "CLAUDE_CODE_USE_VERTEX",
    "CLAUDE_CONFIG_DIR",
    "AWS_BEARER_TOKEN_BEDROCK",
    "CLOUD_ML_REGION",
    "VERTEX_REGION_CLAUDE_4_0_OPUS",
  ]) {
    assert.ok(hiddenFromAgent(name), name);
  }
  for (const name of ["STRIPE_KEY", "TRIAL_ANTHROPIC_API_KEY", "AWS_ACCESS_KEY_ID", "CLAUDE", "MY_ANTHROPIC_KEY"]) {
    assert.ok(!hiddenFromAgent(name), name);
  }
});

test("the name it proposes instead does reach the agent", () => {
  assert.equal(agentName("ANTHROPIC_API_KEY"), "TRIAL_ANTHROPIC_API_KEY");
  assert.ok(!hiddenFromAgent(agentName("CLAUDE_CODE_USE_BEDROCK")));
});
