import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Performance, SlowRow, SlowWork, Week } from "~/data/performance";
import list from "~/work/reasons.json";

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
const work = (id: string, more: Partial<SlowWork> = {}): SlowWork => ({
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

const rounds: SlowRow = {
  row: "rounds",
  works: [
    work("t1", {
      rounds: 4,
      causes: [
        { of: "review", n: 2 },
        { of: "minors", n: 1 },
      ],
    }),
    work("t2", { rounds: 3, causes: [{ of: "minors", n: 2 }] }),
    work("t3", { causes: [{ of: "base", n: 1 }] }),
    work("t4", {
      causes: [
        { of: "minors", n: 1 },
        { of: "cut", n: 1 },
      ],
    }),
  ],
};
const user: SlowRow = {
  row: "user",
  works: [
    work("t1", {
      said: "Make it blue",
      ways: [
        { of: "after", n: 2 },
        { of: "said", n: 1 },
      ],
    }),
    work("t5", { ways: [{ of: "answered", n: 1 }] }),
    work("t6", { said: "Go on", ways: [{ of: "resumed", n: 1 }] }),
  ],
};
const pulls: SlowRow = {
  row: "pulls",
  works: [
    work("p1", { lacked: { code: "size", detail: "900/400" } }),
    work("p2", { lacked: { code: "size", detail: "500/400" } }),
    work("p3", { lacked: { code: "off" }, repo: "acme/blog" }),
    work("p4", { lacked: { code: "off" }, repo: "acme/blog" }),
    work("p5", { lacked: { code: "off" }, repo: "acme/blog" }),
    work("p6", { lacked: { code: "" } }),
    work("p7", { lacked: { code: "checks", detail: "failed" } }),
    work("p8"),
    work("p9"),
    work("p10"),
    work("p11"),
  ],
};
const failed: SlowRow = {
  row: "failed",
  works: [
    work("f1", { kind: "failed" }),
    work("f2", { kind: "failed", why: "the gates still fail after 3 rounds: lint", why_code: "gates" }),
    work("f3", { kind: "failed", why: "the gates still fail after 2 rounds", why_code: "gates" }),
    work("f4", { kind: "failed", why: "the agent did not finish: exit 1", why_code: "agentFailed" }),
  ],
};

const mondays = ["2026-11-02", "2026-11-09", "2026-11-16", "2026-11-23", "2026-11-30", "2026-12-07", "2026-12-14", "2026-12-21"];
const performance = (slow: SlowRow[] | undefined, more: Partial<Performance> = {}): Performance => ({
  week: "2026-12-21",
  now: "2026-12-21",
  first: "2026-10-05",
  weeks: mondays.map((day) => week(day)),
  before: week("2026-12-14"),
  rows: [],
  cost: { usd: 40, works: 20, median_usd: 2, parts: [] },
  top: [work("t1"), work("x1")],
  slow,
  ...more,
});
const all4 = [pulls, rounds, failed, user];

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
  answers = { "/me": {}, "/frame": frame, "/machines": [], "/performance": performance(all4) };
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
const row = (name: string) => $(`[data-slow="${name}"]`)!;
const says = (name: string, what: string) => row(name).querySelector(`[data-${what}]`)!.textContent;
const unfold = (name: string) => click(row(name).querySelector("[data-unfold]"));
// The works of the row that is unfolded go under the rows, with the whole of why.
const opened = (name: string) => $(`[data-slow-open="${name}"]`)!;
const inRow = (name: string) => [...opened(name).querySelectorAll<HTMLElement>("[data-row]")].map((r) => r.dataset.row!.slice(5));
const owns = (name: string) => [...opened(name).querySelectorAll("[data-own]")].map((o) => o.textContent);
const current = () => all('[data-row][aria-current="true"]').map((r) => [r.closest<HTMLElement>("[data-slow-open]")?.dataset.slowOpen ?? "top", r.dataset.row!.slice(5)]);
const requests = () => asked.filter((p) => p.startsWith("/performance"));

test("each row says how many works it has and why in words, in the order kamar gives them and with one request", async () => {
  await open();
  expect(requests()).toEqual(["/performance"]);
  expect(all("[data-slow]").map((r) => [r.dataset.slow, r.querySelector("[data-n]")!.textContent, r.querySelector("[data-name]")!.textContent])).toEqual([
    ["pulls", "11 PRs", "They did not go in alone"],
    ["rounds", "4 pieces of work", "They needed another round"],
    ["failed", "4 pieces of work", "They did not work out"],
    ["user", "3 pieces of work", "You had to step in"],
  ]);
  // Each has a bar as long as its works are to those of the first.
  expect(all("[data-slow] i").map((i) => Math.round(parseFloat(i.style.width)))).toEqual([100, 36, 36, 27]);
  expect(says("rounds", "why")).toBe(
    "Median of 2.5 rounds · in 3 because of minor details, in 1 because of the reviewer, in 1 because of changes in its base, in 1 because of a cut",
  );
  expect(says("user", "why")).toBe("5 times · 2 asking for something once it ended, 1 telling it something while it worked, 1 answering a question, 1 having it go on after a cut");
  expect(says("pulls", "why")).toBe(
    "3 in blog, where it is off · in 2, it goes over the limit of lines · in 1, a person merged it before · in 1, a check failed on GitHub · in 4, it is not known",
  );
  expect(says("failed", "why")).toBe("In 2, the checks still fail · in 1, the agent did not finish · in 1, another reason");
  // It goes between the figures and the rest of the page.
  expect($("[data-tile]")!.compareDocumentPosition($("[data-slows]")!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect($("[data-slows]")!.compareDocumentPosition($("[data-cost]")!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

test("a row unfolds its works in its place, one row at a time, and says of each what is its own", async () => {
  await open();
  expect(row("rounds").querySelector("[data-unfold]")!.getAttribute("aria-expanded")).toBe("false");
  await unfold("rounds");
  expect(at()).toBe(page + "?slow=rounds");
  expect(opened("rounds").querySelector("h3")!.textContent).toBe("4 pieces of work that needed another round");
  expect(opened("rounds").querySelector("[data-whole]")!.textContent).toBe(says("rounds", "why"));
  expect(row("rounds").querySelector("[data-unfold]")!.getAttribute("aria-expanded")).toBe("true");
  expect(inRow("rounds")).toEqual(["t1", "t2", "t3", "t4"]);
  expect(owns("rounds")).toEqual(["the reviewer 2, minor details 1", "minor details 2", "changes in its base 1", "minor details 1, a cut 1"]);
  const first = opened("rounds").querySelector("[data-row]")!;
  expect(first.querySelector("svg")).not.toBeNull();
  expect(first.querySelector("[data-title]")!.textContent).toBe("Job t1");
  expect(first.querySelector('[title="shop"]')).not.toBeNull();
  expect(first.querySelector("[data-cost]")!.textContent).toBe("$3.00");

  await unfold("user");
  expect(at()).toBe(page + "?slow=user");
  expect(all("[data-slow-works]")).toHaveLength(1);
  expect(owns("user")).toEqual(["“Make it blue”· 3 times", "once", "“Go on”· once"]);

  await unfold("failed");
  expect(owns("failed")).toEqual(["another reason", "the checks still fail after 3 rounds: lint", "the checks still fail after 2 rounds", "the agent did not finish"]);
  expect(opened("failed").textContent).not.toContain("exit 1");
  await click(opened("failed").querySelector("[data-fold]"));
  expect(at()).toBe(page);
  expect($("[data-slow-works]")).toBeNull();
  // Unfolding asks for nothing.
  expect(requests()).toEqual(["/performance"]);
});

test("a reason keeps its first letter, which may be of a name", async () => {
  const works = [
    work("f1", { kind: "failed", why: "the computer running it, Workstation, stopped answering at 2026-12-22T10:00:00Z", why_code: "computerGone" }),
    work("f2", { kind: "failed", why: "Claude Code is not signed in: run claude", why_code: "signedOut" }),
  ];
  answers["/performance"] = performance([{ row: "failed", works }]);
  await open(page + "?slow=failed");
  expect(says("failed", "why")).toMatch(/^In 1, Workstation has not answered since .+ · in 1, Claude Code is not signed in/);
  expect(owns("failed")).toEqual([expect.stringMatching(/^Workstation has not/), expect.stringMatching(/^Claude Code is not/)]);
});

test("a reason several works share is said without what is of each, and with no gap for it", async () => {
  // A secret that lacks is asked for, and ends no work.
  const reasons = list.reasons.filter((r) => r.code !== "mcpSecret");
  const why = (text: string, i: number) =>
    text.replace(/\{(\w+)\}/g, (_, name) => (name === "at" ? `2026-12-2${i}T10:00:00Z` : name === "n" || name === "times" ? `7${i}` : `own${i}`));
  const works = reasons.flatMap((r) => [2, 3].map((i) => work(r.code + i, { kind: "failed", why: why(r.text, i), why_code: r.as ?? r.code })));
  for (const [language, checks] of [
    ["en-US", "in 2, the checks still fail · "],
    ["es-ES", "en 2, las comprobaciones siguen fallando · "],
  ]) {
    vi.stubGlobal("navigator", { ...navigator, language });
    answers["/performance"] = performance([{ row: "failed", works }]);
    await open(page + "?slow=failed");
    const said = says("failed", "why")!;
    expect(said).toContain(checks);
    expect(said.split(" · ")).toHaveLength(new Set(works.map((w) => w.why_code)).size);
    expect(said).not.toMatch(/\bN\b|…|own|7\d|another reason|otro motivo/);
  }
});

test("eight works show until the rest are asked for, and those of the pull requests lead to the rule", async () => {
  await open();
  await unfold("pulls");
  expect(inRow("pulls")).toHaveLength(8);
  expect(owns("pulls").slice(0, 3)).toEqual(["900 lines; the limit to merge by itself is 400", "500 lines; the limit to merge by itself is 400", "it is off in blog"]);
  expect($("[data-slow-more]")!.textContent).toBe("3 more");
  await click($("[data-slow-more]"));
  expect(inRow("pulls")).toHaveLength(11);
  expect(owns("pulls").at(-1)).toBe("it is not known");
  expect($("[data-slow-more]")).toBeNull();
  expect($("[data-slow-rule]")!.getAttribute("href")).toBe("/?settings=projects");
  expect(opened("pulls").querySelector("[data-slow-works]")!.lastElementChild).toBe($("[data-slow-rule]"));
  await unfold("rounds");
  expect($("[data-slow-rule]")).toBeNull();
});

test("a row shows eight though all those of the one before were asked for", async () => {
  const many: SlowRow = { row: "rounds", works: Array.from({ length: 10 }, (_, i) => work("r" + i, { causes: [{ of: "review", n: 1 }] })) };
  answers["/performance"] = performance([pulls, many]);
  await open();
  await unfold("pulls");
  await click($("[data-slow-more]"));
  expect(inRow("pulls")).toHaveLength(11);
  await unfold("rounds");
  expect(inRow("rounds")).toHaveLength(8);
  expect($("[data-slow-more]")!.textContent).toBe("2 more");
  await unfold("pulls");
  expect(inRow("pulls")).toHaveLength(8);
});

test("closed from its card, a row has the focus, which is not lost with the button that had it", async () => {
  await open(page + "?slow=rounds");
  $("[data-fold]")!.focus();
  await click($("[data-fold]"));
  expect($("[data-slow-open]")).toBeNull();
  expect(at()).toBe(page);
  expect(document.activeElement).toBe(row("rounds").querySelector("[data-unfold]"));
});

test("the unfolded row is in the address: a link opens with it, and going back from a work finds it", async () => {
  await open(page + "?slow=user");
  expect(inRow("user")).toEqual(["t1", "t5", "t6"]);
  expect(requests()).toEqual(["/performance"]);
  await click(opened("user").querySelector('[data-row="task:t5"]'));
  expect(at()).toBe(page + "?slow=user&work=t5&in=user");
  expect($('[data-panel="work"]')).not.toBeNull();
  await act(async () => history.back());
  await settle(50);
  expect(at()).toBe(page + "?slow=user");
  expect($('[data-panel="work"]')).toBeNull();
  expect(inRow("user")).toEqual(["t1", "t5", "t6"]);

  await open(page + "?slow=nothing");
  expect($("[data-slow-works]")).toBeNull();
});

test("J and K go through the list a work was opened from, also those yet to show, and only there it is marked", async () => {
  await open(page + "?slow=pulls");
  await click(opened("pulls").querySelector('[data-row="task:p8"]'));
  await key("j");
  expect(at()).toBe(page + "?slow=pulls&work=p9&in=pulls");
  expect(inRow("pulls")).toHaveLength(11);
  expect(current()).toEqual([["pulls", "p9"]]);
  await key("k");
  await key("k");
  expect(current()).toEqual([["pulls", "p7"]]);
  await key("Escape");
  expect(at()).toBe(page + "?slow=pulls");

  // t1 is in two rows and among the costliest.
  await unfold("rounds");
  await click(opened("rounds").querySelector('[data-row="task:t1"]'));
  expect(current()).toEqual([["rounds", "t1"]]);
  await key("j");
  expect(at()).toBe(page + "?slow=rounds&work=t2&in=rounds");
  await key("k");
  // It goes on in that row when another is unfolded.
  await unfold("user");
  expect(at()).toBe(page + "?slow=user&work=t1&in=rounds");
  expect(current()).toEqual([]);
  await key("j");
  expect(at()).toBe(page + "?slow=user&work=t2&in=rounds");
  await click($('[data-top] [data-row="task:t1"]'));
  expect(at()).toBe(page + "?slow=user&work=t1");
  expect(current()).toEqual([["top", "t1"]]);
  await key("j");
  expect(at()).toBe(page + "?slow=user&work=x1");
});

test("right click on a work of a row has the menu of the page", async () => {
  await open(page + "?slow=user");
  await act(
    async () =>
      void opened("user")
        .querySelector("[data-row]")!
        .dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 5, clientY: 5 })),
  );
  await settle();
  expect(all("[data-does]").map((b) => b.dataset.does)).toEqual(["link", "duplicate"]);
});

test("the row stays unfolded in another week that has it, and leaves the address in one that does not once that comes", async () => {
  answers["/performance?week=2026-12-14"] = performance([user], { week: "2026-12-14" });
  await open(page + "?slow=user");
  await click($("[data-older]"));
  expect(at()).toBe(page + "?week=2026-12-14&slow=user");
  expect(inRow("user")).toEqual(["t1", "t5", "t6"]);
  await click($("[data-older]"));
  // What is shown is still the week before, and nothing is known of this one.
  expect(at()).toBe(page + "?week=2026-12-07&slow=user");
  expect(inRow("user")).toHaveLength(3);

  answers["/performance?week=2026-11-30"] = performance([rounds], { week: "2026-11-30" });
  await click($("[data-older]"));
  await settle(20);
  expect(at()).toBe(page + "?week=2026-11-30");
  expect($("[data-slow-works]")).toBeNull();
});

test("the row goes with a project or a repository that does not have it", async () => {
  answers["/performance?project=shop"] = performance([user], { by: "repo", rows: performance([]).rows });
  answers["/performance?project=blog"] = performance([rounds]);
  answers["/performance?repo=acme%2Fpay&project=shop"] = performance([rounds], { repo: "acme/pay" });
  await open(page + "?slow=user");
  await click($('[data-project="shop"]'));
  expect(at()).toBe(page + "?slow=user");
  expect(inRow("user")).toHaveLength(3);
  await click($('[data-project="blog"]'));
  expect(at()).toBe(page);

  localStorage.setItem("kamar.project", "shop");
  await open(page + "?repo=acme/pay&slow=user");
  expect(at()).toBe(page + "?repo=acme/pay");
  await open(page + "?repo=acme/pay&slow=rounds");
  await click($("[data-repo]"));
  expect(at()).toBe(page);
});

test("what this device kept of an answer does not close the row: the next one may have it", async () => {
  answers["/performance"] = performance([]);
  await open();
  delete answers["/performance"];
  await open(page + "?slow=user");
  expect($("[data-slow-none]")).not.toBeNull();
  expect(at()).toBe(page + "?slow=user");
});

test("with nothing that slows it down it says so, and so does a week with no work, with the curve as wide", async () => {
  answers["/performance"] = performance([]);
  await open(page + "?slow=user");
  expect($("[data-slow-none]")!.textContent).toBe("Nothing has slowed kamar down this week");
  expect($("[data-slow]")).toBeNull();
  expect(at()).toBe(page);
  const wide = $('[data-tile="untouched"]')!.parentElement!.className;
  answers["/performance"] = performance([], { weeks: mondays.map((day, i) => week(day, i === 7 ? 0 : 5)) });
  await open();
  expect($("[data-slows] h2")!.textContent).toBe("What slows it down that week");
  expect($("[data-slow-none]")!.textContent).toBe("Nothing that week");
  expect($("[data-slow]")).toBeNull();
  expect($('[data-tile="untouched"]')!.parentElement!.className).toBe(wide);

  // What this device kept from before kamar gave it does not say that nothing slowed it down.
  answers["/performance"] = performance(undefined);
  await open();
  expect($("[data-slows]")).not.toBeNull();
  expect($("[data-slow-none]")).toBeNull();
  expect($('[data-tile="untouched"]')!.parentElement!.className).toBe(wide);
});

test("with merging alone off in all that is shown the row says so, and one work is said as one", async () => {
  answers["/performance"] = performance([{ row: "pulls", works: [work("p3", { lacked: { code: "off" } })] }], { alone_off: true });
  await open(page + "?slow=pulls");
  expect(says("pulls", "n")).toBe("1 PR");
  expect(opened("pulls").querySelector("h3")!.textContent).toBe("1 PR that did not go in alone");
  expect(says("pulls", "why")).toBe("Merging on its own is off in all that is shown");
  expect(owns("pulls")).toEqual(["it is off in shop"]);
});

test("the pull requests that weaken tests are one reason, and each says which", async () => {
  const weakens = (id: string, detail: string) => work(id, { lacked: { code: "tests", detail } });
  answers["/performance"] = performance([{ row: "pulls", works: [weakens("p1", "test removed: cart_test.go: TestAdd"), weakens("p2", "test file deleted: sum.test.ts")] }]);
  await open(page + "?slow=pulls");
  expect(says("pulls", "why")).toBe("In 2, it weakens tests");
  expect(owns("pulls")).toEqual(["it weakens tests: test removed: cart_test.go: TestAdd", "it weakens tests: test file deleted: sum.test.ts"]);
});

test("on a phone what is of each work goes under its title with its project, and the cost is left out", async () => {
  phone = true;
  await open(page + "?slow=user");
  const first = opened("user").querySelector("[data-row]")!;
  expect(first.querySelector("[data-cost]")).toBeNull();
  expect(first.querySelector('[data-own] [title="shop"]')).not.toBeNull();
  expect(first.querySelector("[data-times]")!.textContent).toBe("· 3 times");
});
