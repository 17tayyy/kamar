import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { HistoryRow } from "~/data/history";
import { figureOf, performanceMoved, type Performance, type Week } from "~/data/performance";

type Root = import("react-dom/client").Root;

const page = "/settings/performance";
const frame = {
  projects: [
    { name: "shop", repos: ["acme/shop", "acme/pay"], running: 0 },
    { name: "blog", repos: ["acme/blog"], running: 0 },
  ],
  waiting: 0,
  pulls: 0,
  computers: [],
  accounts: [],
};

const mondays = ["2026-11-02", "2026-11-09", "2026-11-16", "2026-11-23", "2026-11-30", "2026-12-07", "2026-12-14", "2026-12-21"];
const hour = 3600;
const week = (day: string, more: Partial<Week> = {}): Week => ({
  week: day,
  untouched: { n: 8, of: 10 },
  first: { n: 7, of: 10 },
  alone: { n: 5, of: 8 },
  lead: { n: 6, seconds: 30 * hour, stretch: "queue", stretch_seconds: 12 * hour },
  cost_usd: 40,
  median_usd: 1.3,
  priced: 10,
  ...more,
});
const nothing: Partial<Week> = {
  untouched: { n: 0, of: 0 },
  first: { n: 0, of: 0 },
  alone: { n: 0, of: 0 },
  lead: { n: 0 },
  cost_usd: undefined,
  median_usd: undefined,
  priced: undefined,
};
const row = (id: string, cost: number): HistoryRow => ({
  key: "task:" + id,
  type: "work",
  kind: "production",
  at: "2026-12-22T10:00:00Z",
  task: id,
  title: "Job " + id,
  repo: "acme/shop",
  project: "shop",
  rounds: 2,
  cost_usd: cost,
});

const performance = (more: Partial<Performance> = {}): Performance => ({
  week: "2026-12-21",
  now: "2026-12-21",
  first: "2026-10-05",
  weeks: mondays.map((day, i) =>
    i === 2
      ? week(day, nothing)
      : i === 4
        ? week(day, { untouched: { n: 3, of: 4 }, cost_usd: 90 })
        : i === 7
          ? week(day, { untouched: { n: 18, of: 20 }, lead: { n: 6, seconds: 14 * hour, stretch: "release", stretch_seconds: 5 * hour }, median_usd: 1.5, priced: 14 })
          : week(day),
  ),
  before: week("2026-12-14"),
  by: "project",
  rows: [
    { name: "shop", untouched: { n: 9, of: 10 }, first: { n: 7, of: 10 }, alone: { n: 0, of: 9 }, off: true, cost_usd: 30 },
    { name: "blog", untouched: { n: 3, of: 4 }, first: { n: 1, of: 4 }, alone: { n: 0, of: 0 }, cost_usd: 9.5 },
    { gone: true, untouched: { n: 1, of: 1 }, first: { n: 1, of: 1 }, alone: { n: 1, of: 1 } },
  ],
  cost: {
    usd: 40,
    works: 14,
    median_usd: 1.5,
    parts: [
      { part: "build", usd: 30 },
      { part: "review", usd: 9.9 },
      { part: "learn", usd: 0.1 },
    ],
    reads: 3,
    reads_usd: 0.4,
  },
  steps: { works: 14, prepare: 120, build: 24 * 60, check: 13 * 60, try: 20, review: 75 * 60 },
  top: [row("t1", 12), row("t2", 8)],
  ...more,
});
const view = (id: string) => ({
  task: { id, state: "done", task: "Job " + id, asked: "", repo: "acme/shop", source: "", created: "", wants_pr: true, can_go_on: true },
});

