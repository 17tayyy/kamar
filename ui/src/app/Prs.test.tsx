import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { PrRow, Prs } from "~/data/prs";

type Root = import("react-dom/client").Root;

const frame = { projects: [{ name: "shop", repos: ["acme/shop"], running: 1 }], waiting: 2, pulls: 3, computers: [], accounts: [] };
const pr = (number: number, more: Partial<PrRow> = {}): PrRow => ({
  pull: "acme/shop#" + number,
  number,
  title: "Pull " + number,
  repo: "acme/shop",
  project: "shop",
  author: "ana",
  url: "https://github.com/acme/shop/pull/" + number,
  state: "open",
  head_sha: "abc",
  additions: 3,
  deletions: 1,
  at: new Date(Date.now() - 60_000).toISOString(),
  ...more,
});
const daysAgo = (n: number) => new Date(new Date().setHours(12, 0, 0, 0) - n * 86_400_000).toISOString();
const page = (): Prs => ({
  yours: [pr(1, { task: "t1", state: "draft", summary: "It keeps the cart." }), pr(2, { task: "t2", risk: "high" }), pr(3, { task: "t3", stopped: "cancelled" })],
  others: [pr(4), pr(5, { state: "draft" })],
  bots: [pr(6, { author: "dependabot[bot]", robot: true }), pr(7, { author: "renovate[bot]", robot: true })],
  working: [pr(8, { task: "t8", task_state: "running", phase: "review", round: 2 }), pr(9, { task: "t9", auto: "kamar" })],
  merged: [pr(10, { state: "merged", alone: true, ships: "pending", at: daysAgo(0) }), pr(11, { state: "merged", at: daysAgo(1) })],
  recent: 2,
  more: true,
  repos: ["acme/shop", "acme/blog"],
  authors: ["ana", "luis"],
});
const pullView = (r: PrRow) => ({ ...r, created: r.at, files: 1, brief_status: "fresh", body: "", head: "b", base: "main", files_touched: [] });
const task = (id: string, state = "done") => ({ id, state, task: "Job " + id, asked: "", repo: "acme/shop", source: "", created: "", wants_pr: true, can_go_on: true });

let sent: { path: string; body: Record<string, unknown> }[] = [];
let asked: string[] = [];
let answers: Record<string, unknown> = {};
let reply: () => Response = () => Response.json({ done: "merged" });
let held: Promise<void> | undefined;
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  [sent, asked, held, phone] = [[], [], undefined, false];
  reply = () => Response.json({ done: "merged" });
  const all = page();
  const works = Object.fromEntries(
    [...all.yours, ...all.others, ...all.bots, ...all.working, ...all.merged].flatMap((r) => {
      const work = {
        ...(r.task && { task: task(r.task, r.task_state ?? (r.stopped || "done")) }),
        pull: pullView(r),
        own: !!r.task,
        auto: r.auto,
        counts: !!r.task || (!r.robot && r.state !== "draft"),
      };
      return [["/work/acme/shop/" + r.number, work], ...(r.task ? [["/work/" + r.task, work]] : [])];
    }),
  );
  const activity = {
    state: { state: "open", mergeable_state: "dirty" },
    checks: [{ name: "build", status: "completed", conclusion: "success" }],
    reviews: [],
    comments: [{ author: "luis", body: "Looks fine", at: daysAgo(1) }],
    line_comments: [],
  };
  answers = {
    "/me": {},
    "/frame": frame,
    "/prs": all,
    "/machines": [],
    "/prs/merged?before=acme%2Fshop%2311": { merged: [pr(12, { state: "merged", at: daysAgo(4) })] },
    "/pulls/acme/shop/4/activity": activity,
    "/pulls/acme/shop/1/activity": { ...activity, state: {} },
    "/work/acme/old/70": { pull: { ...pullView(pr(70)), pull: "acme/old#70", title: "An old one", state: "closed" } },
    ...works,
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
    if (init?.method === "POST") {
      if (path === "/presence") return Response.json({});
      sent.push({ path, body: JSON.parse(String(init.body)) });
      await held;
      return reply();
    }
    asked.push(path);
    const answer = answers[path] ?? answers[path.split("?")[0]];
    return answer ? Response.json(answer) : new Promise(() => {});
  });
});

afterEach(async () => {
  if (root) await act(async () => root!.unmount());
  root = undefined;
  box?.remove();
  vi.unstubAllGlobals();
});

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open(address = "/pulls") {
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
  await settle(20);
}

const $ = (selector: string) => document.querySelector<HTMLElement>(selector);
const panel = () => $('[data-panel="work"]');
const click = async (el: Element | null | undefined) => {
  await act(async () => (el as HTMLElement).click());
  await settle();
};
const key = async (k: string) => {
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  await settle();
};
const type = async (el: HTMLElement | null, text: string) => {
  await act(async () => {
    const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, "value")!.set!.call(el, text);
    el!.dispatchEvent(new Event("input", { bubbles: true }));
  });
};
const inGroup = (group: string) => [...document.querySelectorAll<HTMLElement>(`[data-group="${group}"] [data-pr]`)].map((r) => r.dataset.pr);
const line = (id: string) => $(`[data-pr="${id}"] [data-line]`)?.textContent;
const deed = (name: string) => $(`[data-deed="${name}"]`);
const alerts = () => document.body.textContent;
const menuOf = async (id: string) => {
  await act(async () => void $(`[data-pr="${id}"]`)!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 5, clientY: 5 })));
  await settle();
  return [...document.querySelectorAll<HTMLElement>("[data-does]")].map((b) => b.dataset.does);
};
const pullsInBar = () => $('[data-page="pulls"] [title]')?.textContent;

