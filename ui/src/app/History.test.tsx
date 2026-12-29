import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { History, HistoryDay, HistoryRow, HistoryStrip } from "~/data/history";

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
const bars = () => Array.from({ length: 14 }, (_, i) => ({ day: dayAgo(13 - i), works: i === 5 ? 0 : i + 1, alone: 0, failed: i === 13 ? 1 : 0 }));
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
const strip = (task: string, from: number, to: number, more: Partial<HistoryStrip> = {}): HistoryStrip => ({
  task,
  title: "Job " + task,
  project: "shop",
  kind: "production",
  from,
  to,
  ...more,
});
// t2 and t1 went at once for a while, t3 after both, and t5 went past midnight.
const drawn = () => ({
  [dayAgo(0)]: [
    strip("t5", 0, 90, { before: true, day: dayAgo(1) }),
    strip("t2", 540, 700),
    strip("t1", 600, 660),
    strip("t3", 720, 760, { kind: "failed" }),
    strip("t4", 600, 630, { project: "blog", kind: "report" }),
  ],
  [dayAgo(1)]: [strip("t5", 1380, 1440, { after: true })],
});
const first = (): History => ({
  bars: bars(),
  counts,
  drawn: drawn(),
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
  bars: bars(),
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
    [`/history?before=${dayAgo(1)}`]: older(6),
    [`/history?before=${dayAgo(7)}`]: older(10),
    "/history?filter=failed": {
      bars: bars(),
      counts,
      days: [day(0, [today()[2]])],
      drawn: { [dayAgo(0)]: drawn()[dayAgo(0)].map((s) => ({ ...s, off: s.kind !== "failed" || undefined })) },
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
const chosenDay = () => $("[data-chosen]")?.dataset.day;
const figures = () => Object.fromEntries(all("[data-figure]").map((f) => [f.dataset.figure, f.querySelector("dd")!.textContent + " " + f.querySelector("dt")!.textContent]));
const strips = () => all("[data-strip]").map((s) => s.dataset.strip);
const menuOf = async (k: string) => {
  await act(async () => void rowOf(k)!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 5, clientY: 5 })));
  await settle();
  return all("[data-does]").map((b) => b.dataset.does);
};

test("the page comes whole with one request, each day with its heading and its rows", async () => {
  await open();
  expect(asked.filter((p) => /^\/(history|tasks|pages|releases|work|brain|guards)/.test(p))).toEqual(["/history"]);
  expect(days()).toEqual([dayAgo(0), dayAgo(1)]);
  expect($(`[data-day="${dayAgo(0)}"] h2`)?.textContent).toBe("Today");
  expect(figures()).toEqual({ works: "5 pieces of work", failed: "1 did not work out", cost: "$4.20 estimated cost", alone: "1 went in alone" });
  expect($(`[data-day="${dayAgo(1)}"] h2`)?.textContent).toBe("Yesterday1 piece of work");
  expect(all("[data-bar]")).toHaveLength(14);
  expect($(`[data-bar="${dayAgo(0)}"]`)?.getAttribute("aria-label")).toBe("Today: 13 finished, 1 did not work out");
  // Under the bars, a date, and the last two as they are said.
  const under = all("[data-under]").map((e) => e.textContent);
  expect(under.slice(-2)).toEqual(["Yesterday", "Today"]);
  expect(under[0]).toMatch(/^[A-Z][a-z]{2} \d+$/);
  // The cost says it is an estimate, and one not known is blank and not 0.
  expect(rowOf("task:t1")!.querySelector("[data-cost]")?.textContent).toBe("$1.50");
  expect(rowOf("task:t1")!.querySelector("[data-cost] [title]")?.getAttribute("title")).toContain("estimate");
  expect(rowOf("task:t2")!.querySelector("[data-cost]")?.textContent).toBe("");
  expect(rowOf("task:t3")!.querySelector("[data-kind]")?.textContent).toBe("Did not work out");
  expect(rowOf("release:acme/shop@v5.2")!.textContent).toContain("shop v5.2 released · 2 changes in production");
  expect(rowOf("guard:7")!.textContent).toContain("Guard: The CI");
});

