import { expect, test } from "vitest";
import { joinArgs, mcpServer, pairsText, parsePairs, retype, rowOf, secretsOf, splitArgs } from "./mcp";

test("headers and env read back as they were written", () => {
  const headers = { Authorization: "Bearer ${ERRORS_TOKEN}", "X-Org": "acme" };
  expect(pairsText(headers, ":")).toBe("Authorization: Bearer ${ERRORS_TOKEN}\nX-Org: acme");
  expect(parsePairs(pairsText(headers, ":"), ":")).toEqual(headers);
  expect(parsePairs("KEY=a=b\n\nno separator\n =x", "=")).toEqual({ KEY: "a=b" });
});

test("a command's arguments keep the spaces quoted in them", () => {
  expect(splitArgs(`--dir "my folder" --flag 'a b' x`)).toEqual(["--dir", "my folder", "--flag", "a b", "x"]);
  expect(joinArgs(["--dir", "my folder", "x"])).toBe(`--dir "my folder" x`);
  expect(splitArgs(joinArgs(["a b", "c"]))).toEqual(["a b", "c"]);
});

test("a row says only what its type uses", () => {
  expect(mcpServer({ name: " errors ", type: "http", target: " https://e.example.com/mcp ", args: "--x", pairs: "Authorization: Bearer ${T}" })).toEqual({
    name: "errors",
    type: "http",
    url: "https://e.example.com/mcp",
    headers: { Authorization: "Bearer ${T}" },
  });
  expect(mcpServer({ name: "docs", type: "stdio", target: "docs-mcp", args: "--read-only", pairs: "KEY=${K}" })).toEqual({
    name: "docs",
    type: "stdio",
    command: "docs-mcp",
    args: ["--read-only"],
    env: { KEY: "${K}" },
  });
  expect(mcpServer({ name: " ", type: "http", target: "", args: "", pairs: "" })).toBe(null);
});

test("a server names its secrets once each", () => {
  expect(secretsOf({ name: "e", type: "http", headers: { A: "${T}", B: "${T}-${ORG}" } })).toEqual(["T", "ORG"]);
  expect(secretsOf({ name: "e", type: "stdio", env: null })).toEqual([]);
});

test("a server read into a row and back stays the same, and changing its type keeps its pairs", () => {
  const http = { name: "errors", type: "http" as const, url: "https://e.example.com/mcp", headers: { Authorization: "Bearer ${T}" } };
  const stdio = { name: "docs", type: "stdio" as const, command: "docs-mcp", args: ["--dir", "a b"], env: { KEY: "${K}" } };
  expect(mcpServer(rowOf(http))).toEqual(http);
  expect(mcpServer(rowOf(stdio))).toEqual(stdio);
  expect(mcpServer(retype(rowOf(http), "stdio"))).toEqual({ name: "errors", type: "stdio", command: "", env: { Authorization: "Bearer ${T}" } });
  expect(rowOf()).toEqual({ name: "", type: "http", target: "", args: "", pairs: "" });
});
