import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Board, BoardEnded, BoardPull, BoardWait } from "~/data/board";
import { endTimers } from "./endTimers";

type Root = import("react-dom/client").Root;

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const frame = {
  projects: [
    { name: "shop", repos: ["acme/shop"], running: 1 },
    { name: "blog", repos: ["acme/blog"], running: 0 },
  ],
  waiting: 4,
  pulls: 1,
  computers: [
    { name: "", online: true, slots: 2, running: 1 },
    { name: "desk", online: true, slots: 3, running: 0 },
  ],
  accounts: [],
};
const shop = { repo: "acme/shop", project: "shop", machine: "server" };
const blog = { repo: "acme/blog", project: "blog", machine: "desk" };
const board: Board = {
  ideas: [],
  issues: [
    { ...shop, task: "i1", title: "Coupons that expire", issue: "SHO-4", priority: 2, priority_label: "High", labels: ["prices"], starts: "alone" },
    { ...blog, task: "i2", title: "Reading mode", starts: "after", after: [{ task: "r1", title: "Search with typos" }] },
    { ...blog, title: "A search box", issue: "acme/blog#57", kind: "github", url: "https://github.com/acme/blog/issues/57", starts: "person" },
  ],
  working: [
    {
      ...shop,
      task: "r1",
      title: "Search with typos",
      issue: "SHO-2",
      state: "running",
      phase: "work",
      round: 2,
      since: ago(18),
      additions: 140,
      deletions: 9,
      doing: { kind: "tool", tool: "Edit", detail: "search/like.ts" },
    },
    { ...blog, task: "q1", title: "Sizes in gray", state: "queued", waits: "slot", additions: 0, deletions: 0 },
  ],
  waiting: [
    {
      ...shop,
      key: "ask:w1:Who first?",
      kind: "question",
      task: "w1",
      title: "Waiting list",
      question: "Who hears first?",
      recommended: 1,
      since: ago(24),
      options: [
        { option: 1, label: "The first of the list" },
        { option: 2, label: "All at once", effect: "It fills sooner" },
      ],
    },
    { ...blog, key: "ask:w2:Which color?", kind: "question", task: "w2", title: "New colors", question: "Which color?", since: ago(0) },
    { ...blog, key: "scheduled:w3", kind: "scheduled", task: "w3", title: "Weekly look at errors" },
    {
      ...shop,
      key: "pull:acme/shop#214",
      kind: "pull",
      task: "p1",
      title: "The cart stays between devices",
      issue: "SHO-1",
      pull: {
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
        risk: "medium",
        image: { round: 2, name: "cart.png", url: "/api/tasks/p1/evidence/2/cart.png" },
      },
    },
  ],
  ended: [
    { ...shop, task: "e1", title: "One PDF a quarter", kind: "production", state: "done", ended: new Date().toISOString(), worked: 2280 },
    {
      ...blog,
      task: "e2",
      title: "Stock from the warehouse",
      kind: "failed",
      state: "needs_human",
      ended: ago(0),
      why: "the agent did not finish: API Error: 500 overloaded",
      can_go_on: true,
    },
  ],
  ended_yesterday: 30,
  yesterday_by: { shop: 21, blog: 9 },
  github: { state: "ok" },
  linear: { state: "none" },
};

let sent: { path: string; body: unknown }[] = [];
let answers: Record<string, unknown> = {};
let refuse = "";
let held: Promise<void> | undefined;
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;
let copied = "";

endTimers();
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  sent = [];
  refuse = "";
  held = undefined;
  phone = false;
  copied = "";
  answers = { "/me": {}, "/frame": frame, "/board": board, "/machines": [{ name: "desk", slots: 3, online: true }], "/machines/places": [] };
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
      return refuse ? Response.json({ error: refuse }, { status: 400 }) : Response.json({ id: "t9" });
    }
    const answer = answers[path] ?? answers[path.split("?")[0]] ?? (path.startsWith("/tasks/") && { id: path.slice(7), state: "running", task: "" });
    // The pages of before that a card opens are not what is tried here: they wait for theirs.
    return answer ? Response.json(answer) : new Promise(() => {});
  });
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async (text: string) => void (copied = text) } });
  history.replaceState(null, "", "/board");
  localStorage.setItem("kamar.board.view", "columns");
});

