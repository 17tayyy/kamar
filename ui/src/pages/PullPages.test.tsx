import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

// What kamar answers, by address, and what the pages sent it; a number is the status of a failure.
let answers: (path: string, sent?: any) => unknown;
let sent: [string, unknown][];
let root: Root;
let live: typeof import("~/data/api");
let pages: {
  PullsPage: () => React.ReactNode;
  PullPage: (p: { repo: string; number: string }) => React.ReactNode;
  ReviewPage: () => React.ReactNode;
};

const now = () => new Date().toISOString();
const line = (n: number, more = {}) => ({
  pull: "acme/api#" + n,
  title: "Pull " + n,
  author: "ana",
  state: "open",
  created: now(),
  url: "https://github.com/acme/api/pull/" + n,
  head_sha: "sha" + n,
  files: 1,
  additions: 10,
  deletions: 2,
  brief_status: "fresh",
  ...more,
});
const brief = { summary: "It greets.", why: "Asked.", read_commit: "abcdef123", decisions: [{ what: "Greets in capitals" }], check: ["The greeting"] };
const view = (more = {}) => ({
  ...line(8),
  body: "",
  head: "greet",
  base: "main",
  files_touched: [{ path: "a/b.go", status: "modified", additions: 10, deletions: 2 }],
  brief,
  ...more,
});
const activity = {
  state: { body: "", draft: false, state: "open", merged: false, mergeable: true, mergeable_state: "clean", head_sha: "sha8" },
  checks: [],
  reviews: [],
  comments: [],
  line_comments: [],
};
const question = (answer?: object) => ({
  id: "q1",
  decision: { what: "Greets in capitals", instead: "small letters" },
  ask: { question: "Greets in capitals", options: [{ do: "keep" }, { do: "change" }, { do: "talk" }], recommended: 1 },
  answer,
});
const questions = (answer?: object) => ({
  pull: "acme/api#8",
  repo: "acme/api",
  number: 8,
  title: "Pull 8",
  author: "ana",
  updated: now(),
  public: false,
  questions: [question(answer)],
});

const inbox = (path: string): unknown => {
  if (path.startsWith("/status")) return { repos: [{ repo: "acme/api" }], running: [], waiting_for_user: [], ended_last_day: [], pending_merge: { newest: [] } };
  if (path.startsWith("/happened")) return { tasks_ended: [], releases: [] };
  return path === "/inbox/marks" ? { read: [], gone: [] } : [];
};

