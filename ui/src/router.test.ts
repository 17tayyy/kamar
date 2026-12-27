import { afterEach, expect, test } from "vitest";
import { link, moved, navigate } from "./router";
import { notePath } from "./work/notes";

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
  // A name keeps every sign it has, and only next is the one that is not out.
  expect(moved("/releases/acme/api/v1.0+b1")).toBe("/tasks?work=release:acme/api@v1.0%2Bb1");
  expect(moved("/releases/acme/api/v1.0%2Bb1")).toBe("/tasks?work=release:acme/api@v1.0%2Bb1");
  expect(moved("/releases/acme/api/%239")).toBe("/tasks?work=release:acme/api@%239");
  expect(moved("/releases/acme/api/100%")).toBe("/tasks?work=release:acme/api@100%25");
  expect(moved("/releases/nextcloud/server/v1")).toBe("/tasks?work=release:nextcloud/server@v1");
  expect(moved("/releases")).toBe("/tasks");
  localStorage.clear();
});

test("the notes of the brain open in the page each app has for them", () => {
  const all = [
    // The address, where the app of before opens it, and where the new one does.
    ["/brain", "/settings/brain", "/brain"],
    ["/brain?q=the+cart&kind=how", "/settings/brain?view=notes&find=the%20cart", "/brain?q=the+cart&kind=how"],
    ["/brain?work=note:me/a.md", "/settings/brain?view=notes&note=me%2Fa.md", "/brain?work=note:me/a.md"],
    // How the notes serve is a tab of the performance there, and lists of the page here.
    ["/settings/performance?tab=notes", "/settings/performance?tab=notes", "/brain?by=useful"],
    ["/metrics?tab=notes", "/settings/performance?tab=notes", "/brain?by=useful"],
    ["/brain?by=useful", "/settings/performance?tab=notes", "/brain?by=useful"],
    ["/brain?by=failing&kind=pitfall", "/settings/performance?tab=notes", "/brain?by=failing&kind=pitfall"],
    ["/settings/performance?tab=weeks", "/settings/performance?tab=weeks", "/settings/performance?tab=weeks"],
    ["/brain?work=note:a-note", "/settings/brain?view=notes&find=a-note", "/brain?work=note:a-note"],
    ["/settings/brain", "/settings/brain", "/brain"],
    ["/settings/brain?view=health", "/settings/brain?view=health", "/brain?view=health"],
    ["/brain?view=health", "/settings/brain?view=health", "/brain?view=health"],
    ["/settings/brain?view=history&change=12", "/settings/brain?view=history&change=12", "/brain?view=changes&work=note:change:12&change=12"],
    ["/settings/brain?view=history", "/settings/brain?view=history", "/brain?view=changes"],
    ["/brain?view=changes&kind=how", "/settings/brain?view=history", "/brain?view=changes&kind=how"],
    ["/brain?view=changes&work=note:me/a.md&change=12", "/settings/brain?view=history&change=12", "/brain?view=changes&work=note:me/a.md&change=12"],
    ["/settings/brain?view=notes", "/settings/brain?view=notes", "/brain"],
    ["/settings/brain?view=notes&note=me%2Fa.md", "/settings/brain?view=notes&note=me%2Fa.md", "/brain?work=note:me/a.md"],
    ["/settings/brain?view=notes&find=a-note", "/settings/brain?view=notes&find=a-note", "/brain?work=note:a-note"],
    ["/memory", "/settings/brain", "/brain"],
    ["/memory/waiting", "/settings/brain", "/brain"],
    ["/memory?shelf=api&note=me%2Fa.md", "/settings/brain?view=notes&note=me%2Fa.md", "/brain?work=note:me/a.md"],
    ["/memory?find=a-note", "/settings/brain?view=notes&find=a-note", "/brain?work=note:a-note"],
    ["/memory/changes/12", "/settings/brain?view=history&change=12", "/brain?view=changes&work=note:change:12&change=12"],
    ["/memory/history", "/settings/brain?view=history", "/brain?view=changes"],
    ["/memory/changes", "/settings/brain", "/brain?view=changes"],
    ["/memory/week", "/settings/brain?view=health", "/brain?view=health"],
    ["/memory/skills", "/settings/brain?view=health", "/brain?view=health"],
    ["/memory/corrections", "/settings/brain?view=health", "/brain?view=health"],
  ];
  for (const [address, before] of all) expect(moved(address), address).toBe(before);
  localStorage.setItem("kamar.app.new", "on");
  for (const [address, , now] of all) expect(moved(address), address).toBe(now);
  // The links of the search, the chat and the performance.
  expect(notePath("me/a.md")).toBe("/brain?work=note:me/a.md");
  localStorage.clear();
  expect(notePath("me/a.md")).toBe("/settings/brain?view=notes&note=me%2Fa.md");
});