afterEach(async () => {
  vi.useRealTimers();
  if (root) await act(async () => root!.unmount());
  root = undefined;
  box?.remove();
  vi.unstubAllGlobals();
});

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open() {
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
const column = (name: string) => $(`[data-board-column="${name}"]`)!;
const cards = (name: string) => [...column(name).querySelectorAll<HTMLElement>("[data-card]")].map((c) => c.dataset.card);
const card = (id: string) => $(`[data-card="${id}"]`)!;
const click = (el: Element | null | undefined) => act(async () => (el as HTMLElement).click());
const button = (words: string) => [...document.querySelectorAll<HTMLElement>("button")].findLast((b) => (b.getAttribute("aria-label") || b.textContent || "").includes(words));
const alerts = () => [...document.querySelectorAll('[role="alert"]')].map((a) => a.textContent).join(" ");
const menuOf = async (id: string) => {
  await act(async () => void card(id).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  return [...document.querySelectorAll<HTMLElement>("[data-does]")].map((b) => b.dataset.does);
};
const choose = async (id: string, does: string) => {
  await menuOf(id);
  await click($(`[data-does="${does}"]`));
};
// drag takes a card to a column, as the browser tells of it, and says whether the column took it.
async function drag(id: string, to: string) {
  const over = (type: string) => Object.assign(new Event(type, { bubbles: true, cancelable: true }), { dataTransfer: { setData() {}, effectAllowed: "" } });
  await act(async () => void card(id).dispatchEvent(over("dragstart")));
  let took = false;
  await act(async () => void (took = !column(to).dispatchEvent(over("dragover"))));
  if (took) await act(async () => void column(to).dispatchEvent(over("drop")));
  await act(async () => void document.querySelector(`[data-card="${id}"]`)?.dispatchEvent(over("dragend")));
  return took;
}
// hold keeps kamar from answering what is sent until the function it gives is called.
function hold() {
  let answer = () => {};
  held = new Promise((done) => (answer = done));
  return () => act(async () => answer());
}

test("the board shows its columns with all a card says", async () => {
  await open();
  expect([...document.querySelectorAll("[data-board-column]")].map((c) => (c as HTMLElement).dataset.boardColumn)).toEqual(["ideas", "issues", "working", "review", "ended"]);
  expect(cards("issues")).toEqual(["i1", "i2", "acme/blog#57"]);
  // What asks is under way too, and what else waits but a pull request is in the inbox alone.
  expect(cards("working")).toEqual(["r1", "w1", "w2", "q1"]);
  expect(cards("review")).toEqual(["p1"]);
  expect(cards("ended")).toEqual(["e1", "e2"]);
  expect($('[data-slot="board-summary"]')?.textContent).toBe("1 running · 1 queued");
  for (const words of ["SHO-4", "Coupons that expire", "prices"]) expect(card("i1").textContent).toContain(words);
  expect(card("i2").textContent).toContain("Behind “Search with typos”");
  expect(card("acme/blog#57").textContent).toContain("#57");
  for (const words of ["shop", "SHO-2", "18 min", "Edits", "search/like.ts", "+140", "−9"]) expect(card("r1").textContent).toContain(words);
  expect(card("r1").querySelector("[data-steps]")?.getAttribute("aria-label")).toBe("Phase 2 of 5: Build");
  expect(card("q1").textContent).toContain("Waits for a slot on desk");
  for (const words of ["Waiting list", "Asks you"]) expect(card("w1").textContent).toContain(words);
  expect(card("w1").querySelector("a")?.getAttribute("href")).toBe("/?work=w1&in=waiting");
  expect(card("e1").textContent).toContain("In production");
  expect(card("e2").textContent).toContain("Did not work out");
  expect(card("e2").title).toBe("The agent did not finish");
  expect(card("i2").title).toBe("Starts once this ends: Search with typos");
  expect(card("e2").querySelector("time")?.textContent).toMatch(/^\d+:\d\d/);
  expect(card("w1").querySelector("time")?.textContent).toBe("24 min");
  expect(card("w2").querySelector("time")?.textContent).toBe("now");
});

test("a title shows without marks, and with the names it has whole", async () => {
  const [ci, reads] = ["Fix the CI of `main` in **shop**", "Read KAMAR_RELEASE_TEST_TOKEN from task_replies"];
  answers["/board"] = {
    ...board,
    working: [
      { ...board.working[0], title: ci },
      { ...board.working[1], title: reads },
    ],
  };
  await open();
  const title = (id: string) => card(id).querySelector("[data-title]")?.textContent;
  expect([title("r1"), title("q1")]).toEqual(["Fix the CI of main in shop", reads]);
});

test("what the menu of a card opens and says has its title without marks", async () => {
  const [marks, clean] = ["Fix the CI of `main` and task_replies", "Fix the CI of main and task_replies"];
  answers["/board"] = {
    ...board,
    issues: board.issues.map((i) => ({ ...i, title: marks })),
    working: board.working.map((w) => ({ ...w, title: marks })),
    ended: board.ended.map((e) => ({ ...e, title: marks })),
  };
  answers["/tasks/r1"] = { id: "r1", state: "running", task: marks, repo: "acme/shop" };
  await open();
  const said = () => [...document.querySelectorAll('[role="dialog"], [aria-live="polite"]')].map((e) => e.textContent).join(" ");
  const says = () => [said().includes(clean), said().includes("`")];
  for (const [id, does] of [
    ["r1", "stop"],
    ["r1", "move"],
  ]) {
    await choose(id, does);
    expect(document.querySelector('[role="dialog"]')?.textContent).toContain(clean);
    expect(says()).toEqual([true, false]);
    await act(async () => void document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  }
  await choose("i2", "first");
  expect(says()).toEqual([true, false]);
  await choose("e2", "again");
  expect(says()).toEqual([true, false]);
});

test("a card says what its agent does as the events come, and its phase while no agent works", async () => {
  await open();
  const { takeAgentEvent } = await import("~/work/agents");
  await act(async () => takeAgentEvent({ type: "agent", data: { task: "r1", kind: "tool", tool: "Bash", detail: "pnpm test" } }));
  expect(card("r1").querySelector("[data-doing]")?.textContent).toBe("Runspnpm test");
  const { apply } = await import("~/data/api");
  await act(async () => void apply((path, data) => (path === "/board" ? { ...(data as Board), working: [{ ...board.working[0], phase: "gates" }] } : data)));
  expect(card("r1").querySelector("[data-doing]")).toBeNull();
  expect(card("r1").querySelector("[data-stands]")?.textContent).toBe("Checking");
});

test("a task with no reference, priority or labels says what it is about, what it goes behind and what is left of it", async () => {
  const gist = "Two people at once get the same number. The second one loses what they wrote.";
  const one = { ...shop, task: "k1", title: "Each order has its own number", gist, points: 4, behind: 2, starts: "after" as const, at: ago(3 * 1440), machine: "any" };
  answers["/board"] = { ...board, issues: [{ ...one, after: [{ task: "r1", title: "Search with `typos`" }, { issue: "SHO-9" }] }] };
  await open();
  const facts = (id: string) => [...card(id).querySelectorAll<HTMLElement>("[data-fact]")].map((f) => f.textContent);
  expect(card("k1").querySelector("[data-foot]")!.textContent).toMatch(/shopAny computer3 days$/);
  expect(card("k1").querySelector("[data-gist]")!.textContent).toBe(gist);
  expect(facts("k1")).toEqual(["Behind 2: “Search with typos”", "4 to meet", "2 wait for it"]);
  expect(card("k1").textContent).toContain("Any computer");
  await click(button("List"));
  expect(card("k1").querySelector("[data-beside]")!.textContent).toBe(gist);
  expect(card("k1").textContent).toContain("Behind 2: “Search with typos”");
});

test("an issue says what it is a part of, who opened it and when, and how much it matters in a word", async () => {
  const of = { ...shop, title: "Pay in parts", kind: "linear" as const, issue_kind: "linear" as const, starts: "person" as const };
  answers["/board"] = {
    ...board,
    issues: [
      { ...of, issue: "SHO-7", parts: 3, priority: 1, opened: ago(2 * 1440) },
      { ...of, issue: "SHO-8", part_of: { issue: "SHO-7", title: "Pay in parts" }, by: "ann@example.com", files: 1 },
    ],
  };
  await open();
  const facts = (id: string) => [...card(id).querySelectorAll<HTMLElement>("[data-fact]")].map((f) => f.textContent);
  expect(facts("SHO-7")).toEqual(["3 parts", "Opened 2 days ago"]);
  expect(card("SHO-7").querySelector("[data-rank]")!.textContent).toBe("Urgent");
  expect(facts("SHO-8")).toEqual(["Part of “Pay in parts”", "1 capture", "By ann"]);
  expect(card("SHO-8").querySelector("[data-rank]")).toBeNull();
});

test("a reference is whole, and in the list a title starts where the others do with one or without", async () => {
  const long = "STOREFRONT-12345";
  answers["/board"] = { ...board, issues: [{ ...board.issues[0], issue: long, issue_kind: "linear" }, board.issues[1]] };
  await open();
  const ref = () => card("i1").querySelector<HTMLElement>("[data-ref]")!;
  const uncut = () => {
    expect(ref().textContent).toBe(long);
    // What hides what does not fit wraps it, so that it leaves whole.
    for (let el = ref(); !el.matches("[data-top], article"); el = el.parentElement!) {
      expect(el.className).not.toMatch(/truncate|(^| )w-\d/);
      if (el.className.includes("overflow-hidden")) expect(el.className).toContain("flex-wrap");
    }
  };
  uncut();
  await click(button("List"));
  uncut();
  // How it stands and what it is known by go before a title, and one with no reference keeps the place of it.
  for (const [id, known] of [
    ["i1", long],
    ["i2", ""],
  ]) {
    const [first, second, third] = card(id).children;
    expect([first.querySelector("svg") !== null, second.textContent, third.contains(card(id).querySelector("h3"))]).toEqual([true, known, true]);
    expect(second.className).toMatch(/\bmin-w-/);
  }
});

test("a reference of kamar's own has no mark on a card and one of Linear has it, and in the list they are one under the other with none", async () => {
  answers["/board"] = { ...board, issues: ["kamar", "linear"].map((kind) => ({ ...board.issues[0], task: kind, issue_kind: kind })) };
  await open();
  const marks = () => ["kamar", "linear"].map((id) => card(id).querySelectorAll("[data-ref] svg").length);
  expect(marks()).toEqual([0, 1]);
  await click(button("List"));
  expect(marks()).toEqual([0, 0]);
});

test("what runs, asks or ended says how far it got, and one that did not work out why", async () => {
  const [run] = board.working;
  answers["/board"] = {
    ...board,
    working: [{ ...run, gist: "People misspell what they look for." }],
    waiting: [{ ...board.waiting[0], round: 3, additions: 12, deletions: 5, gist: "Who waits longest loses their place." }],
    ended: [
      { ...board.ended[0], issue: "SHO-3", pull: "acme/shop#31", kind: "merged", rounds: 1, additions: 90, deletions: 7, files: 4, gist: "One file for each quarter." },
      { ...board.ended[1], rounds: 1, worked: 3600, gist: "Read the stock each night." },
    ],
  };
  await open();
  for (const words of ["People misspell", "Building", "Round 2", "Server"]) expect(card("r1").textContent!.toLowerCase()).toContain(words.toLowerCase());
  for (const words of ["Who waits longest", "Asks you", "round 3", "+12", "−5"]) expect(card("w1").textContent).toContain(words);
  expect(card("e1").querySelector("[data-top]")!.textContent).toContain("SHO-3·PR 31");
  for (const words of ["One file for each quarter.", "+90", "−7", "First time · 38 min · 4 files"]) expect(card("e1").textContent).toContain(words);
  // Why is in the words of the inbox, with no error of a program.
  expect(card("e2").querySelector("[data-gist]")!.textContent).toBe("The agent did not finish");
  expect(card("e2").textContent).toContain("1 round · 1 h 0 min");
  await click(button("List"));
  expect(card("e1").textContent).toContain("First time · 38 min · 4 files");
  expect(card("e2").querySelector("[data-beside]")!.textContent).toBe("The agent did not finish");
});

test("every column is as wide as the others, with nothing in it too", async () => {
  await open();
  expect(cards("ideas")).toEqual([]);
  const widths = [...document.querySelectorAll<HTMLElement>("[data-board-column]")].map((c) => c.className.split(" ").filter((k) => /^((min-|max-)?w-|flex-1|shrink)/.test(k)));
  expect(widths[0]).toContain("flex-1");
  for (const one of widths) expect(one).toEqual(widths[0]);
  // On a phone, where a column is most of the page, an empty one leaves room to see the next.
  const onPhone = (group: string) => $(`[data-board-column="${group}"]`)!.className.match(/phone:min-w-\[\d+vw\]/)?.[0];
  expect([onPhone("ideas"), onPhone("issues")]).toEqual(["phone:min-w-[44vw]", "phone:min-w-[84vw]"]);
});

const pulled = (n: number, more: Partial<BoardPull> = {}, of: Partial<BoardWait> = {}): BoardWait => ({
  ...shop,
  key: `pull:acme/shop#${n}`,
  kind: "pull",
  task: `t${n}`,
  title: `Change ${n}`,
  since: ago(n),
  pull: { pull: `acme/shop#${n}`, number: n, url: `https://github.com/acme/shop/pull/${n}`, author: "ana", state: "open", additions: 0, deletions: 0, head_sha: "abc", ...more },
  ...of,
});
const failedOn = (task: string, ended: string, n?: number): BoardEnded => ({
  ...shop,
  task,
  title: `Change ${n}`,
  kind: "failed",
  state: "needs_human",
  ended,
  pull: n ? `acme/shop#${n}` : undefined,
  why: "the agent did not finish: API Error: 500 overloaded",
});
const stands = (id: string) => card(id).querySelector("[data-stands]")!.textContent;

test("to review are the pull requests the inbox has, the latest first, of a work or of a person, and each says how it stands", async () => {
  const decisions = {
    pull: "acme/shop#5",
    repo: "acme/shop",
    number: 5,
    title: "Change 5",
    author: "ana",
    public: false,
    updated: ago(5),
    questions: [{ id: "q1", decision: { what: "Signed in" }, ask: { question: "Signed in?", options: [], recommended: 0 } }],
  };
  answers["/board"] = {
    ...board,
    waiting: [
      ...board.waiting.filter((w) => !w.pull),
      pulled(6, {}, { task: undefined }),
      pulled(3, { pending: true, risk: "high", rounds: 2, additions: 1278, deletions: 136 }, { issue: "SHO-9", repo: "acme/tools" }),
      pulled(1),
      pulled(2, { red: true }),
      pulled(5, {}, { decisions }),
      pulled(4, { state: "draft" }, { task: undefined }),
    ],
  } satisfies Board;
  answers["/frame"] = { ...frame, projects: [{ name: "shop", repos: ["acme/shop", "acme/tools"], running: 1 }, frame.projects[1]] };
  await open();
  const ids = ["t1", "t2", "t3", "pull:acme/shop#4", "t5", "pull:acme/shop#6"];
  expect(cards("review")).toEqual(ids);
  expect(ids.map(stands)).toEqual(["Ready", "CI fails", "CI running", "Draft", "1 decision", "Ready"]);
  for (const words of ["SHO-9·PR 3", "High risk", "2 rounds", "+1,278", "−136", "shop·tools", "3 min"]) expect(card("t3").textContent).toContain(words);
  expect(card("t3").textContent).not.toContain("Server");
  expect(card(ids[5]).textContent).toContain("By ana");
  expect(await menuOf("t1")).toContain("merge");
  await click(button("List"));
  for (const words of ["SHO-9", "PR 3 · CI running", "tools", "+1,278"]) expect(card("t3").textContent).toContain(words);
  for (const words of ["PR 6", "Ready", "shop · By ana"]) expect(card(ids[5]).textContent).toContain(words);
});

test("a work whose pull request is open is in one group alone, whatever became of it", async () => {
  answers["/board"] = {
    ...board,
    working: [board.working[0]],
    waiting: [
      pulled(1),
      pulled(2, { auto: "user" }),
      pulled(3, { waits_turn: { base: "main", behind: 1 } }),
      pulled(4),
      pulled(5),
      pulled(6, { auto: "user" }),
      { ...pulled(7), kind: "decisions" },
      board.waiting[0],
    ],
    ended: [failedOn("t4", ago(0), 4), failedOn("t5", ago(3 * 1440), 5), failedOn("t6", ago(0), 6), failedOn("t8", ago(3 * 1440))],
  } satisfies Board;
  await open();
  const groups = () => Object.fromEntries(["issues", "working", "review", "ended"].map((group) => [group, cards(group)]));
  const all = { issues: ["i1", "i2", "acme/blog#57"], working: ["r1", "w1", "t2", "t3", "t6"], review: ["t1", "t5"], ended: ["t4"] };
  expect(groups()).toEqual(all);
  // One that did not work out on another day still says so, and why.
  expect([stands("t4"), stands("t5"), stands("t2"), stands("t3")]).toEqual(["Did not work out", "Did not work out", "Goes in alone", "Waits its turn"]);
  expect(card("t5").textContent).toContain("The agent did not finish");
  await click(button("List"));
  expect(groups()).toEqual(all);
  expect(card("t5").textContent).toContain("PR 5 · Did not work out");
});

test("one to review opens beside the board among those of its group, and leaves it when it is merged", async () => {
  answers["/board"] = { ...board, waiting: [pulled(1), pulled(2), pulled(3)] };
  await open();
  await click(card("t2").querySelector("a"));
  const at = () => location.pathname + location.search;
  expect(at()).toBe("/board?work=t2&in=review");
  expect($('[data-panel="work"] header')!.textContent).toContain("To review");
  const press = (key: string) => act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true })));
  await press("j");
  expect(at()).toBe("/board?work=t3&in=review");
  await press("k");
  await press("k");
  expect(at()).toBe("/board?work=t1&in=review");
  delete answers["/board"];
  await choose("t3", "merge");
  await settle();
  expect(sent.at(-1)!.path).toBe("/pulls/acme/shop/3/act");
  expect(cards("review")).toEqual(["t1", "t2"]);
});