beforeEach(async () => {
  vi.resetModules();
  vi.useFakeTimers();
  localStorage.clear();
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const watcher = class {
    observe() {}
    disconnect() {}
  };
  vi.stubGlobal("IntersectionObserver", watcher);
  vi.stubGlobal("ResizeObserver", watcher);
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  sent = [];
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    const body = init?.body ? JSON.parse(init.body as string) : undefined;
    if (body) sent.push([path, body]);
    const said = await answers(path, body);
    return new Response(JSON.stringify(typeof said === "number" ? { error: "bad gateway" } : (said ?? [])), { status: typeof said === "number" ? said : 200 });
  });
  document.body.innerHTML = '<div id="root"></div>';
  live = await import("~/data/api");
  pages = { ...(await import("./PullsPage")), ...(await import("./PullPage")), ...(await import("./ReviewPage")) };
  root = createRoot(document.getElementById("root")!);
});
afterEach(async () => {
  await act(async () => root.unmount());
  history.replaceState(null, "", "/");
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const wait = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
const show = async (page: React.ReactNode) => {
  await act(async () => root.render(page));
  await wait(100);
};
const says = () => document.body.textContent!;
const button = (name: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.includes(name));
const press = async (name: string) => {
  await act(async () => button(name)!.click());
  await wait(0);
};
const key = (k: string) => act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
const groups = () =>
  [...document.querySelectorAll("section[aria-label]")].map((s) => s.getAttribute("aria-label") + ": " + [...s.querySelectorAll("a")].map((a) => a.getAttribute("href")).join(" "));

test("the pull requests go by who acts next, and the tabs ask kamar for those in a state", async () => {
  const all = [line(1), line(2, { overlaps_with: [1] }), line(3, { state: "draft", task: "t1" }), line(4, { state: "merged", merged: now() })];
  answers = (path) => (path.includes("state=merged") ? [all[3]] : all);
  history.replaceState(null, "", "/pulls");
  await show(<pages.PullsPage />);
  expect(groups()).toHaveLength(4);
  expect(groups()[0]).toContain("/pulls/acme/api/1");
  expect(groups()[1]).toContain("/pulls/acme/api/2");
  await press("Merged");
  await wait(200);
  expect(location.search).toBe("?state=merged");
  expect(groups()).toEqual(["acme/api: /pulls/acme/api/4"]);
});

test("J and K move the focus down and up the list of pull requests, unless the user types", async () => {
  Element.prototype.scrollIntoView = () => {};
  answers = () => [line(1), line(2, { overlaps_with: [1] })];
  history.replaceState(null, "", "/pulls");
  await show(<pages.PullsPage />);
  const focused = () => document.activeElement!.getAttribute("href");
  const visited = [];
  for (const k of ["j", "j", "j", "k"]) {
    await key(k);
    visited.push(focused());
  }
  expect(visited).toEqual(["/pulls/acme/api/1", "/pulls/acme/api/2", "/pulls/acme/api/2", "/pulls/acme/api/1"]);
  await act(async () => document.querySelector<HTMLElement>('button[aria-label="Filter"]')!.click());
  const box = document.querySelector<HTMLInputElement>('input[type="search"]')!;
  box.focus();
  await act(async () => void box.dispatchEvent(new KeyboardEvent("keydown", { key: "j", bubbles: true })));
  expect(document.activeElement).toBe(box);
});

test("a decision of a pull request is answered with a button, and what came of it stays in sight", async () => {
  let answer: object | undefined;
  answers = (path, body) => {
    if (path.endsWith("/decisions/q1") && body) answer = { choice: "change", draft: "Use small letters" };
    if (path.endsWith("/decisions")) return questions(answer);
    if (path.endsWith("/activity")) return activity;
    return view();
  };
  history.replaceState(null, "", "/pulls/acme/api/8");
  await show(<pages.PullPage number="8" repo="acme/api" />);
  await wait(500);
  await press("Change it to small letters");
  expect(sent).toEqual([]);
  await wait(8_000);
  expect(sent).toEqual([["/pulls/acme/api/8/decisions/q1", { option: 2 }]]);
  expect(document.querySelector("textarea")!.value).toBe("Use small letters");
  answer = { ...answer, posted: "https://github.com/acme/api/pull/8#c1" };
  await act(async () => live.changed());
  await wait(3_000);
  expect(says()).toContain("Use small letters");
});

test("a merge shows on the page as it is asked, and goes back when kamar does not take it", async () => {
  let give!: (said: unknown) => void;
  answers = (path) => {
    if (path.endsWith("/act")) return new Promise((r) => (give = r));
    if (path.endsWith("/activity")) return activity;
    return path.endsWith("/decisions") ? { ...questions(), questions: [] } : view();
  };
  history.replaceState(null, "", "/pulls/acme/api/8");
  await show(<pages.PullPage number="8" repo="acme/api" />);
  await wait(500);
  await press("Squash");
  expect(sent).toEqual([]);
  await act(async () => [...document.querySelectorAll<HTMLButtonElement>("aside button")][0].click());
  expect(sent).toEqual([["/pulls/acme/api/8/act", { action: "merge", method: "squash", sha: "sha8" }]]);
  expect(document.querySelector("dl")!.textContent).toContain("Merged");
  await act(async () => give(502));
  expect(document.querySelector("dl")!.textContent).not.toContain("Merged");
  expect(says()).toContain("Squash");
});

const decision = (n: number, options: object[]) => ({
  items: [`pull:acme/api#${n}:10:2:open`],
  title: "Decide " + n,
  summary: "",
  why: "",
  unasked: "",
  facts: [],
  question: "",
  options,
  recommended: 1,
});
const options = [
  { label: "Merge it", effect: "", does: "merge" },
  { label: "Ask for changes", effect: "", does: "changes" },
];

test("the review takes a decision with a key, moves on, and gives it back when it is undone", async () => {
  answers = (path) => {
    if (path === "/inbox/review") return { state: "ready", key: "k1", review: { decisions: [decision(1, options), decision(2, options)], aside: [], written: now() } };
    return path.startsWith("/pulls?state=open") ? [line(1), line(2)] : inbox(path);
  };
  await show(<pages.ReviewPage />);
  await wait(500);
  const title = () => document.querySelector("article h2")!.textContent;
  expect(title()).toBe("Decide 1");
  sent = [];
  await key("1");
  expect(title()).toBe("Decide 2");
  const { Toaster } = await import("~/components/Toast");
  await show(
    <>
      <pages.ReviewPage />
      <Toaster />
    </>,
  );
  await key("z");
  await wait(8_000);
  expect(sent.filter(([p]) => p.endsWith("/act"))).toEqual([]);
  expect(JSON.parse(localStorage.getItem("kamar:review:k1")!).outcomes).toEqual({});
});

// reopen opens the review as a page of its own, as the browser does once it was closed.
const reopen = async () => {
  await act(async () => root.unmount());
  vi.resetModules();
  pages = { ...pages, ...(await import("./ReviewPage")) };
  root = createRoot(document.getElementById("root")!);
  await show(<pages.ReviewPage />);
  await wait(500);
};

test("a batch sent as the page closes counts as merged only once the inbox shows it", async () => {
  let open = [line(1), line(2), line(3)];
  const batch = { ...decision(1, options), title: "Decide both", items: [1, 2].map((n) => `pull:acme/api#${n}:10:2:open`) };
  let gone = false;
  answers = (path) => {
    if (path === "/inbox/review") return { state: "ready", key: "k1", review: { decisions: [batch, decision(3, options)], aside: [], written: now() } };
    // The page is not there to hear how the merges went.
    if (path.endsWith("/act") && !gone) return new Promise(() => {});
    return path.startsWith("/pulls?state=open") ? open : inbox(path);
  };
  const title = () => document.querySelector("article h2")!.textContent;
  await reopen();
  sent = [];
  await key("1");
  await act(async () => void window.dispatchEvent(new Event("pagehide")));
  expect(sent.map(([p]) => p).filter((p) => p.endsWith("/act"))).toEqual(["/pulls/acme/api/1/act", "/pulls/acme/api/2/act"]);

  // The second did not merge: the batch waits again, and only what is left of it is merged.
  gone = true;
  open = [line(2), line(3)];
  await reopen();
  expect(title()).toBe("Decide both");
  expect(document.querySelector("aside")!.textContent).not.toMatch(/Merged/);
  sent = [];
  await key("1");
  await wait(6_000);
  expect(sent.map(([p]) => p).filter((p) => p.endsWith("/act"))).toEqual(["/pulls/acme/api/2/act"]);

  // Sent again as the page closes, and merged this time.
  gone = false;
  open = [line(3)];
  const kept = JSON.parse(localStorage.getItem("kamar:review:k1")!);
  for (const o of Object.values<{ sent?: string[] }>(kept.outcomes)) o.sent = [];
  localStorage.setItem("kamar:review:k1", JSON.stringify(kept));
  await reopen();
  expect(title()).toBe("Decide 3");
  expect(document.querySelector("aside")!.textContent).toMatch(/Merged/);
});

test("a decision sent as the page closes is not done by an answer or a draft of before", async () => {
  const on = (n: number, id: string, a: object) => ({ ...questions(), pull: "acme/api#" + n, number: n, questions: [{ ...question(a), id }] });
  let decided = [on(8, "q1", { choice: "talk", at: "2026-12-01T09:00:00Z" }), on(1, "changes-1", { choice: "change", draft: "Shorter", at: "2026-12-01T09:00:00Z" })];
  const talk = { ...decision(8, options), items: ["decisions:acme/api#8:q1"] };
  answers = (path) => {
    if (path === "/inbox/review") return { state: "ready", key: "k1", review: { decisions: [talk, decision(1, options)], aside: [], written: now() } };
    // The page is not there to hear what came of it.
    if (path.endsWith("/decisions/q1") || path.endsWith("/changes")) return new Promise(() => {});
    if (path === "/decisions") return decided;
    return path.startsWith("/pulls?state=open") ? [line(1)] : inbox(path);
  };
  const title = () => document.querySelector("article h2")?.textContent;
  await reopen();
  expect(title()).toBe("Greets in capitals");
  sent = [];
  await key("2");
  expect(title()).toBe("Decide 1");
  await press("Ask for changes");
  await press("Keep the draft");
  await act(async () => void window.dispatchEvent(new Event("pagehide")));
  expect(sent).toEqual([
    ["/pulls/acme/api/8/decisions/q1", { option: 2 }],
    ["/pulls/acme/api/1/changes", { body: "Shorter" }],
  ]);

  // Kamar took neither: both wait again.
  await reopen();
  expect(says()).toContain("0 of 2 decided");

  // It took both, and the inbox has the new ones.
  decided = [
    on(8, "q1", { choice: "change", draft: "Small letters", at: "2026-12-01T10:00:00Z" }),
    on(1, "changes-2", { choice: "change", draft: "Shorter", at: "2026-12-01T10:00:00Z" }),
  ];
  await reopen();
  expect(says()).toContain("2 of 2 decided");
});

test("what was written in the review is back in its box when kamar does not take it, also once the user left", async () => {
  answers = (path) => {
    if (path === "/inbox/review") return { state: "ready", key: "k1", review: { decisions: [decision(1, options), decision(2, options)], aside: [], written: now() } };
    if (path.endsWith("/changes")) return 502;
    return path.startsWith("/pulls?state=open") ? [line(1), line(2)] : inbox(path);
  };
  await show(<pages.ReviewPage />);
  await wait(500);
  await press("Ask for changes");
  const box = () => document.querySelector("textarea")!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(box(), "Add a test");
    box().dispatchEvent(new Event("input", { bubbles: true }));
  });
  await press("Keep the draft");
  expect(document.querySelector("article h2")!.textContent).toBe("Decide 2");
  await show(null);
  await wait(8_000);
  expect(sent.filter(([p]) => p.endsWith("/changes"))).toEqual([["/pulls/acme/api/1/changes", { body: "Add a test" }]]);
  await show(<pages.ReviewPage />);
  await wait(500);
  expect(document.querySelector("article h2")!.textContent).toBe("Decide 1");
  await press("Ask for changes");
  expect(box().value).toBe("Add a test");
});

