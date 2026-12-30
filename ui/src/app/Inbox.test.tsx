import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Board, BoardResolved, BoardWait } from "~/data/board";
import { endTimers } from "./endTimers";

type Root = import("react-dom/client").Root;

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const shop = { repo: "acme/shop", project: "shop", machine: "server" };
const blog = { repo: "acme/blog", project: "blog", machine: "desk" };
const frame = {
  projects: [
    { name: "shop", repos: ["acme/shop"], running: 1 },
    { name: "blog", repos: ["acme/blog"], running: 0 },
  ],
  waiting: 5,
  pulls: 1,
  computers: [{ name: "", online: true, slots: 2, running: 1 }],
  accounts: [],
};
const pull = {
  pull: "acme/shop#214",
  number: 214,
  url: "https://github.com/acme/shop/pull/214",
  author: "ana",
  state: "open",
  additions: 240,
  deletions: 20,
  head_sha: "abc",
  counts: true,
  rounds: 2,
};
const asks: BoardWait = { ...shop, key: "ask:w1", kind: "question", task: "w1", title: "Waiting list", question: "Who hears `first`?", since: ago(24), options: [] };
const merges: BoardWait = { ...shop, key: "pull:214", kind: "pull", task: "p1", title: "The cart stays", since: ago(5), pull };
const board: Board = {
  ideas: [],
  issues: [],
  working: [{ ...shop, task: "r1", title: "Search with typos", state: "running", phase: "work", since: ago(18), additions: 1, deletions: 0 }],
  waiting: [asks, merges, { ...blog, key: "proposal:x1", kind: "proposal", title: "Issues of the week", proposal: "x1", since: ago(60) }],
  ended: [
    { ...shop, task: "e1", title: "One PDF a quarter", kind: "production", state: "done", ended: ago(0) },
    { ...blog, task: "e2", title: "Stock from the warehouse", kind: "failed", state: "failed", ended: ago(4_000), why: "It reads 100 an hour", can_go_on: true },
  ],
  resolved: [
    { title: "New colors", project: "blog", task: "w9", how: "answered", at: ago(0) },
    { title: "The old menu", project: "shop", pull: "acme/shop#12", how: "merged", at: ago(0) },
    { title: "Issues of today", project: "shop", proposal: "x0", how: "approved", at: ago(0) },
  ],
  ended_yesterday: 0,
  github: { state: "ok" },
  linear: { state: "none" },
};

let sent: { path: string; body: unknown }[];
let answers: Record<string, unknown>;
let refuse: string;
let held: Promise<void> | undefined;
let phone: boolean;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

endTimers();
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  [sent, refuse, held, phone] = [[], "", undefined, false];
  answers = { "/me": {}, "/frame": frame, "/board": board, "/machines": [] };
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: phone && query.includes("820"), addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    if (init?.method === "POST") {
      if (path === "/presence") return Response.json({});
      sent.push({ path, body: JSON.parse(String(init.body)) });
      await held;
      return refuse ? Response.json({ error: refuse }, { status: 400 }) : Response.json({});
    }
    return answers[path] ? Response.json(answers[path]) : new Promise(() => {});
  });
  history.replaceState(null, "", "/");
});

afterEach(async () => {
  vi.useRealTimers();
  if (root) await act(async () => root!.unmount());
  root = undefined;
  box?.remove();
  vi.unstubAllGlobals();
});

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open(address = "/") {
  history.replaceState(null, "", address);
  vi.resetModules();
  act = (await import("react")).act;
  const { createRoot } = await import("react-dom/client");
  const { NewShell } = await import("./NewShell");
  const { TooltipProvider } = await import("~/components/ui/tooltip");
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () =>
    root!.render(
      <TooltipProvider>
        <NewShell />
      </TooltipProvider>,
    ),
  );
  await settle();
}