test("the list says the same, and the project of the bar filters both", async () => {
  await open();
  await click(button("List"));
  expect($("[data-board]")?.dataset.board).toBe("list");
  expect([...document.querySelectorAll<HTMLElement>("[data-card]")].map((c) => c.dataset.card)).toEqual(["r1", "w1", "w2", "q1", "p1", "i1", "i2", "acme/blog#57", "e1", "e2"]);
  for (const words of ["Search with typos", "Edits", "SHO-2", "+140", "Building · round 2"]) expect(card("r1").textContent).toContain(words);
  expect(await menuOf("r1")).toEqual(["open", "move", "link", "stop"]);
  await click($('[data-project="shop"]'));
  expect([...document.querySelectorAll<HTMLElement>("[data-card]")].map((c) => c.dataset.card)).toEqual(["r1", "w1", "p1", "i1", "e1"]);
  await click(button("Columns"));
  expect(cards("issues")).toEqual(["i1"]);
  expect($('[data-slot="yesterday"]')?.textContent).toBe("21 finished yesterday");
});

test("an issue dragged to Running starts at once, and goes back with the reason when kamar refuses it", async () => {
  await open();
  const answer = hold();
  expect(await drag("i1", "working")).toBe(true);
  expect(cards("issues")).toEqual(["i2", "acme/blog#57"]);
  expect(cards("working")).toEqual(["r1", "w1", "w2", "q1", "i1"]);
  expect(sent).toEqual([{ path: "/tasks/i1/start", body: {} }]);
  refuse = "the plan is over";
  await answer();
  await settle();
  expect(cards("issues")).toEqual(["i1", "i2", "acme/blog#57"]);
  expect(cards("working")).toEqual(["r1", "w1", "w2", "q1"]);
  expect(alerts()).toContain("the plan is over");
});

