import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Board, BoardWait } from "~/data/board";
import type { History, HistoryDay, HistoryHead, HistoryRow } from "~/data/history";

type Root = import("react-dom/client").Root;

const frame = {
  projects: [
    { name: "shop", repos: ["acme/shop"], running: 0 },
    { name: "blog", repos: ["acme/blog"], running: 0 },
  ],
  waiting: 0,

  computers: [],
  accounts: [],
};
// The days go back from the 22nd of December, a Tuesday.
const dayAgo = (n: number) => new Date(Date.UTC(2026, 11, 22 - n)).toISOString().slice(0, 10);
const row = (key: string, day: number, more: Partial<HistoryRow>): HistoryRow => ({
  key,
  type: "work",
  title: key,
  repo: "acme/shop",
  project: "shop",
  at: dayAgo(day) + "T12:00:00Z",
  ...more,
});
const work = (id: string, day: number, more: Partial<HistoryRow> = {}) =>
  row("task:" + id, day, {
    task: id,
    title: "Job " + id,
    kind: "production",
    state: "done",
    pull: "acme/shop#" + id.slice(1),
    url: "https://github.com/acme/shop/pull/" + id.slice(1),
    ...more,
  });
const day = (n: number, rows: HistoryRow[], more: Partial<HistoryDay> = {}): HistoryDay => ({
  day: dayAgo(n),
  works: rows.length,
  things: rows.length,
  alone: 0,
  failed: 0,
  rows,
  ...more,
});
// The 14th had nothing.
const recent = (): HistoryHead[] =>
  Array.from({ length: 14 }, (_, i) => ({ day: dayAgo(13 - i), works: i === 5 ? 0 : i + 1, things: i === 5 ? 0 : i + 1, alone: 0, failed: i === 13 ? 1 : 0 }));
const counts = { production: 3, to_release: 2, failed: 1, report: 2, cancelled: 1 };

const today = () => [
  work("t1", 0, { alone: true, rounds: 1, additions: 5, deletions: 2, worked: 600, cost_usd: 1.5 }),
  work("t2", 0, { kind: "to_release" }),
  work("t3", 0, { kind: "failed", state: "failed", pull: undefined, url: undefined }),
  work("t4", 0, { kind: "report", pull: undefined, url: undefined }),
  row("pull:acme/shop#40", 0, { type: "pull", kind: "production", title: "By a person", pull: "acme/shop#40", url: "https://github.com/acme/shop/pull/40", author: "ana" }),
  row("bots:x", 0, {
    type: "bots",
    kind: "production",
    title: "",
    pulls: [50, 51].map((n) =>
      row("pull:acme/shop#" + n, 0, { type: "pull", kind: "production", title: "Bump " + n, pull: "acme/shop#" + n, bot: true, author: "dependabot[bot]" }),
    ),
  }),
  row("page:p1", 0, { type: "page", kind: "report", title: "The numbers", page: "p1", version: 2, task: "t4" }),
];
const yesterday = () => [
  row("release:acme/shop@v5.2", 1, { type: "release", title: "v5.2", changes: 2 }),
  row("guard:7", 1, { type: "flaky", title: "CI", guard: "The CI", detail: "TestPager", url: "https://github.com/acme/shop/runs/7" }),
  row("brain:2026-12-21T12:00:00Z", 1, {
    type: "brain",
    title: "",
    repo: undefined,
    project: undefined,
    changes: 2,
    shelves: [{ shelf: "projects/shop", keys: ["a.md", "b.md"] }],
  }),
  work("t5", 1),
];
const month = {
  first: dayAgo(60),
  days: Array.from({ length: 23 }, (_, i) => ({ day: dayAgo(22 - i), works: i === 22 ? 13 : 1, alone: 0, failed: i === 9 ? 1 : 0 })),
};
const first = (): History => ({
  recent: recent(),
  counts,
  days: [
    day(0, today(), { works: 5, alone: 1, failed: 1, merged: 3, reports: 2, worked: 600, additions: 5, deletions: 2, cost_usd: 4.2, unpriced: 2 }),
    day(1, yesterday(), { works: 1, merged: 1, versions: ["v5.2"] }),
  ],
  next: dayAgo(1),
});
const view = (r: HistoryRow) => ({
  task: {
    id: r.task,
    state: r.state,
    task: r.title,
    asked: "",
    repo: r.repo,
    source: "",
    created: "",
    wants_pr: true,
    can_go_on: true,
    pr_state: r.pull ? "merged" : undefined,
    report_only: r.kind === "report",
  },
});
const release = {
  repo: "acme/shop",
  name: "v5.2",
  at: dayAgo(1) + "T12:00:00Z",
  pulls: [
    { number: 5, title: "Keep the cart", author: "kamar", summary: "It keeps the cart.", task: "t5" },
    { number: 40, title: "By a person", author: "ana" },
  ],
  writing: false,
};
const waits = (): History => ({
  recent: recent(),
  counts,
  days: [],
  releases: [
    {
      repo: "acme/shop",
      project: "shop",
      after: "v5.2",
      after_at: dayAgo(1) + "T12:00:00Z",
      since: dayAgo(1) + "T13:00:00Z",
      todo: [
        { item: "deploy:2:1", what: "Run the migration" },
        { item: "deploy:2:2", what: "Tell the shops" },
      ],
      rows: [work("t2", 0, { kind: "to_release", day: dayAgo(0) })],
    },
  ],
});

// waiting is what the board says that waits for the user, and pullOf one of those with a pull request.
const board = (waiting: BoardWait[] = []) => ({ ideas: [], issues: [], working: [], waiting, ended: [], resolved: [] }) as unknown as Board;
const pullOf = (n: number, more: Partial<BoardWait> = {}): BoardWait => ({
  key: "pull:" + n,
  kind: "pull",
  title: "feat(cart): wait " + n,
  gist: "It keeps the cart.",
  repo: "acme/shop",
  project: "shop",
  task: "w" + n,
  since: dayAgo(0) + "T10:00:00Z",
  pull: { pull: "acme/shop#" + n, number: n, url: "https://github.com/acme/shop/pull/" + n, author: "kamar", state: "open", additions: 9, deletions: 1 },
  ...more,
});

const calendar = (from: string, to: string, of = "") => `/history/calendar?from=${from}&to=${to}${of}`;

let sent: { path: string; body: Record<string, unknown> }[] = [];
let asked: string[] = [];
let answers: Record<string, unknown> = {};
let told: ((e: { data: string }) => void)[] = [];
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  [sent, asked, told, phone] = [[], [], [], false];
  const older = (n: number): History => ({ days: [day(n, [work("t" + n, n)]), day(n + 1, [work("t" + (n + 1), n + 1)])], next: n < 10 ? dayAgo(n + 1) : undefined });
  answers = {
    "/me": {},
    "/frame": frame,
    "/machines": [],
    "/history": first(),
    "/board": board(),
    [calendar("2026-11-30", "2027-01-03")]: month,
    [`/history?before=${dayAgo(1)}`]: older(6),
    [`/history?before=${dayAgo(7)}`]: older(10),
    "/history?filter=failed": {
      recent: recent(),
      counts,
      days: [day(0, [today()[2]])],
    },
    "/history?filter=to_release&by=repo": waits(),
    "/releases/acme/shop/v5.2": release,
    "/pages/p1": {
      page: { id: "p1", title: "The numbers", version: 2, updated: "" },
      versions: [2, 1].map((version) => ({ version, frame: `/p/p1/${version}/x/`, files: ["index.html"] })),
      comments: [{ id: 1, version: 1, text: "Add the totals", at: "" }],
    },
    "/work/acme/shop/40": {
      pull: { pull: "acme/shop#40", number: 40, title: "By a person", author: "ana", state: "merged", created: "", files: 1, additions: 1, deletions: 0, files_touched: [] },
    },
    ...Object.fromEntries([...today(), ...yesterday()].filter((r) => r.type === "work").map((r) => ["/work/" + r.task, view(r)])),
    "/work/r1": { task: { id: "r1", state: "running", task: "It runs", asked: "", repo: "acme/shop", source: "", created: "", wants_pr: true, can_go_on: true } },
  };
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: phone && query.includes("820"), addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      set onmessage(hear: (e: { data: string }) => void) {
        told.push(hear);
      }
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    if (init?.method === "POST") {
      if (path !== "/presence") sent.push({ path, body: JSON.parse(String(init.body)) });
      return Response.json({ id: "n1" });
    }
    asked.push(path);
    const answer = answers[path] ?? (path.startsWith("/history") ? undefined : answers[path.split("?")[0]]);
    if (answer instanceof Error) return Response.json({ error: answer.message }, { status: 500 });
    if (path.startsWith("/work/") && !answer) return Response.json({ error: "no such task" }, { status: 404 });
    return answer ? Response.json(answer) : new Promise(() => {});
  });
});

async function close() {
  if (root) await act(async () => root!.unmount());
  root = undefined;
  box?.remove();
}

