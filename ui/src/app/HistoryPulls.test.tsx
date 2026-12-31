import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { PrRow, Prs } from "~/data/prs";

type Root = import("react-dom/client").Root;

const frame = { projects: [{ name: "shop", repos: ["acme/shop"], running: 1 }], waiting: 3, computers: [], accounts: [] };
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
const dayOf = (n: number) => daysAgo(n).slice(0, 10);
const day = (n: number, ...rows: PrRow[]) => ({ day: dayOf(n), rows });
// Those of kamar wait for the user, and so do those of other people that are no draft.
const page = (): Prs => ({
  today: dayOf(0),
  counts: { open: 9, merged: 2, closed: 1 },
  open: [
    pr(1, { task: "t1", state: "draft", summary: "It keeps the cart.", counts: true }),
    pr(2, { task: "t2", risk: "high", counts: true }),
    pr(3, { task: "t3", stopped: "cancelled", counts: true }),
    pr(8, { task: "t8", task_state: "running", phase: "review", round: 2, counts: true }),
    pr(9, { task: "t9", auto: "kamar", counts: true }),
    pr(4, { counts: true }),
    pr(5, { state: "draft" }),
    pr(6, { author: "dependabot[bot]", robot: true }),
    pr(7, { author: "renovate[bot]", robot: true }),
  ],
  days: [
    day(0, pr(10, { state: "merged", mine: true, alone: true, ships: "pending", short: "The cart stays", summary: "It stays.", rounds: 3, worked: 5400, at: daysAgo(0) })),
    day(1, pr(11, { state: "merged", at: daysAgo(1) }), pr(13, { state: "closed", at: daysAgo(1) })),
  ],
  more: true,
  repos: ["acme/shop"],
  authors: ["ana", "luis", "renovate[bot]"],
});
const listed = (data: Prs) => [...data.open, ...data.days.flatMap((d) => d.rows)];
// the is one of the open ones, to say something else of it.
const the = (data: Prs, number: number) => data.open.find((r) => r.number === number)!;
const pullView = (r: PrRow) => ({ ...r, created: r.at, files: 1, brief_status: "fresh", body: "", head: "b", base: "main", files_touched: [] });
const task = (id: string, state = "done") => ({ id, state, task: "Job " + id, asked: "", repo: "acme/shop", source: "", created: "", wants_pr: true, can_go_on: true });