let asked: string[] = [];
let answers: Record<string, unknown> = {};
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  [asked, phone] = [[], false];
  answers = {
    "/me": {},
    "/frame": frame,
    "/machines": [],
    "/performance": performance(),
    "/work/t1": view("t1"),
    "/work/t2": view("t2"),
  };
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: phone && query.includes("820"), addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    if (init?.method === "POST") return Response.json({});
    asked.push(path);
    const answer = answers[path] ?? (path.startsWith("/performance?") ? undefined : answers[path.split("?")[0]]);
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

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open(address = page) {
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
const tile = (m: string) => $(`[data-tile="${m}"]`)!;
const say = (el: Element | null | undefined, what: string) => el?.querySelector(`[data-${what}]`)?.textContent;
const $button = (selector: string) => $(selector) as HTMLButtonElement;
const requests = () => asked.filter((p) => !/^\/(me|frame|machines|board|prs|history|auto)(\?|$)/.test(p));

test("the page comes whole with one request: the figures, the projects and the cost", async () => {
  await open();
  expect(requests()).toEqual(["/performance"]);
  expect($("[data-shown]")!.textContent).toBe("week of December 21, so far");
  expect(say(tile("untouched"), "value")).toBe("90 %");
  expect(tile("untouched").querySelector("[data-met]")!.textContent).toBe("On target");
  expect(say(tile("untouched"), "of")).toBe("18 of 20 pieces of work");
  expect(say(tile("untouched"), "before")).toBe("The week before: 80\u00a0%");
  expect(tile("alone").querySelector("[data-met]")!.textContent).toBe("Goal: 80 %");
  expect(say(tile("alone"), "value")).toBe("63 %");
  expect(say(tile("lead"), "value")).toBe("14 h");
  expect(tile("lead").querySelector("[data-met]")!.textContent).toBe("On target");
  expect(say(tile("lead"), "stretch")).toBe("Longest: until it is released, 5\u00a0h");
  expect(say(tile("lead"), "before")).toBe("The week before: 30\u00a0h");
  expect(all("[data-of-row]").map((r) => [...r.children].map((c) => c.textContent))).toEqual([
    ["Sshop", "10", "90 %", "70 %", "Off", "$30.00"],
    ["Bblog", "4", "3 of 4", "1 of 4", "–", "$9.50"],
    ["Repositories kamar no longer has", "1", "1 of 1", "1 of 1", "1 of 1", "–"],
  ]);
  expect(all("[data-part]").map((p) => p.textContent)).toEqual(["Building75 %$30.00", "Reviewing25 %$9.90", "Learning<1 %$0.10"]);
  expect($('[data-sum="total"] dd')!.textContent).toBe("$40.00");
  expect($('[data-sum="median"]')!.textContent).toBe("Median of 14 pieces of work$1.50");
  expect($("[data-reads]")!.textContent).toContain("3 times: $0.40");
  expect(all("[data-row]").map((r) => r.dataset.row)).toEqual(["task:t1", "task:t2"]);
});

test("a week with nothing breaks the line, and one with few works has a hollow point and no goal", async () => {
  await open();
  const line = $('[data-line="untouched"]')!;
  expect(line.querySelectorAll("[data-run]")).toHaveLength(2);
  expect(line.querySelectorAll("[data-under]")).toHaveLength(2);
  expect(line.querySelector('[data-week="2026-11-16"] [data-point]')).toBeNull();
  expect(line.querySelector<HTMLElement>('[data-week="2026-11-30"] [data-point]')!.dataset.point).toBe("hollow");
  expect(line.querySelector('[data-week="2026-11-16"]')!.getAttribute("title")).toContain("Nothing that week");

  const few = week("2026-12-21", { untouched: { n: 3, of: 4 }, lead: { n: 2, seconds: 5 * hour } });
  answers["/performance"] = performance({ weeks: [...mondays.slice(0, 7).map((d) => week(d, nothing)), few], before: week("2026-12-14", nothing) });
  await open();
  expect(say(tile("untouched"), "value")).toBe("3 of 4");
  expect(tile("untouched").querySelector("[data-met]")).toBeNull();
  expect(tile("untouched").querySelector("[data-point]")!.getAttribute("data-point")).toBe("hollow");
  expect(tile("lead").querySelector("[data-met]")).toBeNull();
  expect(say(tile("untouched"), "before")).toBe("Nothing the week before");
});

test("what goes in alone is off only when kamar says so", async () => {
  answers["/performance"] = performance({ alone_off: true });
  await open();
  expect(say(tile("alone"), "value")).toBe("Off");
  expect(tile("alone").querySelector("[data-met]")).toBeNull();
});

test("another week is asked for in the address, and what there is stays until it comes", async () => {
  await open();
  await click($("[data-older]"));
  expect(at()).toBe(page + "?week=2026-12-14");
  expect(asked).toContain("/performance?week=2026-12-14");
  expect($("[data-performance]")!.dataset.performance).toBe("2026-12-21");
  // The arrow goes on from the week asked for, not from the one still shown.
  answers["/performance?week=2026-12-07"] = performance({ week: "2026-12-07", before: week("2026-11-30") });
  await click($("[data-older]"));
  await settle(20);
  expect(at()).toBe(page + "?week=2026-12-07");
  expect($("[data-performance]")!.dataset.performance).toBe("2026-12-07");
  expect($("[data-shown]")!.textContent).toBe("week of December 7");
  await click($("[data-this-week]"));
  expect(at()).toBe(page);
  expect($button("[data-newer]").disabled).toBe(true);

  await click($('[data-line="first"] [data-week="2026-12-07"]'));
  expect(at()).toBe(page + "?week=2026-12-07");
  await click($('[data-bar="2026-12-21"]'));
  expect(at()).toBe(page);
});

test("any day of a week in the address is that week, for the arrows too", async () => {
  answers["/performance?week=2026-12-16"] = performance({ week: "2026-12-14" });
  await open(page + "?week=2026-12-16");
  expect($("[data-shown]")!.textContent).toBe("week of December 14");
  await click($("[data-newer]"));
  expect(at()).toBe(page);

  answers["/performance?week=2026-12-07"] = performance({ week: "2026-12-07" });
  await open(page + "?week=2026-12-16");
  await click($("[data-older]"));
  expect(at()).toBe(page + "?week=2026-12-07");

  // One of this week, or still to come, is this week, with none after it to go to.
  for (const day of ["2026-12-23", "2026-12-27", "2027-02-01"]) {
    answers["/performance?week=" + day] = performance();
    await open(page + "?week=" + day);
    expect($button("[data-newer]").disabled).toBe(true);
    expect($("[data-this-week]")).toBeNull();
  }
});

test("there is no week before the first one", async () => {
  answers["/performance"] = performance({ first: "2026-12-21" });
  await open();
  expect($button("[data-older]").disabled).toBe(true);
});

test("a project pressed is chosen in the bar, and a repository of it stays in the address until it is taken off", async () => {
  const repos = [
    { name: "acme/shop", untouched: { n: 9, of: 10 }, first: { n: 7, of: 10 }, alone: { n: 0, of: 9 } },
    { name: "acme/pay", untouched: { n: 5, of: 5 }, first: { n: 5, of: 5 }, alone: { n: 0, of: 0 } },
  ];
  answers["/performance?project=shop"] = performance({ by: "repo", rows: repos });
  answers["/performance?repo=acme%2Fpay&project=shop"] = performance({ by: "repo", rows: repos, repo: "acme/pay" });
  await open();
  await click($('[data-of-row="shop"] button'));
  await settle(20);
  expect(localStorage.getItem("kamar.project")).toBe("shop");
  expect($('[data-project="shop"]')!.getAttribute("aria-pressed")).toBe("true");
  expect(all("[data-of-row]").map((r) => r.dataset.ofRow)).toEqual(["acme/shop", "acme/pay"]);
  await click($('[data-of-row="acme/pay"] button'));
  await settle(20);
  expect(at()).toBe(page + "?repo=acme/pay");
  expect($('[data-of-row="acme/pay"] button')!.getAttribute("aria-pressed")).toBe("true");
  await click($("[data-repo]"));
  await settle(20);
  expect(at()).toBe(page);
  expect($("[data-repo]")).toBeNull();
});

test("a repository goes from the address as another project, or none, is chosen, and does not come back", async () => {
  const of = (repo?: string) => performance({ by: "repo", rows: performance().rows.map((r) => ({ ...r, name: r.name && "acme/" + r.name })), repo });
  answers["/performance?week=2026-12-14"] = performance({ week: "2026-12-14" });
  answers["/performance?week=2026-12-14&project=shop"] = of();
  answers["/performance?week=2026-12-14&project=blog"] = performance({ by: undefined, rows: [] });
  answers["/performance?week=2026-12-14&repo=acme%2Fshop&project=shop"] = of("acme/shop");
  const choose = async (project: string) => {
    localStorage.setItem("kamar.project", project);
    await open(page + "?week=2026-12-14&repo=acme/shop");
    expect($("[data-repo]")).not.toBeNull();
    asked = [];
  };

  const everything = () => $('[data-project="shop"]')!.previousElementSibling;
  // All of them, by the bar and by the cross of the project in the header, and then back to it.
  for (const leave of [everything, () => $('header button[aria-label^="shop"]')]) {
    await choose("shop");
    await click(leave());
    await settle(20);
    expect(at()).toBe(page + "?week=2026-12-14");
    expect($("[data-repo]")).toBeNull();
    expect(requests()).toEqual(["/performance?week=2026-12-14"]);
    await click($('[data-project="shop"]'));
    await settle(20);
    expect(at()).toBe(page + "?week=2026-12-14");
    expect($("[data-repo]")).toBeNull();
  }

  // By another project, and from it to all of them.
  await choose("shop");
  await click($('[data-project="blog"]'));
  await settle(20);
  expect(at()).toBe(page + "?week=2026-12-14");
  expect(requests()).toEqual(["/performance?week=2026-12-14&project=blog"]);
  await click(everything());
  await settle(20);
  expect(localStorage.getItem("kamar.project")).toBeNull();
  expect(at()).toBe(page + "?week=2026-12-14");
  expect($("[data-repo]")).toBeNull();
});

test("a repository in the address filters nothing with no project chosen", async () => {
  await open(page + "?repo=acme/shop");
  expect(requests()).toEqual(["/performance"]);
  expect($("[data-repo]")).toBeNull();
});

test("a work opens beside the page, J and K go through the costliest, F widens it and Escape closes it", async () => {
  answers["/performance?week=2026-12-14"] = performance({ week: "2026-12-14" });
  await open(page + "?week=2026-12-14");
  await click($('[data-row="task:t1"]'));
  expect(at()).toBe(page + "?week=2026-12-14&work=t1");
  expect($('[data-row="task:t1"]')!.getAttribute("aria-current")).toBe("true");
  expect(panel()).not.toBeNull();
  await key("j");
  expect(at()).toBe(page + "?week=2026-12-14&work=t2");
  await key("k");
  expect(at()).toBe(page + "?week=2026-12-14&work=t1");
  await key("f");
  expect($("[data-performance]")!.closest(".hidden")).not.toBeNull();
  await key("f");
  await key("Escape");
  expect(at()).toBe(page + "?week=2026-12-14");
  expect(panel()).toBeNull();
});

test("the menu of a costliest work has what its panel can do, and deleting is left to the history", async () => {
  answers["/performance"] = performance({ top: [{ ...row("t1", 12), url: "https://github.com/acme/shop/pull/1" }, row("t2", 8)] });
  await open();
  const menuOf = async (id: string) => {
    await act(async () => void $(`[data-row="task:${id}"]`)!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 5, clientY: 5 })));
    await settle();
    return all("[data-does]").map((b) => b.dataset.does);
  };
  expect(await menuOf("t1")).toEqual(["github", "link", "duplicate"]);
  expect(await menuOf("t2")).toEqual(["link", "duplicate"]);
  expect(panel()).toBeNull();
});