afterEach(async () => {
  await close();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

// Each test loads the page anew, and some do a dozen times: seconds, on a busy computer.
vi.setConfig({ testTimeout: 20_000 });

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open(address = "/tasks") {
  await close();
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
  await settle(30);
}

const $ = (selector: string) => document.querySelector<HTMLElement>(selector);
const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)];
const at = () => location.pathname + location.search;
const panel = () => $('[data-panel="work"]');
const click = async (el: Element | null | undefined) => {
  await act(async () => (el as HTMLElement).click());
  await settle(5);
};
// A report opens from its card, whose link is its title.
const press = (k: string) => click(rowOf(k)!.querySelector("h4 a") ?? rowOf(k));
const key = async (k: string) => {
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  await settle(5);
};
const rowOf = (k: string) => $(`[data-row="${k}"]`);
// The day shown, and none when the page has what is new or what a filter finds.
const shownDay = () => $('[data-look="day"]')?.dataset.day;
const look = () => $("[data-look]")?.dataset.look;
const foundDays = () => all('[data-look="found"] [data-day]').map((d) => d.dataset.day);
const listed = () => all("[data-listed]").map((d) => d.dataset.listed);
const inList = (n: number) => $(`[data-listed="${dayAgo(n)}"]`);
const place = (is: string) => $(`[data-place="${is}"]`);
const stats = () => all("[data-stat]").map((f) => [...f.children].map((x) => x.textContent).join(" "));
const rows = (within = "[data-history]") => all(within + " [data-row]").map((r) => r.dataset.row);
// The heading of some rows: its name and what goes after it. The mark of a project is its letter, before its name.
const bands = () => all("[data-band]").map((b) => b.dataset.band + b.textContent!.slice(b.textContent!.indexOf(b.dataset.band!) + b.dataset.band!.length));
const cell = (n: number) => $(`[data-day-cell="${dayAgo(n)}"]`);
const months = () => $("[data-month-button]");
const write = async (field: HTMLInputElement, words: string) => {
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(field, words);
    field.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settle(400);
};
const pick = async (repo: string) => {
  const select = $("[data-filter] select, [data-look] select") as HTMLSelectElement;
  await act(async () => {
    select.value = repo;
    select.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await settle(20);
};
const menuOf = async (k: string) => {
  await act(async () => void rowOf(k)!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 5, clientY: 5 })));
  await settle();
  return all("[data-does]").map((b) => b.dataset.does);
};

test("the page opens on the last day with something, whole, beside the days", async () => {
  await open();
  // The board is asked for what waits for the user, and nothing else.
  expect(asked.filter((p) => /^\/(history|tasks|pages|releases|work|brain|guards|board)/.test(p)).sort()).toEqual(["/board", "/history"]);
  expect([look(), shownDay(), $("[data-look] h2")?.textContent]).toEqual(["day", dayAgo(0), "Tuesday, December 22"]);
  expect(stats()).toEqual([
    "3 PRs Merged, 1 on its own",
    "1 piece of work Did not work out",
    "2 reports What they found",
    "10 min Of agents",
    "+5−2 Lines",
    "$4.20 Cost, with 2 not known",
  ]);
  // The reports go first and what was automatic last. What did not work out goes before the rest of its project.
  expect(rows()).toEqual(["task:t4", "page:p1", "task:t3", "task:t1", "task:t2", "pull:acme/shop#40", "bots:x"]);
  expect(bands()).toEqual(["Reports2", "shop4 · 2 in production · 1 to release · 1 did not work out10 min of agents", "Automatic1"]);
  // Each has what it took, and what it cost as an estimate.
  expect(rowOf("task:t1")!.querySelector("[data-facts]")?.textContent).toMatch(/^1 round · 10 min\+5−2\d+:00.[AP]M$/);
  expect(rowOf("task:t1")!.querySelector("[data-cost]")?.getAttribute("title")).toMatch(/^\$1\.50\. An estimate/);
  expect(rowOf("task:t2")!.querySelector("[data-cost]")).toBeNull();
});

test("the list says of each day what it was about, of which projects and how much, and the ones with nothing are not in it", async () => {
  answers["/history"] = {
    ...first(),
    recent: recent().map((d, i) =>
      i === 12
        ? { ...d, about: "The cart and the search", projects: ["shop", "blog", "docs", "api"], merged: 12, reports: 1, reviews: 2, versions: ["v5.2", "v5.1"], failed: 3 }
        : i === 11
          ? { ...d, top: "fix(cart): `keep` it", projects: ["shop"], merged: 1 }
          : i === 10
            ? { ...d, works: 0 }
            : d,
    ),
  };
  await open();
  expect(listed()).toEqual([0, 1, 2, 3, 4, 5, 6, 7, 9, 10, 11, 12, 13].map(dayAgo));
  expect(inList(0)?.getAttribute("aria-current")).toBe("true");
  const about = (n: number) => inList(n)!.querySelector("[data-about]")?.textContent;
  expect([about(1), about(2), about(3)]).toEqual(["The cart and the search", "fix(cart): keep it", "Only small things"]);
  expect(inList(1)!.textContent).toMatch(/^21Yesterday/);
  expect(inList(2)!.textContent).toMatch(/^20Sunday/);
  // With many projects some are not named.
  expect(inList(1)!.textContent).toContain("+2");
  expect([...inList(1)!.querySelectorAll("[data-counts] [title]")].map((c) => c.getAttribute("title"))).toEqual([
    "12 merged",
    "2 pull requests of others reviewed",
    "1 report",
    "2 versions",
    "3 did not work out",
  ]);
  expect(all("[data-days] h2").map((h) => h.textContent)).toEqual(["This week", "Last week", "December"]);
});

test("pressing a day opens it, and the arrows go to the ones beside it", async () => {
  await open();
  await click(inList(1));
  expect([at(), shownDay()]).toEqual(["/tasks?day=" + dayAgo(1), dayAgo(1)]);
  expect(inList(1)?.getAttribute("aria-current")).toBe("true");
  expect(bands()).toEqual(["shop1", "Versions1", "Automatic2"]);
  expect(rows()).toEqual(["task:t5", "release:acme/shop@v5.2", "guard:7", "brain:2026-12-21T12:00:00Z"]);
  expect(rowOf("release:acme/shop@v5.2")!.textContent).toContain("shop v5.2 released2 changes in production");
  expect(rowOf("guard:7")!.textContent).toContain("Guard: The CI");
  // Out of the projects, what happened has the mark of its own. The brain is of all of them.
  expect(["guard:7", "release:acme/shop@v5.2", "brain:2026-12-21T12:00:00Z"].map((k) => rowOf(k)!.querySelector(".sr-only")?.textContent)).toEqual(["shop", "shop", undefined]);
  await click($('[aria-label="The day after"]'));
  expect(shownDay()).toBe(dayAgo(0));
  expect($('a[aria-label="The day after"]')).toBeNull();
  // The one before the 15th is the 13th: the 14th had nothing.
  answers["/history?day=" + dayAgo(7)] = { days: [day(7, [work("t9", 7)])] };
  await open("/tasks?day=" + dayAgo(7));
  expect($('[aria-label="The day before"]')?.dataset.turn).toBe(dayAgo(9));
});

test("each work says what it did, and one that did not work out why and whether it was done again", async () => {
  const [t1, t2, t3, t4, pull, bots] = today();
  const mine = { ...pull, key: "pull:acme/shop#41", pull: "acme/shop#41", author: "me", mine: true, gist: "It is mine." };
  answers["/history"] = {
    ...first(),
    days: [
      day(0, [
        { ...t1, title: "feat(cart): keep the cart (ENG-1)", issue: "ENG-1", gist: "The cart is **kept**." },
        { ...t2, gist: undefined },
        { ...t3, why: "the disk is full", again: dayAgo(0) + "T14:00:00Z" },
        { ...t4, kind: "failed", state: "failed", why: "the disk is full" },
        { ...pull, gist: "It sorts." },
        mine,
        { ...bots, author: "dependabot[bot]" },
      ]),
    ],
  };
  await open();
  const gist = (k: string) => rowOf(k)!.querySelector("[data-gist]")?.textContent;
  const why = (k: string) => rowOf(k)!.querySelector("[data-why]")?.textContent;
  // The title is said without what the row says apart, and what it did without marks.
  expect(rowOf("task:t1")!.querySelector("[data-title]")?.getAttribute("title")).toBe("Keep the cart");
  expect(rowOf("task:t1")!.textContent).toContain("ENG-1");
  expect([gist("task:t1"), gist("task:t2")]).toEqual(["The cart is kept.", undefined]);
  expect(why("task:t3")).toMatch(/^The disk is full\.Done again, it went in at \d+:00.[AP]M\.$/);
  expect(why("task:t4")).toBe("The disk is full.");
  // Who opened it is said only of what is not the user's.
  const by = (k: string) => rowOf(k)!.querySelector("[data-by]")?.textContent;
  expect([gist("pull:acme/shop#40"), by("pull:acme/shop#40"), gist("pull:acme/shop#41"), by("pull:acme/shop#41")]).toEqual(["It sorts.", "ana", "It is mine.", undefined]);
  expect(rowOf("bots:x")!.textContent).toContain("2 updates of dependencies");
  expect(gist("bots:x")).toBe("shop, by dependabot");
});

