import { expect, test } from "vitest";
import { countText, unconfirmed } from "./Findings";

const minor = { severity: "minor", file: "a.go", problem: "a typo" };
const dropped = { ...minor, was: "blocker", unconfirmed: "a.go:3 checks it" };

test("a finding a second reading did not confirm says what it was and why it is minor", () => {
  expect(unconfirmed(dropped as never)).toBe("Found as «Blocker»; a second reading of the code did not confirm it: a.go:3 checks it");
});

test("the count of a review's findings has apart those a second reading did not confirm", () => {
  const says = (findings: object[]) => countText(findings as never);
  expect(says([])).toBe("");
  expect(says([minor])).toBe("1 finding unresolved");
  expect(says([dropped])).toBe("1 not confirmed");
  expect(says([dropped, minor, dropped])).toBe("1 finding unresolved · 2 not confirmed");
});