test("the page comes whole with one request, each group with what it has", async () => {
  await open();
  expect(asked.filter((p) => p.startsWith("/prs") || p.startsWith("/pulls") || p.startsWith("/work"))).toEqual(["/prs"]);
  expect([...document.querySelectorAll<HTMLElement>("[data-group]")].map((g) => g.dataset.group)).toEqual(["yours", "others", "working", "merged"]);
  expect(inGroup("yours")).toEqual(["t1", "t2", "t3"]);
  expect(inGroup("others")).toEqual(["acme/shop/4", "acme/shop/5"]);
  await click($("[data-bots]"));
  expect(inGroup("others")).toEqual(["acme/shop/4", "acme/shop/5", "acme/shop/6", "acme/shop/7"]);
  expect(line("t1")).toBe("1 · It keeps the cart.");
  expect(line("t3")).toBe("3 · You cancelled its work");
  expect(line("acme/shop/4")).toBe("4 · Opened by ana");
  expect(line("t8")).toContain("round 2");
  expect(line("t9")).toBe("9 · Goes in on its own once its checks end");
  expect(line("acme/shop/10")).toBe("10 · Went in on its own · To be released");
  expect(line("acme/shop/11")).toBe("11 · A person merged it");
});

test("what a row says when kamar would merge it and something is missing, or it did not work out", async () => {
  const { lineOf } = await import("./Prs");
  expect(lineOf(pr(1, { task: "a", misses: { code: "checks", detail: "failed" }, summary: "Never this" }))).toMatch(/^Not merged on its own: \S/);
  expect(lineOf(pr(1, { task: "a", misses: { code: "size", detail: "500/300" } }))).toContain("500");
  expect(lineOf(pr(1, { task: "a", misses: { code: "tests", detail: "test removed: cart_test.go: TestAdd" } }))).toBe(
    "Not merged on its own: it weakens tests: test removed: cart_test.go: TestAdd",
  );
  expect(lineOf(pr(1, { task: "a", stopped: "failed", why: "the gates still fail after 3 rounds: lint" }))).toBe("Did not work out: the checks still fail after 3 rounds: lint");
  // The error of a program is in what opens, and not in a row.
  expect(lineOf(pr(1, { task: "a", stopped: "failed", why: "the agent did not finish: exit status 137" }))).toBe("Did not work out: the agent did not finish");
  expect(lineOf(pr(1, { task: "a", stopped: "failed", why: "fork/exec /srv/x: permission denied" }))).toBe("Did not work out: it stopped on an error");
  expect(lineOf(pr(1, { task: "a", task_state: "queued" }))).toBe("In the queue, to go on");
  expect(lineOf(pr(1, { reverts: 9 }))).toBe("Undoes PR 9");
  // One at work again says so, though it was left to go in on its own.
  expect(lineOf(pr(1, { task: "a", auto: "user", task_state: "running", phase: "review", round: 2 }))).toContain("round 2");
  expect(lineOf(pr(1, { stayed: "moved", summary: "Never this" }))).toBe("Another commit came since you asked to merge it");
  expect(lineOf(pr(1, { stayed: "conflicts", misses: { code: "review" } }))).toBe("It did not go in: it had conflicts with its base");
  expect(lineOf(pr(1, { stayed: "behind", marked: true, misses: { code: "review" } }))).toBe("Goes in on its own once it is up to date with its base");
});

test("a row says its repository where its project has several, with its owner where two have the same name", async () => {
  const repo = (id: string) => $(`[data-pr="${id}"] [data-repo]`);
  await open();
  expect(repo("acme/shop/4")).toBeNull();
  await act(async () => root!.unmount());
  box.remove();
  localStorage.clear();
  answers["/frame"] = { ...frame, projects: [{ name: "shop", repos: ["acme/shop", "acme/api", "studio/api"], running: 1 }] };
  const all = page();
  answers["/prs"] = { ...all, others: [...all.others, pr(70, { pull: "acme/api#70", repo: "acme/api" })] };
  await open();
  expect([repo("acme/shop/4")?.textContent, repo("acme/shop/4")?.title]).toEqual(["shop", "acme/shop"]);
  expect(repo("acme/api/70")?.textContent).toBe("acme/api");
  expect(line("acme/shop/4")).toBe("4 · Opened by ana");
});

test("J and K go through the whole list as it is seen, and closing goes back to the page", async () => {
  await open();
  await click($('[data-pr="t3"]'));
  expect(location.search).toBe("?work=t3");
  expect($('[data-pr="t3"]')?.getAttribute("aria-current")).toBe("true");
  await key("j");
  expect(panel()?.dataset.work).toBe("acme/shop/4");
  await key("k");
  await key("k");
  expect(panel()?.dataset.work).toBe("t2");
  await key("Escape");
  expect(panel()).toBeNull();
  expect(location.pathname + location.search).toBe("/pulls");
});

test("the links of before open their pull request here, also one that is not in the page", async () => {
  await open("/pulls/acme/shop/1?tab=changes");
  expect(location.pathname + location.search).toBe("/pulls?work=acme/shop/1&tab=changes");
  expect($('[data-pr="t1"]')?.getAttribute("aria-current")).toBe("true");
  await act(async () => (await import("~/router")).navigate("/pulls/acme/old/70"));
  await settle(20);
  expect(panel()?.textContent).toContain("An old one");
  expect(inGroup("yours")).toHaveLength(3);
});