test("each filter is there with its number only when it has something, and asks for its own", async () => {
  answers["/history"] = { ...first(), counts: { ...counts, cancelled: 0 } };
  await open();
  const pills = () => all("[data-history-filter]").map((b) => b.dataset.historyFilter + "=" + b.textContent);
  expect(pills()).toEqual(["all=All", "production=In production3", "to_release=To release2", "failed=Did not work out1", "report=Reports2"]);
  for (const filter of ["production", "failed", "report"] as const) {
    answers["/history?filter=" + filter] = {
      bars: bars(),
      counts,
      days: [
        day(
          0,
          today().filter((r) => r.kind === filter && r.type === "work"),
        ),
      ],
    };
    await click($(`[data-history-filter="${filter}"]`));
    await settle(20);
    expect(at()).toBe("/tasks?filter=" + filter);
    expect(asked).toContain("/history?filter=" + filter);
    expect(all("[data-row]").map((r) => r.dataset.row)).toEqual(
      today()
        .filter((r) => r.kind === filter && r.type === "work")
        .map((r) => r.key),
    );
  }
  // One that is on stays in sight though it has nothing.
  answers["/history?filter=cancelled"] = { bars: bars(), counts: { ...counts, cancelled: 0 }, days: [] };
  await open("/tasks?filter=cancelled");
  expect($('[data-history-filter="cancelled"]')?.getAttribute("aria-pressed")).toBe("true");
  expect($("[data-empty]")?.textContent).toBe("Nothing with this filter");
  await click($('[data-history-filter="all"]'));
  expect(at()).toBe("/tasks");
});

test("a day pressed is chosen, with its figures, its drawing and its list, and those before it under it", async () => {
  await open();
  expect([chosenDay(), $('[data-bar][aria-pressed="true"]')?.dataset.bar]).toEqual([dayAgo(0), dayAgo(0)]);
  expect(strips()).toEqual(["t5", "t2", "t1", "t3", "t4"]);
  await click($(`[data-bar="${dayAgo(1)}"]`));
  expect(at()).toBe("/tasks?day=" + dayAgo(1));
  expect([chosenDay(), $('[data-bar][aria-pressed="true"]')?.dataset.bar]).toEqual([dayAgo(1), dayAgo(1)]);
  expect(figures()).toEqual({ works: "1 piece of work", failed: "0 did not work out" });
  expect(strips()).toEqual(["t5"]);
  expect(days()).toEqual([dayAgo(1)]);
  expect(all("[data-chosen] [data-row]").map((x) => x.dataset.row)).toEqual(yesterday().map((x) => x.key));
  // One the days brought do not reach brings those there are until it.
  await click($(`[data-bar="${dayAgo(10)}"]`));
  await settle(40);
  expect(asked.filter((p) => p.startsWith("/history"))).toEqual(["/history", `/history?before=${dayAgo(1)}`, `/history?before=${dayAgo(7)}`]);
  expect(days()).toEqual([10, 11].map(dayAgo));
  expect(chosenDay()).toBe(dayAgo(10));
});

test("the heading of a day before chooses it, seen from its top, and what opens beside the page chooses none", async () => {
  await open();
  await click($(`[data-choose="${dayAgo(1)}"]`));
  expect([at(), chosenDay()]).toEqual(["/tasks?day=" + dayAgo(1), dayAgo(1)]);
  await click($(`[data-bar="${dayAgo(0)}"]`));
  await click(rowOf("guard:7"));
  expect(at()).toBe(`/tasks?day=${dayAgo(0)}&work=guard:7&on=${dayAgo(1)}`);
  expect(chosenDay()).toBe(dayAgo(0));
  await key("Escape");
  expect(at()).toBe("/tasks?day=" + dayAgo(0));
});

