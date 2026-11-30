import { test } from "node:test";
import assert from "node:assert/strict";
import { joinArgs, mcpServer, pairsText, parsePairs, retype, rowOf, secretsOf, splitArgs } from "../src/mcp.ts";

test("headers and env read back as they were written", () => {
  const headers = { Authorization: "Bearer ${ERRORS_TOKEN}", "X-Org": "acme" };
  assert.equal(pairsText(headers, ":"), "Authorization: Bearer ${ERRORS_TOKEN}\nX-Org: acme");
  assert.deepEqual(parsePairs(pairsText(headers, ":"), ":"), headers);
  assert.deepEqual(parsePairs("KEY=a=b\n\nno separator\n =x", "="), { KEY: "a=b" });
});

test("a command's arguments keep the spaces quoted in them", () => {
  assert.deepEqual(splitArgs(`--dir "my folder" --flag 'a b' x`), ["--dir", "my folder", "--flag", "a b", "x"]);
  assert.equal(joinArgs(["--dir", "my folder", "x"]), `--dir "my folder" x`);
  assert.deepEqual(splitArgs(joinArgs(["a b", "c"])), ["a b", "c"]);
});

test("a row says only what its type uses", () => {
  assert.deepEqual(mcpServer({ name: " errors ", type: "http", target: " https://e.example.com/mcp ", args: "--x", pairs: "Authorization: Bearer ${T}" }), {
    name: "errors",
    type: "http",
    url: "https://e.example.com/mcp",
    headers: { Authorization: "Bearer ${T}" },
  });
  assert.deepEqual(mcpServer({ name: "docs", type: "stdio", target: "docs-mcp", args: "--read-only", pairs: "KEY=${K}" }), {
    name: "docs",
    type: "stdio",
    command: "docs-mcp",
    args: ["--read-only"],
    env: { KEY: "${K}" },
  });
  assert.equal(mcpServer({ name: " ", type: "http", target: "", args: "", pairs: "" }), null);
});

test("a server names its secrets once each", () => {
  assert.deepEqual(secretsOf({ name: "e", type: "http", headers: { A: "${T}", B: "${T}-${ORG}" } }), ["T", "ORG"]);
  assert.deepEqual(secretsOf({ name: "e", type: "stdio", env: null }), []);
});

test("a server read into a row and back stays the same, and changing its type keeps its pairs", () => {
  const http = { name: "errors", type: "http" as const, url: "https://e.example.com/mcp", headers: { Authorization: "Bearer ${T}" } };
  const stdio = { name: "docs", type: "stdio" as const, command: "docs-mcp", args: ["--dir", "a b"], env: { KEY: "${K}" } };
  assert.deepEqual(mcpServer(rowOf(http)), http);
  assert.deepEqual(mcpServer(rowOf(stdio)), stdio);
  assert.deepEqual(mcpServer(retype(rowOf(http), "stdio")), { name: "errors", type: "stdio", command: "", env: { Authorization: "Bearer ${T}" } });
  assert.deepEqual(rowOf(), { name: "", type: "http", target: "", args: "", pairs: "" });
});