test("a draft is merged with one press, which shows at once, in the page and in the bar", async () => {
  let go = () => {};
  held = new Promise((done) => (go = done));
  await open("/pulls?work=t1");
  await click(deed("merge"));
  expect(sent).toEqual([{ path: "/pulls/acme/shop/1/act", body: { action: "land", method: "squash", sha: "abc" } }]);
  expect(inGroup("yours")).toEqual(["t2", "t3"]);
  expect(inGroup("merged")[0]).toBe("t1");
  expect(pullsInBar()).toBe("2");
  await act(async () => go());
  await settle(20);
  expect(panel()).toBeNull();
});

test("one whose checks run is left to go in on its own", async () => {
  reply = () => Response.json({ done: "waits" });
  answers["/work/t1"] = { ...(answers["/work/t1"] as object) };
  await open("/pulls?work=t1");
  asked = [];
  delete answers["/prs"];
  delete answers["/work/t1"];
  await click(deed("merge"));
  await settle(20);
  expect(inGroup("working")).toContain("t1");
  expect(line("t1")).toBe("1 · Goes in on its own once its checks end");
  expect(panel()?.dataset.work).toBe("t1");
  expect(deed("hold")).toBeTruthy();
  reply = () => Response.json({});
  await click(deed("hold"));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "hold" });
  expect(inGroup("yours")).toContain("t1");
});

test("one that goes in on its own is held back from its menu too", async () => {
  await open();
  reply = () => Response.json({});
  delete answers["/prs"];
  expect(await menuOf("t9")).toContain("hold");
  await click($('[data-does="hold"]'));
  await settle(20);
  expect(sent.at(-1)).toEqual({ path: "/pulls/acme/shop/9/act", body: { action: "hold" } });
  expect(inGroup("working")).not.toContain("t9");
  expect(inGroup("yours")).toContain("t9");
  expect(await menuOf("t9")).toContain("merge");
});

test("a merge kamar cannot do goes back with the reason", async () => {
  reply = () => Response.json({ error: "conflicts", code: "conflicts" }, { status: 409 });
  await open("/pulls?work=t1");
  await click(deed("merge"));
  await settle(20);
  expect(inGroup("yours")).toEqual(["t1", "t2", "t3"]);
  expect(pullsInBar()).toBe("3");
  expect(alerts()).toContain("It has conflicts with its base");
});

test("the menu has only what can be done, and asks before a merge with a high risk", async () => {
  await open();
  expect(await menuOf("t8")).toEqual(["github", "link"]);
  expect(await menuOf("t9")).toEqual(["hold", "github", "link"]);
  expect(await menuOf("acme/shop/10")).toEqual(["github", "link"]);
  expect(await menuOf("t2")).toEqual(["merge", "github", "link"]);
  await click($('[data-does="merge"]'));
  expect(sent).toEqual([]);
  expect($("[data-confirm]")).toBeTruthy();
  await click(deed("sure"));
  await settle(20);
  expect(sent[0].body).toEqual({ action: "land", method: "squash", sha: "abc", sure: true });
  expect($("[data-confirm]")).toBeNull();
  expect(inGroup("yours")).not.toContain("t2");
});

test("a check in red only GitHub knows of is asked about too, and nothing changes", async () => {
  reply = () => Response.json({ error: "sure", code: "sure", red: ["e2e"], high: false }, { status: 409 });
  await open();
  await menuOf("acme/shop/4");
  await click($('[data-does="merge"]'));
  await settle(20);
  expect($("[data-confirm]")?.textContent).toContain("e2e");
  expect(inGroup("others")).toContain("acme/shop/4");
});

test("a row in red shows nothing until kamar says which, and asks", async () => {
  const all = page();
  all.others[0].red = true;
  answers["/prs"] = all;
  let go = () => {};
  held = new Promise((done) => (go = done));
  reply = () => Response.json({ error: "sure", code: "sure", red: ["e2e"], high: true }, { status: 409 });
  await open();
  expect($('[data-pr="acme/shop/4"] [data-checks]')?.dataset.checks).toBe("red");
  await menuOf("acme/shop/4");
  await click($('[data-does="merge"]'));
  expect(inGroup("others")).toContain("acme/shop/4");
  await act(async () => go());
  await settle(20);
  expect($("[data-confirm]")?.textContent).toContain("e2e");
});

test("going through them only passes by those that wait for the user", async () => {
  await open();
  await click($("[data-review]"));
  expect(panel()?.dataset.work).toBe("t1");
  expect($("[data-at]")?.textContent).toBe("1 of 3");
  await click(deed("merge"));
  await settle(20);
  expect(panel()?.dataset.work).toBe("t2");
});

