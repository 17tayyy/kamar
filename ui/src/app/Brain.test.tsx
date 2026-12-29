import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { BrainCard, BrainDay, BrainPage, BrainRow, NoteWhole } from "~/data/brainPage";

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
// Today is Thursday, the 24th of December.
const today = "2026-12-24";
const row = (name: string, day: string | undefined, more: Partial<BrainRow> = {}): BrainRow => ({
  path: `projects/shop/${name}.md`,
  shelf: "shop",
  place: "project",
  project: "shop",
  title: "About " + name,
  says: `What ${name} says.`,
  kind: "pitfall",
  used: 0,
  ...(day ? { day, at: day + "T10:00:00Z" } : { before: true }),
  ...more,
});
const day = (rows: BrainRow[], notes = rows.length): BrainDay => ({ day: rows[0].day, before: rows[0].before, notes, rows });
const kinds = (pitfall: number, decision: number, preference: number, other: number) => ({ pitfall, decision, preference, other });
const cards: BrainCard[] = [
  { place: "me", notes: 2, kinds: kinds(0, 0, 2, 0), about: ["Texts", "Screens"] },
  { place: "project", project: "shop", notes: 6, kinds: kinds(3, 2, 0, 1), about: ["Prices", "The cart"] },
  { place: "others", notes: 1, kinds: kinds(1, 0, 0, 0) },
];
const page = (days: BrainDay[], more: Partial<BrainPage> = {}): BrainPage => ({
  today,
  learns: true,
  notes: 9,
  used: 14,
  since: "2026-12-03",
  cards,
  kinds: kinds(4, 2, 2, 1),
  days,
  ...more,
});
const limit = row("limit", "2026-12-24", { used: 3 });
const coupons = row("coupons", "2026-12-24", { kind: "decision" });
const short = row("short", "2026-12-23", { path: "me/short.md", place: "me", project: undefined, shelf: "me", kind: "preference", used: 1 });
const monday = row("monday", "2026-12-21", { kind: "other" });
const sunday = row("sunday", "2026-12-20", { path: "projects/gone/sunday.md", place: "others", project: undefined, shelf: "gone" });
const first = () => page([day([limit, coupons]), day([short]), day([monday]), day([sunday])], { next: "0.5.5.x" });
const older = () => page([day([row("early", "2026-12-02")]), day([row("november", "2026-11-30")]), day([row("last-year", "2025-12-30")]), day([row("connected", undefined)])]);