test("a day an agent wrote of is told in its words, by topics, and the rest goes by project", async () => {
  const [t1, t2, t3, ...rest] = today();
  answers["/history"] = {
    ...first(),
    days: [
      day(0, [{ ...t1, short: "The cart is kept", gist: "It stays between visits." }, t2, t3, ...rest, work("b1", 0, { repo: "acme/blog", project: "blog" })], {
        text: { summary: "The cart got better, and search too.", topics: [{ name: "The cart", rows: ["task:t1", "task:gone"] }] },
      }),
    ],
  };
  await open();
  expect($("[data-told]")?.textContent).toBe("The cart got better, and search too.");
  // How they ended goes in a heading only when it was in several ways.
  expect(bands()).toEqual(["Reports2", "The cart110 min of agents", "shop3 · 1 in production · 1 to release · 1 did not work out", "blog1", "Automatic1"]);
  // It has the short title there, with its own at hand.
  const title = rowOf("task:t1")!.querySelector("[data-title]");
  expect([title?.textContent, title?.getAttribute("title")]).toEqual(["The cart is keptWent in on its own, with nobody looking", "Job t1"]);
  expect($('[data-deed="day-text"]')).toBeNull();
});

test("a day nobody wrote of says what there is, and is written when asked for", async () => {
  answers["/history"] = { ...first(), days: [day(0, today()), day(1, yesterday(), { asks: true })] };
  await open();
  expect($("[data-told]")?.textContent).toBe("3 pull requests went in at shop. “Job t3” did not work out.");
  await click(inList(1));
  expect($("[data-told]")?.textContent).toBe("1 pull request went in at shop. Nothing failed.Write the summary");
  answers["/history"] = { ...first(), days: [day(0, today()), day(1, yesterday(), { text: { writing: true } })] };
  await click($('[data-deed="day-text"]'));
  expect(sent).toEqual([{ path: "/history/text", body: { day: dayAgo(1) } }]);
  expect($('[data-told] [role="status"]')?.textContent).toBe("Claude is writing the summary");
  expect($('[data-deed="day-text"]')).toBeNull();
  // One that could not be written says why, and can be asked for again.
  for (const [text, says] of [
    [{ error: "the Claude plan ran out", why: "plan" }, "The plan ran out before Claude wrote the summary"],
    [{ error: "claude: not found", why: "claude" }, "Claude Code is not installed on kamar's server, or is signed out"],
    [{ error: "the agent stopped: error_max_turns" }, "The summary could not be written: the agent stopped"],
    // What kamar has no words for is not read to the user in another language.
    [{ error: "context deadline exceeded" }, "The summary could not be written"],
  ] as const) {
    answers["/history"] = { ...first(), days: [day(1, yesterday(), { asks: true, text })] };
    await open("/tasks?day=" + dayAgo(1));
    expect($("[data-text-failed]")?.textContent).toBe(says);
    expect($('[data-deed="day-text"]')?.textContent).toBe("Write it again");
  }
});

test("a report says in its card what it answers, and a day shows how some of its works look", async () => {
  const shot = (n: number) => ({ image: { url: `/api/tasks/t${n}/evidence/1/a.png` } });
  const [t1, t2, t3, t4] = today();
  answers["/history"] = {
    ...first(),
    days: [day(0, [{ ...t1, ...shot(1) }, { ...t2, ...shot(2) }, t3, { ...t4, gist: "It resolved **8 of 40**.", worked: 600, schedule: "How much it resolves" }])],
  };
  await open();
  const card = rowOf("task:t4")!;
  expect(card.querySelector("h4")?.textContent).toBe("How much it resolves");
  expect(card.querySelector("[data-gist]")?.textContent).toBe("It resolved 8 of 40.");
  expect(all("[data-shot]").map((s) => s.dataset.shot)).toEqual(["task:t1", "task:t2"]);
  await click($('[data-shot="task:t2"]'));
  expect([at(), panel()?.dataset.work]).toEqual(["/tasks?work=t2", "t2"]);
  // One whose file is gone is not a hole.
  await act(async () => void $('[data-shot="task:t1"] img')!.dispatchEvent(new Event("error")));
  expect(all("[data-shot]").map((s) => s.dataset.shot)).toEqual(["task:t2"]);
});

test("the review of another's pull request says who opened it and what it asks for, and opens it", async () => {
  const review = (n: number, more: Partial<HistoryRow>) => row("review:" + n, 0, { type: "review", title: "Sort it", pull: "acme/shop#" + n, author: "ana", ...more });
  answers["/history"] = {
    ...first(),
    days: [day(0, [review(40, { verdict: "change", findings: 3 }), review(41, { verdict: "merge" }), review(42, { verdict: "close" })], { reviews: 3 })],
  };
  await open();
  expect(bands()).toEqual(["Reviewed pull requests of others3"]);
  expect(all("[data-verdict]").map((v) => v.textContent)).toEqual(["Asks for 3 changes", "Fine to merge", "Better to close it"]);
  expect(rowOf("review:40")!.querySelector("[data-by]")?.textContent).toBe("ana");
  await click(rowOf("review:40"));
  expect([at(), panel()?.querySelector("h2")?.textContent]).toEqual(["/tasks?work=acme/shop/40", "By a person"]);
});

test("what the same guard did several times is a line that unfolds, and what it did once is told", async () => {
  const guard = (n: number, more: Partial<HistoryRow> = {}) =>
    row("guard:" + n, 0, { type: "guard", title: "", guard: "Red main", outcome: "billing", at: dayAgo(0) + `T1${n}:00:00Z`, ...more });
  answers["/history"] = { ...first(), days: [day(0, [guard(1), guard(2), guard(3, { guard: "New errors", outcome: "task" })], { works: 0 })] };
  await open();
  expect([rows(), bands()]).toEqual([["guard:3"], ["Automatic2"]]);
  expect(rowOf("guard:3")!.textContent).toContain("New errors in shopIt started a piece of work");
  expect($("[data-fold]")?.textContent).toMatch(/^Red main in shopit went off 2 times: /);
  await click($("[data-fold]"));
  expect(rows()).toEqual(["guard:1", "guard:2", "guard:3"]);
  await click(rowOf("guard:1"));
  expect(at()).toBe(`/tasks?work=guard:1&on=${dayAgo(0)}`);
  expect($('[data-happened="guard"]')?.textContent).toContain("GitHub ran none of it");
});

test("two projects with a topic of the same name fold each on its own", async () => {
  answers["/history"] = {
    ...first(),
    days: [
      day(0, [work("t1", 0), work("b1", 0, { repo: "acme/blog", project: "blog" })], {
        text: {
          summary: "Both have it.",
          topics: [
            { name: "Search", rows: ["task:t1"] },
            { name: "Search", rows: ["task:b1"] },
          ],
        },
      }),
    ],
  };
  await open();
  await click(all('[data-band="Search"] button')[0]);
  expect(rows()).toEqual(["task:b1"]);
});

test("the heading of some rows folds them, and J passes over what is folded", async () => {
  await open();
  const heading = () => $('[data-band="shop"] button')!;
  expect(heading().getAttribute("aria-expanded")).toBe("true");
  await click(heading());
  expect([rows(), heading().getAttribute("aria-expanded")]).toEqual([["task:t4", "page:p1", "bots:x"], "false"]);
  await press("page:p1");
  expect($("[data-at]")?.textContent).toBe("2 of 2");
  await key("j");
  expect(at()).toBe("/tasks?work=page:p1");
  // What opens in it by its address unfolds it.
  await open("/tasks");
  expect(rows()).toContain("task:t1");
});

// seen says when the user was last at the history, and what is new to them then.
const seen = async (last: string, now = dayAgo(0) + "T18:00:00Z", address = "/tasks") => {
  vi.useFakeTimers({ toFake: ["Date"], now: new Date(now) });
  if (last) localStorage.setItem("kamar.history.seen", JSON.stringify({ since: 0, last: Date.parse(last) }));
  await open(address);
};