test("a conversation that did not come says so in the words of the app, and then as GitHub did", async () => {
  const fetched = globalThis.fetch;
  const path = "/pulls/acme/shop/4/activity";
  let down = true;
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) =>
    url === "/api" + path && down ? Response.json({ error: "github: reading acme/shop#4: 404" }, { status: 502 }) : fetched(url, init),
  );
  await open("/pulls?work=acme/shop/4");
  await settle(20);
  await click($('[data-work-tab="talk"]'));
  const said = $("[data-talk] [role=alert]")!;
  expect([...said.querySelectorAll("span > span")].map((s) => s.textContent)).toEqual(["This did not load", "github: reading acme/shop#4: 404"]);
  // On a phone the button goes under it, and does not leave a long error half the row.
  expect(said.className).toContain("flex-wrap");
  expect(said.querySelector(":scope > span")?.className).toContain("basis-60");
  down = false;
  await click(said.querySelector("button"));
  await settle(20);
  expect($("[data-talk]")?.textContent).toContain("Looks fine");
});

test("the conversation of someone else's is read, commented and approved, and what is written is not lost", async () => {
  await open("/pulls?work=acme/shop/4");
  await settle(20);
  expect($("[data-github]")?.textContent).toContain("build");
  expect($("[data-github]")?.textContent).toContain("conflicts");
  await click($('[data-work-tab="talk"]'));
  expect($("[data-talk]")?.textContent).toContain("Looks fine");
  await type($("[data-talk] textarea"), "One thing");
  await key("Escape");
  await click(panel()?.querySelector('[aria-label="Close"]') ?? $('[data-pr="acme/shop/5"]'));
  await click($('[data-pr="acme/shop/4"]'));
  await click($('[data-work-tab="talk"]'));
  expect(($("[data-talk] textarea") as HTMLTextAreaElement).value).toBe("One thing");
  reply = () => Response.json({ error: "GitHub is down" }, { status: 502 });
  await click($('[data-talk-does="comment"]'));
  await settle(20);
  expect(($("[data-talk] textarea") as HTMLTextAreaElement).value).toBe("One thing");
  reply = () => Response.json({});
  await click($('[data-talk-does="comment"]'));
  await settle(20);
  expect(sent.at(-1)).toEqual({ path: "/pulls/acme/shop/4/act", body: { action: "comment", body: "One thing" } });
  await click($('[data-talk-does="approve"]'));
  expect(sent.at(-1)?.body.action).toBe("approve");
});

test("one of kamar takes no approval, and its changes go to its agent", async () => {
  await open("/pulls?work=t1");
  await settle(20);
  await click($('[data-work-tab="talk"]'));
  expect($('[data-talk-does="comment"]')).toBeTruthy();
  expect($('[data-talk-does="approve"]')).toBeNull();
  expect($('[data-talk-does="changes"]')).toBeNull();
  expect(deed("changes")).toBeTruthy();
});

test("the user's own, and one that undoes another, are theirs to review and not someone else's", async () => {
  const all = page();
  const [mine, undoes] = [pr(20, { mine: true }), pr(21, { reverts: 10 })];
  all.yours.push(mine, undoes);
  answers["/prs"] = all;
  answers["/work/acme/shop/20"] = { pull: pullView(mine), own: true, counts: true };
  answers["/work/acme/shop/21"] = { pull: pullView(undoes), counts: true };
  await open();
  for (const n of [20, 21]) {
    await click($(`[data-pr="acme/shop/${n}"]`));
    await settle(20);
    expect(panel()?.dataset.work).toBe("acme/shop/" + n);
    expect(panel()?.textContent).toContain("PR to review");
    expect(panel()?.textContent).not.toContain("Someone else");
  }
  await click($('[data-pr="acme/shop/4"]'));
  await settle(20);
  expect(panel()?.textContent).toContain("Someone else's PR");
});

test("the days before come by their name", async () => {
  await open();
  await click($("[data-older]"));
  await settle(20);
  expect(inGroup("merged")).toEqual(["acme/shop/10", "acme/shop/11", "acme/shop/12"]);
  const days = [...document.querySelectorAll<HTMLElement>("[data-day]")].map((d) => d.dataset.day);
  expect(days[0]).toBe("");
  expect(days[1]).toMatch(/\d/);
  expect($("[data-older]")).toBeNull();
});

test("the filter asks for what kamar keeps, is seen and is taken off with one press", async () => {
  answers["/prs?closed=1"] = { ...page(), yours: [], others: [], bots: [], working: [], merged: [], recent: 0, more: false, closed: [pr(50, { state: "closed" })] };
  await open();
  await click($("[data-filter-button]"));
  await click($('[data-filter] input[type="checkbox"]'));
  await settle(20);
  expect(asked).toContain("/prs?closed=1");
  expect(location.search).toBe("?closed=1");
  expect(inGroup("closed")).toEqual(["acme/shop/50"]);
  await click($("[data-unfilter]"));
  await settle(20);
  expect(location.search).toBe("");
  expect($("[data-unfilter]")).toBeNull();
  expect(inGroup("yours")).toHaveLength(3);
});

test.each([
  ["as they come into sight", "/pulls", true],
  ["only when asked with the closed ones under them", "/pulls?closed=1", false],
])("the days before come %s", async (_, address, alone) => {
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(private seen: (all: { isIntersecting: boolean }[]) => void) {}
      observe() {
        this.seen([{ isIntersecting: true }]);
      }
      disconnect() {}
    },
  );
  answers["/prs?closed=1"] = { ...page(), closed: [pr(50, { state: "closed" })] };
  answers["/prs/merged"] = answers["/prs/merged?before=acme%2Fshop%2311"];
  await open(address);
  const older = () => asked.filter((path) => path.startsWith("/prs/merged")).length;
  expect(older()).toBe(alone ? 1 : 0);
  if (alone) return;
  expect($("[data-older]")?.textContent).toBe("Show the ones before");
  await click($("[data-older]"));
  await settle(20);
  expect(older()).toBe(1);
  expect(inGroup("merged")).toContain("acme/shop/12");
  expect(inGroup("closed")).toEqual(["acme/shop/50"]);
});