const all = "/tasks?pulls=all";
// beside is the list with one of them open.
const beside = (work: string) => all + "&work=" + work;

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
  const data = page();
  const works = Object.fromEntries(
    listed(data).flatMap((r) => {
      const work = {
        ...(r.task && { task: task(r.task, r.task_state ?? (r.stopped || "done")) }),
        pull: pullView(r),
        own: !!r.task,
        auto: r.auto,
        counts: r.counts,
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
    "/prs": data,
    "/machines": [],
    "/history": { days: [], recent: [], counts: {}, pulls: 12 },
    // The days before come with those there were.
    "/prs?rows=120": { ...data, days: [...data.days, day(4, pr(12, { state: "merged", at: daysAgo(4) }))], more: false },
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

async function open(address = all) {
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
const row = (n: number) => $(`[data-look="pulls"] [data-row="pull:acme/shop#${n}"]`);
// inGroup are the numbers of those that are open, or of a day.
const inGroup = (group: string) => [...document.querySelectorAll<HTMLElement>(`[data-pulls="${group}"] [data-row]`)].map((r) => Number(r.dataset.row!.split("#")[1]));
const groups = () => [...document.querySelectorAll<HTMLElement>("[data-pulls]")].map((g) => g.dataset.pulls);
const line = (n: number) => row(n)?.querySelector("[data-why]")?.textContent;
const older = () => $('[data-look="pulls"] [data-older]');
const pill = (state: string) => $(`[data-look="pulls"] [data-history-filter="${state}"]`);
const deed = (name: string) => $(`[data-deed="${name}"]`);
const alerts = () => document.body.textContent;
const menuOf = async (n: number) => {
  await act(async () => void row(n)!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 5, clientY: 5 })));
  await settle();
  return [...document.querySelectorAll<HTMLElement>("[data-does]")].map((b) => b.dataset.does);
};
// waiting is the number of the inbox, in the bar.
const waiting = () => Number($('[data-page="inbox"] span[aria-hidden]')?.textContent ?? 0);

test("the open ones come first, with where each is, and then those that ended by their days", async () => {
  await open();
  expect(asked.filter((p) => p.startsWith("/prs") || p.startsWith("/pulls") || p.startsWith("/work"))).toEqual(["/prs"]);
  expect(groups()).toEqual(["open", dayOf(0), dayOf(1)]);
  expect(inGroup("open")).toEqual([1, 2, 3, 8, 9, 4, 5]);
  await click($('[data-fold="pulls:robots"]'));
  expect(inGroup("open")).toEqual([1, 2, 3, 8, 9, 4, 5, 6, 7]);
  expect([inGroup(dayOf(0)), inGroup(dayOf(1))]).toEqual([[10], [11, 13]]);
  expect(line(1)).toBe("It keeps the cart.");
  expect(line(3)).toBe("You cancelled its work");
  expect(line(5)).toBe("Draft");
  expect(line(8)).toContain("round 2");
  expect(line(9)).toBe("Goes in on its own once its checks end");
  // Those that ended say what the history says of them.
  expect(row(10)?.textContent).toMatch(/To release.*PR 10.*The cart stays.*It stays\..*3 rounds · 1 h 30 min/);
  expect(row(13)?.textContent).toContain("Cancelled");
  expect([...document.querySelectorAll("[data-look=pulls] [data-history-filter]")].map((b) => b.textContent)).toEqual(["All12", "Open9", "Merged2", "Closed1"]);
});

test("the history has them in a place of its own, beside its days", async () => {
  await open("/tasks");
  expect($('[data-place="pulls"]')?.textContent).toBe("All pull requests12");
  await click($('[data-place="pulls"]'));
  await settle(20);
  expect(location.pathname + location.search).toBe(all);
  expect($('[data-place="pulls"]')?.getAttribute("aria-current")).toBeTruthy();
  expect(document.querySelector("h2")).toBeTruthy();
  expect(groups()).toHaveLength(3);
});

test("what a row says when kamar would merge it and something is missing, or it did not work out", async () => {
  const { failsOf, lineOf } = await import("./prsView");
  expect(lineOf(pr(1, { task: "a", misses: { code: "checks", detail: "failed" }, summary: "Never this" }))).toMatch(/^Not merged on its own: \S/);
  expect(lineOf(pr(1, { task: "a", misses: { code: "size", detail: "500/300" } }))).toContain("500");
  expect(lineOf(pr(1, { task: "a", misses: { code: "tests", detail: "test removed: cart_test.go: TestAdd" } }))).toBe(
    "Not merged on its own: it weakens tests: test removed: cart_test.go: TestAdd",
  );
  expect(failsOf(pr(1, { task: "a", stopped: "failed", why: "the gates still fail after 3 rounds: lint" }))).toBe("Did not work out: the checks still fail after 3 rounds: lint");
  // The error of a program is in what opens, and not in a row.
  expect(failsOf(pr(1, { task: "a", stopped: "failed", why: "the agent did not finish: exit status 137" }))).toBe("Did not work out: the agent did not finish");
  expect(failsOf(pr(1, { task: "a", stopped: "failed", why: "fork/exec /srv/x: permission denied" }))).toBe("Did not work out: it stopped on an error");
  expect(lineOf(pr(1, { task: "a", task_state: "queued" }))).toBe("In the queue, to go on");
  expect(lineOf(pr(1, { reverts: 9 }))).toBe("Undoes PR 9");
  // What went wrong is said once, and what else it lacks after it.
  const red = { task: "a", red: true, summary: "Never this" };
  expect([failsOf(pr(1, red)), lineOf(pr(1, { ...red, misses: { code: "checks", detail: "failed" } }))]).toEqual(["Checks fail on GitHub", ""]);
  expect(lineOf(pr(1, { ...red, misses: { code: "size", detail: "500/300" } }))).toContain("500");
  expect(failsOf(pr(1, { task: "a", checks: { passed: 2, of: 3 } }))).toBe("2 of 3 checks pass");
  // One at work again says so, though it was left to go in on its own.
  expect(lineOf(pr(1, { task: "a", auto: "user", task_state: "running", phase: "review", round: 2 }))).toContain("round 2");
  expect(lineOf(pr(1, { stayed: "moved", summary: "Never this" }))).toBe("Another commit came since you asked to merge it");
  expect(lineOf(pr(1, { stayed: "conflicts", misses: { code: "review" } }))).toBe("It did not go in: it had conflicts with its base");
  expect(lineOf(pr(1, { stayed: "behind", marked: true, misses: { code: "review" } }))).toBe("Goes in on its own once it is up to date with its base");
});

test("a row says its repository where its project has several, with its owner where two have the same name", async () => {
  const repo = (id: string) => $(`[data-row="pull:${id}"] [data-repo]`);
  await open();
  expect(repo("acme/shop#4")).toBeNull();
  await act(async () => root!.unmount());
  box.remove();
  localStorage.clear();
  answers["/frame"] = { ...frame, projects: [{ name: "shop", repos: ["acme/shop", "acme/api", "studio/api"], running: 1 }] };
  const data = page();
  answers["/prs"] = { ...data, open: [...data.open, pr(70, { pull: "acme/api#70", repo: "acme/api" })], repos: ["acme/shop", "acme/api"] };
  await open();
  expect([repo("acme/shop#4")?.textContent, repo("acme/shop#4")?.title]).toEqual(["shop", "acme/shop"]);
  expect(repo("acme/api#70")?.textContent).toBe("acme/api");
});

test("the list of pull requests, and one opened in it, are no visit to the days", async () => {
  await open();
  await click(row(4));
  await key("j");
  expect(localStorage.getItem("kamar.history.seen")).toBeNull();
  await key("Escape");
  await click($('[data-page="history"]'));
  expect($('[data-look="pulls"]')).toBeNull();
  expect(localStorage.getItem("kamar.history.seen")).not.toBeNull();
});

test("J and K go through the whole list as it is seen, and closing goes back to it", async () => {
  await open();
  await click(row(3));
  expect(location.pathname + location.search).toBe(beside("t3"));
  expect(row(3)?.getAttribute("aria-current")).toBe("true");
  await key("j");
  expect(panel()?.dataset.work).toBe("t8");
  await key("k");
  await key("k");
  expect(panel()?.dataset.work).toBe("t2");
  await key("Escape");
  expect(panel()).toBeNull();
  expect(location.pathname + location.search).toBe(all);
  // What is folded is passed over, both the robots' and a day.
  await click(row(5));
  await click($(`[data-pulls="${dayOf(0)}"] button`));
  expect(inGroup(dayOf(0))).toEqual([]);
  await key("j");
  expect(panel()?.dataset.work).toBe("acme/shop/11");
});

test("the links of before open their pull request here, also one that is not in the list", async () => {
  await open("/pulls/acme/shop/1?tab=changes");
  expect(location.pathname + location.search).toBe(beside("acme/shop/1") + "&tab=changes");
  expect(row(1)?.getAttribute("aria-current")).toBe("true");
  await act(async () => (await import("~/router")).navigate("/pulls/acme/old/70"));
  await settle(20);
  expect(panel()?.textContent).toContain("An old one");
  expect(inGroup("open")).toHaveLength(7);
});

test("a draft is merged with one press, which shows at once, in the list and in the inbox", async () => {
  let go = () => {};
  held = new Promise((done) => (go = done));
  await open(beside("t1"));
  await click(deed("merge"));
  expect(sent).toEqual([{ path: "/pulls/acme/shop/1/act", body: { action: "land", method: "squash", sha: "abc" } }]);
  expect(inGroup("open")).not.toContain(1);
  expect(inGroup(dayOf(0))).toEqual([1, 10]);
  expect([pill("open"), pill("merged")].map((b) => b?.textContent)).toEqual(["Open8", "Merged3"]);
  expect(waiting()).toBe(2);
  await act(async () => go());
  await settle(20);
  expect(panel()).toBeNull();
});

test("one whose checks run is left to go in on its own", async () => {
  reply = () => Response.json({ done: "waits" });
  answers["/work/t1"] = { ...(answers["/work/t1"] as object) };
  await open(beside("t1"));
  asked = [];
  delete answers["/prs"];
  delete answers["/work/t1"];
  await click(deed("merge"));
  await settle(20);
  expect(waiting()).toBe(2);
  expect(line(1)).toBe("Goes in on its own once its checks end");
  expect(panel()?.dataset.work).toBe("t1");
  expect(deed("hold")).toBeTruthy();
  reply = () => Response.json({});
  await click(deed("hold"));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "hold" });
  expect(line(1)).toBe("It keeps the cart.");
  expect(waiting()).toBe(3);
});