const note = (r: BrainRow, more: Partial<NoteWhole> = {}): NoteWhole => ({
  ...r,
  name: r.path.replace(/^.*\/|\.md$/g, ""),
  file: r.path.replace(/^.*\//, ""),
  body: `**Only** 100 an hour. See [[short]].`,
  content: "---\nname: x\n---\n\nThe file whole",
  given: { to: "repos", repos: [{ repo: "acme/shop", project: "shop", start: true }], start: true, files: ["store/read.ts"] },
  tasks: [],
  said: { helped: 0, unused: 0, confused: 0, repeated: 0 },
  reads: {},
  changes: [{ seq: 12, at: r.at || "2026-12-01T10:00:00Z", day: r.day || "", what: "created", by: "reviewer", by_kamar: true, path: r.path }],
  around: [],
  ...more,
});
const task = (id: string) => ({
  task: { id, state: "done", task: "Job " + id, asked: "", repo: "acme/shop", source: "", created: "", wants_pr: true, can_go_on: true, pr_state: "merged" },
});
const usedBy = [
  { task: "t1", title: "Job t1", state: "running" as const, running: true },
  { task: "t2", title: "Job t2", state: "done" as const, said: "helped" as const, at: "2026-12-23T10:00:00Z" },
  { task: "t3", title: "Job t3", state: "done" as const, said: "confused" as const, why: "It is 200 now", at: "2026-12-22T10:00:00Z" },
  { task: "t4", title: "Job t4", state: "done" as const, said: "unused" as const, repeated: true, repeated_why: "Mind the limit", at: "2026-12-21T10:00:00Z" },
  { task: "t5", gone: true, at: "2026-12-20T10:00:00Z" },
  { task: "t6", title: "Job t6", state: "failed" as const, at: "2026-12-19T10:00:00Z" },
];

let asked: string[] = [];
let answers: Record<string, unknown> = {};
let told: ((e: { data: string }) => void)[] = [];
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

const noteAt = (ref: string) => "/brain/note?ref=" + encodeURIComponent(ref);

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  [asked, told, phone] = [[], [], false];
  answers = {
    "/me": {},
    "/frame": frame,
    "/machines": [],
    "/brain": first(),
    "/brain?after=0.5.5.x": older(),
    [noteAt(limit.path)]: note(limit, {
      origin: { from: "task", task: "t2", title: "Job t2", state: "done", day: "2026-12-24" },
      tasks: usedBy,
      used: 6,
      reads: { file: 2, prompt: 3 },
    }),
    [noteAt(coupons.path)]: note(coupons, { origin: { from: "pull", pull: "acme/shop#209", by: "kamar", title: "Coupons add up", day: "2026-12-24" } }),
    [noteAt(short.path)]: note(short, { body: "Short.", origin: { from: "computer", machine: "desk", day: "2026-12-23" } }),
    [noteAt("short")]: note(short, { body: "Short.", origin: { from: "computer", machine: "desk", day: "2026-12-23" } }),
    [noteAt(monday.path)]: note(monday),
    ...Object.fromEntries(["t1", "t2", "t3"].map((id) => ["/work/" + id, task(id)])),
    "/work/acme/shop/209": {
      pull: { pull: "acme/shop#209", number: 209, title: "Coupons add up", author: "ana", state: "merged", created: "", files: 1, additions: 1, deletions: 0, files_touched: [] },
    },
    "/board": { ideas: [], issues: [], working: [], waiting: [], ended: [], github: { state: "ok" }, linear: { state: "none" } },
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
    if (init?.method === "POST") return Response.json({});
    asked.push(path);
    const answer = answers[path];
    if (!answer && path.startsWith("/brain/note")) return Response.json({ error: "the brain has had no such note" }, { status: 404 });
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
  localStorage.clear();
});

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open(address = "/brain") {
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
const at = () => decodeURIComponent(location.pathname + location.search);
const panel = () => $('[data-panel="work"]');
const click = async (el: Element | null | undefined) => {
  await act(async () => (el as HTMLElement).click());
  await settle(10);
};
const key = async (k: string) => {
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  await settle(10);
};
const type = async (words: string) => {
  const field = $("[data-brain-search]") as HTMLInputElement;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(field, words);
    field.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settle(290);
};
const rowOf = (r: BrainRow) => $(`[data-row="${r.path}"]`);
const rows = () => all("[data-row]").map((r) => r.dataset.row!.replace(/^.*\/|\.md$/g, ""));
const groups = () => all("[data-group] h2").map((h) => h.textContent);

test("the page comes whole with one request, with its cards, its filter and its notes by day", async () => {
  await open();
  expect(asked.filter((p) => p.startsWith("/brain"))).toEqual(["/brain"]);
  const count = $("[data-brain-count]")!;
  expect(count.textContent).toBe("9 notes · used 14 times");
  expect(count.title).toContain("December 3, 2026");
  expect(all("[data-card]").map((c) => c.dataset.card)).toEqual(["me", "shop", "other"]);
  const shop = $('[data-card="shop"]')!;
  expect(shop.textContent).toContain("6Prices, The cart");
  expect(shop.querySelector<HTMLElement>("[data-kinds]")!.title).toBe("Watch out: 3\nDecisions: 2\nHow it works: 1");
  expect(shop.querySelectorAll("[data-kinds] i")).toHaveLength(3);
  expect(all("[data-brain-kind]").map((b) => b.textContent)).toEqual(["All9", "Watch out4", "Decisions2", "How you like it2", "How it works1"]);
  // The last group shown may have more days to come, so it does not say how many it has.
  expect(groups()).toEqual(["Today2", "Yesterday1", "This week1", "Last week"]);
  expect(rowOf(limit)!.textContent).toContain("Watch outAbout limitWhat limit says.");
  expect(rowOf(limit)!.querySelector<HTMLElement>("[data-used]")!.title).toBe("3 pieces of work had it");
  // One that no work has had says no 0.
  expect(rowOf(coupons)!.querySelector("[data-used]")).toBeNull();
  expect($("[data-brain-changes]")!.getAttribute("aria-pressed")).toBe("false");
  expect($("[data-brain-health]")!.getAttribute("href")).toBe("/brain?view=health");
  // The name of a file is not said in the page.
  expect($("[data-brain]")!.textContent).not.toContain(".md");
});

test("more notes come on going down, by months and those of before at the end", async () => {
  await open();
  await click($("[data-older]"));
  expect(asked).toContain("/brain?after=0.5.5.x");
  expect(groups()).toEqual(["Today2", "Yesterday1", "This week1", "Last week1", "December1", "November1", "December 20251", "Before1"]);
  expect($("[data-older]")).toBeNull();
});

test("a thousand notes come fifty at a time, each once, and J brings the next ones", async () => {
  const many = Array.from({ length: 1000 }, (_, i) => row("n" + i, i < 500 ? today : "2026-12-23"));
  const from = (n: number) => {
    // The first of each fifty was already in those before, as when one comes in meanwhile.
    const some = many.slice(Math.max(0, n - 1), n + 50);
    const days = [today, "2026-12-23"].flatMap((d) => {
      const of = some.filter((r) => r.day === d);
      return of.length ? [day(of, 500)] : [];
    });
    return page(days, { notes: 1000, next: n + 50 < 1000 ? String(n + 50) : undefined });
  };
  answers["/brain"] = from(0);
  for (let n = 50; n < 1000; n += 50) answers["/brain?after=" + n] = from(n);
  await open("/brain?work=note:" + many[47].path);
  expect(rows()).toHaveLength(50);
  expect(groups()).toEqual(["Today500"]);
  // Of all there are, not of those brought so far.
  expect($("[data-panel=work]")!.textContent).toContain("48 of 1000");
  await key("j");
  await settle(30);
  expect(rows()).toHaveLength(100);
  await key("Escape");
  for (let n = 100; n < 1000; n += 50) await click($("[data-older]"));
  expect(rows()).toEqual(many.map((_, i) => "n" + i));
  expect(groups()).toEqual(["Today500", "Yesterday500"]);
  expect(asked.filter((p) => p.startsWith("/brain?"))).toHaveLength(19);
}, 20_000);

test("a card pressed leaves only its notes, and pressed again all of them", async () => {
  answers["/brain?card=shop"] = page([day([limit, coupons])], { notes: 6 });
  answers["/brain?card=others"] = page([day([sunday])], { notes: 1 });
  await open();
  await click($('[data-card="shop"]'));
  expect(at()).toBe("/brain?about=shop");
  expect(rows()).toEqual(["limit", "coupons"]);
  expect($('[data-card="shop"]')!.getAttribute("aria-pressed")).toBe("true");
  await click($('[data-card="other"]'));
  expect(at()).toBe("/brain?about=other");
  expect(rows()).toEqual(["sunday"]);
  await click($('[data-card="other"]'));
  expect(at()).toBe("/brain");
  expect(rows()).toHaveLength(5);
});

test("with a project in the bar there are no cards, just what it is about, and a card in the address leaves it", async () => {
  localStorage.setItem("kamar.project", "shop");
  answers["/brain?project=shop"] = page([day([limit])], { cards: [cards[1]] });
  await open("/brain?about=me");
  expect(at()).toBe("/brain");
  expect(all("[data-card]")).toEqual([]);
  expect($("[data-own]")!.textContent).toBe("SshopPrices, The cart");
  expect(rows()).toEqual(["limit"]);
});

test("a project nothing says what it is about shows no line of its own", async () => {
  localStorage.setItem("kamar.project", "shop");
  const { about: _, ...bare } = cards[1];
  answers["/brain?project=shop"] = page([day([limit])], { cards: [bare] });
  await open("/brain");
  expect($("[data-own]")).toBeNull();
  expect(rows()).toEqual(["limit"]);
});

test("the filter asks for its type, which the address says", async () => {
  answers["/brain?kind=other"] = page([day([monday])]);
  await open();
  await click($('[data-brain-kind="how"]'));
  expect(at()).toBe("/brain?kind=how");
  expect(rows()).toEqual(["monday"]);
  expect($('[data-brain-kind="how"]')!.getAttribute("aria-pressed")).toBe("true");
  expect(all("[data-brain-kind]")).toHaveLength(5);
  await click($('[data-brain-kind="all"]'));
  expect(at()).toBe("/brain");
});

test("a search has no days, the best first, and the archived ones folded at the end", async () => {
  const old = row("old-limit", "2026-10-01", { archived: true });
  answers["/brain?q=limit"] = page([], { days: undefined, rows: [short, limit], archived: { notes: 1, rows: [old] } });
  answers["/brain?q=nothing"] = page([], { days: undefined, rows: [], archived: { notes: 0, rows: [] } });
  await open();
  await type("limit");
  expect(at()).toBe("/brain?q=limit");
  expect(groups()).toEqual([]);
  expect(rows()).toEqual(["short", "limit"]);
  const fold = $("[data-archived] button")!;
  expect(fold.textContent).toBe("Archived1");
  expect(fold.getAttribute("aria-expanded")).toBe("false");
  await click(fold);
  expect(rows()).toEqual(["short", "limit", "old-limit"]);
  await type("nothing");
  expect($("[data-empty]")!.textContent).toBe("It knows nothing about that yet");
  expect($("[data-archived]")).toBeNull();
  await type("");
  expect(at()).toBe("/brain");
  expect(groups()).toHaveLength(4);
});

test("with no notes it says that it will write them down, or that learning is off", async () => {
  const none = { cards: [], notes: 0, used: 0, since: undefined, kinds: kinds(0, 0, 0, 0) };
  answers["/brain"] = page([], none);
  await open();
  expect($("[data-empty]")!.textContent).toBe("It has no notes yetIt will write down what it learns from each piece of work.");
  expect(all("[data-brain-kind], [data-card]")).toEqual([]);
  answers["/brain"] = page([], { ...none, learns: false });
  await open();
  expect($("[data-empty] a")!.getAttribute("href")).toBe("/brain?settings=agents#opt-learn");
});

test("a note opens with one request, and J, K, F and Escape do as everywhere", async () => {
  await open();
  await click(rowOf(limit));
  expect(at()).toBe("/brain?work=note:" + limit.path);
  expect(asked.filter((p) => p === noteAt(limit.path))).toHaveLength(1);
  expect(panel()!.querySelector("h2")!.textContent).toBe("About limit");
  expect(panel()!.querySelector("[data-whose]")!.textContent).toBe("Sshop");
  expect(panel()!.querySelector("[data-note-kind]")!.textContent).toBe("Watch out");
  expect(panel()!.querySelector("[data-body] strong")!.textContent).toBe("Only");
  expect(panel()!.querySelector("[data-files]")!.textContent).toContain("store/read.ts");
  expect(rowOf(limit)!.getAttribute("aria-current")).toBe("true");
  await key("j");
  expect(at()).toBe("/brain?work=note:" + coupons.path);
  await key("j");
  expect(at()).toBe("/brain?work=note:" + short.path);
  await key("k");
  expect(at()).toBe("/brain?work=note:" + coupons.path);
  await key("f");
  expect(panel()!.hasAttribute("data-wide")).toBe(true);
  await key("Escape");
  expect(panel()).toBeNull();
  expect(at()).toBe("/brain");
  // No note is asked for as if it were a work.
  expect(asked.filter((p) => p.startsWith("/work/"))).toEqual([]);
});

test("a note says where it comes from: a task, a pull request kamar decided alone, a computer or nowhere", async () => {
  await open("/brain?work=note:" + limit.path);
  const from = () => panel()!.querySelector<HTMLElement>("[data-origin]")!;
  expect([from().dataset.origin, from().textContent]).toEqual(["task", expect.stringContaining("Learned in a piece of workJob t2")]);
  await key("j");
  expect([from().dataset.origin, from().textContent]).toEqual(["pull", expect.stringContaining("kamar decided it on its own in PR 209Coupons add up")]);
  await key("j");
  expect([from().dataset.origin, from().textContent]).toEqual(["computer", expect.stringContaining("Written on desk")]);
  expect(from().querySelector("a")).toBeNull();
  await key("j");
  expect([from().dataset.origin, from().textContent]).toEqual(["none", "Where it comes fromIt is not known"]);
  answers[noteAt(limit.path)] = note(limit, { origin: { from: "task", task: "t9", gone: true } });
  await open("/brain?work=note:" + limit.path);
  expect(from().textContent).toContain("Learned in a piece of work that was deleted");
  expect(from().querySelector("a")).toBeNull();
  answers[noteAt(coupons.path)] = note(coupons, { origin: { from: "pull", pull: "acme/shop#209", by: "user" } });
  await open("/brain?work=note:" + coupons.path);
  expect(from().textContent).toContain("You decided it in PR 209");
});

test("its work and its pull request open in the same place, and closing them goes back to the note", async () => {
  await open("/brain?work=note:" + limit.path);
  await click($('[data-origin="task"] a'));
  expect(at()).toBe(`/brain?work=t2&of=note:${limit.path}`);
  expect(panel()!.dataset.work).toBe("t2");
  expect(asked).toContain("/work/t2");
  await key("Escape");
  expect(at()).toBe("/brain?work=note:" + limit.path);
  await click($('[data-note-task="t3"]'));
  await key("Escape");
  await key("j");
  await click($('[data-origin="pull"] a'));
  expect(at()).toBe(`/brain?work=acme/shop/209&of=note:${coupons.path}`);
  await key("Escape");
  await key("Escape");
  expect(at()).toBe("/brain");
});

test("a note opened from a work goes back to it, on any page, and from there to what was under it", async () => {
  const learned = [
    { title: "The limit of the store", kind: "pitfall", outcome: "kept", path: limit.path },
    { title: "trivial", outcome: "dropped", reason: "trivial" },
  ];
  answers["/work/t1"] = { ...task("t1"), notes: { learned } };
  await open("/?work=t1");
  expect(all("[data-learned]").map((n) => n.textContent)).toEqual(["Watch outThe limit of the store"]);
  await click($("[data-learned]"));
  const { openOver } = await import("~/data/brainPage");
  expect(at()).toBe(`/?work=note:${limit.path}&of=t1`);
  expect(panel()!.querySelector("h2")!.textContent).toBe("About limit");
  // A link to another note opens it in the same place, and the work is still what comes back.
  await click(panel()!.querySelector("[data-body] a"));
  expect(at()).toBe(`/?work=note:${short.path}&of=t1`);
  await key("Escape");
  expect(at()).toBe("/?work=t1");
  expect(panel()!.dataset.work).toBe("t1");
  // On the history, what the work was opened from is still behind it.
  expect(openOver("note:me/a.md", "/tasks?work=t5&of=release:acme/shop@v1")).toBe("/tasks?work=note:me/a.md&of=t5&of=release:acme/shop@v1");
  expect(openOver("t1", "/tasks?work=note:me/a.md&of=t1&of=release:acme/shop@v1")).toBe("/tasks?work=t1&of=note:me/a.md&of=release:acme/shop@v1");
  expect(openOver("note:me/a.md", "/settings/performance?week=2026-10-05&work=t5")).toBe("/settings/performance?week=2026-10-05&work=note:me/a.md&of=t5");
  expect(openOver("note:me/a.md", "/chat/c1")).toBe("/brain?work=note:me/a.md");
});

test("a note opened from the work that learned it goes to that work and back to the note", async () => {
  answers["/work/t1"] = { ...task("t1"), notes: { learned: [{ title: "The limit", outcome: "kept", path: limit.path }] } };
  answers[noteAt(limit.path)] = note(limit, { origin: { from: "task", task: "t1", title: "Job t1", state: "done" } });
  await open("/?work=t1");
  await click($("[data-learned]"));
  await click($('[data-origin="task"] a'));
  expect(at()).toBe(`/?work=t1&of=note:${limit.path}`);
  expect(panel()!.dataset.work).toBe("t1");
  // Round and round, each is behind only once.
  await click($("[data-learned]"));
  expect(at()).toBe(`/?work=note:${limit.path}&of=t1`);
  await click($('[data-origin="task"] a'));
  await key("Escape");
  expect(at()).toBe("/?work=note:" + limit.path);
  expect(panel()!.querySelector("h2")!.textContent).toBe("About limit");
  await key("Escape");
  expect(at()).toBe("/");
});

test("a note opened while reviewing leaves the review as it was once it closes", async () => {
  const yours = [1, 2].map((n) => ({
    pull: "acme/shop#" + n,
    number: n,
    title: "Job t" + n,
    url: "",
    author: "ana",
    state: "open",
    repo: "acme/shop",
    project: "shop",
    task: "t" + n,
    additions: 1,
    deletions: 0,
    at: "",
  }));
  answers["/prs"] = { yours, others: [], bots: [], working: [], merged: [], recent: 0, repos: [], authors: [] };
  answers["/work/t1"] = { ...task("t1"), notes: { learned: [{ title: "The limit", outcome: "kept", path: limit.path }] } };
  await open("/pulls?work=t1&review=1");
  expect(panel()!.hasAttribute("data-wide")).toBe(true);
  await click($("[data-learned]"));
  expect(at()).toBe(`/pulls?work=note:${limit.path}&review=t1&of=t1`);
  expect(panel()!.hasAttribute("data-wide")).toBe(false);
  // Through another note and another work, it is still the first work that was being reviewed.
  await click(panel()!.querySelector("[data-body] a"));
  const { openOver } = await import("~/data/brainPage");
  expect(openOver("t2", at())).toBe(`/pulls?work=t2&review=t1&of=note:${short.path}&of=t1`);
  await key("Escape");
  expect(at()).toBe("/pulls?work=t1&review=1");
  expect(panel()!.hasAttribute("data-wide")).toBe(true);
  expect(panel()!.textContent).toContain("going through them");
});

test("the work that used it: five, those that have it now first, with what each said, and the rest on a press", async () => {
  await open("/brain?work=note:" + limit.path);
  const used = () => all("[data-note-task]").map((x) => x.textContent);
  expect(used()).toHaveLength(5);
  expect(used()[0]).toBe("Job t1Has it now");
  expect(used()[1]).toMatch(/^Job t2It helped/);
  expect(used()[2]).toMatch(/^Job t3It confused it: It is 200 now/);
  expect(used()[3]).toMatch(/^Job t4It did not need it · Its reviewer had to say it again: Mind the limit/);
  expect(used()[4]).toMatch(/^A piece of work that was deleted/);
  await click($("[data-tasks-more]"));
  expect(used()).toHaveLength(6);
  expect($("[data-tasks-more]")).toBeNull();
  expect($("[data-reads]")!.textContent).toBe("Your sessions read it 5 times");
});

test("its changes unfold in it, and its file is only among more details", async () => {
  answers[noteAt(limit.path)] = note(limit, {
    reads: { file: 2, prompt: 3 },
    around: [
      { path: "projects/shop/limit-200.md", title: "The limit is 200", kind: "pitfall", how: "superseded_by" },
      { path: "projects/shop/limit-50.md", title: "The limit was 50", kind: "pitfall", how: "supersedes", archived: true },
      { path: short.path, title: "Short", kind: "preference", how: "links" },
      { path: coupons.path, title: "Coupons", kind: "decision", how: "mentions" },
      { path: "projects/shop/cart.md", title: "The cart", kind: "other", how: "related" },
    ],
  });
  await open("/brain?work=note:" + limit.path);
  const change = $('[data-change="12"]')!;
  expect(change.textContent).toMatch(/^Written · kamar/);
  expect(change.getAttribute("aria-expanded")).toBe("false");
  expect(panel()!.textContent).not.toContain("limit.md");
  await click($("[data-more] button"));
  expect($("[data-more]")!.textContent).toContain(limit.path);
  expect($("[data-more]")!.textContent).toContain("shop, from the start");
  // How the notes around it stand to it, and how the sessions that read it came to it.
  expect(all("[data-around]").map((x) => x.textContent)).toEqual([
    "The limit is 200It replaces this one",
    "The limit was 50This one replaces it · Archived",
    "ShortThis one links to it",
    "CouponsIt links to this one",
    "The cartThey share sources or tags",
  ]);
  expect($("[data-more]")!.textContent).toContain("With your message: 3 · On touching a file: 2");
  await click($("[data-markdown]"));
  expect($("[data-more] pre")!.textContent).toContain("The file whole");
});

test("a note asked for by its name or an old path has its path put in the address, with no step back", async () => {
  await open("/brain?work=note:short");
  expect(at()).toBe("/brain?work=note:" + short.path);
  expect(asked.filter((p) => p.startsWith("/brain/note?") && p.includes("short"))).toEqual([noteAt("short")]);
  expect(panel()!.querySelector("h2")!.textContent).toBe("About short");
  const steps = history.length;
  await key("k");
  await key("j");
  expect(history.length).toBe(steps);
});

test("one that is gone says so, and one that never was offers to search for it", async () => {
  answers[noteAt("me/a.md")] = { gone: true, path: "me/a.md", title: "An old one", at: "2026-12-20T10:00:00Z", day: "2026-12-20", by: "desk", changes: [] };
  await open("/brain?work=note:me/a.md");
  expect($("[data-gone]")!.textContent).toContain("An old oneThis note is no longer in the brain");
  await open("/brain?work=note:the-big-box");
  expect($("[data-find]")!.getAttribute("href")).toBe("/brain?q=the+big+box");
});

test("the addresses of before open the page, and those of how it stands its view", async () => {
  for (const [from, to] of [
    ["/settings/brain?view=notes", "/brain"],
    [`/settings/brain?view=notes&note=${encodeURIComponent(limit.path)}`, "/brain?work=note:" + limit.path],
    ["/settings/brain?view=notes&find=short", "/brain?work=note:" + short.path],
    ["/memory", "/brain"],
    ["/memory/waiting", "/brain"],
    ["/memory?note=me%2Fshort.md", "/brain?work=note:" + short.path],
  ]) {
    await open(from);
    expect(at()).toBe(to);
    expect($('[data-page="brain"]')!.getAttribute("aria-current")).toBe("page");
    expect($("[data-brain]")).not.toBeNull();
  }
  for (const [from, to] of [
    ["/settings/brain?view=health", "/brain?view=health"],
    ["/memory/week", "/brain?view=health"],
  ]) {
    await open(from);
    expect(at()).toBe(to);
    expect($('[data-page="brain"]')!.getAttribute("aria-current")).toBe("page");
    expect($("[data-brain]")).toBeNull();
  }
});

test("on a phone the search is alone, the menu leads to the page and a note takes the screen", async () => {
  phone = true;
  await open();
  await click($('[data-pop-opens="more"]'));
  expect($('[data-pop] [data-page="brain"]')!.getAttribute("href")).toBe("/brain");
  await key("Escape");
  expect($("[data-brain-count]")!.className).toContain("phone:hidden");
  await click(rowOf(limit));
  expect(panel()!.className).toContain("fixed inset-0");
  await click($('[data-origin="task"] a'));
  await click($('[aria-label="Back"]'));
  expect(at()).toBe("/brain?work=note:" + limit.path);
  await click($('[aria-label="Back"]'));
  expect(at()).toBe("/brain");
});

test("what comes in while reading does not move the row being read", async () => {
  await open();
  (await import("~/data/api")).startLive();
  const el = $("[data-brain]")!;
  // Each row is 40 px high, in the order drawn, and the page is scrolled by 100.
  el.scrollTop = 100;
  const rect = vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
    const i = all("[data-row]").indexOf(this as HTMLElement);
    const top = i < 0 ? 0 : i * 40 - el.scrollTop;
    return { top, bottom: top + 40 } as DOMRect;
  });
  await act(async () => void el.dispatchEvent(new Event("scroll", { bubbles: true })));
  answers["/brain"] = page([day([row("fresh", today), limit, coupons]), day([short]), day([monday]), day([sunday])], { next: "0.5.5.x" });
  await act(async () => told.forEach((tell) => tell({ data: JSON.stringify({ type: "changed" }) })));
  await settle(2_300);
  expect(rows()[0]).toBe("fresh");
  expect(el.scrollTop).toBe(140);
  rect.mockRestore();
});