test("who comes back finds first what ended while they were away, with what waits for them", async () => {
  const late = work("t6", 1, { at: dayAgo(1) + "T19:00:00Z" });
  answers["/history"] = { ...first(), days: [day(0, today()), day(1, [late, ...yesterday()])] };
  answers["/board"] = board([pullOf(7), pullOf(8, { since: dayAgo(3) + "T10:00:00Z" })]);
  await seen(dayAgo(1) + "T15:00:00Z");
  expect([look(), $("[data-look] h2")?.textContent]).toEqual(["new", expect.stringMatching(/^While you were awaysince yesterday at \d+:00.[AP]M$/)]);
  expect($("[data-told]")?.textContent).toBe("4 pull requests went in at shop. “Job t3” did not work out.");
  expect(stats().slice(0, 3)).toEqual(["2 Waiting for you", "4 PRs Merged, 1 on its own", "1 piece of work Did not work out"]);
  // It goes by how it ended, and what the user had seen of the day before is not there.
  expect(bands()).toEqual(["Waiting for you2Go through the 2", "Did not work out1", "Merged4 · 3 in production · 1 to release", "Reports2", "Automatic1"]);
  expect(rows()).toEqual(["wait:pull:7", "wait:pull:8", "task:t3", "task:t6", "task:t1", "task:t2", "pull:acme/shop#40", "task:t4", "page:p1", "bots:x"]);
  expect(rowOf("task:t6")!.querySelector("time")?.textContent).toMatch(/^Dec 21, /);
  // It is a place of the list, and so says today of what waits.
  expect([place("new")?.textContent, place("new")?.getAttribute("aria-current")]).toEqual(["While you were away2 wait for you", "true"]);
  expect(inList(0)!.querySelector("[data-waits]")?.textContent).toBe("2 wait for you");
  await click(inList(0));
  expect([look(), place("new")?.getAttribute("aria-current")]).toEqual(["day", null]);
  await click(place("new"));
  expect([at(), look()]).toEqual(["/tasks?day=new", "new"]);
});

test("a pull request reviewed and merged the same day is passed over once, and only the row pressed says it is open", async () => {
  const review = row("review:1", 0, { type: "review", title: "By a person", pull: "acme/shop#40", author: "ana", verdict: "merge" });
  const merged = today()[4]!;
  answers["/history"] = { ...first(), days: [day(0, [work("t1", 0), merged, work("t2", 0), review])] };
  await open("/tasks?day=" + dayAgo(0));
  const marked = () => all('[data-row][aria-current="true"]').map((r) => r.dataset.row);
  expect(rows()).toEqual(["task:t1", "pull:acme/shop#40", "task:t2", "review:1"]);
  await click(rowOf("task:t1"));
  const went = [];
  for (let i = 0; i < 4; i++) {
    await key("j");
    went.push(marked().join());
  }
  expect(went).toEqual(["pull:acme/shop#40", "task:t2", "task:t2", "task:t2"]);
  // Its review is what was pressed: it goes on from there, and what opens says how the pull request stands.
  await click(rowOf("review:1"));
  await settle(20);
  expect(panel()?.textContent).toContain("Merged");
  expect([panel()?.dataset.work, marked(), $("[data-at]")?.textContent]).toEqual(["acme/shop/40", ["review:1"], expect.stringMatching(/^3 of 3/)]);
  await key("k");
  expect(marked()).toEqual(["task:t2"]);
  await key("k");
  expect(marked()).toEqual(["pull:acme/shop#40"]);
});

test("a pull request that waits, reviewed while the user was away, is passed over once too", async () => {
  answers["/board"] = board([pullOf(8, { task: undefined })]);
  answers["/history"] = {
    ...first(),
    days: [day(0, [work("t1", 0), row("review:1", 0, { type: "review", title: "Wait 8", pull: "acme/shop#8", author: "ana", verdict: "merge" })])],
  };
  await seen(dayAgo(0) + "T09:00:00Z");
  expect(rows()).toEqual(["wait:pull:8", "task:t1", "review:1"]);
  await click(rowOf("wait:pull:8")!.querySelector("h4 a"));
  expect(all('[data-row][aria-current="true"]').map((r) => r.dataset.row)).toEqual(["wait:pull:8"]);
  await key("j");
  await key("j");
  expect(at()).toBe("/tasks?day=new&work=t1");
});

test("who opens one thing from a notification has not been at the history until they leave it", async () => {
  await seen(dayAgo(1) + "T15:00:00Z", undefined, "/tasks?work=t1");
  expect(panel()?.dataset.work).toBe("t1");
  vi.setSystemTime(new Date(dayAgo(0) + "T23:00:00Z"));
  await open("/tasks?work=t1");
  // What ended before that is still new.
  expect([look(), rows().includes("task:t3")]).toEqual(["new", true]);
  await key("Escape");
  expect([panel(), look()]).toEqual([null, "new"]);
  vi.setSystemTime(new Date(dayAgo(-1) + "T23:00:00Z"));
  await open();
  expect(look()).toBe("day");
});

test("what was new stays while the user is there, and is gone once they left and came back with nothing", async () => {
  await seen(dayAgo(1) + "T15:00:00Z");
  expect(look()).toBe("new");
  vi.setSystemTime(new Date(dayAgo(0) + "T19:00:00Z"));
  await open();
  expect(look()).toBe("new");
  // What ended once they were back is not among it.
  answers["/history"] = { ...first(), days: [day(0, [work("t9", 0, { at: dayAgo(0) + "T19:30:00Z" }), ...today()]), day(1, yesterday())] };
  await open();
  expect(rows()).not.toContain("task:t9");
  vi.setSystemTime(new Date(dayAgo(-1) + "T19:00:00Z"));
  await open();
  expect(rows()).toEqual(["task:t9"]);
  vi.setSystemTime(new Date(dayAgo(-2) + "T19:00:00Z"));
  await open();
  expect([look(), place("new")]).toEqual(["day", null]);
  // Its address says there was nothing.
  await open("/tasks?day=new");
  expect([look(), $("[data-none]")?.textContent]).toEqual(["new", "Nothing ended while you were away"]);
});

test("who was away for long finds what ended in the last week, and who comes for the first time a day", async () => {
  await seen(dayAgo(40) + "T15:00:00Z");
  expect($("[data-look] h2")?.textContent).toBe("While you were awayin the last week");
  expect(rows()).toEqual(expect.arrayContaining(["task:t1", "task:t5"]));
  localStorage.clear();
  await open();
  expect(look()).toBe("day");
});

test("what waits opens beside, J goes on through it to what ended, and what is of neither opens in the inbox", async () => {
  answers["/board"] = board([
    {
      key: "setup:https://github.com/acme/blog.git:2026-12-22T09:00:00Z",
      kind: "setup",
      title: "acme/blog",
      repo: "acme/blog",
      project: "blog",
      since: dayAgo(0) + "T11:00:00Z",
      setup: "ready",
    },
    { ...pullOf(7), kind: "question", pull: undefined, question: "Which one?", since: dayAgo(0) + "T10:30:00Z" },
    pullOf(8),
  ]);
  answers["/work/w7"] = view(work("w7", 0, { state: "waiting" }));
  answers["/work/w8"] = view(work("w8", 0));
  await seen(dayAgo(0) + "T09:00:00Z");
  const card = (k: string) => rowOf("wait:" + k)!.querySelector("h4")!;
  const [setup] = rows();
  expect(rowOf(setup!)!.textContent).toContain("Its setup is ready to read");
  expect(rowOf(setup!)!.querySelector("a")?.getAttribute("href")).toMatch(/^\/\?work=wait:setup/);
  // A question goes before the title of its work.
  expect([card("pull:7").textContent, card("pull:8").textContent]).toEqual(["Which one?", "Wait 8"]);
  await click(card("pull:8").querySelector("a"));
  expect([at(), panel()?.dataset.work]).toEqual(["/tasks?day=new&work=w8", "w8"]);
  await key("j");
  expect(at()).toBe("/tasks?day=new&work=t3");
  await key("k");
  await key("k");
  expect(at()).toBe("/tasks?day=new&work=w7");
  // Folded, it is passed over.
  await click($('[data-band="Waiting for you"] button'));
  await click(rowOf("task:t3"));
  expect($("[data-at]")?.textContent).toMatch(/^1 of /);
});

test("the filters are asked for with their numbers, each finds its own by days, and taking them off goes back to the day", async () => {
  answers["/history"] = { ...first(), counts: { ...counts, cancelled: 0 } };
  answers["/history?filter=all"] = first();
  await open("/tasks?day=" + dayAgo(1));
  expect(all("[data-history-filter]")).toEqual([]);
  await click($("[data-filter-button]"));
  await settle(20);
  expect([at(), look()]).toEqual([`/tasks?filter=all&day=${dayAgo(1)}`, "found"]);
  const pills = () => all("[data-history-filter]").map((b) => b.dataset.historyFilter + "=" + b.textContent);
  expect(pills()).toEqual(["all=All", "production=In production3", "to_release=To release2", "failed=Did not work out1", "report=Reports2", "cancelled=Cancelled1"]);
  expect(foundDays()).toEqual([dayAgo(0), dayAgo(1)]);
  expect($(`[data-day="${dayAgo(0)}"] [data-choose]`)?.textContent).toBe("TodayDecember 225 pieces of work · $1.50 · 1 did not work out");
  for (const filter of ["production", "failed", "report"] as const) {
    const own = today().filter((r) => r.kind === filter && r.type === "work");
    answers["/history?filter=" + filter] = { recent: recent(), counts, days: [day(0, own)] };
    await click($(`[data-history-filter="${filter}"]`));
    await settle(20);
    expect(at()).toBe(`/tasks?filter=${filter}&day=${dayAgo(1)}`);
    expect(asked).toContain("/history?filter=" + filter);
    expect(rows()).toEqual(own.map((r) => r.key));
  }
  await click($("[data-filter-button]"));
  expect([at(), shownDay()]).toEqual(["/tasks?day=" + dayAgo(1), dayAgo(1)]);
  // One that is on stays in sight though it has nothing.
  answers["/history?filter=cancelled"] = { recent: recent(), counts: { ...counts, cancelled: 0 }, days: [] };
  await open("/tasks?filter=cancelled");
  expect($('[data-history-filter="cancelled"]')?.getAttribute("aria-pressed")).toBe("true");
  expect($("[data-empty]")?.textContent).toBe("Nothing with this filter");
});