test("one that goes in on its own is held back from its menu too", async () => {
  await open();
  reply = () => Response.json({});
  delete answers["/prs"];
  expect(await menuOf(9)).toContain("hold");
  await click($('[data-does="hold"]'));
  await settle(20);
  expect(sent.at(-1)).toEqual({ path: "/pulls/acme/shop/9/act", body: { action: "hold" } });
  expect(line(9)).toBeUndefined();
  expect(waiting()).toBe(4);
  expect(await menuOf(9)).toContain("merge");
});

test("a merge kamar cannot do goes back with the reason", async () => {
  reply = () => Response.json({ error: "conflicts", code: "conflicts" }, { status: 409 });
  await open(beside("t1"));
  await click(deed("merge"));
  await settle(20);
  expect([inGroup("open")[0], inGroup(dayOf(0))]).toEqual([1, [10]]);
  expect(waiting()).toBe(3);
  expect(alerts()).toContain("It has conflicts with its base");
});

test("the menu has only what can be done, and asks before a merge with a high risk", async () => {
  await open();
  expect(await menuOf(8)).toEqual(["github", "link"]);
  expect(await menuOf(9)).toEqual(["hold", "github", "link"]);
  expect(await menuOf(10)).toEqual(["github", "link"]);
  expect(await menuOf(2)).toEqual(["merge", "github", "link"]);
  await click($('[data-does="merge"]'));
  expect(sent).toEqual([]);
  expect($("[data-confirm]")).toBeTruthy();
  await click(deed("sure"));
  await settle(20);
  expect(sent[0].body).toEqual({ action: "land", method: "squash", sha: "abc", sure: true });
  expect($("[data-confirm]")).toBeNull();
  expect(inGroup("open")).not.toContain(2);
});