test("a day before the bars is chosen by its address with no bar marked, and one with nothing is asked for alone", async () => {
  const old = (n: number): History => ({ days: [day(n, [work("t" + n, n)], { cost_usd: 2 })], drawn: { [dayAgo(n)]: [strip("t" + n, 60, 120)] } });
  answers[`/history?before=${dayAgo(7)}`] = { ...old(20), next: dayAgo(20) };
  answers[`/history?before=${dayAgo(20)}`] = old(30);
  await open("/tasks?day=" + dayAgo(20));
  await settle(40);
  expect([chosenDay(), $('[data-bar][aria-pressed="true"]')]).toEqual([dayAgo(20), null]);
  expect([figures().cost, strips()]).toEqual(["$2.00 estimated cost", ["t20"]]);
  // The days between two brought have nothing with the filter, but may have work.
  answers["/history?day=" + dayAgo(25)] = { bars: bars(), counts, days: [day(25, [], { works: 3 })], drawn: { [dayAgo(25)]: [strip("t9", 0, 30, { off: true })] } };
  await open("/tasks?day=" + dayAgo(25));
  await settle(60);
  expect(asked).toContain("/history?day=" + dayAgo(25));
  expect([chosenDay(), figures().works, strips(), days()]).toEqual([dayAgo(25), "3 pieces of work", ["t9"], [dayAgo(25), dayAgo(30)]]);
});

test("an address with what is no day, or one that has not come, is today", async () => {
  for (const day of ["soon", "2026-13-40", dayAgo(-3)]) {
    await open("/tasks?day=" + day);
    expect(chosenDay()).toBe(dayAgo(0));
  }
});

test("the drawing has a line for each project and puts one under the other those that went at once", async () => {
  await open();
  expect(all("[data-drawn]").map((p) => [p.dataset.drawn, [...p.querySelectorAll<HTMLElement>("[data-strip]")].map((s) => s.dataset.strip + "/" + s.dataset.line)])).toEqual([
    ["shop", ["t5/0", "t2/0", "t1/1", "t3/0"]],
    ["blog", ["t4/0"]],
  ]);
  const of = (id: string) => $(`[data-drawn] [data-strip="${id}"]`)!;
  expect(of("t2").style.insetInlineStart).toBe("37.5%");
  expect(of("t3").className).toContain("bg-app-chart-red");
  // Under the pointer it says which one it is, and one cut at midnight, where it goes on and the day it counts in.
  expect($("[data-over]")?.textContent).toBe("By the hour");
  await act(async () => void of("t1").dispatchEvent(new MouseEvent("mouseover", { bubbles: true })));
  expect($("[data-over]")?.textContent).toMatch(/^Job t110:00.AM – 11:00.AM$/);
  expect(of("t5").getAttribute("aria-label")).toMatch(/^Job t5 · shop · In production · From the day before until 1:30.AM · Counts on: Yesterday$/);
  expect(of("t5").className).toContain("rounded-s-none");
  await click(of("t1"));
  expect([at(), panel()?.dataset.work]).toEqual(["/tasks?work=t1", "t1"]);
  expect(of("t1").getAttribute("aria-current")).toBe("true");
  // The class shared for the focus puts the outline out: the mark has to turn it on again.
  expect(of("t1").className).toContain("aria-[current=true]:outline-solid");
  // What comes into sight is its row, and not its strip.
  expect($('[data-history] [data-row][aria-current="true"]')).toBe(rowOf("task:t1"));
  await key("Escape");
  await click($(`[data-bar="${dayAgo(1)}"]`));
  expect(of("t5").getAttribute("aria-label")).toMatch(/From 11:00.PM, into the day after$/);
  expect(of("t5").className).toContain("rounded-e-none");
});

test("a work opened from the drawing has its state though the day it counts in is not here", async () => {
  answers["/history"] = { ...first(), drawn: { [dayAgo(1)]: [strip("t9", 60, 120, { day: dayAgo(0) })] } };
  answers["/work/t9"] = view(work("t9", 0));
  await open("/tasks?day=" + dayAgo(1));
  await click($('[data-strip="t9"]'));
  expect(at()).toBe(`/tasks?day=${dayAgo(1)}&work=t9`);
  expect(panel()?.textContent).toContain("In production");
});