test("a day among what was found opens whole", async () => {
  await open("/tasks?filter=failed");
  expect(foundDays()).toEqual([dayAgo(0)]);
  await click($(`[data-choose="${dayAgo(0)}"]`));
  expect([at(), shownDay(), rows().length]).toEqual(["/tasks?day=" + dayAgo(0), dayAgo(0), 7]);
});

test("words find what has them in any day, with a repository too, and there is a way back", async () => {
  answers["/history?q=cart"] = { recent: recent(), counts, days: [day(0, [today()[0]])] };
  answers["/history?filter=all&q=cart&repo=acme%2Fshop"] = { recent: recent(), counts, days: [day(2, [work("t7", 2)])] };
  await open("/tasks?day=" + dayAgo(1));
  const field = $("[data-filter] input") as HTMLInputElement;
  await write(field, "cart");
  expect([at(), foundDays(), rows()]).toEqual([`/tasks?q=cart&day=${dayAgo(1)}`, [dayAgo(0)], ["task:t1"]]);
  await pick("acme/shop");
  expect([at(), foundDays()]).toEqual([`/tasks?q=cart&filter=all&repo=acme/shop&day=${dayAgo(1)}`, [dayAgo(2)]]);
  await pick("");
  await open(`/tasks?q=cart&day=${dayAgo(1)}`);
  await write($("[data-filter] input") as HTMLInputElement, "");
  expect([at(), shownDay()]).toEqual(["/tasks?day=" + dayAgo(1), dayAgo(1)]);
});

test("the days before those the page came with are asked for by the list, six weeks at a time", async () => {
  const before = calendar("2026-10-28", "2026-12-08");
  answers[before] = { first: dayAgo(50), days: [day(50, []), day(14, [])].map(({ rows: _, ...d }) => ({ ...d, works: 3, things: 3 })) };
  await open();
  expect([listed().at(-1), $("[data-older]")?.textContent]).toEqual([dayAgo(13), "Bringing the ones before…"]);
  await click($("[data-older]"));
  await settle(20);
  expect([listed().slice(-2), $("[data-older]")]).toEqual([[dayAgo(14), dayAgo(50)], null]);
  expect(all("[data-days] h2").map((h) => h.textContent)).toEqual(["This week", "Last week", "December", "November"]);
});

test("a day of long ago is chosen by its address, with the list down to it, and one with nothing says so", async () => {
  answers[calendar("2026-10-28", "2026-12-08")] = { first: dayAgo(60), days: [{ day: dayAgo(20), works: 1, things: 1, alone: 0, failed: 0, about: "The first cart" }] };
  answers["/history?day=" + dayAgo(20)] = { days: [day(20, [work("t20", 20)], { merged: 1, cost_usd: 2 })] };
  await open("/tasks?day=" + dayAgo(20));
  await settle(20);
  expect([shownDay(), rows(), stats()]).toEqual([dayAgo(20), ["task:t20"], ["1 PR Merged", "$2.00 Cost"]]);
  expect(inList(20)?.getAttribute("aria-current")).toBe("true");
  answers["/history?day=" + dayAgo(8)] = { days: [day(8, [])] };
  await open("/tasks?day=" + dayAgo(8));
  expect([shownDay(), $("[data-none]")?.textContent, $("[data-stats]")]).toEqual([dayAgo(8), "Nothing that day", null]);
});

test("a day that cannot be brought says why, and is asked for again", async () => {
  answers["/history?day=" + dayAgo(3)] = new Error("kamar is restarting");
  await open("/tasks?day=" + dayAgo(3));
  expect($('[data-look="day"] [role="alert"]')?.textContent).toContain("kamar is restarting");
  answers["/history?day=" + dayAgo(3)] = { days: [day(3, [work("t9", 3)])] };
  await click($('[data-look="day"] [role="alert"] button'));
  await settle(20);
  expect(rows()).toEqual(["task:t9"]);
});

test("an address with what is no day, or one that has not come, opens on the last with something", async () => {
  for (const day of ["soon", "2026-13-40", dayAgo(-3)]) {
    await open("/tasks?day=" + day);
    expect([look(), shownDay()]).toEqual(["day", dayAgo(0)]);
  }
});

test("the link of the board to yesterday opens that day", async () => {
  await open("/tasks?day=yesterday");
  expect(shownDay()).toBe(dayAgo(1));
});

test("the month says how much ended each day and which had something that did not work out, and goes back a month", async () => {
  await open();
  expect($("[data-month]")).toBeNull();
  await click(months());
  await settle(20);
  expect($("[data-month] h3")?.textContent).toBe("December");
  expect(cell(0)?.getAttribute("aria-label")).toBe("Today: 13 finished, 1 did not work out");
  expect(cell(1)?.getAttribute("aria-label")).toBe("Yesterday: 13 finished");
  // A day with nothing is not said to have 0, the one with the most is the darkest and one that has not come is not pressed.
  expect(cell(8)?.getAttribute("aria-label")).toBe("Monday, December 14");
  expect([cell(8), cell(13), cell(0)].map((c) => c!.dataset.shade)).toEqual(["0", "1", "4"]);
  expect((cell(-1) as HTMLButtonElement).disabled).toBe(true);
  const [before, after] = all("[data-month] button").slice(0, 2) as HTMLButtonElement[];
  expect([before.disabled, after.disabled]).toEqual([false, true]);
  answers[calendar("2026-10-26", "2026-12-06")] = {
    first: "2026-11-05",
    days: [
      { day: "2026-11-09", works: 3, alone: 0, failed: 0 },
      { day: "2026-11-10", works: 2, alone: 0, failed: 2 },
    ],
  };
  await click(before);
  await settle(20);
  expect($("[data-month] h3")?.textContent).toBe("November");
  expect($('[data-day-cell="2026-11-09"]')?.getAttribute("aria-label")).toBe("Monday, November 9: 3 finished");
  expect($('[data-day-cell="2026-11-10"]')?.getAttribute("aria-label")).toBe("Tuesday, November 10: 2 did not work out");
  // Before the first that ended there is nothing to go to.
  expect((all("[data-month] button")[0] as HTMLButtonElement).disabled).toBe(true);
  await click(all("[data-month] button")[1]);
  await click(cell(1));
  expect([at(), shownDay(), cell(1)?.getAttribute("aria-pressed")]).toEqual(["/tasks?day=" + dayAgo(1), dayAgo(1), "true"]);
  await click(months());
  expect([$("[data-month]"), months()?.getAttribute("aria-pressed")]).toEqual([null, "false"]);
});

test("with a project the page and its days are of it, with no marks, and a phone says which one", async () => {
  localStorage.setItem("kamar.project", "shop");
  answers["/history?project=shop"] = { ...first(), recent: recent().map((b) => ({ ...b, projects: ["shop"], works: 2, failed: 0 })) };
  await open();
  expect(asked.filter((p) => p.startsWith("/history"))).toEqual(["/history?project=shop"]);
  expect(inList(1)!.querySelector(".sr-only")?.textContent).not.toBe("shop");
  await click(months());
  expect(asked).toContain(calendar("2026-11-30", "2027-01-03", "&project=shop"));
  phone = true;
  await open();
  expect($("[data-phone-project]")?.textContent).toContain("shop");
});

test("on a phone the days are a page and each day another, with the way back and to those beside it", async () => {
  phone = true;
  await open();
  expect([listed().length, look(), rows()]).toEqual([13, undefined, []]);
  expect(all("[data-listed][aria-current]")).toEqual([]);
  await click(inList(1));
  expect([at(), listed(), shownDay()]).toEqual(["/tasks?day=" + dayAgo(1), [], dayAgo(1)]);
  expect($("[data-day-head] h1")?.textContent).toBe("Yesterday");
  await click($('[data-day-head] [aria-label="The day after"]'));
  expect([shownDay(), $("[data-day-head] h1")?.textContent]).toEqual([dayAgo(0), "Today"]);
  await click($('[data-day-head] [aria-label="Back to the days"]'));
  expect([at(), listed().length]).toEqual(["/tasks", 13]);
  await click(months());
  await settle(20);
  await click(cell(1));
  expect([at(), $("[data-month]")]).toEqual(["/tasks?day=" + dayAgo(1), null]);
  await seen(dayAgo(1) + "T15:00:00Z");
  await click(place("new"));
  expect([at(), look(), $("[data-day-head] h1")?.textContent]).toEqual(["/tasks?day=new", "new", "While you were away"]);
});