test("on a phone the large curve and the cost choose a week, not the small lines, and the table leaves out the first round and the cost", async () => {
  phone = true;
  answers["/performance?week=2026-11-30"] = performance({ week: "2026-11-30" });
  await open();
  expect($('[data-line="first"] button')).toBeNull();
  const title = $("[data-performance] h2")!.parentElement!;
  expect(title.className).toContain("phone:min-h-app-touch");
  // What the large one changed goes beside its value and not beside its name, which takes the same lines in every week.
  expect(tile("untouched").querySelector("h3")!.parentElement!.textContent).toBe("Work that goes out without you stepping in");
  expect(tile("untouched").querySelector("[data-value]")!.parentElement!.querySelector<HTMLElement>("[data-change]")!.title).toBe("+10 since the week before");
  expect(tile("untouched").querySelector("[data-change] [aria-hidden]")!.textContent).toBe("+10");
  await click($('[data-line="untouched"] [data-week="2026-11-30"]'));
  expect(at()).toBe(page + "?week=2026-11-30");
  // The dates that hide where there is no room are those beside that of the chosen week, the fifth.
  expect(all("[data-date]").map((d) => d.className.includes("invisible"))).toEqual(mondays.map((_, i) => i % 2 === 1));
  // A long week breaks beside the arrows, and does not send them to a line of their own.
  expect($("[data-shown]")!.className).toContain("phone:w-[calc(100%-6rem)]");
  // What comes back goes in the line of the title, which was as high without it, and so the curve stays where it was pressed.
  expect(title.contains($("[data-this-week]"))).toBe(true);
  await click($('[data-bar="2026-12-21"]'));
  expect(at()).toBe(page);
  expect($('[data-of-row="shop"]')!.children).toHaveLength(4);
  expect(all("[data-table] th").map((h) => h.textContent)).toEqual(["Project", "Work", "Without you", "Go in alone"]);
  await click($('[data-bar="2026-11-30"]'));
  expect(at()).toBe(page + "?week=2026-11-30");
});