test("a filter dims the strips it leaves out, and what waits for a release has no drawing", async () => {
  await open("/tasks?filter=failed");
  expect(all("[data-strip]:not([data-off])").map((s) => s.dataset.strip)).toEqual(["t3"]);
  expect(all("[data-strip][data-off]")).toHaveLength(4);
  expect(all("[data-off]").every((s) => s.className.includes("opacity-20"))).toBe(true);
  // A kind keeps the day chosen.
  await click($(`[data-bar="${dayAgo(1)}"]`));
  await click($('[data-history-filter="all"]'));
  expect(at()).toBe("/tasks?day=" + dayAgo(1));
  await click($('[data-history-filter="to_release"]'));
  await settle(20);
  expect(at()).toBe("/tasks?filter=to_release");
  expect([$("[data-drawing]"), $("[data-chosen]")]).toEqual([null, null]);
});

test("forty works in a day are each in the drawing with no two over each other, and in the list", async () => {
  const many = Array.from({ length: 40 }, (_, i) => "w" + (i + 1));
  const all40 = many.map((id, i) => strip(id, i * 30, i * 30 + (i % 3 ? 50 : 2), { project: i % 2 ? "shop" : "blog" }));
  answers["/history"] = {
    ...first(),
    days: [
      day(
        0,
        many.map((id) => work(id, 0)),
        { unpriced: 3, cost_usd: 9 },
      ),
    ],
    drawn: { [dayAgo(0)]: all40 },
  };
  await open();
  expect([strips().length, all("[data-chosen] [data-row]").length]).toEqual([40, 40]);
  expect([figures().works, figures().cost]).toEqual(["40 pieces of work", "$9.00 estimated cost, with 3 not known"]);
  const { drawnBy, least } = await import("./historyView");
  for (const { strips, lines } of drawnBy(all40, ["shop", "blog"])) {
    expect(lines).toBeLessThan(4);
    for (const a of strips)
      for (const b of strips)
        if (a !== b && a.line === b.line)
          expect(Math.max(a.strip.to, a.strip.from + least) <= b.strip.from || Math.max(b.strip.to, b.strip.from + least) <= a.strip.from).toBe(true);
  }
});

test("on a phone each strip has at least 24 px for a finger, that no other shares", async () => {
  phone = true;
  const short = [0, 20, 21, 60, 700, 705, 1400, 1430, 1439].map((from, i) => strip("s" + i, from, from + 1));
  answers["/history"] = { ...first(), drawn: { [dayAgo(0)]: [...short, strip("long", 100, 400)] } };
  await open();
  // The drawing is 640 px wide at its narrowest, and the room of a strip is said by its own width.
  const rooms = all("[data-strip]").map((s) => {
    const [from, wide] = [parseFloat(s.style.insetInlineStart), parseFloat(/([\d.]+)%/.exec(s.style.width)![1])];
    // The 1 px a strip leaves free is given back to its room, as many times as that is wider.
    const { style } = s.querySelector<HTMLElement>("[data-touch]")!;
    const [starts, takes] = [style.insetInlineStart, style.width].map((x) => {
      const [, share, sign, px] = /^calc\((\S+)% ([+-]) (\S+)px\)$/.exec(x)!;
      expect(Number(share) / 100).toBeCloseTo(Number(sign + px), 3);
      return (Number(share) / 100) * wide;
    });
    return { line: s.dataset.line, start: from + starts, end: from + starts + takes, from, to: from + wide };
  });
  expect(rooms).toHaveLength(10);
  for (const a of rooms) {
    expect(((a.end - a.start) / 100) * 640).toBeGreaterThanOrEqual(23.99);
    expect([a.start > -0.01, a.start <= a.from + 0.01, a.end >= a.to - 0.01, a.end < 100.01]).toEqual([true, true, true, true]);
    for (const b of rooms) if (a !== b && a.line === b.line) expect(a.end <= b.start + 0.01 || b.end <= a.start + 0.01).toBe(true);
  }
  // With a pointer the strip is enough.
  phone = false;
  await open();
  expect($("[data-touch]")).toBeNull();
});

