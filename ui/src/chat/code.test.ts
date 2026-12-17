// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { createElement } from "react";
import { expect, test } from "vitest";
import { codeOf, fenceLanguage, fenceTitle } from "./code";

test("a fence says its language and its file", () => {
  expect(fenceLanguage("hljs language-go")).toBe("go");
  expect(fenceLanguage(undefined)).toBe("text");
  expect(fenceTitle('title="cmd/a.go" {1,2}')).toBe("cmd/a.go");
  expect(fenceTitle("filename=b.ts")).toBe("b.ts");
  expect(fenceTitle("{1} src/c.tsx")).toBe("src/c.tsx");
  expect(fenceTitle("showLineNumbers")).toBe("");
});

test("only a block with code alone is a code block", () => {
  const code = createElement("code", { className: "language-sh" }, "ls", " -l\n");
  expect(codeOf(code)).toEqual({ code: "ls -l\n", language: "sh", title: "" });
  expect(codeOf([code, "more"])).toBeNull();
  expect(codeOf("text")).toBeNull();
});