test("an issue behind another does not move, and says what it goes after", async () => {
  await open();
  expect(await drag("i2", "working")).toBe(true);
  expect(sent).toEqual([]);
  expect(cards("issues")).toContain("i2");
  expect(document.body.textContent).toContain("It starts once this is in: Search with typos");
  expect(await menuOf("i2")).not.toContain("start");
  expect(await drag("i1", "ended")).toBe(false);
});

test("an issue with no task yet starts from its menu, or stays when kamar refuses it", async () => {
  await open();
  const answer = hold();
  await choose("acme/blog#57", "start");
  expect(cards("working")).toEqual(["r1", "w1", "w2", "q1", "acme/blog#57"]);
  expect(sent).toEqual([{ path: "/issues/take", body: { ref: "acme/blog#57", kind: "github", repo: "acme/blog", start: true } }]);
  refuse = "the issue is closed";
  await answer();
  await settle();
  expect(cards("issues")).toContain("acme/blog#57");
  expect(alerts()).toContain("the issue is closed");
});

test("one that did not work out goes on at once, or stays with the reason", async () => {
  await open();
  const answer = hold();
  await choose("e2", "again");
  expect(cards("ended")).toEqual(["e1"]);
  expect(cards("working")).toEqual(["r1", "w1", "w2", "q1", "e2"]);
  expect(sent[0].path).toBe("/tasks/e2/answer");
  expect((sent[0].body as { answer: string }).answer).toContain("Try it again");
  refuse = "its worktree is gone";
  await answer();
  await settle();
  expect(cards("ended")).toEqual(["e1", "e2"]);
  expect(alerts()).toContain("its worktree is gone");
});