test("a phone has the filter in its top", async () => {
  phone = true;
  await open();
  expect($("header [data-filter-button]")).toBeTruthy();
  expect(inGroup("yours")).toHaveLength(3);
});

test("on a phone, where its line is cut, a merged one says first whether it is out", async () => {
  phone = true;
  await open();
  expect(line("acme/shop/10")).toBe("10 · To be released · Went in on its own");
  expect(line("acme/shop/11")).toBe("11 · A person merged it");
});

const menuOfPanel = async () => {
  await click(panel()!.querySelector('header [aria-haspopup="menu"]'));
  return [...document.querySelectorAll<HTMLElement>("[data-does]")].map((b) => b.dataset.does);
};

test("the menu of a work closes its pull request, which comes back when kamar cannot", async () => {
  await open("/pulls?work=acme/shop/4");
  expect(await menuOfPanel()).toEqual(["github", "link", "close"]);
  reply = () => Response.json({ error: "GitHub is down" }, { status: 502 });
  await click($('[data-does="close"]'));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "close" });
  expect(inGroup("others")).toContain("acme/shop/4");
  expect(alerts()).toContain("GitHub is down");
  reply = () => Response.json({});
  delete answers["/prs"];
  delete answers["/frame"];
  await menuOfPanel();
  await click($('[data-does="close"]'));
  await settle(20);
  expect(inGroup("others")).not.toContain("acme/shop/4");
  expect(pullsInBar()).toBe("2");
});

test("one closed can be opened again, and one that went in on its own can be undone", async () => {
  await open("/pulls?work=acme/old/70");
  expect(await menuOfPanel()).toEqual(["github", "reopen"]);
  await click($('[data-does="reopen"]'));
  expect(sent.at(-1)).toEqual({ path: "/pulls/acme/old/70/act", body: { action: "reopen" } });
  const alone = answers["/work/acme/shop/10"] as { pull: object };
  answers["/work/acme/shop/10"] = { ...alone, pull: { ...alone.pull, merged_alone: true } };
  await act(async () => (await import("~/router")).navigate("/pulls?work=acme/shop/10"));
  await settle(20);
  expect(await menuOfPanel()).toContain("revert");
  await click($('[data-does="revert"]'));
  expect(sent.at(-1)?.path).toBe("/pulls/acme/shop/10/revert");
});

test("undoing one shows at once in its row and beside it, cannot be done twice, and goes back when kamar cannot", async () => {
  const alone = answers["/work/acme/shop/10"] as { pull: object };
  answers["/work/acme/shop/10"] = { ...alone, pull: { ...alone.pull, merged_alone: true } };
  await open("/pulls?work=acme/shop/10");
  let free = () => {};
  held = new Promise<void>((done) => (free = done));
  reply = refused;
  await menuOfPanel();
  await click($('[data-does="revert"]'));
  expect(line("acme/shop/10")).toContain("kamar is undoing it");
  expect($("[data-undone]")?.textContent).toBe("kamar is undoing it");
  expect(await menuOfPanel()).not.toContain("revert");
  await act(async () => free());
  await settle(20);
  expect(document.body.textContent).toContain("GitHub is down");
  expect(line("acme/shop/10")).not.toContain("undoing");
  expect($("[data-undone]")).toBeNull();
});

const before = (number: number) => `/prs/merged?before=acme%2Fshop%23${number}`;

test.each(["takes it", "cannot"])("undoing one of the days before shows in its row at once, and what comes of it when kamar %s", async (then) => {
  const old = pr(12, { state: "merged", alone: true, ships: "production", at: daysAgo(4) });
  answers[before(11)] = { merged: [old] };
  answers["/work/acme/shop/12"] = { pull: { ...pullView(old), merged_alone: true } };
  await open();
  await click($("[data-older]"));
  await settle(20);
  await click($('[data-pr="acme/shop/12"]'));
  await settle(20);
  let free = () => {};
  held = new Promise<void>((done) => (free = done));
  reply = then === "cannot" ? refused : () => Response.json({ number: 90 });
  await menuOfPanel();
  await click($('[data-does="revert"]'));
  expect(sent.at(-1)?.path).toBe("/pulls/acme/shop/12/revert");
  expect(line("acme/shop/12")).toBe("12 · Went in on its own · In production · kamar is undoing it");
  if (then !== "cannot") answers[before(11)] = { merged: [{ ...old, reverted_by: 90 }] };
  await act(async () => free());
  await settle(400);
  expect(line("acme/shop/12")).toBe("12 · Went in on its own · In production" + (then === "cannot" ? "" : " · PR 90 undoes it"));
  expect(inGroup("merged")).toEqual(["acme/shop/10", "acme/shop/11", "acme/shop/12"]);
});