test("a check in red only GitHub knows of is asked about too, and nothing changes", async () => {
  reply = () => Response.json({ error: "sure", code: "sure", red: ["e2e"], high: false }, { status: 409 });
  await open();
  await menuOf(4);
  await click($('[data-does="merge"]'));
  await settle(20);
  expect($("[data-confirm]")?.textContent).toContain("e2e");
  expect(inGroup("open")).toContain(4);
});

test("a row in red shows nothing until kamar says which, and asks", async () => {
  const data = page();
  the(data, 4).red = true;
  answers["/prs"] = data;
  let go = () => {};
  held = new Promise((done) => (go = done));
  reply = () => Response.json({ error: "sure", code: "sure", red: ["e2e"], high: true }, { status: 409 });
  await open();
  expect(line(4)).toBe("Checks fail on GitHub");
  await menuOf(4);
  await click($('[data-does="merge"]'));
  expect(inGroup("open")).toContain(4);
  await act(async () => go());
  await settle(20);
  expect($("[data-confirm]")?.textContent).toContain("e2e");
});

test("a conversation that did not come says so in the words of the app, and then as GitHub did", async () => {
  const fetched = globalThis.fetch;
  const path = "/pulls/acme/shop/4/activity";
  let down = true;
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) =>
    url === "/api" + path && down ? Response.json({ error: "github: reading acme/shop#4: 404" }, { status: 502 }) : fetched(url, init),
  );
  await open(beside("acme/shop/4"));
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
  await open(beside("acme/shop/4"));
  await settle(20);
  expect($("[data-github]")?.textContent).toContain("build");
  expect($("[data-github]")?.textContent).toContain("conflicts");
  await click($('[data-work-tab="talk"]'));
  expect($("[data-talk]")?.textContent).toContain("Looks fine");
  await type($("[data-talk] textarea"), "One thing");
  await key("Escape");
  await click(panel()?.querySelector('[aria-label="Close"]') ?? row(5));
  await click(row(4));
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
  await open(beside("t1"));
  await settle(20);
  await click($('[data-work-tab="talk"]'));
  expect($('[data-talk-does="comment"]')).toBeTruthy();
  expect($('[data-talk-does="approve"]')).toBeNull();
  expect($('[data-talk-does="changes"]')).toBeNull();
  expect(deed("changes")).toBeTruthy();
});

test("the user's own, and one that undoes another, are theirs to review and not someone else's", async () => {
  const data = page();
  const [mine, undoes] = [pr(20, { mine: true }), pr(21, { reverts: 10 })];
  data.open.push(mine, undoes);
  answers["/prs"] = data;
  answers["/work/acme/shop/20"] = { pull: pullView(mine), own: true, counts: true };
  answers["/work/acme/shop/21"] = { pull: pullView(undoes), counts: true };
  await open();
  for (const n of [20, 21]) {
    await click(row(n));
    await settle(20);
    expect(panel()?.dataset.work).toBe("acme/shop/" + n);
    expect(panel()?.textContent).toContain("PR to review");
    expect(panel()?.textContent).not.toContain("Someone else");
  }
  await click(row(4));
  await settle(20);
  expect(panel()?.textContent).toContain("Someone else's PR");
});

test("the ones before come with their days, and one that failed is asked for again", async () => {
  const more = answers["/prs?rows=120"] as Prs;
  answers["/prs?rows=120"] = { ...more, more: true };
  await open();
  expect($("[data-pulls]:last-of-type")?.textContent).toContain("Yesterday2");
  await click(older());
  await settle(20);
  expect([inGroup("open").length, groups()]).toEqual([7, ["open", dayOf(0), dayOf(1), dayOf(4)]]);
  expect(inGroup(dayOf(4))).toEqual([12]);

  const fetched = globalThis.fetch;
  let down = true;
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    if (url !== "/api/prs?rows=240" || !down) return fetched(url, init);
    return Response.json({ error: "GitHub is down" }, { status: 502 });
  });
  await click(older());
  await settle(20);
  // Those there were stay while the others come, and when they do not.
  expect(older()?.textContent).toContain("Try again");
  expect(inGroup(dayOf(4))).toEqual([12]);
  down = false;
  answers["/prs?rows=240"] = { ...more, days: [...more.days, day(5, pr(14, { state: "merged", at: daysAgo(5) }))] };
  await click(older());
  await settle(20);
  expect(inGroup(dayOf(5))).toEqual([14]);
  expect(older()).toBeNull();
});