test("a phone shows how each one ended and what it took, and what opens takes all of it", async () => {
  phone = true;
  await open("/tasks?day=" + dayAgo(0));
  expect(rowOf("task:t1")!.textContent).toMatch(/^In productionJob t1.*PR 1 · 1 round · 10 min · \+5−2/);
  // What is not out yet says so in words, once.
  expect(rowOf("task:t2")!.textContent).toMatch(/^Job t2To release · PR 2/);
  await click(rowOf("task:t2"));
  expect(panel()?.className).toContain("fixed inset-0");
});

test("what has no cost known says so, and never 0", async () => {
  answers["/history"] = { ...first(), days: [day(0, [work("t1", 0)], { unpriced: 1 })] };
  await open();
  expect(stats().at(-1)).toBe("Not known Cost");
});

test("what the page is about goes in with the shared animation, which stands still for who asks", async () => {
  await open("/tasks");
  const { rise } = await import("./look");
  expect(rise).toContain("motion-reduce:animate-none");
  expect(rise.split(" ").every((c) => $("[data-look]")!.classList.contains(c))).toBe(true);
});

test("a work and a pull request open the same panel as on the board, and J and K pass by the list", async () => {
  await open();
  await click(rowOf("task:t1"));
  expect(at()).toBe("/tasks?work=t1");
  expect(panel()?.dataset.work).toBe("t1");
  expect(panel()?.querySelector("h2")?.textContent).toBe("Job t1");
  // The two reports and t3, which did not work out, go before it.
  expect($("[data-at]")?.textContent).toBe("4 of 6");
  expect(asked.filter((p) => p.startsWith("/work/page"))).toEqual([]);
  await key("j");
  expect(at()).toBe("/tasks?work=t2");
  await key("k");
  expect(at()).toBe("/tasks?work=t1");
  await click(rowOf("pull:acme/shop#40"));
  expect(at()).toBe("/tasks?work=acme/shop/40");
  expect(panel()?.querySelector("h2")?.textContent).toBe("By a person");
  // The robots' row unfolds in the place of opening.
  await key("Escape");
  expect(at()).toBe("/tasks");
  await click(rowOf("bots:x"));
  expect(panel()).toBeNull();
  expect(rowOf("pull:acme/shop#50")?.getAttribute("href")).toBe("/tasks?work=acme/shop/50");
});

test("passing on brings the days before as the last one comes near, though the list is not seen", async () => {
  phone = true;
  const found = (n: number, next = ""): History => ({
    recent: recent(),
    counts,
    days: [day(n, [work("t" + n, n)]), day(n + 1, [work("t" + (n + 1), n + 1)])],
    next: next || undefined,
  });
  answers["/history?filter=production"] = found(5, dayAgo(6));
  answers[`/history?filter=production&before=${dayAgo(6)}`] = found(7, dayAgo(8));
  answers[`/history?filter=production&before=${dayAgo(8)}`] = found(9);
  await open("/tasks?filter=production&work=t5");
  await settle(20);
  const older = () => asked.filter((p) => p.includes("before="));
  expect([older(), $("[data-at]")?.textContent]).toEqual([[`/history?filter=production&before=${dayAgo(6)}`], "1 of 4"]);
  for (const id of ["t6", "t7", "t8", "t9", "t10"]) {
    await key("j");
    await settle(20);
    expect(panel()?.dataset.work).toBe(id);
  }
  expect([$("[data-at]")?.textContent, older().length]).toEqual(["6 of 6", 2]);
});

test("a page passed to from a work with all the width has it too", async () => {
  await open("/tasks?work=t4");
  await key("f");
  expect(panel()?.dataset.wide).toBe("true");
  await key("j");
  expect(at()).toBe("/tasks?work=page:p1");
  expect(panel()?.dataset.wide).toBe("true");
  expect(panel()?.className).toContain("flex-1");
  // With all of it, the key gives the list its place back, and then opens the page alone.
  await key("f");
  expect(at()).toBe("/tasks?work=page:p1");
  expect(panel()?.dataset.wide).toBeUndefined();
  await key("f");
  expect(at()).toBe("/pages/p1");
});

test("a page opens to be read there, with its versions and comments, and passes to what is next", async () => {
  await open();
  await press("page:p1");
  expect(at()).toBe("/tasks?work=page:p1");
  expect(panel()?.querySelector("iframe")?.getAttribute("src")).toBe("/p/p1/2/x/");
  expect(all('[data-panel="work"] select option')).toHaveLength(2);
  expect(panel()?.textContent).toContain("Add the totals");
  await key("j");
  expect(panel()?.dataset.work).toBe("t3");
  await key("k");
  await key("f");
  expect(at()).toBe("/pages/p1");
  expect($("iframe")?.getAttribute("src")).toBe("/p/p1/2/x/");
});

test("a release opens its pull requests with what each does, and its notes are only written when asked for", async () => {
  await open("/tasks?day=" + dayAgo(1));
  await click(rowOf("release:acme/shop@v5.2"));
  expect(all("[data-release-pull]").map((p) => p.textContent)).toEqual(["Keep the cartIt keeps the cart.#5", "By a person#40"]);
  expect(sent).toEqual([]);
  await click($('[data-deed="write"]'));
  expect(sent).toEqual([{ path: "/releases/notes", body: { repo: "acme/shop", name: "v5.2", again: false } }]);
  // Each opens its own panel, and closing that goes back to the release.
  await click($('[data-release-pull="5"]'));
  expect(at()).toBe(`/tasks?day=${dayAgo(1)}&work=t5&of=release:acme/shop@v5.2`);
  await key("Escape");
  expect(at()).toBe(`/tasks?day=${dayAgo(1)}&work=release:acme/shop@v5.2`);
});

test("what opens from a release or from another work keeps the day chosen, and so does closing it", async () => {
  const chosen = dayAgo(1);
  await open("/tasks?day=" + chosen);
  await click(rowOf("release:acme/shop@v5.2"));
  await click($('[data-release-pull="5"]'));
  expect([at(), shownDay()]).toEqual([`/tasks?day=${chosen}&work=t5&of=release:acme/shop@v5.2`, chosen]);
  await key("Escape");
  expect([at(), shownDay()]).toEqual([`/tasks?day=${chosen}&work=release:acme/shop@v5.2`, chosen]);
  const { workHere } = await import("~/data/prs");
  history.replaceState(null, "", `/tasks?filter=failed&day=${chosen}&work=t3`);
  expect(workHere("acme/shop/7")).toBe(`/tasks?filter=failed&day=${chosen}&work=acme/shop/7`);
});

test("a release with its notes shows them, and one that could not be written says why", async () => {
  answers["/releases/acme/shop/v5.2"] = {
    ...release,
    notes: {
      headline: "The cart stays",
      summary: "It is kept.",
      groups: [{ title: "Cart", items: ["Kept between devices"] }],
      risks: [{ level: "high", what: "Old carts", pull: 5 }],
    },
  };
  await open("/tasks?work=release:acme/shop@v5.2");
  expect(panel()?.querySelector("h2")?.textContent).toBe("The cart stays");
  expect($("[data-notes]")?.textContent).toContain("Kept between devices");
  expect($("[data-notes]")?.textContent).toContain("Old carts#5");
  expect($('[data-deed="write"]')).toBeNull();
  answers["/releases/acme/shop/v5.2"] = { ...release, notes: { error: "no plan left" } };
  await open("/tasks?work=release:acme/shop@v5.2");
  expect($("[data-unwritten]")?.textContent).toContain("no plan left");
  expect($('[data-deed="write"]')).not.toBeNull();
});

test("what happened as the day changed opens by the day it is of for kamar", async () => {
  const guard = { ...yesterday()[1]!, at: dayAgo(1) + "T23:30:00Z" };
  answers["/history"] = { ...first(), days: [day(0, [guard]), day(1, [work("t5", 1)])] };
  await open();
  await click(rowOf("guard:7"));
  expect(at()).toBe(`/tasks?work=guard:7&on=${dayAgo(0)}`);
});

test("a report says in its card that it has a page, which opens from there and from its menu", async () => {
  answers["/history"] = { ...first(), days: [day(0, [{ ...today()[3]!, page: "p1" }, work("t1", 0)])] };
  await open("/tasks?day=" + dayAgo(0));
  expect(await menuOf("task:t1")).not.toContain("page");
  expect(rowOf("task:t4")!.querySelector("[data-page]")?.textContent).toBe("Open its page");
  await click(rowOf("task:t4")!.querySelector("[data-page]"));
  expect([at(), panel()?.dataset.work]).toEqual([`/tasks?day=${dayAgo(0)}&work=page:p1`, "page:p1"]);
});