const $ = (selector: string) => document.querySelector<HTMLElement>(selector);
const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)];
// rows are those that wait: one that has just left is on its way out of the list.
const rows = () => all("[data-inbox] [data-card]").flatMap((c) => (c.closest("[data-out]") ? [] : [c.dataset.card]));
const row = (id: string) => $(`[data-inbox] [data-card="${id}"]`)!;
const panel = () => $('[data-panel="work"]');
const opened = () => panel()?.dataset.work;
const key = (k: string) => act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
// reload is the page opened again at an address.
async function reload(address: string) {
  await act(async () => root!.unmount());
  box.remove();
  await open(address);
}
const at = () => location.pathname + location.search;
const click = async (el: Element | null | undefined) => {
  await act(async () => (el as HTMLElement).click());
  await settle();
};
const inBar = (page: string) => $(`[data-page="${page}"]`)!.textContent;
const alerts = () =>
  all('[role="alert"]')
    .map((a) => a.textContent)
    .join(" ");
const menuOf = async (id: string) => {
  await act(async () => void row(id).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  return all("[data-does]").map((b) => b.dataset.does);
};
const choose = async (id: string, does: string) => {
  await menuOf(id);
  await click($(`[data-does="${does}"]`));
};
const hold = () => {
  let answer = () => {};
  held = new Promise((done) => (answer = done));
  return () => act(async () => answer());
};

test("what a pull request has to decide while its task goes on is a question, and not one to merge", async () => {
  const decisions = {
    pull: "acme/shop#214",
    repo: "acme/shop",
    number: 214,
    title: "The cart stays",
    author: "me",
    task: "p1",
    public: false,
    updated: "",
    questions: [{ id: "d1" }],
  };
  answers["/board"] = { ...board, waiting: [{ ...shop, key: "decisions:214", kind: "decisions", task: "p1", title: "The cart stays", since: ago(5), decisions }], ended: [] };
  await open();
  expect(rows()).toEqual(["p1"]);
  expect(row("p1").textContent).toContain("1 decision of PR 214");
  expect(row("p1").textContent).not.toContain("ready");
  expect(row("p1").querySelector("[data-state]")?.getAttribute("data-state")).toBe("asks");
});

test("the inbox is what opens first, with all that waits for the user, the latest first, and what each one needs", async () => {
  await open();
  expect($("main h1")!.textContent).toBe("Inbox");
  // What did not work out waits too, from whatever day.
  expect(rows()).toEqual(["p1", "w1", "proposal:x1", "e2"]);
  expect(row("w1").textContent).toContain("Who hears first?");
  expect(row("w1").textContent).toContain("Waiting list");
  expect(row("w1").querySelector("time")!.textContent).toBe("24 min");
  expect(row("p1").textContent).toContain("PR 214 · ready to merge");
  // The error as it came is in what opens, and not here.
  expect(row("e2").textContent).toContain("It stopped on an error");
  expect(row("e2").textContent + row("e2").title).not.toContain("It reads 100 an hour");
  expect(all("[data-inbox] [data-kind]").map((r) => r.dataset.kind)).toEqual(["pull", "question", "proposal", "failed"]);
  expect(inBar("inbox")).toContain("4 things wait for you");
  expect($('[data-slot="inbox-summary"]')!.textContent).toBe("4 things wait for you");
});

test("a pull request in the inbox says how it stands", async () => {
  const says = async (more: object, wait: Partial<BoardWait> = {}) => {
    answers["/board"] = { ...board, waiting: [{ ...merges, ...wait, pull: { ...pull, ...more } }] };
    await open();
    const text = row(wait.task === undefined && "task" in wait ? "pull:214" : "p1").querySelector("p")!.textContent;
    await act(async () => root!.unmount());
    root = undefined;
    box.remove();
    localStorage.clear();
    return text;
  };
  expect(await says({ pending: true })).toBe("PR 214 · its checks still run");
  expect(await says({ red: true })).toBe("PR 214 · a check fails");
  expect(await says({}, { task: undefined })).toBe("PR 214 · from ana");
  expect(await says({ state: "draft" }, { task: undefined })).toBe("PR 214 · draft of ana");
});

test("a pull request in the inbox says its repository where its project has several, and opens on GitHub from its menu", async () => {
  const says = () => row("p1").querySelector("p")!.textContent;
  await open();
  expect([says(), row("p1").title]).toEqual(["PR 214 · ready to merge", ""]);
  await act(async () => root!.unmount());
  box.remove();
  localStorage.clear();
  answers["/frame"] = { ...frame, projects: [{ name: "shop", repos: ["acme/shop", "acme/api"], running: 1 }, frame.projects[1]] };
  await open();
  expect([says(), row("p1").title]).toEqual(["shop · PR 214 · ready to merge", "acme/shop"]);
  // A question is of no pull request.
  expect(row("w1").querySelector("[data-repo]")).toBeNull();
  const away = vi.spyOn(window, "open").mockReturnValue(null);
  expect(await menuOf("p1")).toEqual(["merge", "github", "link"]);
  await click($('[data-does="github"]'));
  expect(away).toHaveBeenCalledWith(pull.url, "_blank", "noopener");
  away.mockRestore();
});

test("one that waits only for its decisions says its repository and opens on GitHub too", async () => {
  const decisions = {
    pull: "acme/shop#8",
    repo: "acme/shop",
    number: 8,
    url: "https://github.com/acme/shop/pull/8",
    title: "Greet",
    author: "ana",
    public: false,
    updated: ago(1),
    questions: [],
  };
  answers["/frame"] = { ...frame, projects: [{ name: "shop", repos: ["acme/shop", "acme/api"], running: 1 }] };
  answers["/board"] = { ...board, waiting: [{ ...shop, key: "decisions:8", kind: "decisions", title: "Greet", decisions, since: ago(1) }] };
  await open();
  const [id] = rows();
  expect(row(id!).querySelector("p")!.textContent).toMatch(/^shop · .*PR 8/);
  expect(await menuOf(id!)).toEqual(["github", "link"]);
});

test("where there is room the first one is open at the side, with no address of its own, and on a phone only what is pressed", async () => {
  await open();
  expect([opened(), at(), row("p1").getAttribute("aria-current")]).toEqual(["p1", "/", "true"]);
  await click(row("w1").querySelector("a"));
  expect([opened(), at(), row("w1").getAttribute("aria-current"), row("p1").getAttribute("aria-current")]).toEqual(["w1", "/?work=w1&in=waiting", "true", null]);
  await act(async () => root!.unmount());
  box.remove();
  phone = true;
  await open();
  expect([opened(), rows().length]).toEqual([undefined, 4]);
  expect($('nav[aria-label="Pages"] [data-page="inbox"]')!.textContent).toContain("4 things wait for you");
  await click(row("w1").querySelector("a"));
  expect(opened()).toBe("w1");
  expect($('[data-panel="work"]')!.className).toContain("fixed inset-0");
});

test("the project of the bar filters the inbox, whose number is of all", async () => {
  await open();
  await click($('[data-project="blog"]'));
  expect([rows(), opened()]).toEqual([["proposal:x1", "e2"], "wait:proposal:x1"]);
  expect(all("[data-resolved] [data-how]").map((r) => r.dataset.how)).toEqual(["answered"]);
  expect(inBar("inbox")).toContain("4 things wait for you");
});

test("what was settled today is under what waits, with how, and opens to be read", async () => {
  await open();
  const settled = () => all("[data-resolved] [data-how]");
  expect(settled().map((r) => [r.dataset.how, r.getAttribute("href")])).toEqual([
    ["answered", "/?work=w9&in=waiting"],
    ["merged", "/?work=acme/shop/12&in=waiting"],
    ["approved", "/?work=wait:proposal:x0&in=waiting"],
  ]);
  expect(settled()[1].textContent).toContain("The old menu");
  expect(settled()[1].textContent).toContain("Merged");
  await click(settled()[0]);
  await settle(20);
  // It does not wait, and stays open all the same.
  expect([opened(), settled()[0].getAttribute("aria-current")]).toEqual(["w9", "true"]);
});

test("a kamar of before, which does not say what was settled, has its inbox with no such list", async () => {
  answers["/board"] = { ...board, resolved: undefined };
  await open();
  expect([rows().length, $("[data-resolved]")]).toEqual([4, null]);
});

test("with nothing left the inbox says so, over what was settled today", async () => {
  answers["/board"] = { ...board, waiting: [], ended: [board.ended[0]] };
  await open();
  expect($('[data-slot="inbox-empty"]')!.textContent).toContain("All caught up");
  expect(all("[data-resolved] [data-how]")).toHaveLength(3);
  expect([opened(), $('[data-slot="inbox-summary"]'), inBar("inbox")]).toEqual([undefined, null, "Inbox"]);
});

test("a pull request merged from the menu of its row leaves at once, and comes back with the reason when it cannot be", async () => {
  await open();
  const answer = hold();
  refuse = "GitHub is down";
  await choose("p1", "merge");
  expect(sent).toEqual([{ path: "/pulls/acme/shop/214/act", body: { action: "land", method: "squash", sha: "abc" } }]);
  // What is open gives way to the next one.
  expect([rows(), opened()]).toEqual([["w1", "proposal:x1", "e2"], "w1"]);
  expect($('[data-page="pulls"] [title]')).toBeNull();
  await answer();
  await settle();
  expect(rows()).toContain("p1");
  expect($('[data-page="pulls"] [title]')?.textContent).toBe("1");
  expect(alerts()).toContain("GitHub is down");
});

test("one with a high risk is asked about before it is merged from the menu of its row", async () => {
  answers["/board"] = { ...board, waiting: [{ ...merges, pull: { ...pull, risk: "high" } }] };
  await open();
  await choose("p1", "merge");
  expect(sent).toEqual([]);
  expect($("[data-confirm]")).toBeTruthy();
  await click($('[data-deed="sure"]'));
  expect(sent).toEqual([{ path: "/pulls/acme/shop/214/act", body: { action: "land", method: "squash", sha: "abc", sure: true } }]);
});

test("one that did not work out goes on or is left as it is from its row, which can be undone", async () => {
  await open();
  expect(await menuOf("e2")).toEqual(["again", "link", "leave"]);
  await choose("e2", "leave");
  expect(rows()).not.toContain("e2");
  await click(all("button").findLast((b) => b.textContent!.includes("Undo")));
  expect(rows()).toContain("e2");
  expect(sent).toEqual([]);
  await choose("e2", "again");
  expect(rows()).not.toContain("e2");
  expect(sent[0].path).toBe("/tasks/e2/answer");
});

test("a task with two things that wait has a row for each, and with its pull request alone one that did not work out has one", async () => {
  const said = vi.spyOn(console, "error").mockImplementation(() => {});
  const secret: BoardWait = { ...shop, key: "secret:p1", kind: "secret", task: "p1", title: "The cart stays", secret: "MAIL_KEY", since: ago(1) };
  answers["/board"] = { ...board, waiting: [secret, merges], ended: [{ ...board.ended[1], task: "p1" }] };
  await open();
  expect(rows()).toEqual(["p1", "p1"]);
  expect(said.mock.calls.filter(([what]) => String(what).includes("same key"))).toEqual([]);
  said.mockRestore();
});

test("what kamar has under way is in the bar on every page, with what asks, and opens where it is", async () => {
  await open("/pulls");
  await settle(20);
  const live = () => all("[data-under-way] [data-live]").map((l) => [l.dataset.live, l.getAttribute("href")]);
  expect(live()).toEqual([
    ["r1", "/board?work=r1&in=working&from=/pulls"],
    ["w1", "/?work=w1&in=waiting"],
  ]);
  expect($('[data-live="r1"]')!.textContent).toContain("18 min");
  expect(inBar("board")).toBe("Board1 running");
  await click($('[data-project="blog"]'));
  expect($("[data-under-way]")).toBeNull();
});

test("a work under way opens on the whole page from the bar, and closing it goes back to the page the user was at", async () => {
  answers["/board"] = { ...board, waiting: [], working: ["r1", "r2", "r3"].map((task) => ({ ...board.working[0], task })) };
  const wide = () => [opened(), panel()?.dataset.wide];
  await open("/pulls?closed=1");
  await settle(20);
  await click($('[data-live="r1"]'));
  expect(wide()).toEqual(["r1", "true"]);
  // It is as it was after a reload, and with another of them open.
  await reload(at());
  expect(wide()).toEqual(["r1", "true"]);
  await click($('[data-live="r2"]'));
  expect(wide()).toEqual(["r2", "true"]);
  await key("j");
  expect(wide()).toEqual(["r3", "true"]);
  await key("Escape");
  expect([at(), opened()]).toEqual(["/pulls?closed=1", undefined]);
  // Made small it is beside the board, as any other, and stays so.
  await click($('[data-live="r1"]'));
  await click(panel()!.querySelector('[aria-label="Shrink"]'));
  expect([at(), ...wide()]).toEqual(["/board?work=r1&in=working", "r1", undefined]);
  await key("Escape");
  expect([at(), opened()]).toEqual(["/board", undefined]);
});

test("from the board with a work beside it, the bar opens that one or another on the whole page", async () => {
  answers["/board"] = { ...board, waiting: [], working: ["r1", "r2"].map((task) => ({ ...board.working[0], task })) };
  await open("/board?work=r1&in=working");
  expect(panel()?.dataset.wide).toBeUndefined();
  await click($('[data-live="r1"]'));
  expect([opened(), panel()?.dataset.wide]).toEqual(["r1", "true"]);
  await key("Escape");
  expect([at(), opened()]).toEqual(["/board", undefined]);
  await reload("/board?work=r1&in=working");
  await click($('[data-live="r2"]'));
  await key("Escape");
  expect([at(), opened(), panel()?.dataset.wide]).toEqual(["/board?work=r1&in=working", "r1", undefined]);
});

test("an address that names a page of another site as where it came from leads to the board", async () => {
  await open();
  for (const from of ["https://example.com/", "//example.com/", "/api/frame"]) {
    await reload("/board?work=r1&in=working&from=" + encodeURIComponent(from));
    expect(panel()?.dataset.wide).toBeUndefined();
    await key("Escape");
    expect(at()).toBe("/board");
  }
});

test("a long list under way in the bar has the first ones and how many more there are", async () => {
  answers["/board"] = { ...board, waiting: [], working: Array.from({ length: 11 }, (_, i) => ({ ...board.working[0], task: "r" + i })) };
  await open();
  expect(all("[data-under-way] [data-live]")).toHaveLength(8);
  expect([$("[data-under-way-more]")!.textContent, $("[data-under-way-more]")!.getAttribute("href")]).toEqual(["3 more", "/board"]);
});

test("the inbox is out of what the board of today had under its own column: that address opens here", async () => {
  await open("/?work=w1&in=waiting&review=1");
  expect(opened()).toBe("w1");
  await act(async () => root!.unmount());
  box.remove();
  await open("/?work=r1&in=working");
  expect([at(), opened()]).toEqual(["/board?work=r1&in=working", "r1"]);
});

test("how something was settled has its words in both languages", async () => {
  const { en, es } = await import("~/strings/inbox");
  const how: BoardResolved["how"][] = ["merged", "answered", "changes", "again", "approved", "dropped", "left"];
  for (const words of [en, es]) expect(how.every((h) => words[`inbox.how.${h}`])).toBe(true);
});

test("a row says in plain words why a work did not work out, and that the first part went in when it came after the merge", async () => {
  const failed = (task: string, more: object) => ({ ...board.ended[1], task, title: "Work " + task, machine: "desk", ...more });
  answers["/board"] = {
    ...board,
    waiting: [],
    ended: [
      failed("f1", { why: "the worktree is gone: stat /srv/x: no such file or directory", why_code: "worktreeGone", after_merge: true }),
      failed("f2", { why: "the agent did not finish: write /srv/x: no space left on device", why_code: "agentFailed" }),
      failed("f3", { why: "the computer running it, desk, stopped answering at 2026-12-20T10:00:00Z", why_code: "computerGoneSince" }),
    ],
  };
  await open();
  expect(row("f1").title).toBe("It went in, but not what you asked after");
  expect(row("f2").title).toBe("The disk of desk filled up");
  expect(row("f3").title).toMatch(/^desk has not answered since/);
  for (const id of ["f1", "f2", "f3"]) {
    expect(row(id).textContent).toContain(row(id).title);
    expect(row(id).textContent).not.toContain("/srv/x");
  }
});