test("one more page of the days before leaves the others as they are, and one that failed is asked for again", async () => {
  answers[before(11)] = { merged: [pr(12, { state: "merged", at: daysAgo(4) })], more: true };
  answers[before(12)] = null;
  await open();
  await click($("[data-older]"));
  await settle(20);
  expect($("[data-older]")).toBeTruthy();
  const fetched = globalThis.fetch;
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    if (url !== "/api" + before(12) || answers[before(12)]) return fetched(url, init);
    asked.push(before(12));
    return Response.json({ error: "GitHub is down" }, { status: 502 });
  });
  await click($("[data-older]"));
  await settle(20);
  expect($("[data-older]")?.textContent).toContain("Try again");
  expect(inGroup("merged")).toEqual(["acme/shop/10", "acme/shop/11", "acme/shop/12"]);
  answers[before(12)] = { merged: [pr(13, { state: "merged", at: daysAgo(5) })] };
  await click($("[data-older]"));
  await settle(20);
  expect(inGroup("merged")).toEqual(["acme/shop/10", "acme/shop/11", "acme/shop/12", "acme/shop/13"]);
  expect($("[data-older]")).toBeNull();
  expect(asked.filter((p) => p.startsWith("/prs/merged"))).toEqual([before(11), before(12), before(12)]);
});

test("the closed ones say how many there are, and more of them come when asked", async () => {
  const closed = [pr(30, { state: "closed" }), pr(31, { state: "closed" })];
  answers["/prs"] = { ...page(), closed, closed_all: 340 };
  await open("/pulls?closed=1&q=pull");
  expect($('[data-group="closed"] h2')?.textContent).toContain("340");
  expect($("[data-more-closed]")?.getAttribute("href")).toBe("/pulls?q=pull&closed=2");
  answers["/prs"] = { ...page(), closed, closed_all: 2 };
  await click($("[data-more-closed]"));
  await settle(20);
  expect(asked.some((p) => p.startsWith("/prs?") && p.includes("closed=2"))).toBe(true);
  expect($('[data-group="closed"] h2')?.textContent).toContain("2");
  expect($("[data-more-closed]")).toBeNull();
});

test("one that another undoes says which, whether that one went in or not", async () => {
  const all = page();
  all.merged[0].reverted_by = 12;
  answers["/prs"] = all;
  await open("/pulls");
  expect(line("acme/shop/10")).toBe("10 · Went in on its own · To be released · PR 12 undoes it");
});

const refused = () => Response.json({ error: "GitHub is down" }, { status: 502 });
// still leaves the page with what kamar answered already, so that what is seen is what the user did.
const still = () => {
  for (const path of Object.keys(answers)) if (/^\/(prs|frame|work)/.test(path)) delete answers[path];
};

test.each([
  ["moved", "Another commit came"],
  ["conflicts", "it had conflicts with its base"],
  ["review", "GitHub asked for a review"],
  ["behind", "it was behind its base"],
] as const)("one that stayed out for %s says so, and is merged as it is now", async (stayed, says) => {
  const all = page();
  all.others[0].stayed = stayed;
  answers["/prs"] = all;
  answers["/work/acme/shop/4"] = { ...(answers["/work/acme/shop/4"] as object), stayed };
  await open("/pulls?work=acme/shop/4");
  expect(inGroup("others")).toContain("acme/shop/4");
  expect(line("acme/shop/4")).toContain(says);
  expect($("[data-foot]")?.textContent).toContain(says);
  still();
  reply = () => Response.json({ done: "waits" });
  await click(deed("merge"));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "land", method: "squash", sha: "abc" });
  expect(line("acme/shop/4")).toBe("4 · Goes in on its own once its checks end");
  expect($("[data-foot]")?.textContent).not.toContain(says);
});

test("one that waits for its turn is not the user's, says behind which one, and goes next once asked for", async () => {
  const waits_turn = { base: "main", behind: 7, turn: 5 };
  const all = page();
  const [one] = all.yours.splice(0, 1);
  all.working.push({ ...one, waits_turn });
  answers["/prs"] = all;
  const work = answers["/work/t1"] as { pull: object };
  answers["/work/t1"] = { ...work, counts: undefined, pull: { ...work.pull, waits_turn } };
  await open("/pulls?work=t1");
  still();
  const says = "It conflicts with main: kamar has its agent bring it up to date in its turn, behind PR 7";
  expect(inGroup("yours")).not.toContain("t1");
  expect(inGroup("working")).toContain("t1");
  expect(line("t1")).toBe("1 · Behind PR 7 to catch up with main");
  expect($('[data-pr="t1"] [data-line]')?.title).toBe(says);
  expect($("[data-foot]")?.textContent).toContain(says);
  expect(deed("merge")?.textContent).toBe("Merge");
  const before = pullsInBar();

  reply = () => Response.json({ done: "next" });
  await click(deed("merge"));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "land", method: "squash", sha: "abc" });
  expect(document.body.textContent).toContain("It goes next once the round under way ends, and in on its own once it is ready");
  expect(line("t1")).toBe("1 · Behind PR 7 to catch up with main");
  expect($("[data-foot]")?.textContent).toContain(says + ". Then it goes in on its own");
  expect(pullsInBar()).toBe(before);
  // One that goes in on its own already can still be put next.
  expect(deed("merge")?.textContent).toBe("Put it next");
  expect(await menuOf("t1")).toEqual(expect.arrayContaining(["merge", "hold"]));
  await key("Escape");

  reply = () => Response.json({});
  await click(deed("hold"));
  await settle(20);
  expect(inGroup("working")).toContain("t1");
  expect($("[data-foot]")?.textContent).not.toContain("on its own");
  expect(pullsInBar()).toBe(before);

  // With a check that failed it goes next, and not in on its own.
  reply = () => Response.json({ done: "first" });
  await click(deed("merge"));
  await settle(20);
  expect(document.body.textContent).toContain("It goes next, and then waits for you: a check failed, so it does not go in on its own");
  expect(inGroup("working")).toContain("t1");
  expect(deed("merge")?.textContent).toBe("Merge");
  expect(pullsInBar()).toBe(before);
});

