import { expect, test } from "vitest";
import { joinArgs, parsePairs, splitArgs } from "./mcp";

test("headers and env are read as they were written", () => {
  expect(parsePairs("Authorization: Bearer ${ERRORS_TOKEN}\nX-Org: acme", ":")).toEqual({ Authorization: "Bearer ${ERRORS_TOKEN}", "X-Org": "acme" });
  expect(parsePairs("KEY=a=b\n\nno separator\n =x", "=")).toEqual({ KEY: "a=b" });
});

test("a command's arguments keep the spaces quoted in them", () => {
  expect(splitArgs(`--dir "my folder" --flag 'a b' x`)).toEqual(["--dir", "my folder", "--flag", "a b", "x"]);
  expect(joinArgs(["--dir", "my folder", "x"])).toBe(`--dir "my folder" x`);
  expect(splitArgs(joinArgs(["a b", "c"]))).toEqual(["a b", "c"]);
});