test("on a phone the bars come in with the one chosen in sight, and the drawing from an hour written", async () => {
  phone = true;
  const sizes = { scrollWidth: 728, clientWidth: 358, offsetWidth: 52 };
  for (const [name, value] of Object.entries(sizes)) vi.spyOn(HTMLElement.prototype, name as "scrollWidth", "get").mockReturnValue(value);
  vi.spyOn(HTMLElement.prototype, "offsetLeft", "get").mockImplementation(function (this: HTMLElement) {
    return this.dataset.bar ? [...this.parentElement!.children].indexOf(this) * 52 : 0;
  });
  const { [dayAgo(8)]: _, ...rest } = drawn();
  answers["/history"] = { ...first(), drawn: { ...rest, [dayAgo(8)]: [strip("t9", 400, 460)] } };
  await open("/tasks?day=" + dayAgo(8));
  expect($("[data-bars] .overflow-x-auto")!.scrollLeft).toBe(5 * 52 - 153);
  expect($("[data-drawing] .overflow-x-auto")!.scrollLeft).toBe(182);
  vi.restoreAllMocks();
});

test("the day chosen and the strip of what is open stay in sight when it leaves less room", async () => {
  const sizes: { seen?: Element; tell: () => void }[] = [];
  vi.stubGlobal(
    "ResizeObserver",
    class {
      seen?: Element;
      constructor(readonly tell: () => void) {
        sizes.push(this);
      }
      observe(x: Element) {
        this.seen = x;
      }
      disconnect() {}
    },
  );
  const wide = vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(728);
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(52);
  vi.spyOn(HTMLElement.prototype, "offsetLeft", "get").mockImplementation(function (this: HTMLElement) {
    return this.dataset.bar ? [...this.parentElement!.children].indexOf(this) * 52 : this.dataset.strip === "t2" ? 600 : 0;
  });
  await open("/tasks?work=t2");
  const drawing = $("[data-drawing] .overflow-x-auto")!;
  const chart = $("[data-bars] .overflow-x-auto")!;
  expect(drawing.scrollLeft).toBe(0);
  wide.mockReturnValue(358);
  sizes.filter((s) => s.seen === drawing || s.seen === chart).forEach((s) => s.tell());
  expect(drawing.scrollLeft).toBe(600 - 153);
  expect(chart.scrollLeft).toBe(13 * 52 - 153);
  vi.restoreAllMocks();
});

test("a day whose costs are not known says so, and never 0", async () => {
  answers["/history"] = { ...first(), days: [day(0, [work("t1", 0)], { unpriced: 1 })] };
  await open();
  expect(figures().cost).toBe("– cost not known");
});

test("the bars have over them what did not work out, and go in with the shared animation, which stands still for who asks", async () => {
  answers["/history"] = { ...first(), bars: bars().map((b) => ({ ...b, works: 12345, failed: 5 })) };
  await open("/tasks");
  expect([...$("[data-bar]")!.querySelectorAll<HTMLElement>("[data-out]")].map((x) => x.dataset.out)).toEqual(["no", "yes"]);
  expect(all("[data-bar] [data-total]").map((x) => x.textContent)).toEqual(Array(14).fill("12345"));
  expect($("[data-bar]")!.getAttribute("aria-label")).toContain("12340");
  const { rise } = await import("./look");
  expect(rise).toContain("motion-reduce:animate-none");
  for (const moves of [...all("[data-out]"), ...all("[data-strip]")]) expect(rise.split(" ").every((c) => moves.classList.contains(c))).toBe(true);
});