test("one that waits for its turn says why what the user asked of it is off, and goes next in red once they say yes", async () => {
  const waits_turn = { base: "main", behind: 7, turn: 5 };
  const all = page();
  const [one] = all.yours.splice(0, 1);
  all.working.push({ ...one, waits_turn, stayed: "checks" });
  answers["/prs"] = all;
  const work = answers["/work/t1"] as { pull: object };
  answers["/work/t1"] = { ...work, counts: undefined, stayed: "checks", pull: { ...work.pull, waits_turn } };
  await open("/pulls?work=t1");
  still();
  const says = "It did not go in: a check failed. It conflicts with main: kamar has its agent bring it up to date in its turn, behind PR 7";
  expect(line("t1")).toBe("1 · It did not go in: a check failed · Behind PR 7 to catch up with main");
  expect($('[data-pr="t1"] [data-line]')?.title).toBe(says);
  expect($("[data-foot]")?.textContent).toContain(says);

  reply = () => Response.json({ error: "sure", code: "sure", red: ["lint"], high: false }, { status: 409 });
  await click(deed("merge"));
  await settle(20);
  expect($("[data-confirm]")?.textContent).toContain("lint");
  reply = () => Response.json({ done: "first" });
  await click(deed("sure"));
  await settle(20);
  expect(document.body.textContent).toContain("It goes next, and then waits for you: a check failed, so it does not go in on its own");
  expect($("[data-confirm]")).toBeNull();
  expect(deed("merge")?.textContent).toBe("Merge");
  expect($("[data-foot]")?.textContent).toContain(says);
});

test("one that waits for its turn says that its computer is off", async () => {
  const { lineOf } = await import("./Prs");
  const { goesInOf } = await import("./workActions");
  const { firstText } = await import("~/work/pull");
  const waits_turn = { base: "main", breaks: true, behind: 7, computer: "laptop" };
  expect(lineOf(pr(1, { task: "a", waits_turn }))).toBe("Behind PR 7 to catch up with main, with laptop off");
  expect(goesInOf({ waits_turn })).toBe(
    "What came into main breaks it: kamar has its agent bring it up to date in its turn, behind PR 7. laptop, where its agent goes on, is off: the others go before it until it is back",
  );
  expect(firstText(waits_turn)).toBe("laptop is off: it goes next once it is back, and in on its own once it is ready");
});

test("one GitHub keeps out that kamar still merges on its own says so, and can be taken off", async () => {
  const says = "Goes in on its own once a review approves it, as GitHub asks";
  const kept = { stayed: "review", marked: true } as const;
  const all = page();
  Object.assign(all.yours[0], kept);
  answers["/prs"] = all;
  answers["/work/t1"] = { ...(answers["/work/t1"] as object), ...kept };
  await open("/pulls?work=t1");
  still();
  expect(inGroup("yours")).toContain("t1");
  expect(line("t1")).toBe("1 · " + says);
  expect($("[data-foot]")?.textContent).toContain(says);
  expect(deed("merge")).toBeTruthy();
  expect(await menuOf("t1")).toContain("merge");
  await key("Escape");
  const before = pullsInBar();

  reply = refused;
  await click(deed("hold"));
  await settle(20);
  expect($("[data-foot]")?.textContent).toContain(says);
  expect(line("t1")).toBe("1 · " + says);

  reply = () => Response.json({});
  await click(deed("hold"));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "hold" });
  expect(deed("hold")).toBeFalsy();
  expect(deed("merge")).toBeTruthy();
  expect($("[data-foot]")?.textContent).not.toContain("on its own");
  expect(line("t1")).not.toContain("on its own");
  expect(inGroup("yours")).toContain("t1");
  expect(pullsInBar()).toBe(before);
});

test("what kamar refuses to undo, open again, hold back or approve goes back with the reason", async () => {
  reply = refused;
  await open("/pulls?work=t9");
  await click(deed("hold"));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "hold" });
  expect(inGroup("working")).toContain("t9");
  expect(deed("hold")).toBeTruthy();
  expect(pullsInBar()).toBe("3");

  const go = async (work: string) => {
    await act(async () => (await import("~/router")).navigate("/pulls?work=" + work));
    await settle(20);
  };
  await go("acme/old/70");
  await menuOfPanel();
  await click($('[data-does="reopen"]'));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "reopen" });
  expect(await menuOfPanel()).toContain("reopen");
  expect(pullsInBar()).toBe("3");
  await key("Escape");

  const alone = answers["/work/acme/shop/10"] as { pull: object };
  answers["/work/acme/shop/10"] = { ...alone, pull: { ...alone.pull, merged_alone: true } };
  await go("acme/shop/10");
  await menuOfPanel();
  await click($('[data-does="revert"]'));
  await settle(20);
  expect(sent.at(-1)?.path).toBe("/pulls/acme/shop/10/revert");
  expect(await menuOfPanel()).toContain("revert");
  await key("Escape");

  await go("acme/shop/4");
  await click($('[data-work-tab="talk"]'));
  await type($("[data-talk] textarea"), "Good");
  await click($('[data-talk-does="approve"]'));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "approve", body: "Good" });
  expect($("[data-talk]")?.textContent).not.toContain("Approved it");
  expect(($("[data-talk] textarea") as HTMLTextAreaElement).value).toBe("Good");
  expect(alerts()).toContain("GitHub is down");
});