const knew = (n: number) => Array.from({ length: n }, (_, i) => ({ path: `projects/shop/k${i}.md`, title: "Known " + i, kind: "decision" }));
const state = (id: string, of: string, more: object = {}) => ({ task: { ...task(id).task, state: of, pr_state: undefined, ...more } });
const lines = (selector: string) => all(selector).map((n) => n.textContent);

test("a work that goes on or waits says what it already knew, so far, five at first", async () => {
  for (const [of, more] of [["running"], ["waiting", { question: "Which?" }], ["waiting", { question: "API_KEY", secret: "API_KEY" }]] as [string, object?][]) {
    answers["/work/t1"] = { ...state("t1", of, more), notes: { knew: [...knew(6), { path: limit.path, title: "The limit", kind: "pitfall" }], so_far: true } };
    await open("/?work=t1");
    expect($("[data-knew-all] h3")!.textContent).toBe("What it already knewso far");
    expect(lines("[data-knew]")).toEqual([0, 1, 2, 3, 4].map((i) => "DecisionsKnown " + i));
    expect($("[data-learned-all]")).toBeNull();
    await click($("[data-knew-more]"));
    expect(lines("[data-knew]")).toHaveLength(7);
    expect($("[data-knew-more]")).toBeNull();
    expect(asked.filter((p) => p.startsWith("/work/t1"))).toEqual(["/work/t1"]);
    asked = [];
  }
});