test("the ones before come as they come into sight, and as J reaches the last", async () => {
  await open(beside("acme/shop/10"));
  expect(asked).not.toContain("/prs?rows=120");
  await key("j");
  await settle(20);
  expect(asked).toContain("/prs?rows=120");
  await key("j");
  await key("j");
  expect(panel()?.dataset.work).toBe("acme/shop/12");
  await act(async () => root!.unmount());
  box.remove();
  asked = [];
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
  await open();
  expect(asked).toContain("/prs?rows=120");
});

test("each state, project and person asks for its own, and stays in the address", async () => {
  answers["/prs?state=closed"] = { ...page(), open: [], days: [day(1, pr(13, { state: "closed", at: daysAgo(1) }))], more: false };
  answers["/prs?state=closed&author=luis"] = { ...page(), counts: { open: 0, merged: 0, closed: 0 }, open: [], days: [], more: false };
  answers["/frame"] = { ...frame, projects: [...frame.projects, { name: "blog", repos: ["acme/blog", "acme/press"], running: 0 }] };
  answers["/prs?project=blog"] = answers["/prs?q=cart"] = { ...page(), open: [pr(4)], days: [], more: false };
  await open();
  await click(pill("closed"));
  await settle(20);
  expect(location.search).toBe("?pulls=closed");
  expect([groups(), pill("closed")?.getAttribute("aria-pressed")]).toEqual([[dayOf(1)], "true"]);
  const pick = async (label: string, value: string) => {
    const field = $(`[data-look="pulls"] select[aria-label="${label}"]`) as HTMLSelectElement;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value")!.set!.call(field, value);
      field.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await settle(20);
    return field;
  };
  const field = await pick("Author", "luis");
  // A robot goes by its name.
  expect([...field.options].map((o) => o.textContent)).toEqual(["Everyone", "ana", "luis", "renovate"]);
  expect(location.search).toBe("?pulls=closed&author=luis");
  expect($('[data-look="pulls"]')?.textContent).toContain("No pull request passes the filter");
  await click($('[data-place="pulls"]'));
  await pick("Project", "blog");
  expect(location.search).toBe("?pulls=all&project=blog");
  expect(inGroup("open")).toEqual([4]);
  // Only a project with several repositories asks for one.
  expect($('[data-look="pulls"] select[aria-label="Repository"]')).toBeTruthy();
  await click($('[data-place="pulls"]'));
  expect($('[data-look="pulls"] select[aria-label="Repository"]')).toBeNull();
  await type($("header input"), "cart");
  await settle(600);
  expect(location.search).toBe("?pulls=all&q=cart");
  expect(asked).toContain("/prs?q=cart");
});

test("with a project chosen in the bar only its own are asked for, and no other can be chosen", async () => {
  localStorage.setItem("kamar.project", "shop");
  answers["/prs?project=shop"] = page();
  await open();
  expect(inGroup("open")).toHaveLength(7);
  expect(asked).not.toContain("/prs");
  expect($('[data-look="pulls"] select[aria-label="Project"]')).toBeNull();
});

test("one that does not come says why, and is asked for again", async () => {
  const fetched = globalThis.fetch;
  let down = true;
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) =>
    url === "/api/prs" && down ? Response.json({ error: "kamar is starting" }, { status: 503 }) : fetched(url, init),
  );
  await open();
  const said = $('[data-look="pulls"] [role="alert"]');
  expect(said?.textContent).toContain("kamar is starting");
  down = false;
  await click(said?.querySelector("button"));
  await settle(20);
  expect(inGroup("open")).toHaveLength(7);
});

