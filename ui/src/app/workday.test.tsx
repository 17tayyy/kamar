import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Board, BoardEnded } from "~/data/board";
import type { History, HistoryHead, HistoryRow } from "~/data/history";
import type { Prs } from "~/data/prs";

// It is two in the night of the 23rd of December in Madrid, where the settings say the user is: the day that began on the
// 22nd at seven, which is 06:00 in UTC. The browser is somewhere else.
const now = "2026-12-23T01:00:00Z";
const browsers = ["Asia/Tokyo", "America/New_York"];
const [today, yesterday] = ["2026-12-22", "2026-12-21"];
const [beforeSeven, atSeven, inTheNight] = ["2026-12-22T05:59:00Z", "2026-12-22T06:00:00Z", "2026-12-23T00:30:00Z"];

const frame = { projects: [{ name: "shop", repos: ["acme/shop"], running: 0 }], waiting: 0, computers: [], accounts: [], workday: { starts: 7, zone: "Europe/Madrid" } };
const shop = { repo: "acme/shop", project: "shop" };
const failed = (task: string, ended: string): BoardEnded => ({ ...shop, task, title: "Job " + task, kind: "failed", state: "failed", ended, why: "it broke" });
const board = (): Board =>
  ({
    ideas: [],
    issues: [],
    working: [],
    waiting: [],
    resolved: [],
    ended: [failed("f1", inTheNight), failed("f2", atSeven), failed("f3", beforeSeven)],
    ended_yesterday: 1,
    github: { state: "ok" },
    linear: { state: "none" },
  }) as unknown as Board;
const work = (id: string, at: string, more: Partial<HistoryRow> = {}): HistoryRow => ({
  ...shop,
  key: "task:" + id,
  type: "work",
  task: id,
  title: "Job " + id,
  kind: "production",
  state: "done",
  at,
  ...more,
});
const head = (day: string): HistoryHead => ({ day, works: 1, things: 1, alone: 0, failed: 0 });
const recent = Array.from({ length: 14 }, (_, i) => head(new Date(Date.parse(yesterday) - (12 - i) * 86_400_000).toISOString().slice(0, 10)));
const past = (): History => ({
  recent,
  counts: { production: 2, to_release: 1, failed: 0, report: 0, cancelled: 0 },
  days: [
    { ...head(today), rows: [work("t3", inTheNight), work("t2", "2026-12-22T20:00:00Z"), work("t1", atSeven)] },
    { ...head(yesterday), rows: [work("t0", beforeSeven)] },
  ],
});
const pulls = (): Prs => ({
  today,
  counts: { open: 2, merged: 0, closed: 0 },
  open: [atSeven, beforeSeven].map((at, i) => ({
    pull: `acme/shop#${i + 1}`,
    number: i + 1,
    title: "Pull " + i,
    ...shop,
    author: "ana",
    url: "",
    state: "open",
    additions: 1,
    deletions: 0,
    at,
  })),
  days: [],
  repos: ["acme/shop"],
  authors: ["ana"],
});

type Root = import("react-dom/client").Root;
let answers: Record<string, unknown> = {};
let root: Root | undefined;
let box: HTMLElement | undefined;
let act: typeof import("react").act;
const zone = process.env.TZ;

vi.setConfig({ testTimeout: 20_000 });

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  vi.useFakeTimers({ toFake: ["Date"], now: new Date(now) });
  answers = { "/me": {}, "/frame": frame, "/board": board(), "/history": past(), "/prs": pulls(), "/machines": [] };
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string) => {
    const path = url.replace("/api", "");
    const answer = answers[path] ?? answers[path.split("?")[0]];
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
  if (zone === undefined) delete process.env.TZ;
  else process.env.TZ = zone;
});

// from has the browser in a time zone, with the app loaded anew.
function from(browser: string) {
  process.env.TZ = browser;
  vi.resetModules();
  expect(Intl.DateTimeFormat().resolvedOptions().timeZone).toBe(browser);
}

async function open(address: string, browser: string) {
  await close();
  history.replaceState(null, "", address);
  from(browser);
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
  await act(() => new Promise<void>((done) => setTimeout(done, 50)));
}

const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)];
// clock is an hour as that browser says it.
const clock = (at: string) => new Intl.DateTimeFormat("en-US", { hour: "numeric", minute: "2-digit" }).format(new Date(at));
const plain = (says?: string | null) => says?.replaceAll("\u202f", " ");

test.each(browsers)("in the night the board has what ended since seven in the morning, from %s", async (browser) => {
  await open("/board", browser);
  const ended = all('[data-board-column="ended"] [data-card]');
  expect(ended.map((c) => c.dataset.card)).toEqual(["f1", "f2"]);
  expect(ended.map((c) => plain(c.querySelector("time")?.textContent))).toEqual([inTheNight, atSeven].map((at) => plain(clock(at))));
  // What did not work out before is still to settle, and the inbox has it.
  await open("/", browser);
  expect(document.body.textContent).toContain("Job f3");
});