test("a day with nothing says so in its place, and the filter stays", async () => {
  await open("/tasks?filter=failed");
  await click($(`[data-bar="${dayAgo(3)}"]`));
  await settle(20);
  expect(at()).toBe(`/tasks?filter=failed&day=${dayAgo(3)}`);
  expect(days()).toEqual([dayAgo(3)]);
  expect($(`[data-day="${dayAgo(3)}"] [data-none]`)?.textContent).toBe("Nothing that day with this filter");
  expect($('[data-history-filter="failed"]')?.getAttribute("aria-pressed")).toBe("true");
  // One with nothing at all has neither figures nor a drawing.
  await click($('[data-history-filter="all"]'));
  await click($(`[data-bar="${dayAgo(8)}"]`));
  await settle(40);
  expect([$("[data-none]")?.textContent, $("[data-figures]"), $("[data-drawing]")]).toEqual(["Nothing that day", null, null]);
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

test("with a project the page and its bars are of it, and a phone says which one", async () => {
  localStorage.setItem("kamar.project", "shop");
  phone = true;
  answers["/history?project=shop"] = { ...first(), bars: bars().map((b) => ({ ...b, works: 2, failed: 0 })) };
  await open();
  expect(asked.filter((p) => p.startsWith("/history"))).toEqual(["/history?project=shop"]);
  expect($(`[data-bar="${dayAgo(4)}"]`)?.getAttribute("aria-label")).toContain("2 finished");
  expect($("[data-phone-project]")?.textContent).toContain("shop");
});

test("a work and a pull request open the same panel as on the board, and J and K pass by the list", async () => {
  await open();
  await click(rowOf("task:t1"));
  expect(at()).toBe("/tasks?work=t1");
  expect(panel()?.dataset.work).toBe("t1");
  expect(panel()?.querySelector("h2")?.textContent).toBe("Job t1");
  expect($("[data-at]")?.textContent).toBe("1 of 10");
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
  await open("/tasks?work=t5");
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
  await key("j");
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
  expect(asked.filter((p) => p.startsWith("/history"))).toEqual(["/history", "/history?filter=to_release&by=repo"]);
  expect(all("[data-bar]")).toHaveLength(14);
  expect($('[data-release="acme/shop"] h2')?.textContent).toMatch(/shopLatest version: v5\.2, .+ · The next one waits since /);
  expect(rowOf("task:t2")).not.toBeNull();
  // A day pressed goes to what merged in it, and one with nothing says so.
  const went: (string | undefined)[] = [];
  Element.prototype.scrollIntoView = function (this: HTMLElement) {
    went.push(this.dataset.row);
  };
  await click($(`[data-bar="${dayAgo(0)}"]`));
  expect(went).toEqual(["task:t2"]);
  expect($("[data-none]")).toBeNull();
  await click($(`[data-bar="${dayAgo(4)}"]`));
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

test("a day pressed goes to what merged in it as kamar counts the days, whatever the browser's zone", async () => {
  const late = waits();
  late.releases![0].rows[0].day = dayAgo(1);
  answers["/history?filter=to_release&by=repo"] = late;
  await open("/tasks?filter=to_release");
  const went: (string | undefined)[] = [];
  Element.prototype.scrollIntoView = function (this: HTMLElement) {
    went.push(this.dataset.row);
  };
  await click($(`[data-bar="${dayAgo(1)}"]`));
  expect([went, $("[data-none]")]).toEqual([["task:t2"], null]);
  await click($(`[data-bar="${dayAgo(0)}"]`));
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
  answers["/history?filter=failed&repo=acme%2Fblog"] = { bars: bars(), counts, days: [] };
  await open("/tasks?filter=failed");
  await click($("[data-filter-button]"));
  expect($("[data-filter] input")?.getAttribute("placeholder")).toBe("Search the history");
  const select = $("[data-filter] select") as HTMLSelectElement;
  expect([...select.options].map((o) => o.value)).toEqual(["", "acme/shop", "acme/blog"]);
  await act(async () => {
    select.value = "acme/blog";
    select.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await settle(20);
  expect(at()).toBe("/tasks?filter=failed&repo=acme/blog");
  expect($("[data-empty]")?.textContent).toBe("Nothing with this filter");
  await click($("[data-unfilter]"));
  expect(at()).toBe("/tasks?filter=failed");
});

test("words and a repository keep the day chosen, dim its strips and say when there is more after it", async () => {
  const chosen = dayAgo(1);
  const dimmed = { [chosen]: [strip("t5", 1380, 1440, { after: true, off: true })] };
  answers["/history?q=cart"] = { bars: bars(), counts, days: [day(0, [today()[0]])], drawn: dimmed };
  answers["/history?q=cart&repo=acme%2Fshop"] = { bars: bars(), counts, days: [day(2, [work("t7", 2)])], drawn: dimmed };
  const seen = () => [at(), chosenDay(), all("[data-strip][data-off]").length];
  await open("/tasks?day=" + chosen);
  expect($("[data-later]")).toBeNull();
  await click($("[data-filter-button]"));
  const field = $("[data-filter] input") as HTMLInputElement;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(field, "cart");
    field.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settle(400);
  expect(seen()).toEqual([`/tasks?q=cart&day=${chosen}`, chosen, 1]);
  expect($("[data-later]")?.textContent).toBe("There is more after this day. The latest: Today");
  const select = $("[data-filter] select") as HTMLSelectElement;
  await act(async () => {
    select.value = "acme/shop";
    select.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await settle(20);
  expect(seen()).toEqual([`/tasks?q=cart&repo=acme/shop&day=${chosen}`, chosen, 1]);
  expect($("[data-later]")).toBeNull();
  await click($("[data-unfilter]"));
  expect(seen()).toEqual([`/tasks?day=${chosen}`, chosen, 0]);
  // The line goes to the last day with something.
  await open(`/tasks?q=cart&day=${chosen}`);
  await click($("[data-later]"));
  expect([at(), chosenDay()]).toEqual([`/tasks?q=cart&day=${dayAgo(0)}`, dayAgo(0)]);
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
  answers["/history?filter=to_release&by=repo"] = { bars: bars(), counts: { ...counts, to_release: 0 }, days: [], releases: [] };
  await open("/releases/next/acme/shop");
  expect(at()).toBe("/tasks?filter=to_release");
  expect($("[data-empty]")?.textContent).toBe("Nothing waits for a release");
});

test("a history with nothing says so, with no bars and no filters", async () => {
  answers["/history"] = {
    bars: bars().map((b) => ({ ...b, works: 0, failed: 0 })),
    counts: { production: 0, to_release: 0, failed: 0, report: 0, cancelled: 0 },
    days: [],
  };
  await open();
  expect($("[data-empty]")?.textContent).toContain("Nothing has ended yet");
  expect($("[data-empty]")?.matches(":first-child")).toBe(true);
  expect($("[data-bars]")).toBeNull();
  expect(all("[data-history-filter]")).toEqual([]);
});

test("with nothing in two weeks there are no bars, and the filters are the first of the page", async () => {
  answers["/history"] = { bars: bars().map((b) => ({ ...b, works: 0, failed: 0 })), counts, days: [] };
  await open();
  expect($("[data-bars]")).toBeNull();
  expect($('[data-history-filter="all"]')?.closest(".first\\:mt-1\\.5")?.matches(":first-child")).toBe(true);
});

test("a phone shows how each one ended and what it took, and what opens takes all of it", async () => {
  phone = true;
  await open();
  expect(rowOf("task:t1")!.textContent).toMatch(/Job t1.*shop.*In production.*10 min/);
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
  answers["/history"] = { ...first(), bars: [...bars().slice(1), { day: next, works: 0, alone: 0, failed: 0 }] };
  await act(async () => told.forEach((hear) => hear({ data: JSON.stringify({ type: "changed" }) })));
  await settle(2_300);
  expect([chosenDay(), days()[1]]).toEqual([next, dayAgo(0)]);
  expect(list.scrollTop).toBe(290);
  await click($(`[data-choose="${dayAgo(1)}"]`));
  expect([chosenDay(), list.scrollTop]).toEqual([dayAgo(1), 0]);
  rect.mockRestore();
});