test("with nothing to measure it says so, and still leads to the notes of the brain", async () => {
  answers["/performance"] = performance({ first: "2026-12-21", weeks: mondays.map((d) => week(d, nothing)), rows: [], top: [], cost: { works: 0, parts: [] } });
  await open();
  expect($("[data-empty]")!.textContent).toContain("Nothing to measure yet");
  expect($("[data-tile]")).toBeNull();
  expect($("[data-notes]")!.getAttribute("href")).toBe("/brain?by=useful");
  const kinds = { pitfall: 0, decision: 0, preference: 0, other: 0 };
  answers["/brain?by=useful"] = { today: "2026-12-24", by: "useful", notes: 0, used: 0, cards: [{ place: "me", notes: 1, kinds: { ...kinds, preference: 1 } }], kinds, rows: [] };
  await click($("[data-notes]"));
  expect(at()).toBe("/brain?by=useful");
  expect($('[data-list="useful"]')).not.toBeNull();
});

test("the addresses of before open here, and that of the notes in the lists of the brain", async () => {
  for (const tab of ["summary", "weeks", "tasks"]) {
    await open(`${page}?tab=${tab}`);
    expect(at()).toBe(page);
    expect($("[data-performance]")).not.toBeNull();
  }
  expect(performanceMoved(page + "?work=t1&tab=summary")).toBeUndefined();
  await open(page + "?tab=notes");
  expect(at()).toBe("/brain?by=useful");
  expect($("[data-performance]")).toBeNull();
  // It is also the name a tab of what opens beside may have.
  await open(page + "?work=t1&tab=notes");
  expect(at()).toBe(page + "?work=t1&tab=notes");
  const { moved } = await import("~/router");
  expect(moved("/metrics")).toBe(page);
});