test("Escape leaves the review, though the app listens for it too, and is left to a dialog that is open", async () => {
  answers = (path) => (path === "/inbox/review" ? { state: "ready", key: "k1", review: { decisions: [decision(1, options)], aside: [], written: now() } } : inbox(path));
  const { useShortcuts } = await import("~/lib/keyboard");
  function Shell({ dialog }: { dialog: boolean }) {
    useShortcuts([{ keys: "escape", run: () => {} }]);
    return (
      <>
        <pages.ReviewPage />
        {dialog && <div role="dialog" />}
      </>
    );
  }
  history.replaceState(null, "", "/review");
  await show(<Shell dialog />);
  await key("Escape");
  expect(location.pathname).toBe("/review");
  await show(<Shell dialog={false} />);
  await key("Escape");
  expect(location.pathname).toBe("/");
});

test("the review says what each thing of it is, also a task that waits for an OK to start", async () => {
  const task = { id: "t9", state: "queued", task: "Look at the dependencies", repo: "acme/api", created: now(), scheduled: { id: "s1", name: "Weekly look" } };
  answers = (path) => {
    if (path === "/inbox/review")
      return { state: "ready", key: "k1", review: { decisions: [{ ...decision(1, options), items: ["scheduled:t9"] }, decision(2, options)], aside: [], written: now() } };
    if (path.startsWith("/status")) return { ...(inbox(path) as object), asking_ok: [task] };
    return path.startsWith("/pulls?state=open") ? [line(2)] : inbox(path);
  };
  await show(<pages.ReviewPage />);
  await wait(500);
  expect(document.querySelector("article")!.textContent).toContain("A task to start · api");
});