test("a phone has them in a page of their own, with the way back and the filter in its top", async () => {
  phone = true;
  answers["/prs?q=cart"] = { ...page(), open: [pr(4)], days: [], more: false };
  await open("/tasks");
  await click($('[data-place="pulls"]'));
  await settle(20);
  expect($("header")?.textContent).toContain("All pull requests");
  expect($("[data-place]")).toBeNull();
  // Where one is stays, and what it does is in what opens.
  expect([line(1), line(3)]).toEqual([undefined, "You cancelled its work"]);
  // One that merged and is not out yet says so in words, with what it took.
  expect(row(10)?.querySelector("[data-meta]")?.textContent).toMatch(/^To release · PR 10 · 3 rounds · 1 h 30 min · /);
  await click($("header [data-filter-button]"));
  await type($("[data-filter] input"), "cart");
  await settle(600);
  expect(location.search).toBe("?pulls=all&q=cart");
  await click($("[data-unfilter]"));
  await settle(20);
  expect(location.search).toBe("?pulls=all");
  await click($("header a"));
  await settle(20);
  expect(location.pathname + location.search).toBe("/tasks");
});

const menuOfPanel = async () => {
  await click(panel()!.querySelector('header [aria-haspopup="menu"]'));
  return [...document.querySelectorAll<HTMLElement>("[data-does]")].map((b) => b.dataset.does);
};

test("the menu of a work closes its pull request, which comes back when kamar cannot", async () => {
  await open(beside("acme/shop/4"));
  expect(await menuOfPanel()).toEqual(["github", "link", "close"]);
  reply = () => Response.json({ error: "GitHub is down" }, { status: 502 });
  await click($('[data-does="close"]'));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "close" });
  expect(inGroup("open")).toContain(4);
  expect(alerts()).toContain("GitHub is down");
  reply = () => Response.json({});
  delete answers["/prs"];
  delete answers["/frame"];
  await menuOfPanel();
  await click($('[data-does="close"]'));
  await settle(20);
  expect(inGroup("open")).not.toContain(4);
  expect([inGroup(dayOf(0)), pill("closed")?.textContent]).toEqual([[4, 10], "Closed2"]);
  expect(waiting()).toBe(2);
});

test("one closed can be opened again, and one that went in on its own can be undone", async () => {
  await open(beside("acme/old/70"));
  expect(await menuOfPanel()).toEqual(["github", "reopen"]);
  await click($('[data-does="reopen"]'));
  expect(sent.at(-1)).toEqual({ path: "/pulls/acme/old/70/act", body: { action: "reopen" } });
  const alone = answers["/work/acme/shop/10"] as { pull: object };
  answers["/work/acme/shop/10"] = { ...alone, pull: { ...alone.pull, merged_alone: true } };
  await act(async () => (await import("~/router")).navigate(beside("acme/shop/10")));
  await settle(20);
  expect(await menuOfPanel()).toContain("revert");
  await click($('[data-does="revert"]'));
  expect(sent.at(-1)?.path).toBe("/pulls/acme/shop/10/revert");
});

test("undoing one shows at once in its row and beside it, cannot be done twice, and goes back when kamar cannot", async () => {
  const alone = answers["/work/acme/shop/10"] as { pull: object };
  answers["/work/acme/shop/10"] = { ...alone, pull: { ...alone.pull, merged_alone: true } };
  await open(beside("acme/shop/10"));
  let free = () => {};
  held = new Promise<void>((done) => (free = done));
  reply = refused;
  await menuOfPanel();
  await click($('[data-does="revert"]'));
  expect(line(10)).toBe("kamar is undoing it");
  expect($("[data-undone]")?.textContent).toBe("kamar is undoing it");
  expect(await menuOfPanel()).not.toContain("revert");
  await act(async () => free());
  await settle(20);
  expect(document.body.textContent).toContain("GitHub is down");
  expect(line(10)).toBeUndefined();
  expect($("[data-undone]")).toBeNull();
});

test.each(["takes it", "cannot"])("undoing one of the days before shows in its row at once, and what comes of it when kamar %s", async (then) => {
  const old = pr(12, { state: "merged", alone: true, ships: "production", at: daysAgo(4) });
  const more = answers["/prs?rows=120"] as Prs;
  const withOld = (r: PrRow) => ({ ...more, days: [...more.days.slice(0, 2), day(4, r)] });
  answers["/prs?rows=120"] = withOld(old);
  answers["/work/acme/shop/12"] = { pull: { ...pullView(old), merged_alone: true } };
  await open();
  await click(older());
  await settle(20);
  await click(row(12));
  await settle(20);
  let free = () => {};
  held = new Promise<void>((done) => (free = done));
  reply = then === "cannot" ? refused : () => Response.json({ number: 90 });
  await menuOfPanel();
  await click($('[data-does="revert"]'));
  expect(sent.at(-1)?.path).toBe("/pulls/acme/shop/12/revert");
  expect(line(12)).toBe("kamar is undoing it");
  if (then !== "cannot") answers["/prs?rows=120"] = withOld({ ...old, reverted_by: 90 });
  await act(async () => free());
  await settle(400);
  expect(line(12)).toBe(then === "cannot" ? undefined : "PR 90 undoes it");
  expect(inGroup(dayOf(4))).toEqual([12]);
});

