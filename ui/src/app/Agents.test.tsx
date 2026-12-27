import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { AgentRow, AgentWork, Performance, Week } from "~/data/performance";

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

const week = (day: string, works = 20): Week => ({
  week: day,
  untouched: { n: works, of: works },
  first: { n: 0, of: works },
  alone: { n: 0, of: works },
  lead: { n: 0 },
  cost_usd: 40,
});
const work = (id: string, more: Partial<AgentWork> = {}): AgentWork => ({
  key: "task:" + id,
  type: "work",
  kind: "production",
  at: "2026-12-22T10:00:00Z",
  task: id,
  title: "Job " + id,
  repo: "acme/shop",
  project: "shop",
  rounds: 2,
  cost_usd: 3,
  ...more,
});

const agent = (name: AgentRow["agent"], more: Partial<AgentRow> = {}): AgentRow => ({
  agent: name,
  works: 0,
  did: {},
  model: "claude-opus-5-5",
  effort: "high",
  latest: [],
  ...more,
});
const pull = (n: number, brief: AgentWork["brief"]): AgentWork => ({
  key: `pull:acme/shop#${n}`,
  type: "pull",
  at: "2026-12-22T10:00:00Z",
  pull: `acme/shop#${n}`,
  title: "Change " + n,
  repo: "acme/shop",
  project: "shop",
  brief,
});
const rows = [
  agent("plan", { works: 3, did: { ready: 2, waited: 1 }, cost_usd: 1.5, latest: [work("t1", { did: { ready: 1 } })] }),
  agent("task", { works: 20, did: { rounds: 31, extra: 11 }, cost_usd: 30, latest: [work("t1", { did: { rounds: 2, extra: 1 } }), work("t2", { did: { rounds: 1 } })] }),
  agent("trial", { works: 9, did: { tried: 8, not_run: 1 }, cost_usd: 4 }),
  agent("reviewer", { works: 20, did: { reviewed: 30, approved: 18, minors: 4, sent_back: 7, no_verdict: 1 }, cost_usd: 4 }),
  agent("learn"),
  agent("notes", { cost_usd: 0.5 }),
  agent("briefs", { model: "", effort: "", did: { open: 4, fresh: 3, overlap: 1 }, latest: [{ ...pull(7, "fresh"), task: "t9" }, pull(8, "ask")] }),
];

