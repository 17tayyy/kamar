import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test } from "vitest";
import { Findings } from "./Findings";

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