test("one that another undoes says which, whether that one went in or not", async () => {
  const data = page();
  data.days[0].rows[0].reverted_by = 12;
  answers["/prs"] = data;
  await open();
  expect(line(10)).toBe("PR 12 undoes it");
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
  const data = page();
  the(data, 4).stayed = stayed;
  answers["/prs"] = data;
  answers["/work/acme/shop/4"] = { ...(answers["/work/acme/shop/4"] as object), stayed };
  await open(beside("acme/shop/4"));
  expect(line(4)).toContain(says);
  expect($("[data-foot]")?.textContent).toContain(says);
  still();
  reply = () => Response.json({ done: "waits" });
  await click(deed("merge"));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "land", method: "squash", sha: "abc" });
  expect(line(4)).toBe("Goes in on its own once its checks end");
  expect($("[data-foot]")?.textContent).not.toContain(says);
});

test("one that waits for its turn says behind which one, and goes next once asked for", async () => {
  const waits_turn = { base: "main", behind: 7, turn: 5 };
  const data = page();
  Object.assign(the(data, 1), { waits_turn, counts: undefined });
  answers["/prs"] = data;
  const work = answers["/work/t1"] as { pull: object };
  answers["/work/t1"] = { ...work, counts: undefined, pull: { ...work.pull, waits_turn } };
  await open(beside("t1"));
  still();
  const says = "It conflicts with main: kamar has its agent bring it up to date in its turn, behind PR 7";
  expect(line(1)).toBe("Behind PR 7 to catch up with main");
  expect(row(1)?.querySelector<HTMLElement>("[data-line]")?.title).toBe(says);
  expect($("[data-foot]")?.textContent).toContain(says);
  expect(deed("merge")?.textContent).toBe("Merge");
  const before = waiting();

  reply = () => Response.json({ done: "next" });
  await click(deed("merge"));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "land", method: "squash", sha: "abc" });
  expect(document.body.textContent).toContain("It goes next once the round under way ends, and in on its own once it is ready");
  expect(line(1)).toBe("Behind PR 7 to catch up with main");
  expect($("[data-foot]")?.textContent).toContain(says + ". Then it goes in on its own");
  expect(waiting()).toBe(before);
  // One that goes in on its own already can still be put next.
  expect(deed("merge")?.textContent).toBe("Put it next");
  expect(await menuOf(1)).toEqual(expect.arrayContaining(["merge", "hold"]));
  await key("Escape");

  reply = () => Response.json({});
  await click(deed("hold"));
  await settle(20);
  expect(line(1)).toBe("Behind PR 7 to catch up with main");
  expect($("[data-foot]")?.textContent).not.toContain("on its own");
  expect(waiting()).toBe(before);

  // With a check that failed it goes next, and not in on its own.
  reply = () => Response.json({ done: "first" });
  await click(deed("merge"));
  await settle(20);
  expect(document.body.textContent).toContain("It goes next, and then waits for you: a check failed, so it does not go in on its own");
  expect(line(1)).toBe("Behind PR 7 to catch up with main");
  expect(deed("merge")?.textContent).toBe("Merge");
  expect(waiting()).toBe(before);
});

test("one that waits for its turn says why what the user asked of it is off, and goes next in red once they say yes", async () => {
  const waits_turn = { base: "main", behind: 7, turn: 5 };
  const data = page();
  Object.assign(the(data, 1), { waits_turn, counts: undefined, stayed: "checks" });
  answers["/prs"] = data;
  const work = answers["/work/t1"] as { pull: object };
  answers["/work/t1"] = { ...work, counts: undefined, stayed: "checks", pull: { ...work.pull, waits_turn } };
  await open(beside("t1"));
  still();
  const says = "It did not go in: a check failed. It conflicts with main: kamar has its agent bring it up to date in its turn, behind PR 7";
  expect(line(1)).toBe("It did not go in: a check failed · Behind PR 7 to catch up with main");
  expect(row(1)?.querySelector<HTMLElement>("[data-line]")?.title).toBe(says);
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
  const { lineOf } = await import("./prsView");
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
  const data = page();
  Object.assign(the(data, 1), kept);
  answers["/prs"] = data;
  answers["/work/t1"] = { ...(answers["/work/t1"] as object), ...kept };
  await open(beside("t1"));
  still();
  expect(line(1)).toBe(says);
  expect($("[data-foot]")?.textContent).toContain(says);
  expect(deed("merge")).toBeTruthy();
  expect(await menuOf(1)).toContain("merge");
  await key("Escape");
  const before = waiting();

  reply = refused;
  await click(deed("hold"));
  await settle(20);
  expect($("[data-foot]")?.textContent).toContain(says);
  expect(line(1)).toBe(says);

  reply = () => Response.json({});
  await click(deed("hold"));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "hold" });
  expect(deed("hold")).toBeFalsy();
  expect(deed("merge")).toBeTruthy();
  expect($("[data-foot]")?.textContent).not.toContain("on its own");
  expect(line(1)).not.toContain("on its own");
  expect(waiting()).toBe(before);
});

