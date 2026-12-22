import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test } from "vitest";
import { Findings, verdictText } from "./Findings";

test("a finding marked as not real is crossed out, and one to fix is not", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  document.body.innerHTML = '<div id="root"></div>';
  const root = createRoot(document.getElementById("root")!);
  const findings = ["the first", "the second"].map((problem) => ({ severity: "minor", file: "a.go", line: 1, problem }));
  await act(async () => root.render(<Findings findings={findings as never} task="t1" round={1} actionable running={false} />));
  const crossed = () => [...document.querySelectorAll(".line-through")].map((x) => x.textContent);
  const press = (name: string, i: number) => act(async () => [...document.querySelectorAll("button")].filter((b) => b.textContent!.includes(name))[i].click());
  await press("Fix", 0);
  await press("Not real", 1);
  expect(crossed()).toEqual(["a.go:1 the second"]);
  await press("Not real", 1);
  expect(crossed()).toEqual([]);
  await act(async () => root.unmount());
});

test("a finding a second reading did not confirm says what it was and why it is minor", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  document.body.innerHTML = '<div id="root"></div>';
  const root = createRoot(document.getElementById("root")!);
  const findings = [{ severity: "minor", was: "blocker", unconfirmed: "a.go:3 checks it", file: "a.go", problem: "a nil map" }];
  await act(async () => root.render(<Findings findings={findings} task="t1" round={1} actionable={false} running={false} />));
  expect(document.body.textContent).toContain("Found as «Blocker»; a second reading of the code did not confirm it: a.go:3 checks it");
  await act(async () => root.unmount());
});

test("what the reviewer made of a change counts apart the findings a second reading did not confirm", () => {
  const minor = { severity: "minor", file: "a.go", problem: "a typo" };
  const dropped = { ...minor, was: "blocker", unconfirmed: "a.go:3 checks it" };
  const says = (approved: boolean, findings: object[], report = false) => verdictText({ approved, summary: "", findings: findings as never }, report);
  expect(says(true, [])).toBe("approved the change with no findings");
  expect(says(true, [minor])).toBe("approved the change with 1 minor finding");
  expect(says(true, [dropped])).toBe("approved the change with no open findings · 1 not confirmed");
  expect(says(true, [dropped, minor, dropped], true)).toBe("approved the report with 1 minor finding · 2 not confirmed");
  expect(says(false, [{ ...minor, severity: "major" }, dropped])).toBe("asked for changes · 1 not confirmed");
});

test("a review of only what changed since an approved commit says so, with the commit", () => {
  const review = { approved: true, summary: "", since: "1234567890abcdef" };
  expect(verdictText(review)).toBe("approved the change with no findings · read only what changed since 1234567, which it had approved");
});