test("what a figure changed is what goes between the two that are seen, and not between those behind them", async () => {
  const { changeOf } = await import("~/data/performance");
  const { changeText } = await import("./performanceWords");
  const changed = (m: "lead" | "cost", now: number, before: number) => {
    const of = (value: number) => figureOf(week("2026-12-21", m === "lead" ? { lead: { n: 9, seconds: value * hour } } : { median_usd: value }), m);
    const c = changeOf(of(now), of(before), m)!;
    return [changeText(m, c.by), c.better];
  };
  // 14 h and 14 h, and 15 h and 21 h.
  expect(changed("lead", 14.4, 13.6)).toEqual(["", false]);
  expect(changed("lead", 14.6, 21.4)).toEqual(["−6 h", true]);
  expect(changed("lead", 15.5, 14.4)).toEqual(["+2 h", false]);
  // 30 min and 50 min, 50 min and 1 h, and 4.3 days and 3.1 days, which are 28.8 h.
  expect(changed("lead", 0.5, 0.835)).toEqual(["−20 min", true]);
  expect(changed("lead", 0.835, 1.4)).toEqual(["−10 min", true]);
  expect(changed("lead", 103, 74)).toEqual(["+29 h", false]);
  // $3.31 and $3.30, and $3.30 and $3.30.
  expect(changed("cost", 3.305, 3.304)).toEqual(["+0.01", false]);
  expect(changed("cost", 3.304, 3.296)).toEqual(["", false]);
});