test("what kamar refuses to undo, open again, hold back or approve goes back with the reason", async () => {
  reply = refused;
  await open(beside("t9"));
  await click(deed("hold"));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "hold" });
  expect(line(9)).toBe("Goes in on its own once its checks end");
  expect(deed("hold")).toBeTruthy();
  expect(waiting()).toBe(3);

  const go = async (work: string) => {
    await act(async () => (await import("~/router")).navigate(beside(work)));
    await settle(20);
  };
  await go("acme/old/70");
  await menuOfPanel();
  await click($('[data-does="reopen"]'));
  await settle(20);
  expect(sent.at(-1)?.body).toEqual({ action: "reopen" });
  expect(await menuOfPanel()).toContain("reopen");
  expect(waiting()).toBe(3);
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
  ["a filter", "", "/prs?q=pull"],
  ["a filter and a project", "shop", "/prs?q=pull&project=shop"],
])("the number of the inbox has only those that wait, with %s", async (_, project, path) => {
  localStorage.setItem("kamar.project", project);
  const data = page();
  const closed = [pr(50, { state: "closed", at: daysAgo(4) }), pr(51, { state: "closed", draft: true, at: daysAgo(4) })];
  answers[path] = { ...data, days: [...data.days, day(4, ...closed)] };
  delete answers["/prs"];
  await open(all + "&q=pull");
  still();
  const pressed = async (n: number, does: string) => {
    await menuOf(n);
    await click($(`[data-does="${does}"]`));
    await settle(20);
    return waiting();
  };
  expect(await pressed(5, "merge")).toBe(3);
  await click($('[data-fold="pulls:robots"]'));
  expect(await pressed(6, "merge")).toBe(3);
  expect(await pressed(4, "merge")).toBe(2);
  const { hold, reopen } = await import("./land");
  const on = (n: number) => ({ pull: "acme/shop#" + n, title: "" });
  await act(async () => void (await hold(on(9))));
  expect(waiting()).toBe(3);
  await act(async () => void (await reopen(on(50))));
  expect(waiting()).toBe(4);
  // One that was a draft of somebody else is one again, and waits for nobody.
  await act(async () => void (await reopen(on(51))));
  expect(waiting()).toBe(4);
  expect(inGroup("open").slice(0, 2)).toEqual([51, 50]);
  expect(line(51)).toBe("Draft");
});

test("a pull request open outside its list is counted by what its work says", async () => {
  const old = answers["/work/acme/old/70"] as object;
  answers["/work/acme/old/70"] = { ...old, counts: true };
  await open(beside("acme/old/70"));
  still();
  reply = () => Response.json({});
  await menuOfPanel();
  await click($('[data-does="reopen"]'));
  await settle(20);
  expect(waiting()).toBe(4);
  await menuOfPanel();
  await click($('[data-does="close"]'));
  await settle(20);
  expect(waiting()).toBe(3);
});

test("where kamar briefs none on its own, or could not, it is asked to", async () => {
  const asks = (status: string, more = {}) => {
    const four = answers["/work/acme/shop/4"] as { pull: object };
    answers["/work/acme/shop/4"] = { ...four, pull: { ...four.pull, brief_status: status, ...more } };
  };
  const brief = () => $("[data-brief]");
  asks("ask");
  await open(beside("acme/shop/4"));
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
  await open(beside("acme/shop/4"));
  expect($("[data-brief]")).toBeTruthy();
  expect(panel()?.textContent).not.toContain("on its own.");
  await click(row(1));
  await settle(20);
  expect($("[data-brief]")).toBeNull();
});

test("another pull request with the same files opens in this list", async () => {
  const four = answers["/work/acme/shop/4"] as { pull: object };
  answers["/work/acme/shop/4"] = { ...four, pull: { ...four.pull, overlaps_with: [5] } };
  await open(beside("acme/shop/4"));
  await click([...panel()!.querySelectorAll("a")].find((a) => a.getAttribute("href")?.includes("acme/shop/5")));
  expect(location.pathname + location.search).toBe(beside("acme/shop/5"));
  expect(row(5)?.getAttribute("aria-current")).toBe("true");
});

test("J and K do nothing while the user types over the pull requests", async () => {
  await open(beside("acme/shop/4"));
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