test.each([
  ["a filter", "", "/prs?closed=1"],
  ["a filter and a project", "shop", "/prs?closed=1&project=shop"],
])("the number of the bar has only those that wait, with %s", async (_, project, path) => {
  localStorage.setItem("kamar.project", project);
  const closed = [pr(50, { state: "closed" }), pr(51, { state: "closed", draft: true })];
  answers[path] = { ...page(), closed };
  delete answers["/prs"];
  for (const r of closed) answers["/work/acme/shop/" + r.number] = { pull: pullView(r), counts: !r.draft };
  await open("/pulls?closed=1");
  still();
  const pressed = async (id: string, does: string) => {
    await menuOf(id);
    await click($(`[data-does="${does}"]`));
    await settle(20);
    return pullsInBar();
  };
  expect(await pressed("acme/shop/5", "merge")).toBe("3");
  await click($("[data-bots]"));
  expect(await pressed("acme/shop/6", "merge")).toBe("3");
  expect(await pressed("acme/shop/4", "merge")).toBe("2");
  const { hold, reopen } = await import("./land");
  const on = (n: number) => ({ pull: "acme/shop#" + n, title: "" });
  await act(async () => void (await hold(on(9))));
  expect(pullsInBar()).toBe("3");
  expect(inGroup("yours")).toContain("t9");
  await act(async () => void (await reopen(on(50))));
  expect(pullsInBar()).toBe("4");
  await act(async () => void (await reopen(on(51))));
  expect(pullsInBar()).toBe("4");
  expect(inGroup("others")).toEqual(expect.arrayContaining(["acme/shop/50", "acme/shop/51"]));
});

test("a pull request open outside its page is counted by what its work says", async () => {
  const old = answers["/work/acme/old/70"] as object;
  answers["/work/acme/old/70"] = { ...old, counts: true };
  await open("/pulls?work=acme/old/70");
  still();
  reply = () => Response.json({});
  await menuOfPanel();
  await click($('[data-does="reopen"]'));
  await settle(20);
  expect(pullsInBar()).toBe("4");
  await menuOfPanel();
  await click($('[data-does="close"]'));
  await settle(20);
  expect(pullsInBar()).toBe("3");
});

test("where kamar briefs none on its own, or could not, it is asked to", async () => {
  const asks = (status: string, more = {}) => {
    const four = answers["/work/acme/shop/4"] as { pull: object };
    answers["/work/acme/shop/4"] = { ...four, pull: { ...four.pull, brief_status: status, ...more } };
  };
  const brief = () => $("[data-brief]");
  asks("ask");
  await open("/pulls?work=acme/shop/4");
  expect(panel()?.textContent).toContain("does not brief the pull requests of this repository on its own");
  reply = refused;
  await click(brief());
  await settle(20);
  expect(sent.at(-1)?.path).toBe("/pulls/acme/shop/4/brief");
  expect(alerts()).toContain("GitHub is down");
  expect(brief()).toBeTruthy();

  let go = () => {};
  held = new Promise((done) => (go = done));
  reply = () => Response.json({});
  await click(brief());
  expect(brief()).toBeNull();
  expect(panel()?.textContent).toContain("kamar is briefing it");
  asks("ask", { brief_asked: true });
  await act(async () => go());
  await settle(20);
  expect(panel()?.textContent).toContain("kamar is briefing it");
});

test("a brief that failed can be asked for again, and one there is cannot", async () => {
  const four = answers["/work/acme/shop/4"] as { pull: object };
  answers["/work/acme/shop/4"] = { ...four, pull: { ...four.pull, brief_status: "failed" } };
  await open("/pulls?work=acme/shop/4");
  expect($("[data-brief]")).toBeTruthy();
  expect(panel()?.textContent).not.toContain("on its own.");
  await click($('[data-pr="t1"]'));
  await settle(20);
  expect($("[data-brief]")).toBeNull();
});

test("another pull request with the same files opens in this page", async () => {
  const four = answers["/work/acme/shop/4"] as { pull: object };
  answers["/work/acme/shop/4"] = { ...four, pull: { ...four.pull, overlaps_with: [5] } };
  await open("/pulls?work=acme/shop/4");
  await click([...panel()!.querySelectorAll("a")].find((a) => a.getAttribute("href")?.includes("acme/shop/5")));
  expect(location.pathname + location.search).toBe("/pulls?work=acme/shop/5");
  expect($('[data-pr="acme/shop/5"]')?.getAttribute("aria-current")).toBe("true");
});

test("J and K do nothing while the user types over the pull requests", async () => {
  await open("/pulls?work=acme/shop/4");
  const first = panel()!.dataset.work;
  await key("j");
  const next = panel()!.dataset.work;
  expect(next).not.toBe(first);
  await key("k");
  expect(panel()!.dataset.work).toBe(first);
  await key("/");
  const field = $('[role="combobox"]')!;
  field.focus();
  await act(async () => void field.dispatchEvent(new KeyboardEvent("keydown", { key: "j", bubbles: true, cancelable: true })));
  await settle();
  expect([document.activeElement === field, panel()!.dataset.work]).toEqual([true, first]);
});