test("a link of an open work stays on the page", async () => {
  history.replaceState(null, "", page + "?week=2026-12-14&repo=acme/shop&work=t1");
  const { workHere } = await import("~/data/prs");
  expect(workHere("acme/shop/7")).toBe(page + "?week=2026-12-14&repo=acme/shop&work=acme/shop/7");
});

test("a goal is met by what is shown of it, in 24 hours or less for what an issue takes", () => {
  const met = (more: Partial<Week>, m: "untouched" | "lead") => figureOf(week("2026-12-21", more), m).met;
  expect(met({ untouched: { n: 17, of: 20 } }, "untouched")).toBe(true);
  expect(met({ untouched: { n: 16, of: 20 } }, "untouched")).toBe(false);
  expect(met({ lead: { n: 5, seconds: 24 * hour } }, "lead")).toBe(true);
  expect(met({ lead: { n: 5, seconds: 25 * hour } }, "lead")).toBe(false);
  expect(met({ lead: { n: 4, seconds: hour } }, "lead")).toBe(false);
});

test("each figure says what it changed since the week before, green for the better, and none of few works", async () => {
  const changed = (m: string) => {
    const el = tile(m).querySelector<HTMLElement>("[data-change]");
    return el && [el.dataset.change, el.title];
  };
  await open();
  expect(changed("untouched")).toEqual(["better", "+10 since the week before"]);
  expect(changed("first")).toEqual(["same", "As the week before"]);
  // Less is better in what an issue takes and in what a work costs.
  expect(changed("lead")).toEqual(["better", "−16 h since the week before"]);
  expect(changed("cost")).toEqual(["worse", "+0.20 since the week before"]);
  expect(say(tile("cost"), "value")).toBe("$1.50");
  expect(say(tile("cost"), "of")).toBe("Median of 14 pieces of work");
  expect(tile("cost").querySelector("[data-goal]")).toBeNull();
  expect(all("[data-tile]").map((el) => el.querySelector("[data-goal]") !== null)).toEqual([true, true, true, true, false]);

  answers["/performance"] = performance({ before: week("2026-12-14", { untouched: { n: 3, of: 4 }, median_usd: 9, priced: 2 }) });
  await open();
  expect(changed("untouched")).toBeNull();
  expect(changed("cost")).toBeNull();
});

test("where a work goes says the minutes of each step, and that nothing was kept is not 0", async () => {
  const steps = () => all("[data-step]").map((s) => [s.dataset.step, s.querySelector("[data-minutes]")!.textContent]);
  await open();
  expect(steps()).toEqual([
    ["prepare", "2 min"],
    ["build", "24 min"],
    ["check", "13 min"],
    ["try", "<1 min"],
    ["review", "1 h 15 min"],
  ]);
  expect($("[data-steps-of]")!.textContent).toBe("Average of 14 pieces of work, without what they waited");
  expect($('[data-step="review"] i')!.style.getPropertyValue("--part")).toBe("100%");
  answers["/performance"] = performance({ steps: undefined });
  await open();
  expect($("[data-step]")).toBeNull();
  expect($("[data-steps-none]")).not.toBeNull();
});

test("the cost of the week goes by project, the most first, and a press chooses it", async () => {
  answers["/performance?project=blog"] = performance({ by: undefined, rows: [] });
  const rows = performance().rows.map((r) => ({ ...r, cost_usd: r.gone ? 90 : r.name === "blog" ? 50 : r.cost_usd }));
  answers["/performance"] = performance({ rows });
  await open();
  expect(all("[data-cost-of]").map((r) => [r.dataset.costOf, Math.round(parseFloat(r.querySelector("i")!.style.width))])).toEqual([
    ["blog", 56],
    ["shop", 33],
    ["gone", 100],
  ]);
  expect($('[data-cost-of="gone"] button')).toBeNull();
  await click($('[data-cost-of="blog"] button'));
  await settle(20);
  expect(localStorage.getItem("kamar.project")).toBe("blog");
  expect($("[data-cost-by]")).toBeNull();
});