test("an issue put first goes to the top, or back to its place", async () => {
  await open();
  const answer = hold();
  await choose("i2", "first");
  expect(cards("issues")).toEqual(["i2", "i1", "acme/blog#57"]);
  expect(sent).toEqual([{ path: "/tasks/i2/start-mode", body: { move: "top" } }]);
  refuse = "it already started";
  await answer();
  await settle();
  expect(cards("issues")).toEqual(["i1", "i2", "acme/blog#57"]);
  expect(alerts()).toContain("it already started");
});

test("stopping a task and taking one out of the queue show at once, or go back", async () => {
  await open();
  let answer = hold();
  await choose("r1", "stop");
  await click($("[data-deed=stop-sure]"));
  expect(sent).toEqual([{ path: "/tasks/r1/cancel", body: { reason: "" } }]);
  expect(card("r1").textContent).toContain("Stopping");
  refuse = "it just ended";
  await answer();
  await settle();
  expect(card("r1").textContent).toContain("search/like.ts");
  expect(alerts()).toContain("it just ended");

  refuse = "";
  answer = hold();
  await choose("q1", "stop");
  await click($("[data-deed=stop-sure]"));
  expect(sent[1].path).toBe("/tasks/q1/cancel");
  expect(cards("working")).toEqual(["r1", "w1", "w2"]);
  refuse = "it just started";
  await answer();
  await settle();
  expect(cards("working")).toEqual(["r1", "w1", "w2", "q1"]);
});

test("one of the queue has no dashes while it is open, under the edge of the one chosen", async () => {
  answers["/tasks/q1"] = { id: "q1", state: "queued", task: "Sizes in gray", repo: "acme/blog", machine: "desk" };
  await open();
  expect(card("q1").className).toContain("border-dashed");
  await click(card("q1").querySelector<HTMLElement>("[data-title]"));
  expect(card("q1").getAttribute("aria-current")).toBe("true");
  expect(card("q1").className).not.toContain("border-dashed");
});

test("a task moved to another computer says it at once, or goes back", async () => {
  answers["/tasks/q1"] = { id: "q1", state: "queued", task: "Sizes in gray", repo: "acme/blog", machine: "desk" };
  await open();
  const answer = hold();
  await choose("q1", "move");
  await settle();
  await click([...document.querySelectorAll<HTMLElement>('[role="dialog"] [role="option"]')].find((o) => o.textContent?.includes("Server")));
  await click($("[data-deed=move-sure]"));
  expect(sent).toEqual([{ path: "/tasks/q1/machine", body: { machine: "server", stop: false } }]);
  expect(card("q1").textContent).toContain("Waits for a slot on Server");
  refuse = "it takes no such repository";
  await answer();
  await settle();
  expect(card("q1").textContent).toContain("Waits for a slot on desk");
  expect(alerts()).toContain("it takes no such repository");
});

