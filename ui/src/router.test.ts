import { afterEach, expect, test } from "vitest";
import { link, moved, navigate } from "./router";

afterEach(() => history.replaceState(null, "", "/"));

test("the addresses of the web at / open the page that does their work here", () => {
  const at = (to: string) => moved(to);
  expect(at("/metrics")).toBe("/settings/performance");
  expect(at("/agents?agent=task")).toBe("/settings/agents?agent=task");
  expect(at("/releases/next/acme/api")).toBe("/pulls");
  expect(at("/settings/keys#opt-x")).toBe("/settings/github#opt-x");
  expect(at("/tasks?tab=schedules&guard=g1")).toBe("/guards?open=g1");
  expect(at("/tasks?tab=schedules&schedule=s1")).toBe("/schedules?open=s1");
  expect(at("/memory")).toBe("/settings/brain");
  expect(at("/memory/waiting")).toBe("/settings/brain");
  expect(at("/memory/changes/12")).toBe("/settings/brain?view=history&change=12");
  expect(at("/memory?shelf=api&note=projects%2Fapi%2Fa.md")).toBe("/settings/brain?view=notes&note=projects%2Fapi%2Fa.md");
  expect(at("/memory?find=a-note")).toBe("/settings/brain?view=notes&find=a-note");
  for (const same of ["/", "/tasks/1a2b?tab=proofs", "/pulls/acme/api/3", "/settings/brain?view=health"]) expect(at(same)).toBe(same);
});

test("a page of a task opens in the app with its tab, and a file of its evidence straight from kamar", () => {
  expect(link("/tasks/1a2b?tab=proofs").href).toBe("/tasks/1a2b?tab=proofs");
  navigate("/tasks/1a2b?tab=proofs");
  expect(location.pathname + location.search).toBe("/tasks/1a2b?tab=proofs");
  expect(link("/api/tasks/1a2b/evidence/1/page.png")).toEqual({ href: "/api/tasks/1a2b/evidence/1/page.png" });
});

test("the pages of the releases open in the history of the new app", () => {
  localStorage.setItem("kamar.app.new", "on");
  expect(moved("/releases/acme/api/v1.2")).toBe("/tasks?work=release:acme/api@v1.2");
  expect(moved("/releases/next/acme/api")).toBe("/tasks?filter=to_release");
  expect(moved("/releases")).toBe("/tasks");
  localStorage.clear();
});