test("another week changes every figure, what slows it down, the steps and the cost", async () => {
  const slow = (n: number) => [{ row: "rounds" as const, works: Array.from({ length: n }, (_, i) => ({ ...row("s" + i, 1), causes: [{ of: "review" as const, n: 1 }] })) }];
  answers["/performance"] = performance({ slow: slow(3) });
  answers["/performance?week=2026-12-07"] = performance({
    week: "2026-12-07",
    before: week("2026-11-30"),
    weeks: mondays.map((day, i) =>
      i === 5
        ? week(day, { untouched: { n: 5, of: 10 }, first: { n: 4, of: 10 }, alone: { n: 1, of: 10 }, lead: { n: 6, seconds: 50 * hour }, median_usd: 7, priced: 9 })
        : week(day),
    ),
    slow: slow(1),
    steps: { works: 9, prepare: 60, build: 60, check: 60, try: 60, review: 60 },
    rows: [{ ...performance().rows[0], cost_usd: 77 }],
  });
  const shown = () => [
    ...all("[data-tile]").map((el) => el.querySelector("[data-value]")!.textContent),
    $('[data-slow="rounds"] [data-n]')!.textContent,
    ...all("[data-minutes]").map((el) => el.textContent),
    $('[data-cost-of="shop"]')!.textContent,
  ];
  await open();
  const before = shown();
  await click($('[data-line="untouched"] [data-week="2026-12-07"]'));
  await settle(20);
  expect(shown()).toEqual(["50 %", "40 %", "10 %", "50 h", "$7.00", "1 piece of work", "1 min", "1 min", "1 min", "1 min", "1 min", "Sshop$77.00"]);
  expect(shown().filter((s, i) => s === before[i])).toEqual([]);
});

test("the curves and the bars draw themselves by the transitions of the app, which do nothing with reduced motion", async () => {
  const { draws, grows } = await import("./look");
  for (const look of [draws, grows]) expect(look).toContain("motion-reduce:animate-none");
  const [failed, user] = [
    { row: "failed" as const, works: [row("s1", 1), row("s2", 2)] },
    { row: "user" as const, works: [row("s3", 3)] },
  ];
  answers["/performance"] = performance({ slow: [failed, user] });
  await open();
  const curves = all("[data-line]").map((l) => l.querySelector("[data-run]")!.closest("svg")!);
  const lying = () => all("[data-slow] i, [data-cost-of] i, [data-part] i");
  const bars = lying();
  expect(curves).toHaveLength(5);
  expect(bars.length).toBeGreaterThan(1);
  for (const el of [...curves, ...bars]) expect(el.getAttribute("class")).toContain(draws);
  for (const el of all("[data-step] i, [data-bar] i")) expect(el.className).toContain(grows);
  // Another week does not draw them again, not even where it goes in another order: they are the same ones, each in its place.
  const { rows, cost } = performance();
  const costs = rows.map((r) => ({ ...r, cost_usd: r.name === "blog" ? 90 : r.cost_usd }));
  answers["/performance?week=2026-12-14"] = performance({
    week: "2026-12-14",
    slow: [{ ...user, works: [row("s3", 3), row("s4", 4), row("s5", 5)] }, failed],
    rows: costs,
    cost: { ...cost, parts: [...cost.parts].reverse().map((p, i) => ({ ...p, usd: 50 - i })) },
  });
  const order = () => all("[data-slow], [data-cost-of], [data-part]").map((el) => el.dataset.slow ?? el.dataset.costOf ?? el.dataset.part);
  const before = order();
  await click($("[data-older]"));
  await settle(20);
  expect(all("[data-line]").map((l) => l.querySelector("[data-run]")!.closest("svg")!)).toEqual(curves);
  expect(order()).not.toEqual(before);
  expect(lying().map((el, i) => el === bars[i])).toEqual(bars.map(() => true));
});