test("the menu has only what can be done with each card", async () => {
  await open();
  expect(await menuOf("i1")).toEqual(["open", "start", "move", "link", "drop"]);
  expect(await menuOf("i2")).toEqual(["open", "first", "move", "link", "drop"]);
  expect(await menuOf("acme/blog#57")).toEqual(["open", "start", "link"]);
  expect(await menuOf("r1")).toEqual(["open", "move", "link", "stop"]);
  expect(await menuOf("e1")).toEqual(["open", "link"]);
  expect(await menuOf("e2")).toEqual(["open", "again", "move", "link", "leave"]);
  await choose("e1", "link");
  await settle();
  expect(copied).toBe(location.origin + "/board?work=e1&in=ended");
  await click(card("w1").querySelector("a"));
  expect(location.pathname + location.search).toBe("/?work=w1&in=waiting");
});

test("one that waits for a paused computer says so", async () => {
  answers["/board"] = { ...board, working: board.working.map((w) => (w.task === "q1" ? { ...w, waits: "machine_paused" } : w)) };
  await open();
  expect(card("q1").textContent).toContain("desk is paused");
});

test("one that waits for room on the disk of its computer says so", async () => {
  answers["/board"] = { ...board, working: board.working.map((w) => (w.task === "q1" ? { ...w, waits: "machine_no_room" } : w)) };
  await open();
  expect(card("q1").textContent).toContain("desk has no room on its disk");
});

test.each([
  ["machine_off", "All the computers are off", "Todos los ordenadores están apagados"],
  ["machine_paused", "All the computers are paused or off", "Todos los ordenadores están en pausa o apagados"],
  ["machine_no_room", "No computer can take it: the disk of one has no room", "Ningún ordenador puede cogerlo: falta sitio en el disco de alguno"],
  ["machine_updating", "The computers are updating", "Los ordenadores se están actualizando"],
  ["machine_repo", "No available computer takes this repository", "Ningún ordenador disponible lleva este repositorio"],
] as const)("one that waits for any computer says how they all are: %s", async (waits, words, inSpanish) => {
  answers["/board"] = { ...board, working: board.working.map((w) => (w.task === "q1" ? { ...w, machine: "any", waits } : w)) };
  await open();
  const said = [...card("q1").querySelectorAll("span")].find((e) => e.textContent === words)!;
  // It ends in what tells one from another, so the card does not cut it.
  expect(said.className).not.toContain("truncate");
  const { es } = await import("~/strings/board");
  expect(es[`board.queued.any.${waits}`]).toBe(inSpanish);
  await click(button("List"));
  expect(card("q1").textContent).toContain(words);
});

test("one left to go in on its own is under way on the board, out of the inbox, and can be taken off from its menu", async () => {
  const one = board.waiting.find((w) => w.pull)!;
  answers["/board"] = { ...board, waiting: board.waiting.map((w) => (w === one ? { ...w, pull: { ...w.pull!, auto: "user" as const } } : w)) };
  await open();
  const inbox = () => document.querySelector('[data-page="inbox"]')!.textContent;
  expect(cards("working")).toEqual(["r1", "w1", "w2", "q1", "p1"]);
  expect(card("p1").textContent).toContain("Goes in on its own once its checks end");
  expect(inbox()).toContain("4");
  expect(await menuOf("p1")).toEqual(["open", "hold", "github", "link"]);
  // In the list it is said beside the title, out of the facts, which have no room for it.
  await click(button("List"));
  expect(card("p1").querySelector("h3")!.nextElementSibling!.textContent).toBe("Goes in on its own once its checks end");
  expect(card("p1").querySelector("[data-facts]")!.textContent).not.toContain("Goes in on its own");
  // What the user does shows before kamar answers.
  delete answers["/board"];
  delete answers["/frame"];
  await choose("p1", "hold");
  expect(sent.at(-1)).toEqual({ path: "/pulls/acme/shop/214/act", body: { action: "hold" } });
  expect(cards("working")).not.toContain("p1");
  expect(inbox()).toContain("5");
});

test("one that waits for its turn is under way on the board, out of the inbox, and says behind which one", async () => {
  const waits_turn = { base: "main", behind: 7 };
  answers["/board"] = { ...board, waiting: board.waiting.map((w) => (w.pull ? { ...w, pull: { ...w.pull, counts: undefined, waits_turn } } : w)) };
  answers["/frame"] = { ...frame, waiting: 3, pulls: 1 };
  await open();
  const says = "It conflicts with main: kamar has its agent bring it up to date in its turn, behind PR 7";
  expect(cards("working")).toEqual(["r1", "w1", "w2", "q1", "p1"]);
  expect(document.querySelector('[data-page="inbox"]')!.textContent).toContain("4");
  expect(card("p1").textContent).toContain(says);
  expect(await menuOf("p1")).toEqual(["open", "merge", "github", "link"]);
  await click(button("List"));
  expect(card("p1").querySelector("h3")!.nextElementSibling!.textContent).toBe(says);
  // Beside the board its panel names the group it is in, and not that it waits for the user.
  await click(card("p1").querySelector("a"));
  const panel = document.querySelector('[data-panel="work"] header')!.textContent;
  expect(panel).toContain("Running");
  expect(panel).not.toContain("Waits for you");
});