test("what a guard and the brain did opens what happened", async () => {
  await open("/tasks?day=" + dayAgo(1));
  await click(rowOf("guard:7"));
  expect(at()).toBe(`/tasks?day=${dayAgo(1)}&work=guard:7`);
  expect($('[data-happened="flaky"]')?.textContent).toContain("TestPager");
  await key("j");
  expect($('[data-happened="brain"]')?.textContent).toContain("projects/shop: ");
  // Its address finds it out of its day too, and in one the page did not come with.
  await open(`/tasks?work=guard:7&on=${dayAgo(1)}`);
  expect([shownDay(), $('[data-happened="flaky"]')?.textContent]).toEqual([dayAgo(0), expect.stringContaining("TestPager")]);
  answers["/history?day=" + dayAgo(9)] = { days: [day(9, [{ ...yesterday()[1], key: "guard:9", detail: "TestCart" }])] };
  await open(`/tasks?work=guard:9&on=${dayAgo(9)}`);
  await settle(20);
  expect($('[data-happened="flaky"]')?.textContent).toContain("TestCart");
  // One that is not there says so.
  await open(`/tasks?work=guard:99`);
  expect(panel()?.textContent).toContain("That is not in the history");
});

test("what waits for a release goes by repository, and what is left to do is marked as done", async () => {
  await open();
  expect(place("to_release")?.textContent).toBe("To release2");
  await click(place("to_release"));
  await settle(20);
  expect([at(), place("to_release")?.getAttribute("aria-current")]).toEqual(["/tasks?filter=to_release", "true"]);
  expect(asked.filter((p) => p.startsWith("/history"))).toEqual(["/history", "/history?filter=to_release&by=repo"]);
  const waiting = "1 PR waiting since yesterday";
  expect(bands()).toEqual(["shopafter v5.2, out yesterday · " + waiting + waiting]);
  expect(rowOf("task:t2")).not.toBeNull();
  answers["/history?filter=to_release&by=repo"] = { ...waits(), releases: waits().releases!.map((r) => ({ ...r, todo: r.todo.slice(1) })) };
  await click($('[data-todo="deploy:2:1"]'));
  expect(sent).toEqual([{ path: "/next/acme/shop/check", body: { item: "deploy:2:1", done: true } }]);
  expect(all("[data-todo]").map((x) => x.dataset.todo)).toEqual(["deploy:2:2"]);
  expect(document.body.textContent).toContain("Marked as done");
  // Undone, it is back in the list and nothing says it is done.
  answers["/history?filter=to_release&by=repo"] = waits();
  await click(all("button").find((b) => b.textContent!.trim().startsWith("Undo")));
  await settle(200);
  expect(sent[1]).toEqual({ path: "/next/acme/shop/check", body: { item: "deploy:2:1", done: false } });
  expect(all("[data-todo]").map((x) => x.dataset.todo)).toEqual(["deploy:2:1", "deploy:2:2"]);
  expect(document.body.textContent).not.toContain("Marked as done");
});

test("what needs production stays by its repository with nothing waiting for a release, until it is marked as done", async () => {
  const left = { item: "deploy:9", what: "#7 Pay with a real card" };
  // One has versions and none of its pull requests waits; the other has none.
  const shop = { ...waits().releases![0], since: undefined, todo: [left], rows: [] };
  const docs = { repo: "acme/docs", project: "docs", after: "", todo: [{ item: "deploy:10", what: "#3 See the page" }], rows: [] };
  answers["/history?filter=to_release&by=repo"] = { ...waits(), releases: [shop, docs] };
  await open("/tasks?filter=to_release");
  expect(bands()).toEqual(["shopafter v5.2, out yesterday", "docs"]);
  expect(all("[data-todo]").map((x) => x.dataset.todo)).toEqual(["deploy:9", "deploy:10"]);
  answers["/history?filter=to_release&by=repo"] = { ...waits(), releases: [docs] };
  await click($('[data-todo="deploy:9"]'));
  expect(sent).toEqual([{ path: "/next/acme/shop/check", body: { item: "deploy:9", done: true } }]);
  expect(bands()).toEqual(["docs"]);
});

test("what is left to do once deployed is found from the history with nothing waiting for a release", async () => {
  const left = { item: "deploy:9", what: "#7 Pay with a real card" };
  const some = { counts: { ...counts, to_release: 0, after_deploy: 1 } };
  const shop = { ...waits().releases![0], since: undefined, todo: [left], rows: [] };
  for (const by of ["filter", "place"]) {
    answers["/history"] = { ...first(), ...some };
    answers["/history?filter=all"] = { ...first(), ...some };
    answers["/history?filter=to_release&by=repo"] = { ...waits(), ...some, releases: [shop] };
    await open("/tasks");
    // Nothing waits for a release, so it goes by what there is.
    expect(place("to_release")?.textContent).toBe("Left to do1");
    if (by === "filter") {
      await click($("[data-filter-button]"));
      await settle(20);
      expect($('[data-history-filter="to_release"]')?.textContent).toBe("Left to do1");
      await click($('[data-history-filter="to_release"]'));
    } else await click(place("to_release"));
    await settle(20);
    expect([$('[data-history-filter="to_release"]')?.getAttribute("aria-pressed"), place("to_release")?.getAttribute("aria-current")]).toEqual(["true", "true"]);
    expect(all("[data-todo]").map((x) => x.dataset.todo)).toEqual(["deploy:9"]);
  }
  // Marked, it goes, and undone it is back.
  const none = { ...first(), counts: { ...counts, to_release: 0 } };
  answers["/history?filter=to_release&by=repo"] = { ...waits(), ...none, releases: [] };
  await click($('[data-todo="deploy:9"]'));
  await settle(20);
  expect([all("[data-todo]").length, $("[data-empty]")?.textContent]).toEqual([0, "Nothing waits for a release or is left to do"]);
  answers["/history?filter=to_release&by=repo"] = { ...waits(), ...some, releases: [shop] };
  await click(all("button").find((b) => b.textContent!.trim().startsWith("Undo")));
  await settle(200);
  expect(sent.map((x) => x.body)).toEqual([
    { item: "deploy:9", done: true },
    { item: "deploy:9", done: false },
  ]);
  expect(all("[data-todo]").map((x) => x.dataset.todo)).toEqual(["deploy:9"]);
  // With nothing left either, neither offers it.
  answers["/history"] = answers["/history?filter=all"] = none;
  await open("/tasks?filter=all");
  expect([$('[data-history-filter="to_release"]'), place("to_release")]).toEqual([null, null]);
});

test("what is left to do where nothing waits is said beside what waits for a release", async () => {
  answers["/history"] = { ...first(), counts: { ...counts, after_deploy: 1 } };
  await open();
  expect(place("to_release")?.textContent).toBe("To release2 · 1 left to do");
});
test("the menu of a work has what can be done, and deleting asks first", async () => {
  await open();
  expect(await menuOf("task:t3")).toEqual(["link", "duplicate", "delete"]);
  expect(await menuOf("task:t1")).toEqual(["github", "link", "duplicate", "delete"]);
  await click($('[data-does="duplicate"]'));
  expect(sent).toEqual([{ path: "/tasks/t1/duplicate", body: { start: false } }]);
  await menuOf("task:t1");
  await click($('[data-does="delete"]'));
  expect(sent).toHaveLength(1);
  expect($("[data-confirm]")?.textContent).toContain("This cannot be undone");
  await click(all("[data-confirm] button")[1]);
  expect(sent).toHaveLength(1);
  await menuOf("task:t1");
  await click($('[data-does="delete"]'));
  answers["/history"] = { ...first(), days: [day(0, today().slice(1)), day(1, yesterday())] };
  await click($('[data-deed="sure"]'));
  expect(sent[1].path).toBe("/tasks/t1/delete");
  expect(rowOf("task:t1")).toBeNull();
});

test("deleting or copying a work whose title has marks says it without them", async () => {
  answers["/history"] = { ...first(), days: [day(0, [work("t1", 0, { title: "Fix the CI of `main` and task_replies" }), ...today().slice(1)])] };
  const title = "Fix the CI of main and task_replies";
  const toasts = () => $('[aria-live="polite"]')?.textContent ?? "";
  await open();
  await menuOf("task:t1");
  await click($('[data-does="duplicate"]'));
  expect([toasts().includes(title), toasts().includes("`")]).toEqual([true, false]);
  await menuOf("task:t1");
  await click($('[data-does="delete"]'));
  const asks = $("[data-confirm]")!;
  expect([asks.querySelector("p")?.textContent, asks.textContent!.includes("`")]).toEqual([title, false]);
  await click($('[data-deed="sure"]'));
  expect([sent[1].path, toasts().includes("`")]).toEqual(["/tasks/t1/delete", false]);
});