const mondays = ["2026-11-02", "2026-11-09", "2026-11-16", "2026-11-23", "2026-11-30", "2026-12-07", "2026-12-14", "2026-12-21"];
const performance = (agents: AgentRow[] | undefined, more: Partial<Performance> = {}): Performance => ({
  week: "2026-12-21",
  now: "2026-12-21",
  first: "2026-10-05",
  weeks: mondays.map((day) => week(day)),
  before: week("2026-12-14"),
  rows: [],
  cost: { usd: 40, works: 20, median_usd: 2, parts: [] },
  top: [work("t1"), work("x1")],
  slow: [],
  agents,
  ...more,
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
  answers = { "/me": {}, "/frame": frame, "/machines": [], "/performance": performance(rows) };
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: phone && query.includes("820"), addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string) => {
    const path = url.replace("/api", "");
    asked.push(path);
    const [, id] = /^\/work\/(.+)$/.exec(path) || [];
    if (id)
      return Response.json({
        task: { id, state: "done", task: "Job " + id, asked: "", repo: "acme/shop", source: "", created: "", wants_pr: true, can_go_on: true },
      });
    return answers[path] ? Response.json(answers[path]) : new Promise(() => {});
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
  localStorage.setItem("kamar.app.new", "on");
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
const click = async (el: Element | null | undefined) => {
  await act(async () => (el as HTMLElement).click());
  await settle(20);
};
const key = async (k: string) => {
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  await settle(5);
};
const row = (name: string) => $(`[data-agent="${name}"]`)!;
const did = (name: string) => row(name).querySelector("[data-did]")!.textContent;
const cost = (name: string) => row(name).querySelector("[data-cost]")!.textContent;
const unfold = (name: string) => click(row(name).querySelector("[data-unfold]"));
const inside = () => all("[data-agent-inside]").map((i) => i.dataset.agentInside);
const current = () => all('[data-row][aria-current="true"]').map((r) => [r.closest<HTMLElement>("[data-agent]")?.dataset.agent ?? "top", r.dataset.row]);
const requests = () => asked.filter((p) => p.startsWith("/performance"));

test("each agent says in few words what it did and what it cost, with the one request of the page", async () => {
  await open();
  expect(all("[data-agent] h3").map((h) => h.textContent)).toEqual(["Prepare", "Build", "Try", "Review", "Learn", "Notes", "Summaries of the PRs"]);
  expect(did("plan")).toBe("3 pieces of work · 2 ready to start, 1 asked you first");
  expect(did("task")).toBe("20 pieces of work · 31 rounds, 11 after the first");
  expect(did("reviewer")).toBe("20 pieces of work · 18 approved, 4 with minor details, 7 sent back, 1 with no verdict");
  expect(did("briefs")).toBe("4 open PRs · 3 up to date, 1 touching the same files as another");
  // One that did nothing says so, and so does one whose cost is of cancelled work.
  expect(did("learn")).toBe("It did nothing that week");
  expect(did("notes")).toBe("It only worked on what was cancelled");
  expect([cost("task"), cost("learn"), cost("briefs")]).toEqual(["$30.00", "–", "–"]);
  expect(requests()).toHaveLength(1);
  expect(inside()).toEqual([]);
});

test("an agent unfolds in its place with its figures, what it may touch, what it runs with and the last it did", async () => {
  await open();
  await unfold("task");
  expect(at()).toBe(page + "?agent=task");
  expect(inside()).toEqual(["task"]);
  expect(all("[data-figure]").map((f) => f.textContent)).toEqual(["Pieces of work20", "Rounds31", "After the first11"]);
  expect($("[data-may]")!.textContent).toContain("in a worktree of its own");
  expect($("[data-model]")!.textContent).toBe("It runs now with Opus 5.5 · High");
  expect($("[data-model]")!.getAttribute("href")).toBe(page + "?agent=task&settings=agents#opt-agents-task-model");
  expect([...row("task").querySelectorAll("[data-own]")].map((o) => o.textContent)).toEqual(["2 rounds, 1 after the first", "1 round"]);
  // One at a time.
  await unfold("learn");
  expect(inside()).toEqual(["learn"]);
  expect(row("learn").querySelector("[data-none]")).not.toBeNull();
  await unfold("learn");
  expect([at(), inside(), requests().length]).toEqual([page, [], 1]);
});

test("what an agent did last opens beside, and J goes through its list", async () => {
  await open(page + "?agent=task");
  expect(inside()).toEqual(["task"]);
  await click(row("task").querySelector("[data-row]"));
  expect(at()).toBe(page + "?agent=task&work=t1&in=task");
  expect(current()).toEqual([["task", "task:t1"]]);
  await key("j");
  expect(at()).toBe(page + "?agent=task&work=t2&in=task");
  expect(requests()).toHaveLength(1);
});

test("the open pull requests say how their summary stands, and that what they cost has no date", async () => {
  await open(page + "?agent=briefs");
  expect([...row("briefs").querySelectorAll("[data-own]")].map((o) => o.textContent)).toEqual(["up to date", "its summary waits for you to ask"]);
  expect(row("briefs").textContent).toContain("has no date");
  // One of kamar's or of the user's own has another icon than those of other people.
  expect(new Set([...row("briefs").querySelectorAll("[data-row] svg")].map((s) => s.outerHTML)).size).toBe(2);
  expect($("[data-model]")!.textContent).toBe("It runs now with Default model");
});

test("an open pull request says how it stands also in its panel", async () => {
  await open(page + "?agent=briefs");
  const icon = (within: string) => $(`${within} svg[data-state]`)?.dataset.state;
  for (const [n, state] of [
    [7, "review"],
    [8, "other"],
  ]) {
    const line = `[data-agent="briefs"] [data-row="pull:acme/shop#${n}"]`;
    await click($(line));
    expect([icon(line), icon("[data-panel=work]")]).toEqual([state, state]);
  }
});

test("an agent that the week does not have leaves the address", async () => {
  answers["/performance?week=2026-12-14"] = performance(rows.slice(0, 6), { week: "2026-12-14" });
  await open(page + "?week=2026-12-14&agent=briefs");
  expect($('[data-agent="briefs"]')).toBeNull();
  expect(at()).toBe(page + "?week=2026-12-14");
});

test("the addresses of before open the performance with their agent", async () => {
  await open("/settings/agents?agent=reviewer");
  expect([at(), inside()]).toEqual([page + "?agent=reviewer", ["reviewer"]]);
  await open("/settings/agents?view=week");
  expect([at(), inside()]).toEqual([page, []]);
});

test("with nothing to measure the agents are there still, and the open pull requests with them", async () => {
  const nothing = mondays.map((day) => ({ ...week(day, 0), cost_usd: undefined }));
  const idle = rows.map((r) => (r.agent === "briefs" ? r : agent(r.agent)));
  answers["/performance"] = performance(idle, { first: "2026-12-21", weeks: nothing, cost: { works: 0, parts: [] }, top: [], slow: undefined });
  await open("/settings/agents?agent=briefs");
  expect($("[data-empty]")!.textContent).toContain("Nothing to measure yet");
  expect($("[data-tile]")).toBeNull();
  expect(rows.map((r) => did(r.agent))).toEqual([...Array(6).fill("It did nothing that week"), "4 open PRs · 3 up to date, 1 touching the same files as another"]);
  expect([at(), inside()]).toEqual([page + "?agent=briefs", ["briefs"]]);
  expect(row("briefs").querySelectorAll("[data-row]")).toHaveLength(2);
});

test("an answer without them, and a week with nothing, still draw the page", async () => {
  answers["/performance"] = performance(undefined);
  await open();
  expect($("[data-performance]")).not.toBeNull();
  expect($("[data-agents]")).toBeNull();
});