test("the link of a card covers all of it but what can be pressed by itself", async () => {
  await open();
  for (const el of document.querySelectorAll<HTMLElement>("[data-card]")) {
    expect(el.querySelector("[data-title]")!.parentElement!.className).toContain("after:z-1");
    const over = [...el.querySelectorAll<HTMLElement>("*")].filter((x) => /(^| )(relative|absolute|z-\d+)( |$)/.test(x.getAttribute("class") || ""));
    for (const x of over) expect(x.matches("button, form") || !!x.querySelector(":scope > button")).toBe(true);
    for (const x of el.querySelectorAll("button, input")) expect(over.some((o) => o.contains(x))).toBe(true);
  }
});

test("the first issue of a project can go first while others are before it", async () => {
  await open();
  await click($('[data-project="blog"]'));
  expect(cards("issues")).toEqual(["i2", "acme/blog#57"]);
  expect(await menuOf("i2")).toContain("first");
  await click(button("List"));
  expect(await menuOf("i2")).toContain("first");
  await click($('[data-project="shop"]'));
  expect(await menuOf("i1")).not.toContain("first");
});

const dialog = () => $('[role="dialog"]');
const inDialog = (words: string) => [...dialog()!.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === words);
const option = (words: string) => [...dialog()!.querySelectorAll<HTMLButtonElement>('[role="option"]')].find((b) => b.textContent!.startsWith(words))!;

test("stopping asks over the board, Escape closes what it asks, and it can be asked again when kamar did not stop it", async () => {
  await open();
  await choose("r1", "stop");
  expect([location.pathname + location.search, !!dialog()]).toEqual(["/board", true]);
  (document.activeElement as HTMLElement).blur();
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  expect([dialog(), sent]).toEqual([null, []]);

  refuse = "it just ended";
  await choose("r1", "stop");
  await click($("[data-deed=stop-sure]"));
  await settle();
  expect(alerts()).toContain("it just ended");
  expect(await menuOf("r1")).toContain("stop");
});

test("where a work runs is changed over the board, which says what that does", async () => {
  let line = { id: "r1", state: "waiting", task: "Search with typos", repo: "acme/shop", machine: "desk", placed: true, worked_on: "desk", rounds: [] as object[] };
  const computer = (name: string) => ({ name, slots: 1, online: true, running: 0, waiting: 0 });
  Object.assign(answers, {
    "/tasks/r1": line,
    "/machines": ["desk", "laptop", "shelf"].map(computer),
    "/machines/places": ["desk", "laptop", "shelf", "server"].map((name) => ({ name, repos: null, names: name === "shelf" ? ["acme/web"] : null, any: name !== "server" })),
  });
  const { again } = await open().then(() => import("~/data/api"));
  const now = async (more: object) => {
    line = { ...line, ...more };
    answers["/tasks/r1"] = line;
    await act(async () => again("/tasks/r1"));
    await settle(20);
  };
  await choose("r1", "move");
  await settle(20);
  // One that does not take its repository cannot be picked.
  expect(option("shelf").disabled).toBe(true);
  await click(option("laptop"));
  expect(dialog()!.textContent).toContain("Nothing of it is published, so on another computer it starts from the beginning; what it did so far stays on: desk.");
  await now({ rounds: [{ number: 1, machine: "laptop" }] });
  expect(dialog()!.textContent).toContain("on laptop it goes on from what it did there before; what it did since stays on: desk.");
  // One that runs meanwhile stops first, and the dialog asks for that.
  expect(inDialog("Change")).toBeTruthy();
  await now({ state: "running", started: ago(5) });
  expect(inDialog("Change")).toBeUndefined();
  await click(inDialog("Stop and change"));
  expect(sent).toEqual([{ path: "/tasks/r1/machine", body: { machine: "laptop", stop: true } }]);
  expect(dialog()).toBeNull();
});

test("what kamar says as it happens reaches the board that is open, with nothing to press", async () => {
  type Stream = { onmessage?: (m: { data: string }) => void; onopen?: () => void };
  const streams: Stream[] = [];
  vi.stubGlobal(
    "EventSource",
    class {
      constructor() {
        streams.push(this as Stream);
      }
      close() {}
    },
  );
  await open();
  await act(async () => (await import("~/data/api")).startLive());
  const say = (e: object) => act(async () => streams[0].onmessage!({ data: JSON.stringify(e) }));
  await say({ type: "agent", data: { task: "r1", kind: "tool", tool: "Bash", detail: "pnpm test" } });
  expect(card("r1").querySelector("[data-doing]")?.textContent).toBe("Runspnpm test");
  answers["/board"] = { ...board, working: [], waiting: [], ended: [{ ...board.working[0], kind: "production", state: "done", ended: new Date().toISOString() }] };
  await say({ type: "changed" });
  for (let i = 0; i < 100 && cards("working").length; i++) await settle(20);
  expect([cards("working"), cards("ended")]).toEqual([[], ["r1"]]);
  expect(streams).toHaveLength(1);
});

test("with one computer there is nowhere to move a task to", async () => {
  answers["/frame"] = { ...frame, computers: frame.computers.slice(0, 1) };
  await open();
  expect(await menuOf("r1")).toEqual(["open", "link", "stop"]);
});

test("what finished yesterday leads to that day of the history", async () => {
  await open();
  expect($('[data-slot="yesterday"]')?.textContent).toBe("30 finished yesterday");
  await click($('[data-slot="yesterday"]'));
  expect(location.pathname + location.search).toBe("/tasks?day=yesterday");
});

