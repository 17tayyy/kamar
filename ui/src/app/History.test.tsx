import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { History, HistoryDay, HistoryRow } from "~/data/history";

type Root = import("react-dom/client").Root;

const frame = {
  projects: [
    { name: "shop", repos: ["acme/shop"], running: 0 },
    { name: "blog", repos: ["acme/blog"], running: 0 },
  ],
  waiting: 0,
  pulls: 0,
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
const day = (n: number, rows: HistoryRow[], more: Partial<HistoryDay> = {}): HistoryDay => ({ day: dayAgo(n), works: rows.length, alone: 0, failed: 0, rows, ...more });
const recent = () => Array.from({ length: 14 }, (_, i) => ({ day: dayAgo(13 - i), works: i === 5 ? 0 : i + 1, alone: 0, failed: i === 13 ? 1 : 0 }));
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
  days: [day(0, today(), { works: 5, alone: 1, failed: 1, cost_usd: 4.2 }), day(1, yesterday(), { works: 1 })],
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
const key = async (k: string) => {
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  await settle(5);
};
const rowOf = (k: string) => $(`[data-row="${k}"]`);
const days = () => all("[data-day]").map((d) => d.dataset.day);
// The day chosen, and none when the page tells what is new.
const chosenDay = () => $("[data-chosen]")?.dataset.day;
const figures = () => all("[data-sum] > span").map((f) => f.textContent);
const rows = (within = "[data-history]") => all(within + " [data-row]").map((r) => r.dataset.row);
// The mark of a project is its letter, which goes before its name.
const bands = () => all("[data-band]").map((b) => b.textContent!.slice(1));
// The days of the calendar, and those over the list where it has no room.
const cell = (n: number) => $(`[data-rail] [data-day-cell="${dayAgo(n)}"]`);
const pressed = () => $('[data-rail] [data-day-cell][aria-pressed="true"]')?.dataset.dayCell;
const listAsked = () => asked.filter((p) => p.startsWith("/history") && !p.startsWith("/history/calendar"));
const write = async (field: HTMLInputElement, words: string) => {
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(field, words);
    field.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settle(400);
};
const pick = async (repo: string) => {
  const select = $("[data-filter] select") as HTMLSelectElement;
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

test("the page is drawn from one request, with what ended today by project and the day before", async () => {
  // Apart from it only the calendar asks, and nothing waits for that.
  delete answers[calendar("2026-11-30", "2027-01-03")];
  await open();
  expect(asked.filter((p) => /^\/(history|tasks|pages|releases|work|brain|guards)/.test(p)).sort()).toEqual(["/history", calendar("2026-11-30", "2027-01-03")]);
  expect($("[data-new] h2")?.textContent).toBe("5 pieces of work today");
  expect(figures()).toEqual(["1 to release", "2 in production", "1 report", "1 did not work out", "1 went in alone", "$1.50, with 3 not known"]);
  // What did not work out goes before the rest of its project.
  expect(rows("[data-new]")).toEqual(["task:t3", "task:t1", "task:t2", "task:t4", "pull:acme/shop#40", "bots:x", "page:p1"]);
  expect(bands()).toEqual(["shop1 to release · 2 in production · 1 report · 1 did not work out", "shop1 in production"]);
  expect(days()).toEqual([dayAgo(1)]);
  expect($(`[data-day="${dayAgo(1)}"] h2`)?.textContent).toBe("YesterdayDecember 211 piece of work");
  // The versions go first, and what the brain and the guards did, last.
  expect(rows(`[data-day="${dayAgo(1)}"]`)).toEqual(["release:acme/shop@v5.2", "task:t5", "brain:2026-12-21T12:00:00Z", "guard:7"]);
  // The cost says it is an estimate, and one not known is blank and not 0.
  expect(rowOf("task:t1")!.querySelector("[data-cost]")?.textContent).toBe("$1.50");
  expect(rowOf("task:t1")!.querySelector("[data-cost] [title]")?.getAttribute("title")).toContain("estimate");
  expect(rowOf("task:t2")!.querySelector("[data-cost]")?.textContent).toBe("");
  expect(rowOf("release:acme/shop@v5.2")!.textContent).toContain("shop v5.2 released · 2 changes in production");
  expect(rowOf("guard:7")!.textContent).toContain("Guard: The CI");
  // Out of the projects, what happened has the mark of its own. The brain is of all of them.
  expect(["guard:7", "release:acme/shop@v5.2", "brain:2026-12-21T12:00:00Z"].map((k) => rowOf(k)!.querySelector(".sr-only")?.textContent)).toEqual(["shop", "shop", undefined]);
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
  expect([gist("pull:acme/shop#40"), gist("pull:acme/shop#41")]).toEqual(["ana · It sorts.", "It is mine."]);
  expect(rowOf("bots:x")!.textContent).toContain("2 updates of dependencies");
  expect(gist("bots:x")).toBe("shop, by dependabot");
});

// seen says when the user was last at the history, and what is new to them then.
const seen = async (last: string, now = dayAgo(0) + "T18:00:00Z") => {
  vi.useFakeTimers({ toFake: ["Date"], now: new Date(now) });
  if (last) localStorage.setItem("kamar.history.seen", JSON.stringify({ since: 0, last: Date.parse(last) }));
  await open();
};

test("the page opens on what ended since the user was last there", async () => {
  const late = work("t6", 1, { at: dayAgo(1) + "T19:00:00Z" });
  answers["/history"] = { ...first(), days: [day(0, today(), { works: 5 }), day(1, [late, ...yesterday()], { works: 2, cost_usd: 3 })], next: undefined };
  await seen(dayAgo(1) + "T15:00:00Z");
  // The day before has the rest, and says what it has left and not the whole of it.
  expect($("[data-new] h2")?.textContent).toMatch(/^6 pieces of work since (yesterday at|last night)/);
  expect(rows("[data-new]")).toContain("task:t6");
  expect($("[data-seen]")?.textContent).toBe("You had seen it up to here");
  expect($(`[data-day="${dayAgo(1)}"] [data-head]`)?.textContent).toBe("1 piece of work");
  expect(rows(`[data-day="${dayAgo(1)}"]`)).not.toContain("task:t6");
  // Who goes away for a moment still has it as new, and who comes back the day after does not.
  vi.setSystemTime(new Date(dayAgo(0) + "T19:00:00Z"));
  await open();
  expect(rows("[data-new]")).toContain("task:t6");
  vi.setSystemTime(new Date(dayAgo(-1) + "T19:00:00Z"));
  await open();
  expect($("[data-new] h2")?.textContent).toMatch(/^Nothing new since (yesterday at|last night)/);
  expect([figures(), $("[data-seen]"), days()]).toEqual([[], null, [dayAgo(0), dayAgo(1)]]);
});

test("what is new with no work among it is not said to be nothing", async () => {
  const [version, guard] = yesterday().map((r) => ({ ...r, at: dayAgo(0) + "T12:00:00Z" }));
  for (const [rowsNew, title] of [
    [[version, guard], /^What is new since (yesterday at|last night)/],
    [[today()[5], today()[6]], /^What is new since (yesterday at|last night)/],
    [[work("t9", 0, { kind: "cancelled", state: "cancelled" })], /^What is new since (yesterday at|last night)/],
    [[], /^Nothing new since (yesterday at|last night)/],
  ] as const) {
    answers["/history"] = { ...first(), days: [day(0, [...rowsNew], { works: 0 }), day(1, yesterday(), { works: 1 })], next: undefined };
    await seen(dayAgo(1) + "T15:00:00Z");
    expect($("[data-new] h2")?.textContent).toMatch(title);
    expect([rows("[data-new]").length, figures()]).toEqual([rowsNew.length, []]);
  }
});

test("what is new to who was away for long is there while the rest of it comes, or cannot, with no number yet", async () => {
  const more = `/history?before=${dayAgo(1)}`;
  delete answers[more];
  await seen(dayAgo(40) + "T15:00:00Z");
  expect(listAsked()).toEqual(["/history", more]);
  expect([$("[data-new] h2")?.textContent, figures()]).toEqual(["What is new in the last week", []]);
  expect(rows("[data-new]")).toEqual(expect.arrayContaining(["task:t1", "task:t5"]));
  answers[more] = new Error("kamar is restarting");
  await seen(dayAgo(40) + "T15:00:00Z");
  await settle(40);
  expect(rows("[data-new]")).toEqual(expect.arrayContaining(["task:t1", "task:t5"]));
  expect([$("[data-older]")?.textContent, $('[data-history] [role="status"]')]).toEqual(["Could not bring the ones before. Try again", null]);
  // The same with a day chosen that is here, while that of what is open is not.
  await open(`/tasks?day=${dayAgo(1)}&on=${dayAgo(9)}`);
  expect(rows("[data-chosen]")).toContain("task:t5");
});

test("what is new to who was away for long is that of a week, and the days it takes are brought", async () => {
  await seen(dayAgo(40) + "T15:00:00Z");
  await settle(40);
  expect($("[data-new] h2")?.textContent).toBe("7 pieces of work in the last week");
  expect(listAsked()).toEqual(["/history", `/history?before=${dayAgo(1)}`]);
  expect([rows("[data-new]").at(-3), days()]).toEqual(["task:t6", [dayAgo(7)]]);
});

test("a filter, some words and a day chosen leave out what is new", async () => {
  await seen(dayAgo(1) + "T15:00:00Z");
  expect($("[data-new]")).not.toBeNull();
  for (const search of ["?filter=failed", "?day=" + dayAgo(0)]) {
    await open("/tasks" + search);
    expect([$("[data-new]"), days()[0]]).toEqual([null, dayAgo(0)]);
  }
});

test("each filter is there with its number only when it has something, and asks for its own", async () => {
  answers["/history"] = { ...first(), counts: { ...counts, cancelled: 0 } };
  await open();
  const pills = () => all("[data-history-filter]").map((b) => b.dataset.historyFilter + "=" + b.textContent);
  expect(pills()).toEqual(["all=All", "production=In production3", "to_release=To release2", "failed=Did not work out1", "report=Reports2"]);
  for (const filter of ["production", "failed", "report"] as const) {
    const own = today().filter((r) => r.kind === filter && r.type === "work");
    answers["/history?filter=" + filter] = { recent: recent(), counts, days: [day(0, own)] };
    await click($(`[data-history-filter="${filter}"]`));
    await settle(20);
    expect(at()).toBe("/tasks?filter=" + filter);
    expect(asked).toContain("/history?filter=" + filter);
    expect(rows()).toEqual(own.map((r) => r.key));
    // The heading of a project does not repeat what all of them say.
    expect(bands()).toEqual(["shop"]);
  }
  // One that is on stays in sight though it has nothing.
  answers["/history?filter=cancelled"] = { recent: recent(), counts: { ...counts, cancelled: 0 }, days: [] };
  await open("/tasks?filter=cancelled");
  expect($('[data-history-filter="cancelled"]')?.getAttribute("aria-pressed")).toBe("true");
  expect($("[data-empty]")?.textContent).toBe("Nothing with this filter");
  await click($('[data-history-filter="all"]'));
  expect(at()).toBe("/tasks");
});

test("a day pressed in the calendar is chosen, with what it adds up to and its list, and those before it under it", async () => {
  await open();
  expect([chosenDay(), pressed(), $("[data-latest]")]).toEqual([undefined, dayAgo(0), null]);
  await click(cell(1));
  expect(at()).toBe("/tasks?day=" + dayAgo(1));
  expect([chosenDay(), pressed()]).toEqual([dayAgo(1), dayAgo(1)]);
  expect($("[data-lead] h2")?.textContent).toBe("Yesterday");
  expect(figures()).toEqual(["1 in production", "Nothing failed"]);
  expect(days()).toEqual([dayAgo(1)]);
  expect(rows("[data-chosen]")).toEqual(["release:acme/shop@v5.2", "task:t5", "brain:2026-12-21T12:00:00Z", "guard:7"]);
  // What a filter, some words or a repository leave of the day does not say that nothing else failed.
  for (const search of ["filter=production", "q=cart", "repo=acme%2Fshop"]) {
    answers["/history?" + search] = { recent: recent(), counts, days: [day(0, [today()[0]]), day(1, [work("t5", 1)])] };
    await open(`/tasks?${search}&day=${dayAgo(0)}`);
    expect(figures(), search).toEqual(["1 in production", "1 went in alone", "$1.50"]);
  }
  asked = [];
  await open("/tasks?day=" + dayAgo(1));
  // One the days brought do not reach brings those there are until it.
  await click(cell(10));
  await settle(40);
  expect(listAsked()).toEqual(["/history", `/history?before=${dayAgo(1)}`, `/history?before=${dayAgo(7)}`]);
  expect(days()).toEqual([10, 11].map(dayAgo));
  expect(chosenDay()).toBe(dayAgo(10));
  await click($("[data-latest]"));
  expect([at(), $("[data-new]") !== null]).toEqual(["/tasks", true]);
});

test("the calendar says how much ended each day and which had something that did not work out, and goes back a month", async () => {
  await open();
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
  expect($('[data-rail] [data-day-cell="2026-11-09"]')?.getAttribute("aria-label")).toBe("Monday, November 9: 3 finished");
  expect($('[data-rail] [data-day-cell="2026-11-10"]')?.getAttribute("aria-label")).toBe("Tuesday, November 10: 2 did not work out");
  // Before the first that ended there is nothing to go to.
  expect((all("[data-month] button")[0] as HTMLButtonElement).disabled).toBe(true);
  await click(all("[data-month] button")[1]);
  expect($("[data-month] h3")?.textContent).toBe("December");
});

test("beside the list is what waits for a release in each repository, which is also a filter, and what did not work out", async () => {
  const old = work("t8", 5, { kind: "failed", state: "failed", day: dayAgo(5), pull: undefined, url: undefined, again: dayAgo(4) + "T12:00:00Z" });
  answers["/history"] = {
    ...first(),
    waits: [
      { repo: "acme/shop", project: "shop", after: "v5.2", since: dayAgo(1) + "T13:00:00Z", n: 3 },
      { repo: "acme/blog", project: "blog", since: dayAgo(9) + "T13:00:00Z", n: 1 },
    ],
    not_out: [old],
  };
  answers["/work/t8"] = view(old);
  answers["/history?filter=to_release&repo=acme%2Fshop&by=repo"] = { ...waits(), waits: [{ repo: "acme/shop", project: "shop", since: dayAgo(1) + "T13:00:00Z", n: 3 }] };
  await open();
  expect($("[data-waits] h3")?.textContent).toBe("To release 4");
  expect(all("[data-wait]").map((w) => w.textContent!.slice(1))).toEqual(["shopafter v5.2 · waiting since yesterday3", "blogwaiting since Dec 131"]);
  await click($('[data-wait="acme/shop"]'));
  await settle(20);
  expect(at()).toBe("/tasks?filter=to_release&repo=acme/shop");
  expect($('[data-wait="acme/shop"]')?.getAttribute("aria-pressed")).toBe("true");
  await click($('[data-wait="acme/shop"]'));
  expect(at()).toBe("/tasks");
  // One that did not work out opens though its day was not brought.
  expect($("[data-not-out]")?.textContent).toBe("Did not work out 1 in two weeksJob t8Dec 17 · done again and in");
  await click($("[data-apart]"));
  await settle(20);
  expect([at(), panel()?.querySelector("h2")?.textContent]).toEqual(["/tasks?work=t8", "Job t8"]);
  expect($("[data-apart]")?.getAttribute("aria-current")).toBe("true");
  // With nothing of either, neither is there.
  answers["/history"] = { ...first(), waits: [], not_out: [] };
  await open();
  expect([$("[data-waits]"), $("[data-not-out]")]).toEqual([null, null]);
});

test("the heading of a day before chooses it, seen from its top, and what opens beside the page chooses none", async () => {
  await open();
  await click($(`[data-choose="${dayAgo(1)}"]`));
  expect([at(), chosenDay()]).toEqual(["/tasks?day=" + dayAgo(1), dayAgo(1)]);
  await click(cell(0));
  expect(at()).toBe("/tasks");
  await click(rowOf("guard:7"));
  expect(at()).toBe(`/tasks?work=guard:7&on=${dayAgo(1)}`);
  expect(chosenDay()).toBeUndefined();
  await key("Escape");
  expect(at()).toBe("/tasks");
});

test("a day before the last two weeks is chosen by its address, and one with nothing is asked for alone", async () => {
  const old = (n: number): History => ({ days: [day(n, [work("t" + n, n)], { cost_usd: 2 })] });
  answers[`/history?before=${dayAgo(7)}`] = { ...old(20), next: dayAgo(20) };
  answers[`/history?before=${dayAgo(20)}`] = old(30);
  await open("/tasks?day=" + dayAgo(20));
  await settle(40);
  expect([chosenDay(), pressed()]).toEqual([dayAgo(20), dayAgo(20)]);
  expect(figures()).toEqual(["1 in production", "Nothing failed", "$2.00"]);
  // The days between two brought have nothing with the filter, but may have work.
  answers["/history?day=" + dayAgo(25)] = { recent: recent(), counts, days: [day(25, [work("t9", 25)])] };
  await open("/tasks?day=" + dayAgo(25));
  await settle(60);
  expect(asked).toContain("/history?day=" + dayAgo(25));
  expect([chosenDay(), rows("[data-chosen]"), days()]).toEqual([dayAgo(25), ["task:t9"], [dayAgo(25), dayAgo(30)]]);
});

test("an address with what is no day, or one that has not come, opens on what is new", async () => {
  for (const day of ["soon", "2026-13-40", dayAgo(-3)]) {
    await open("/tasks?day=" + day);
    expect([chosenDay(), $("[data-new]") !== null]).toEqual([undefined, true]);
  }
});

test("a filter keeps the day chosen, and what waits for a release has none", async () => {
  await open("/tasks?filter=failed");
  await click(cell(1));
  await click($('[data-history-filter="all"]'));
  expect(at()).toBe("/tasks?day=" + dayAgo(1));
  await click($('[data-history-filter="to_release"]'));
  await settle(20);
  expect(at()).toBe("/tasks?filter=to_release");
  expect($("[data-chosen]")).toBeNull();
});

test("a project with many works shows some and unfolds the rest, which J passes to too, and a filter folds none", async () => {
  const many = Array.from({ length: 40 }, (_, i) => work("w" + (i + 1), 0));
  answers["/history"] = {
    ...first(),
    days: [
      day(0, many),
      day(
        1,
        many.slice(0, 12).map((r) => ({ ...r, key: r.key + "y", task: r.task + "y" })),
      ),
    ],
    next: undefined,
  };
  answers["/history?filter=production"] = { ...first(), days: [day(0, many)], next: undefined };
  await open();
  // What the page is about has more of them in sight than a day before.
  expect([rows("[data-new]").length, rows(`[data-day="${dayAgo(1)}"]`).length]).toEqual([20, 8]);
  expect(all("[data-more]").map((m) => m.textContent)).toEqual(["See 20 more", "See 4 more"]);
  await click($("[data-more]"));
  expect(rows("[data-new]")).toHaveLength(40);
  await open("/tasks?work=w20");
  await key("j");
  expect([at(), rows("[data-new]").length]).toEqual(["/tasks?work=w21", 40]);
  await open("/tasks?filter=production");
  expect([rows().length, $("[data-more]")]).toEqual([40, null]);
});

test("on a phone the last days are over the list, and the month takes their place when asked for", async () => {
  phone = true;
  await open();
  const cells = () => all("[data-day-cell]").map((c) => c.dataset.dayCell);
  expect(cells()).toEqual([6, 5, 4, 3, 2, 1, 0].map(dayAgo));
  // The last two weeks came with the page: only the month is asked for.
  expect(asked.filter((p) => p.startsWith("/history/calendar"))).toEqual([]);
  expect($("[data-rail]")).toBeNull();
  // Far from today, the days are those around the one chosen.
  await open("/tasks?day=" + dayAgo(9));
  expect([cells()[0], cells()[6]]).toEqual([dayAgo(12), dayAgo(6)]);
  expect($('[data-day-cell][aria-pressed="true"]')?.dataset.dayCell).toBe(dayAgo(9));
  await click($("[data-month-button]"));
  expect([$("[data-month] h3")?.textContent, cells().length]).toEqual(["December", 35]);
  await click($(`[data-day-cell="${dayAgo(1)}"]`));
  expect(at()).toBe("/tasks?day=" + dayAgo(1));
  await click($("[data-month-button]"));
  expect(cells()).toHaveLength(7);
});

test("on a computer with little room the month takes the place of the last days and gives it back, from the same button", async () => {
  await open();
  const cells = () => all("[data-history] [data-day-cell]").length;
  const button = $("[data-history] [data-month-button]")!;
  expect([cells(), button.getAttribute("aria-label"), button.getAttribute("aria-pressed")]).toEqual([7, "See the month", "false"]);
  button.focus();
  await click(button);
  expect([cells(), $("[data-history] [data-month-button]") === button, button.getAttribute("aria-pressed")]).toEqual([35, true, "true"]);
  expect(document.activeElement).toBe(button);
  await click(button);
  expect([cells(), button.getAttribute("aria-pressed"), document.activeElement === button]).toEqual([7, "false", true]);
});

test("what has no cost known says so, and never 0", async () => {
  answers["/history"] = { ...first(), days: [day(0, [work("t1", 0)], { unpriced: 1 })] };
  await open();
  expect(figures().at(-1)).toBe("Cost not known");
});

test("what the page is about goes in with the shared animation, which stands still for who asks", async () => {
  await open("/tasks");
  const { rise } = await import("./look");
  expect(rise).toContain("motion-reduce:animate-none");
  expect(rise.split(" ").every((c) => $("[data-lead]")!.classList.contains(c))).toBe(true);
});

test("a day with nothing says so in its place, and the filter stays", async () => {
  await open("/tasks?filter=failed");
  await click(cell(3));
  await settle(20);
  expect(at()).toBe(`/tasks?filter=failed&day=${dayAgo(3)}`);
  expect(days()).toEqual([dayAgo(3)]);
  expect($(`[data-day="${dayAgo(3)}"] [data-none]`)?.textContent).toBe("Nothing that day with this filter");
  expect($('[data-history-filter="failed"]')?.getAttribute("aria-pressed")).toBe("true");
  // One with nothing at all adds up to nothing.
  await click($('[data-history-filter="all"]'));
  await click(cell(8));
  await settle(40);
  expect([$("[data-none]")?.textContent, $("[data-sum]")]).toEqual(["Nothing that day", null]);
});

test("the link of the board to yesterday chooses that day", async () => {
  await open("/tasks?day=yesterday");
  expect(chosenDay()).toBe(dayAgo(1));
});

test("passing back from the first of the day chosen chooses the day after", async () => {
  await open(`/tasks?day=${dayAgo(1)}&work=release:acme/shop@v5.2`);
  await key("k");
  expect([at(), chosenDay()]).toEqual([`/tasks?day=${dayAgo(0)}&work=page:p1`, dayAgo(0)]);
  await key("j");
  expect([at(), chosenDay()]).toEqual([`/tasks?day=${dayAgo(0)}&work=release:acme/shop@v5.2`, dayAgo(0)]);
});

test("with a project the page and its days are of it, and a phone says which one", async () => {
  localStorage.setItem("kamar.project", "shop");
  phone = true;
  answers["/history?project=shop"] = { ...first(), recent: recent().map((b) => ({ ...b, works: 2, failed: 0 })) };
  await open();
  expect(listAsked()).toEqual(["/history?project=shop"]);
  expect($(`[data-day-cell="${dayAgo(4)}"]`)?.getAttribute("aria-label")).toContain("2 finished");
  expect($("[data-phone-project]")?.textContent).toContain("shop");
  await click($("[data-month-button]"));
  expect(asked).toContain(calendar("2026-11-30", "2027-01-03", "&project=shop"));
});

test("a work and a pull request open the same panel as on the board, and J and K pass by the list", async () => {
  await open();
  await click(rowOf("task:t1"));
  expect(at()).toBe("/tasks?work=t1");
  expect(panel()?.dataset.work).toBe("t1");
  expect(panel()?.querySelector("h2")?.textContent).toBe("Job t1");
  // t3, which did not work out, goes before it.
  expect($("[data-at]")?.textContent).toBe("2 of 10");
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
  await open(`/tasks?work=guard:7&on=${dayAgo(1)}`);
  await settle(20);
  expect(asked.filter((p) => p.startsWith("/history?"))).toEqual([`/history?before=${dayAgo(1)}`]);
  expect($("[data-at]")?.textContent).toBe("10 of 12");
  await key("j");
  await settle(20);
  expect(panel()?.dataset.work).toBe("t6");
  expect($("[data-at]")?.textContent).toBe("11 of 14");
  for (const id of ["t7", "t10", "t11"]) {
    await key("j");
    expect(panel()?.dataset.work).toBe(id);
  }
  expect($("[data-at]")?.textContent).toBe("14 of 14");
  expect(asked.filter((p) => p.startsWith("/history?"))).toHaveLength(2);
});

test("a page passed to from a work with all the width has it too", async () => {
  await open("/tasks?work=acme/shop/40");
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
  await click(rowOf("page:p1"));
  expect(at()).toBe("/tasks?work=page:p1");
  expect(panel()?.querySelector("iframe")?.getAttribute("src")).toBe("/p/p1/2/x/");
  expect(all('[data-panel="work"] select option')).toHaveLength(2);
  expect(panel()?.textContent).toContain("Add the totals");
  await key("j");
  expect(panel()?.dataset.work).toBe("release:acme/shop@v5.2");
  await key("k");
  await key("f");
  expect(at()).toBe("/pages/p1");
  expect($("iframe")?.getAttribute("src")).toBe("/p/p1/2/x/");
});

test("a release opens its pull requests with what each does, and its notes are only written when asked for", async () => {
  await open();
  await click(rowOf("release:acme/shop@v5.2"));
  expect(all("[data-release-pull]").map((p) => p.textContent)).toEqual(["Keep the cartIt keeps the cart.#5", "By a person#40"]);
  expect(sent).toEqual([]);
  await click($('[data-deed="write"]'));
  expect(sent).toEqual([{ path: "/releases/notes", body: { repo: "acme/shop", name: "v5.2", again: false } }]);
  // Each opens its own panel, and closing that goes back to the release.
  await click($('[data-release-pull="5"]'));
  expect(at()).toBe("/tasks?work=t5&of=release:acme/shop@v5.2");
  await key("Escape");
  expect(at()).toBe("/tasks?work=release:acme/shop@v5.2");
});

test("what opens from a release or from another work keeps the day chosen, and so does closing it", async () => {
  const chosen = dayAgo(1);
  await open("/tasks?day=" + chosen);
  await click(rowOf("release:acme/shop@v5.2"));
  await click($('[data-release-pull="5"]'));
  expect([at(), chosenDay()]).toEqual([`/tasks?day=${chosen}&work=t5&of=release:acme/shop@v5.2`, chosen]);
  await key("Escape");
  expect([at(), chosenDay()]).toEqual([`/tasks?day=${chosen}&work=release:acme/shop@v5.2`, chosen]);
  const { workHere } = await import("~/data/prs");
  history.replaceState(null, "", `/tasks?filter=failed&day=${chosen}&work=t3`);
  expect(workHere("acme/shop/7")).toBe(`/tasks?filter=failed&day=${chosen}&work=acme/shop/7`);
});

test("a release with its notes shows them, and one that could not be written says why", async () => {
  answers["/releases/acme/shop/v5.2"] = {
    ...release,
    notes: { headline: "The cart stays", summary: "It is kept.", groups: [{ title: "Cart", items: ["Kept between devices"] }], risks: [{ level: "high", what: "Old carts" }] },
  };
  await open("/tasks?work=release:acme/shop@v5.2");
  expect(panel()?.querySelector("h2")?.textContent).toBe("The cart stays");
  expect($("[data-notes]")?.textContent).toContain("Kept between devices");
  expect($("[data-notes]")?.textContent).toContain("Old carts");
  expect($('[data-deed="write"]')).toBeNull();
  answers["/releases/acme/shop/v5.2"] = { ...release, notes: { error: "no plan left" } };
  await open("/tasks?work=release:acme/shop@v5.2");
  expect($("[data-unwritten]")?.textContent).toContain("no plan left");
  expect($('[data-deed="write"]')).not.toBeNull();
});

test("what a guard and the brain did opens what happened", async () => {
  await open();
  await click(rowOf("guard:7"));
  expect(at()).toBe(`/tasks?work=guard:7&on=${dayAgo(1)}`);
  expect($('[data-happened="flaky"]')?.textContent).toContain("TestPager");
  await key("k");
  expect($('[data-happened="brain"]')?.textContent).toContain("projects/shop: ");
  // The address of one with its day, as they were and as a link is copied, finds it.
  await open(`/tasks?day=${dayAgo(1)}&work=guard:7`);
  expect($('[data-happened="flaky"]')?.textContent).toContain("TestPager");
  // One that is not there says so, once all there is to look in came.
  await open(`/tasks?work=guard:99`);
  expect(panel()?.textContent).toContain("That is not in the history");
});

test("what waits for a release goes by repository, and what is left to do is marked as done", async () => {
  await open();
  await click($('[data-history-filter="to_release"]'));
  await settle(20);
  expect(listAsked()).toEqual(["/history", "/history?filter=to_release&by=repo"]);
  // When that version was is said there, where a phone has it too.
  expect(bands()).toEqual(["shopafter v5.2, out yesterdaywaiting since yesterday"]);
  expect(rowOf("task:t2")).not.toBeNull();
  // A day pressed goes to what merged in it, and one with nothing says so.
  const went: (string | undefined)[] = [];
  Element.prototype.scrollIntoView = function (this: HTMLElement) {
    went.push(this.dataset.row);
  };
  await click(cell(0));
  expect(went).toEqual(["task:t2"]);
  expect($("[data-none]")).toBeNull();
  await click(cell(4));
  expect(at()).toBe(`/tasks?filter=to_release&day=${dayAgo(4)}`);
  expect($("[data-none]")?.textContent).toBe("Nothing that day with this filter");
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
  const some = { counts: { ...counts, to_release: 0, after_deploy: 1 }, waits: [{ repo: "acme/shop", project: "shop", after: "v5.2", n: 0, left: 1 }] };
  const shop = { ...waits().releases![0], since: undefined, todo: [left], rows: [] };
  for (const by of ['[data-history-filter="to_release"]', '[data-wait="acme/shop"]']) {
    answers["/history"] = { ...first(), ...some };
    answers["/history?filter=to_release&by=repo"] = answers["/history?filter=to_release&repo=acme%2Fshop&by=repo"] = { ...waits(), ...some, releases: [shop] };
    await open("/tasks");
    // Nothing waits, so no number says that something does.
    expect($('[data-history-filter="to_release"]')?.textContent).toBe("To release");
    expect($("[data-waits]")?.textContent).toBe("To release Sshopafter v5.2 · 1 left to do");
    await click($(by));
    await settle(20);
    expect($('[data-history-filter="to_release"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(all("[data-todo]").map((x) => x.dataset.todo)).toEqual(["deploy:9"]);
  }
  // With nothing left either, neither offers it.
  answers["/history"] = { ...first(), counts: { ...counts, to_release: 0 } };
  await open("/tasks");
  expect([$('[data-history-filter="to_release"]'), $("[data-waits]")]).toEqual([null, null]);
});

test("a day pressed goes to what merged in it as kamar counts the days, whatever the browser's zone", async () => {
  const late = waits();
  late.releases![0].rows[0].day = dayAgo(1);
  answers["/history?filter=to_release&by=repo"] = late;
  await open("/tasks?filter=to_release");
  const went: (string | undefined)[] = [];
  Element.prototype.scrollIntoView = function (this: HTMLElement) {
    went.push(this.dataset.row);
  };
  await click(cell(1));
  expect([went, $("[data-none]")]).toEqual([["task:t2"], null]);
  await click(cell(0));
  expect($("[data-none]")?.textContent).toBe("Nothing that day with this filter");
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

test("the filter of the header takes words and a repository, on a phone too, and leaves the kind as it is", async () => {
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
  expect(at()).toBe("/tasks?filter=failed");
});

test("words and a repository keep the day chosen, and there is always a way back to the latest", async () => {
  const chosen = dayAgo(1);
  answers["/history?q=cart"] = { recent: recent(), counts, days: [day(0, [today()[0]])] };
  answers["/history?q=cart&repo=acme%2Fshop"] = { recent: recent(), counts, days: [day(2, [work("t7", 2)])] };
  await open("/tasks?day=" + chosen);
  const field = $("[data-filter] input") as HTMLInputElement;
  await write(field, "cart");
  expect([at(), chosenDay(), $("[data-none]")?.textContent]).toEqual([`/tasks?q=cart&day=${chosen}`, chosen, "Nothing that day with this filter"]);
  await pick("acme/shop");
  expect([at(), chosenDay(), days()]).toEqual([`/tasks?q=cart&repo=acme/shop&day=${chosen}`, chosen, [chosen, dayAgo(2)]]);
  await pick("");
  await click($("[data-latest]"));
  expect([at(), days(), rows()]).toEqual(["/tasks?q=cart", [dayAgo(0)], ["task:t1"]]);
  await write(field, "");
  expect([at(), $("[data-new]") !== null]).toEqual(["/tasks", true]);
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
  expect($("[data-empty]")?.textContent).toBe("Nothing waits for a release");
});

test("a history with nothing says so, with no filters", async () => {
  answers["/history"] = {
    recent: recent().map((b) => ({ ...b, works: 0, failed: 0 })),
    counts: { production: 0, to_release: 0, failed: 0, report: 0, cancelled: 0 },
    days: [],
  };
  await open();
  expect($("[data-empty]")?.textContent).toContain("Nothing has ended yet");
  expect(all("[data-history-filter]")).toEqual([]);
});

test("with nothing in two weeks the filters are still there, and no day has a shade", async () => {
  answers["/history"] = { recent: recent().map((b) => ({ ...b, works: 0, failed: 0 })), counts, days: [] };
  delete answers[calendar("2026-11-30", "2027-01-03")];
  await open();
  expect($('[data-history-filter="production"]')).not.toBeNull();
  expect(new Set(all("[data-rail] [data-shade]").map((c) => c.dataset.shade))).toEqual(new Set(["0"]));
});

test("a phone shows how each one ended and what it took, and what opens takes all of it", async () => {
  phone = true;
  await open();
  expect(rowOf("task:t1")!.textContent).toMatch(/^In productionJob t1.*PR 1 · 10 min · /);
  expect(rowOf("task:t2")!.textContent).toMatch(/^Job t2To release · PR 2 · /);
  expect(rowOf("task:t1")!.querySelector("[data-cost]")).toBeNull();
  await click(rowOf("task:t2"));
  expect(panel()?.className).toContain("fixed inset-0");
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

test("the new day that comes at midnight does not move who reads further down, and one chosen is seen from its top", async () => {
  await open();
  const { startLive } = await import("~/data/api");
  startLive();
  // jsdom lays nothing out: each row is 40 px high, and what a day says over its rows 100.
  const rect = vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
    const list = this.closest<HTMLElement>("[data-history]");
    if (!list || this === list) return { top: 0, bottom: 600 } as DOMRect;
    const before = (what: string) => [...list.querySelectorAll(what)].filter((x) => x !== this && x.compareDocumentPosition(this) & Node.DOCUMENT_POSITION_FOLLOWING).length;
    const top = before("[data-row]") * 40 + before("[data-day]") * 100 - list.scrollTop;
    return { top, bottom: top + 40 } as DOMRect;
  });
  const list = $("[data-history]")!;
  list.scrollTop = 190;
  await act(async () => void list.dispatchEvent(new Event("scroll")));
  const next = dayAgo(-1);
  answers["/history"] = { ...first(), recent: [...recent().slice(1), { day: next, works: 0, alone: 0, failed: 0 }] };
  await act(async () => told.forEach((hear) => hear({ data: JSON.stringify({ type: "changed" }) })));
  await settle(2_300);
  expect([$("[data-new] h2")?.textContent, days()]).toEqual(["Nothing new today", [dayAgo(0), dayAgo(1)]]);
  expect(list.scrollTop).toBe(290);
  await click($(`[data-choose="${dayAgo(1)}"]`));
  expect([chosenDay(), list.scrollTop]).toEqual([dayAgo(1), 0]);
  rect.mockRestore();
});