test("a work that ended, a report too, says what it learned, what it did not keep and what it knew", async () => {
  const notes = {
    knew: [
      { path: coupons.path, title: "Coupons add up", kind: "decision", said: "helped", why: "It held" },
      { path: limit.path, title: "The limit", kind: "pitfall", said: "confused", why: "It is 200 now" },
      { title: "One that was deleted" },
    ],
    learned: [
      { path: monday.path, title: "Monday", kind: "other", outcome: "kept" },
      { path: short.path, title: "Short", kind: "preference", outcome: "accepted", changed: true },
      { title: "Blue is better", outcome: "waiting", reason: "preference", for_user: true },
      { title: "Everyone sees it", outcome: "dropped", reason: "trivial", why: "in English" },
      { title: "One a fix took over", outcome: "dropped", reason: "replaced", why: "in English" },
      { title: "Of another version", outcome: "dropped", reason: "from-the-future", why: "What kamar said" },
      { title: "Said with no words", outcome: "dropped", reason: "from-the-future" },
      { title: "No", outcome: "rejected", reason: "preference" },
      { title: "Bare", outcome: "dropped" },
    ],
  };
  for (const work of [
    state("t1", "done"),
    state("t1", "failed", { why: "It broke" }),
    state("t1", "done", { report_only: true, report: "What was found." }),
    state("t1", "needs_human", { report: "What was found.", decision: { question: "Close it?", options: [{ label: "Yes", effect: "It ends", option: 1 }] } }),
  ]) {
    answers["/work/t1"] = { ...work, notes };
    await open("/?work=t1");
    expect($("[data-learned-all] h3")!.textContent).toBe("What it has learned");
    expect(lines("[data-learned]")).toEqual([
      "How it worksMonday",
      "How you like itShortIt changed it",
      "Blue is betterTell kamar in a Claude Code session whether to keep itWaits for you",
    ]);
    // No page decides one that waits for the user.
    expect(all("[data-learned]").map((n) => n.getAttribute("href"))).toEqual([`/?work=note:${monday.path}&of=t1`, `/?work=note:${short.path}&of=t1`, null]);
    const fold = $("[data-not-kept]")!;
    expect([fold.textContent, fold.getAttribute("aria-expanded")]).toEqual(["6 it has not kept", "false"]);
    await click(fold);
    expect(lines("[data-learned]").slice(3)).toEqual([
      "Everyone sees itWhy: trivial",
      "One a fix took overWhy: another proposal on that note took its place",
      "Of another versionWhy: What kamar said",
      "Said with no wordsWhy: from-the-future",
      "NoRejected by you",
      "BareDropped",
    ]);
    expect($("[data-knew-all] h3")!.textContent).toBe("What it already knew");
    expect(lines("[data-knew]")).toEqual(["DecisionsCoupons add upIt helped", "Watch outThe limitIt is 200 nowIt confused it", "One that was deleted"]);
    // What it learned goes first, and one that is gone leads nowhere.
    expect($("[data-learned-all]")!.compareDocumentPosition($("[data-knew-all]")!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(all("[data-knew]").map((n) => n.tagName)).toEqual(["A", "A", "DIV"]);
  }
});

test("a work of before kamar kept what it was given, or a pull request of no work, says nothing of notes", async () => {
  answers["/work/t1"] = state("t1", "done");
  for (const id of ["t1", "acme/shop/209"]) {
    await open("/?work=" + id);
    expect(panel()!.textContent).toContain(id === "t1" ? "Job t1" : "Coupons add up");
    expect($("[data-learned-all], [data-knew-all]")).toBeNull();
    expect(panel()!.textContent).not.toMatch(/knew|learned/);
  }
});

test("a note opened from a work goes back to the same tab, with Escape and with Back", async () => {
  const round = { number: 1, turns: 1, review: { approved: true, summary: "Good.", findings: [] } };
  answers["/work/t1"] = { ...state("t1", "done", { rounds: [round] }), notes: { knew: [{ path: limit.path, title: "The limit", kind: "pitfall" }] } };
  await open("/?work=t1&tab=rounds");
  const tab = () => $('[data-work-tab][aria-selected="true"]')!.dataset.workTab;
  expect(tab()).toBe("rounds");
  await click($('[data-work-tab="summary"]'));
  expect(at()).toBe("/?work=t1");
  for (const back of [() => key("Escape"), () => act(async () => history.back())]) {
    await click($("[data-knew]"));
    expect(panel()!.dataset.work).toBe("note:" + limit.path);
    await back();
    await settle(50);
    expect([at(), panel()!.dataset.work, tab()]).toEqual(["/?work=t1", "t1", "summary"]);
  }
});

const listOf = (by: "useful" | "unused" | "failing", rows: BrainRow[], more: Partial<BrainPage> = {}) => page([], { by, days: undefined, rows, notes: rows.length, ...more });
const pickList = async (by: string) => {
  await click($("[data-brain-by]"));
  await click($(`[data-by-choice="${by}"]`));
};

test("a button chooses what the notes are looked at by, which the address says along with the rest", async () => {
  answers["/brain?by=useful"] = listOf("useful", [
    { ...limit, helped: 12 },
    { ...coupons, helped: 1 },
  ]);
  answers["/brain?kind=decision&by=useful"] = listOf("useful", [{ ...coupons, helped: 1 }]);
  answers["/brain?kind=decision&card=shop&by=useful"] = listOf("useful", []);
  await open();
  expect($("[data-brain-by]")!.textContent).toBe("Latest first");
  await click($("[data-brain-by]"));
  expect(all("[data-by-choice]").map((c) => [c.textContent!.trim(), c.getAttribute("aria-checked")])).toEqual([
    ["Latest first", "true"],
    ["The most useful", "false"],
    ["Not used", "false"],
    ["Failing", "false"],
  ]);
  await click($('[data-by-choice="useful"]'));
  expect(at()).toBe("/brain?by=useful");
  expect($("[data-list] h2")!.textContent).toBe("The most useful2");
  expect($("[data-counted]")!.textContent).toBe("By how many pieces of work each one helped. Counted since December 3, 2026.");
  expect(lines("[data-helped]")).toEqual(["12 pieces of work", "1 piece of work"]);
  expect(groups()).toEqual([]);
  expect(asked.filter((p) => p.startsWith("/brain"))).toEqual(["/brain", "/brain?by=useful"]);
  await click($('[data-brain-kind="decision"]'));
  expect(at()).toBe("/brain?kind=decision&by=useful");
  expect(rows()).toEqual(["coupons"]);
  await click(rowOf(coupons));
  expect(at()).toBe(`/brain?kind=decision&by=useful&work=note:${coupons.path}`);
  await key("Escape");
  await click($('[data-card="shop"]'));
  expect(at()).toBe("/brain?kind=decision&about=shop&by=useful");
  expect($("[data-empty]")!.textContent).toBe("None has helped a piece of work yet");
  await pickList("recent");
  expect(at()).toBe("/brain?kind=decision&about=shop");
});

test("those not used say which of the two happens to them and how many times sessions read them", async () => {
  const some = [
    { ...limit, unused: "ignored" as const, used: 5 },
    { ...coupons, unused: "not_given" as const, read: 2 },
  ];
  answers["/brain?by=unused"] = listOf("unused", some, { weeks: 2 });
  await open("/brain?by=unused");
  expect(lines("[data-unused]")).toEqual(["5 pieces of work had it and it helped none", "No work has had it in 2 weeks · Your sessions read it 2 times"]);
  // What is counted since later than those weeks is not said of all of them.
  answers["/brain?by=unused"] = listOf("unused", some, { weeks: 4 });
  await open("/brain?by=unused");
  expect(lines("[data-unused]")[1]).toBe("No work has had it since it is counted · Your sessions read it 2 times");
});

test("those that fail say why and open the work, which goes back to the list", async () => {
  answers["/brain?by=failing"] = listOf("failing", [
    { ...limit, fails: { how: "confused", why: "It is 200 now", task: "t1", title: "Job t1", at: "" } },
    { ...coupons, fails: { how: "repeated", why: "Mind the coupons", task: "t9", gone: true, at: "" } },
  ]);
  await open("/brain?by=failing");
  expect(lines("[data-fails]")).toEqual(["It confused it: It is 200 nowJob t1", "Its reviewer had to say it again: Mind the couponsA piece of work that was deleted"]);
  expect(all("[data-fail-task]")).toHaveLength(1);
  await click($("[data-fail-task]"));
  expect(at()).toBe("/brain?by=failing&work=t1");
  expect(panel()!.dataset.work).toBe("t1");
  await key("Escape");
  expect(at()).toBe("/brain?by=failing");
});

test("a list goes on as the user goes down it", async () => {
  answers["/brain?by=useful"] = listOf("useful", [{ ...limit, helped: 3 }], { notes: 2, next: "a.1" });
  answers["/brain?by=useful&after=a.1"] = listOf("useful", [{ ...coupons, helped: 1 }], { notes: 2 });
  await open("/brain?by=useful");
  await click($("[data-older]"));
  expect(rows()).toEqual(["limit", "coupons"]);
  expect($("[data-older]")).toBeNull();
});

test("the tab of the notes in the performance opens the most useful ones", async () => {
  answers["/brain?by=useful"] = listOf("useful", [{ ...limit, helped: 3 }]);
  await open("/settings/performance?tab=notes");
  expect(at()).toBe("/brain?by=useful");
  expect(rows()).toEqual(["limit"]);
});