test.each(browsers)("in the night the history calls today the day that began in the morning, from %s", async (browser) => {
  await open("/tasks?day=" + today, browser);
  const listed = all("[data-listed]").map((d) => [d.dataset.listed, /Today|Yesterday/.exec(d.textContent)?.[0]]);
  expect(listed.slice(0, 2)).toEqual([
    [today, "Today"],
    [yesterday, "Yesterday"],
  ]);
  expect(document.querySelector<HTMLElement>('[data-look="day"]')?.dataset.day).toBe(today);
  // Those of the morning go first, and those of the night the last.
  expect(all("[data-history] [data-row]").map((r) => r.dataset.row)).toEqual(["task:t1", "task:t2", "task:t3"]);
  await open("/tasks?day=yesterday", browser);
  expect(document.querySelector<HTMLElement>('[data-look="day"]')?.dataset.day).toBe(yesterday);
  expect(all("[data-history] [data-row]").map((r) => r.dataset.row)).toEqual(["task:t0"]);
});

test.each(browsers)("in the night a pull request opened since seven has its hour, and one from before its day, from %s", async (browser) => {
  await open("/tasks?pulls=all", browser);
  const hours = Object.fromEntries(all("[data-history] [data-row]").map((r) => [r.dataset.row, plain(r.querySelector("time")?.textContent)]));
  expect(Object.values(hours)).toEqual([plain(clock(atSeven)), "Dec 21"]);
});

test.each(browsers)("what waits for a release waits since the day of work it is of, from %s", async (browser) => {
  const waits = (since: string): History => ({
    ...past(),
    days: [],
    releases: [{ ...shop, after: "v1", after_at: beforeSeven, since, todo: [], rows: [work("t1", since, { kind: "to_release", day: today })] }],
  });
  for (const [since, says] of [
    [atSeven, "waiting since today"],
    [beforeSeven, "waiting since yesterday"],
    ["2026-12-21T05:59:00Z", "waiting since Dec 20"],
  ]) {
    answers["/history?filter=to_release&by=repo"] = waits(since);
    await open("/tasks?filter=to_release", browser);
    expect(document.querySelector("[data-release]")?.textContent).toContain(says);
    expect(document.querySelector("[data-release]")?.textContent).toContain("out yesterday");
  }
});

test.each(browsers)("a time, how long ago it was, when it was done again and since when the user was away go by that day, from %s", async (browser) => {
  from(browser);
  const { load } = await import("~/data/api");
  await load("/frame");
  const { ago, at, agoByDate, atByDate } = await import("~/work/format");
  expect([at(atSeven), at(beforeSeven)].map((says) => says.includes("Dec"))).toEqual([false, true]);
  expect([ago(atSeven), ago(beforeSeven), ago("2026-12-21T05:59:00Z")]).toEqual(["19 hours ago", "yesterday", "2 days ago"]);
  // The brain goes by the calendar.
  expect(agoByDate(atSeven)).toBe("yesterday");
  expect(atByDate(now).includes("Dec")).toBe(false);

  const { againSays, todayOf } = await import("./historyView");
  expect(todayOf(undefined)).toBe(today);
  expect(againSays(work("t1", atSeven, { again: inTheNight }), "at two")).toContain("at two");
  expect(againSays(work("t1", beforeSeven, { again: inTheNight }), "at two")).toContain("December 22");

  const { awaySays } = await import("./historyAway");
  const away = (since: string) => awaySays({ since: Date.parse(since), came: Date.parse(now) });
  expect([away(atSeven), away(beforeSeven), away("2026-12-20T05:59:00Z")]).toEqual([
    expect.stringContaining("today"),
    expect.stringContaining("yesterday"),
    expect.stringContaining("Saturday"),
  ]);
});

test("a day changes at seven as the clocks do, also where the browser does not know the zone", async () => {
  from("Asia/Tokyo");
  const { load } = await import("~/data/api");
  await load("/frame");
  const { workdayOf } = await import("~/data/workday");
  const days = ["2026-03-29T04:59:00Z", "2026-03-29T05:00:00Z", "2026-10-25T05:59:00Z", "2026-10-25T06:00:00Z"].map(workdayOf);
  expect(days).toEqual(["2026-03-28", "2026-03-29", "2026-10-24", "2026-10-25"]);

  from("Asia/Tokyo");
  answers["/frame"] = { ...frame, workday: { starts: 7, zone: "Nowhere/Known" } };
  await (await import("~/data/api")).load("/frame");
  expect((await import("~/data/workday")).workdayOf("2026-12-22T21:59:00Z")).toBe("2026-12-22");
});

test("what the brain did in a night, which its page links to with the date, opens in the day the history has it in", async () => {
  from("America/New_York");
  await (await import("~/data/api")).load("/frame");
  const { dayOf } = await import("~/data/history");
  const key = "brain:2026-12-22T03:00:00Z";
  expect(dayOf(`/tasks?day=${today}&work=${key}`)).toBe(yesterday);
  expect(dayOf(`/tasks?day=${today}&work=${key}&on=${yesterday}`)).toBe(today);
  expect(dayOf(`/tasks?day=${today}&work=t1`)).toBe(today);
});