test("a phone has the list too, and one button goes to the columns and back", async () => {
  phone = true;
  localStorage.clear();
  await open();
  expect($("[data-board]")?.dataset.board).toBe("list");
  await click(button("Columns"));
  expect($("[data-board]")?.dataset.board).toBe("columns");
  await click(button("List"));
  expect($("[data-board]")?.dataset.board).toBe("list");
  // Under its title, what its agent does and why it did not work out; and in a line, what it is of and how it stands.
  const said = (id: string) => [...card(id).querySelectorAll("[data-doing], p, [data-under]")].map((x) => x.textContent);
  expect(said("r1")).toEqual(["Editssearch/like.ts", expect.stringMatching(/^SshopSHO-2·Building · round 2/)]);
  expect(said("e2")).toEqual(["The agent did not finish", expect.stringMatching(/^BblogDid not work out/)]);
});

test("a group of the list folds, out of reach of the keyboard, and stays so on this device", async () => {
  localStorage.clear();
  await open();
  const head = (name: string) => column(name).querySelector<HTMLButtonElement>("h2 button")!;
  const fold = (name: string) => column(name).querySelector<HTMLElement>("[data-fold]")!;
  expect([head("issues").getAttribute("aria-expanded"), head("issues").textContent]).toEqual(["true", "Issues3"]);
  // Its arrow is all it has before its name: it goes in the column of the states of its rows.
  expect(head("issues").querySelectorAll("svg")).toHaveLength(1);
  await click(head("issues"));
  expect([head("issues").getAttribute("aria-expanded"), fold("issues").dataset.fold, fold("issues").hasAttribute("inert")]).toEqual(["false", "shut", true]);
  expect(fold("working").hasAttribute("inert")).toBe(false);
  await act(async () => root!.unmount());
  box.remove();
  await open();
  expect(head("issues").getAttribute("aria-expanded")).toBe("false");
  await click(head("issues"));
  expect(fold("issues").hasAttribute("inert")).toBe(false);
});

test("a long press opens the menu on a phone", async () => {
  phone = true;
  await open();
  vi.useFakeTimers();
  const touch = Object.assign(new Event("touchstart", { bubbles: true }), { touches: [{ clientX: 5, clientY: 5 }] });
  await act(async () => void card("e2").dispatchEvent(touch));
  await act(async () => void (await vi.advanceTimersByTimeAsync(500)));
  expect([...document.querySelectorAll<HTMLElement>("[data-does]")].map((b) => b.dataset.does)).toEqual(["open", "again", "move", "link", "leave"]);
});

test("the menu of a long press stays when the list moves under the finger, and closes with a touch elsewhere", async () => {
  phone = true;
  await open();
  vi.useFakeTimers();
  const touch = () => Object.assign(new Event("touchstart", { bubbles: true }), { touches: [{ clientX: 5, clientY: 5 }] });
  const mouse = (type: string) => new MouseEvent(type, { bubbles: true, cancelable: true, clientX: 5, clientY: 5 });
  await act(async () => void card("e2").dispatchEvent(touch()));
  await act(async () => void (await vi.advanceTimersByTimeAsync(500)));
  const before = location.href;
  // What the browser sends when the finger lifts lands on the card that is there now.
  await act(async () => void card("e1").dispatchEvent(mouse("mousedown")));
  await act(async () => void card("e1").querySelector("[data-title]")!.dispatchEvent(mouse("click")));
  expect($("[data-does]")).not.toBeNull();
  expect(location.href).toBe(before);
  await act(async () => void card("e1").dispatchEvent(touch()));
  expect($("[data-does]")).toBeNull();
});

test("a long column draws more as the user goes down it, with no button", async () => {
  answers["/board"] = { ...board, ended: Array.from({ length: 130 }, (_, i) => ({ ...board.ended[0], task: "n" + i })) };
  const height = vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockReturnValue(4_000);
  await open();
  expect(cards("ended")).toHaveLength(60);
  expect($('[data-slot="yesterday"]')).toBeNull();
  const scroller = $('[data-scrolls="ended"]')!;
  for (const n of [120, 130]) {
    scroller.scrollTop = 3_500;
    // What it adds makes it longer, so its end is out of sight again.
    await act(async () => {
      scroller.dispatchEvent(new Event("scroll", { bubbles: true }));
      scroller.scrollTop = 0;
    });
    expect(cards("ended")).toHaveLength(n);
  }
  expect($('[data-slot="yesterday"]')).not.toBeNull();
  height.mockRestore();
});

test("an empty board says so in each column, and why the issues could not be read", async () => {
  answers["/board"] = {
    ideas: [],
    issues: [],
    working: [],
    waiting: [],
    ended: [],
    ended_yesterday: 0,
    github: { state: "error", problem: "bad token" },
    linear: { state: "none" },
  };
  await open();
  for (const [name, words] of Object.entries({
    ideas: "No ideas",
    issues: "No issues",
    working: "Nothing running",
    review: "No PR to review",
    ended: "Nothing has finished today",
  }))
    expect(column(name).textContent).toContain(words);
  expect(column("issues").textContent).toContain("The issues of GitHub could not be read: bad token");
  // With nothing running, the header does not count it.
  expect($('[data-slot="board-summary"]')?.textContent).toBe("Nothing running");
});

test("the board opens whole with what the device kept, before kamar answers", async () => {
  const many = <T,>(n: number, of: T, id: string) => Array.from({ length: n }, (_, i) => ({ ...of, task: id + i, key: id + i }));
  answers["/board"] = { ...board, working: many(6, board.working[0], "r"), waiting: many(6, board.waiting[0], "w"), ended: many(30, board.ended[0], "e") };
  await open();
  await settle(700);
  await act(async () => root!.unmount());
  box.remove();
  const kept = Object.keys(localStorage).filter((key) => key.startsWith("kamar.kept:"));
  expect(kept.some((key) => key.includes("/board"))).toBe(true);

  vi.stubGlobal("fetch", () => new Promise(() => {}));
  await open();
  expect([cards("working"), cards("ended")].map((c) => c.length)).toEqual([12, 30]);
});