test("a phone takes words and a repository from its header, and its cross goes back to the days", async () => {
  phone = true;
  answers["/history?filter=failed&repo=acme%2Fblog"] = { recent: recent(), counts, days: [] };
  await open("/tasks?filter=failed");
  await click($("[data-filter-button]"));
  expect($("[data-filter] input")?.getAttribute("placeholder")).toBe("Search the history");
  expect([...($("[data-filter] select") as HTMLSelectElement).options].map((o) => o.value)).toEqual(["", "acme/shop", "acme/blog"]);
  await pick("acme/blog");
  expect(at()).toBe("/tasks?filter=failed&repo=acme/blog");
  expect($("[data-empty]")?.textContent).toBe("Nothing with this filter");
  await click($("[data-unfilter]"));
  expect([at(), listed().length]).toEqual(["/tasks", 13]);
  // With no filter on, its button opens them all.
  answers["/history?filter=all"] = first();
  await click($("[data-filter-button]"));
  await settle(20);
  expect([at(), foundDays()]).toEqual(["/tasks?filter=all", [dayAgo(0), dayAgo(1)]]);
  await click($("[data-filter-button]"));
  expect([at(), listed().length]).toEqual(["/tasks", 13]);
});

test("the addresses of before open here, on the board or whole", async () => {
  await open("/tasks/t1");
  expect(at()).toBe("/tasks?work=t1");
  expect(panel()?.dataset.work).toBe("t1");
  await open("/tasks/r1");
  expect(at()).toBe("/board?work=r1");
  await open("/tasks/gone");
  expect(at()).toBe("/tasks?work=gone");
  await open("/pages/p1");
  expect(at()).toBe("/pages/p1");
  expect($("iframe")?.getAttribute("src")).toBe("/p/p1/2/x/");
  await open("/pages");
  expect(at()).toBe("/tasks?filter=report");
  await open("/releases/acme/shop/v5.2");
  expect(at()).toBe("/tasks?work=release:acme/shop@v5.2");
  expect(all("[data-release-pull]")).toHaveLength(2);
  await open("/releases/next/acme/shop");
  expect(at()).toBe("/tasks?filter=to_release");
  expect($('[data-release="acme/shop"]')).not.toBeNull();
});

// reviewed is the answer for a task with a round to show in its tabs, and chosen the tab its panel has open.
const reviewed = () => {
  const gate = { name: "test", ok: true, output: "" };
  return { task: { ...view(today()[0]).task, rounds: [{ number: 1, gates: [gate], review: { verdict: "approve", findings: [] } }] } };
};
const chosen = () => panel()?.querySelector('[role="tab"][aria-selected="true"]')?.textContent;

test("the address of a task keeps the tab it says", async () => {
  answers["/work/t1"] = reviewed();
  await open("/tasks/t1?tab=proofs");
  expect(at()).toBe("/tasks?work=t1&tab=proofs");
  expect(chosen()).toContain("Proofs");
  await open("/tasks/t1?tab=reviewer");
  expect(chosen()).toContain("Rounds");
  await open("/tasks/t1?tab=talk");
  expect(at()).toBe("/tasks?work=t1&tab=talk");
  await open("/tasks/r1?tab=session");
  expect(at()).toBe("/board?work=r1&tab=session");
});

test("the links of before the tabs, which name a part of the page, open the tab that has it", async () => {
  answers["/work/t1"] = reviewed();
  for (const [part, tab, says] of [
    ["pruebas", "proofs", "Proofs"],
    ["revisor", "rounds", "Rounds"],
    ["actividad", "rounds", "Rounds"],
  ]) {
    await open("/tasks/t1?tab=review&part=" + part);
    expect(at()).toBe("/tasks?work=t1&tab=" + tab);
    expect(chosen()).toContain(says);
  }
  await open("/tasks/t1?part=pruebas");
  expect(at()).toBe("/tasks?work=t1&tab=proofs");
});

test("the address of a task opens it with no tab when it says one there is not", async () => {
  answers["/work/t1"] = reviewed();
  for (const search of ["tab=none", "tab=summary", "tab=review&part=resumen", "tab=review"]) {
    await open("/tasks/t1?" + search);
    expect(at()).toBe("/tasks?work=t1");
  }
});

test("the address of a release keeps every sign of its name", async () => {
  answers["/releases/acme/shop/v1.0%2Bb1"] = { ...release, name: "v1.0+b1" };
  await open("/releases/acme/shop/v1.0+b1");
  expect(panel()?.textContent).toContain("v1.0+b1");
  expect(all("[data-release-pull]")).toHaveLength(2);
});

test("with nothing that waits for a release, its address says so", async () => {
  answers["/history?filter=to_release&by=repo"] = { recent: recent(), counts: { ...counts, to_release: 0 }, days: [], releases: [] };
  await open("/releases/next/acme/shop");
  expect(at()).toBe("/tasks?filter=to_release");
  expect($("[data-empty]")?.textContent).toBe("Nothing waits for a release or is left to do");
});

test("a history with nothing says so, with no filters", async () => {
  answers["/history"] = {
    recent: recent().map((b) => ({ ...b, works: 0, things: 0, failed: 0 })),
    counts: { production: 0, to_release: 0, failed: 0, report: 0, cancelled: 0 },
    days: [],
  };
  await open();
  expect($("[data-empty]")?.textContent).toContain("Nothing has ended yet");
  expect(all("[data-history-filter]")).toEqual([]);
});

test("with nothing in two weeks the days before are still there", async () => {
  answers["/history"] = { recent: recent().map((b) => ({ ...b, works: 0, things: 0, failed: 0 })), counts, days: [day(30, [work("t30", 30)], { merged: 1 })], next: undefined };
  await open();
  expect([shownDay(), listed()[0]]).toEqual([dayAgo(30), dayAgo(0)]);
  expect(inList(0)!.querySelector("[data-about]")?.textContent).toBe("Nothing yet");
});

test("what ends while it is open comes in without moving what is being read", async () => {
  const { useHold } = await import("./historyView");
  const { createRoot } = await import("react-dom/client");
  const { useRef } = await import("react");
  act = (await import("react")).act;
  // jsdom lays nothing out: each row is 40 px high, from the top of what is scrolled.
  const rect = vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
    const list = this.closest("[data-scrolls]")!;
    const top = this === list ? 0 : [...list.children].indexOf(this) * 40 - list.scrollTop;
    return { top, bottom: top + 40 } as DOMRect;
  });
  function List({ keys, of = "all" }: { keys: string[]; of?: string }) {
    const at = useRef<HTMLDivElement>(null);
    const scrolled = useHold(at, keys, of);
    return (
      <div data-scrolls="" onScroll={scrolled} ref={at}>
        {keys.map((k) => (
          <p data-row={k} key={k} />
        ))}
      </div>
    );
  }
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () => root!.render(<List keys={["a", "b", "c"]} />));
  const list = $("[data-scrolls]")!;
  // At the very top, what is new is seen.
  await act(async () => root!.render(<List keys={["z", "a", "b", "c"]} />));
  expect(list.scrollTop).toBe(0);
  list.scrollTop = 50;
  await act(async () => void list.dispatchEvent(new Event("scroll")));
  await act(async () => root!.render(<List keys={["y", "x", "z", "a", "b", "c"]} />));
  expect(list.scrollTop).toBe(130);
  // Another filter is another list, which is not held.
  await act(async () => root!.render(<List keys={["b", "c"]} of="failed" />));
  expect(list.scrollTop).toBe(130);
  rect.mockRestore();
});

test("the summary of a day of long ago is there as soon as it is written", async () => {
  const path = "/history?day=" + dayAgo(20);
  answers[path] = { days: [day(20, yesterday(), { text: { writing: true } })] };
  await open("/tasks?day=" + dayAgo(20));
  await settle(20);
  expect($("[data-told]")?.textContent).toContain("Claude is writing the summary");
  const { startLive } = await import("~/data/api");
  startLive();
  answers[path] = { days: [day(20, yesterday(), { text: { summary: "The cart was kept." } })] };
  await act(async () => told.forEach((hear) => hear({ data: JSON.stringify({ type: "changed" }) })));
  await settle(2_300);
  expect($("[data-told]")?.textContent).toBe("The cart was kept.");
});

test("the page asks again as kamar changes, and has what ended meanwhile", async () => {
  const { startLive } = await (async () => {
    await open();
    return import("~/data/api");
  })();
  startLive();
  answers["/history"] = { ...first(), days: [day(0, [work("t9", 0), ...today()]), day(1, yesterday())] };
  await act(async () => told.forEach((hear) => hear({ data: JSON.stringify({ type: "changed" }) })));
  await settle(2_300);
  expect(rowOf("task:t9")).not.toBeNull();
});

test("another day is seen from its top, and the new one of midnight does not take who reads yesterday away from it", async () => {
  await open("/tasks?day=" + dayAgo(1));
  const { startLive } = await import("~/data/api");
  startLive();
  const box = $("[data-history]")!;
  const went: number[] = [];
  box.scrollTo = ((to: { top: number }) => void went.push(to.top)) as typeof box.scrollTo;
  const next = dayAgo(-1);
  answers["/history"] = { ...first(), recent: [...recent().slice(1), { day: next, works: 0, things: 0, alone: 0, failed: 0 }] };
  await act(async () => told.forEach((hear) => hear({ data: JSON.stringify({ type: "changed" }) })));
  await settle(2_300);
  expect([listed()[0], shownDay(), went]).toEqual([next, dayAgo(1), []]);
  await click(inList(0));
  expect([shownDay(), went]).toEqual([dayAgo(0), [0]]);
});
