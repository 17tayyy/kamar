import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { BrainCard, BrainDay, BrainPage, BrainRow, BrainVault, NoteWhole } from "~/data/brainPage";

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
// vault is all the brain, with these notes and the pairs of them that are tied.
const vault = (notes: BrainRow[], links: [number, number][] = [], more: Partial<BrainVault> = {}): BrainVault => ({
  vault: true,
  today: "2026-12-24",
  learns: true,
  notes: notes.length,
  used: 14,
  since: "2026-12-03",
  cards: cards,
  kinds: kinds(4, 2, 2, 1),
  items: notes.map(({ path, title, short, kind, used, place }) => ({ path, title, short, kind, used, in: [place === "me" ? 0 : place === "project" ? 1 : 2] })),
  links,
  ...more,
});
// The notes of the brain, the latest first, and what ties them: the limit to the coupons and to the short one.
const everyNote = [limit, coupons, short, monday, sunday];
const ties: [number, number][] = [
  [0, 1],
  [0, 2],
];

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
let medium = false;
let calm = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

const noteAt = (ref: string) => "/brain/note?ref=" + encodeURIComponent(ref);

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  localStorage.setItem("kamar.brain.open", "me\nshop\nother");
  [asked, told, phone, medium, calm] = [[], [], false, false, false];
  answers = {
    "/me": {},
    "/frame": frame,
    "/machines": [],
    "/brain/vault": vault(everyNote, ties),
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
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: query.includes("820") ? phone : query.includes("1279") ? phone || medium : query.includes("reduce") && calm,
    addEventListener() {},
    removeEventListener() {},
  }));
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
// head is what an open note has at its top: its name and, when it is under it, its sentence.
const head = () => [panel()!.querySelector("h2")!.textContent, panel()!.querySelector("[data-sentence]")?.textContent];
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
const names = () => all("[data-row] [data-title]").map((r) => r.textContent);
const folder = (key: string) => $(`[data-folder="${key}"] button`);
const graph = () => $("[data-graph-side]")!.dataset.graphSide;

test("the page comes whole with one request: the folders, folded, the types and the graph on all the rest", async () => {
  localStorage.removeItem("kamar.brain.open");
  await open();
  expect(asked.filter((p) => p.startsWith("/brain"))).toEqual(["/brain/vault"]);
  const count = $("[data-brain-count]")!;
  expect(count.textContent).toBe("5 notes · used 14 times");
  expect(count.title).toContain("December 3, 2026");
  expect(all("[data-folder]").map((f) => f.textContent)).toEqual(["About you1", "Sshop3", "Other1"]);
  expect(folder("shop")!.title).toBe("Prices, The cart\nWatch out: 3\nDecisions: 2\nHow it works: 1");
  expect(all("[data-folder] button").map((b) => b.getAttribute("aria-expanded"))).toEqual(["false", "false", "false"]);
  expect(rows()).toEqual([]);
  expect(panel()).toBeNull();
  expect(graph()).toBe("whole");
  expect($("[data-graph]")!.dataset.graph).toBe("5");
  expect($("[data-graph-all]")).toBeNull();
  expect(all("[data-brain-kind]").map((b) => [b.getAttribute("aria-label"), b.getAttribute("aria-pressed")])).toEqual([
    ["How it works: 1", "true"],
    ["Watch out: 4", "true"],
    ["Decisions: 2", "true"],
    ["How you like it: 2", "true"],
  ]);
  // The types are over the graph, by their names, and the folders have only the search over them.
  expect(all("[data-graph] [data-brain-kind]").map((b) => b.textContent)).toEqual(["How it works", "Watch out", "Decisions", "How you like it"]);
  expect(all("[data-graph-zoom] button").map((b) => b.title)).toEqual(["Zoom in", "Zoom out", "Fit the graph"]);
  expect($("[data-brain-by]")!.getAttribute("aria-label")).toBe("Looked at by: Folders");
  expect($("[data-brain-health]")!.getAttribute("href")).toBe("/brain?view=health");
  expect($("[data-teach]")).not.toBeNull();
  // The name of a file is not said in the page.
  expect($("[data-vault-side]")!.textContent).not.toContain(".md");
});

test("a folder unfolds with the latest notes first, and this device remembers it", async () => {
  localStorage.removeItem("kamar.brain.open");
  await open();
  await click(folder("shop"));
  expect(rows()).toEqual(["limit", "coupons", "monday"]);
  await open();
  expect(rows()).toEqual(["limit", "coupons", "monday"]);
  await click(folder("shop"));
  await open();
  expect(rows()).toEqual([]);
});

test("one goes in, unfolds a folder, opens a note, follows a link and goes back to the graph", async () => {
  localStorage.removeItem("kamar.brain.open");
  answers[noteAt(limit.path)] = note(limit, {
    around: [
      { path: coupons.path, title: coupons.title, short: "Adding coupons", kind: "decision", how: "links" },
      { path: short.path, title: short.title, kind: "preference", how: "mentions" },
    ],
  });
  await open();
  await click(folder("shop"));
  await click(rowOf(limit));
  expect(panel()!.querySelector("h2")!.textContent).toBe("About limit");
  expect([graph(), $("[data-graph-open]")!.dataset.graphOpen]).toEqual(["beside", limit.path]);
  // The note goes between the folders and the graph.
  expect($("[data-vault]")!.contains(panel())).toBe(true);
  const linked = panel()!.querySelector("[data-linked]")!;
  expect(linked.textContent).toBe("Linked with2Adding couponsThis one links to itAbout shortIt links to this one");
  await click(panel()!.querySelector("[data-body] a"));
  expect(at()).toBe("/brain?work=note:" + short.path);
  await click($("[data-graph-all]"));
  expect(at()).toBe("/brain");
  expect([panel(), graph(), $("[data-graph-open]")]).toEqual([null, "whole", null]);
});

test("a note goes by its short name, or by how its sentence begins until it has one", async () => {
  const long = "The shop reads at most one hundred prices an hour, and then it stops";
  const some = [
    { ...limit, title: long, short: "Prices an hour" },
    { ...coupons, title: long },
    { ...monday, title: "Three words, only" },
  ];
  answers["/brain/vault"] = vault(some);
  answers[noteAt(coupons.path)] = note(some[1]);
  await open();
  expect(names()).toEqual(["Prices an hour", "The shop reads at most one…", "Three words, only"]);
  expect(rowOf(limit)!.title).toBe(long + "\n3 pieces of work had it");
  expect(rowOf(coupons)!.title).toBe(long);
  await click(rowOf(coupons));
  expect(head()).toEqual([long, undefined]);
  expect(panel()!.querySelector("[data-tasks]")).not.toBeNull();
});

test("an open note has its short name at its top and its sentence under it, once, also when the name comes meanwhile", async () => {
  const long = "The shop reads at most one hundred prices an hour, and then it stops";
  // A name that says what the sentence does is not said twice.
  const same = { ...coupons, title: "Coupons, added up.", short: "Coupons added up" };
  const named = (short?: string) => {
    const now = { ...limit, title: long, short };
    answers["/brain/vault"] = vault([now, same]);
    answers[noteAt(limit.path)] = note(now);
  };
  named();
  answers[noteAt(coupons.path)] = note(same);
  await open("/brain?work=note:" + coupons.path);
  expect(head()).toEqual(["Coupons, added up.", undefined]);
  await click(rowOf(limit));
  expect([names()[0], ...head()]).toEqual(["The shop reads at most one…", long, undefined]);
  (await import("~/data/api")).startLive();
  named("Prices an hour");
  await act(async () => told.forEach((tell) => tell({ data: JSON.stringify({ type: "changed" }) })));
  await settle(2_300);
  expect([names()[0], ...head()]).toEqual(["Prices an hour", "Prices an hour", long]);
  expect(panel()!.getAttribute("aria-label")).toBe("Prices an hour");
});

test("what stands for a short name has no more than six words", async () => {
  const { nameOf } = await import("~/data/brainPage");
  for (const title of ["", "One", "One two three four five six", "One two three, four five: six seven", "a ".repeat(40)]) {
    expect(nameOf({ title }).split(" ").length).toBeLessThanOrEqual(6);
  }
  expect(nameOf({ title: "One two three four five six" })).toBe("One two three four five six");
  expect(nameOf({ title: "One two three, four five six: seven" })).toBe("One two three, four five six…");
});

test("a note of several projects is in the folder of each, and J goes through it once", async () => {
  const both = vault([limit, coupons]);
  both.cards = [cards[1], { ...cards[1], project: "blog" }];
  both.items = both.items.map((x, i) => ({ ...x, in: i ? [0] : [0, 1] }));
  answers["/brain/vault"] = both;
  localStorage.setItem("kamar.brain.open", "shop\nblog");
  await open("/brain?work=note:" + limit.path);
  expect(rows()).toEqual(["limit", "coupons", "limit"]);
  expect(panel()!.textContent).toContain("1 of 2");
  await key("j");
  expect(at()).toBe("/brain?work=note:" + coupons.path);
});

test("a folder of a thousand notes draws them a hundred at a time, and J goes on through all", async () => {
  const many = Array.from({ length: 1000 }, (_, i) => row("n" + i, today));
  answers["/brain/vault"] = vault(many);
  await open("/brain?work=note:" + many[47].path);
  expect(rows()).toHaveLength(100);
  expect(panel()!.textContent).toContain("48 of 1000");
  await key("j");
  expect(at()).toBe("/brain?work=note:" + many[48].path);
  await key("Escape");
  await click($("[data-older]"));
  expect(rows()).toEqual(many.slice(0, 200).map((_, i) => "n" + i));
  expect(asked.filter((p) => p.startsWith("/brain/vault"))).toHaveLength(1);
}, 40_000);

test("an address with a folder has only its notes, and leaves it", async () => {
  localStorage.removeItem("kamar.brain.open");
  await open("/brain?about=shop");
  expect(all("[data-folder]").map((f) => f.dataset.folder)).toEqual(["shop"]);
  expect(rows()).toEqual(["limit", "coupons", "monday"]);
  expect($("[data-graph]")!.dataset.graph).toBe("3");
  await click($("[data-about]"));
  await click($('[data-about-choice="other"]'));
  expect(at()).toBe("/brain?about=other");
  expect(rows()).toEqual(["sunday"]);
  await click($("[data-about]"));
  await click($('[data-about-choice="all"]'));
  expect(at()).toBe("/brain");
  expect(all("[data-folder]")).toHaveLength(3);
});

test("with a project in the bar there are only its notes and what it is about, and a folder in the address leaves it", async () => {
  localStorage.setItem("kamar.project", "shop");
  answers["/brain/vault?project=shop"] = vault([limit], [], { cards: [cards[1]], items: [{ path: limit.path, title: limit.title, kind: "pitfall", in: [0] }] });
  await open("/brain?about=me");
  expect(at()).toBe("/brain");
  expect(all("[data-folder]").map((f) => f.dataset.folder)).toEqual(["shop"]);
  expect($("[data-graph]")!.dataset.graph).toBe("1");
  expect($("[data-own]")!.textContent).toBe("SshopPrices, The cart");
  expect(rows()).toEqual(["limit"]);
});

test("a project nothing says what it is about shows no line of its own", async () => {
  localStorage.setItem("kamar.project", "shop");
  const { about: _, ...bare } = cards[1];
  answers["/brain/vault?project=shop"] = vault([limit], [], { cards: [bare], items: [{ path: limit.path, title: limit.title, kind: "pitfall", in: [0] }] });
  await open("/brain");
  expect($("[data-own]")).toBeNull();
  expect(rows()).toEqual(["limit"]);
});

test("each type is turned on and off, in the folders and in the graph, and the address says which are on", async () => {
  await open();
  await click($('[data-brain-kind="pitfall"]'));
  expect(at()).toBe("/brain?kind=decision,preference,how");
  expect(rows()).toEqual(["short", "coupons", "monday"]);
  expect($("[data-graph]")!.dataset.graph).toBe("3");
  expect($('[data-brain-kind="pitfall"]')!.getAttribute("aria-pressed")).toBe("false");
  await click($('[data-brain-kind="pitfall"]'));
  expect(at()).toBe("/brain");
  // The address of before has one alone.
  await open("/brain?kind=how");
  expect(rows()).toEqual(["monday"]);
  expect(asked).not.toContain("/brain?kind=other");
  // With none on, all are back.
  await click($('[data-brain-kind="how"]'));
  expect(at()).toBe("/brain");
  expect(rows()).toHaveLength(5);
});

test("a search takes the place of the folders, the best first and the archived ones at the end, and shows in the graph", async () => {
  const old = row("old-limit", "2026-10-01", { archived: true });
  answers["/brain?q=limit"] = page([], { days: undefined, rows: [short, limit], matches: [short.path, limit.path, coupons.path], archived: { notes: 1, rows: [old] } });
  answers["/brain?q=nothing"] = page([], { days: undefined, rows: [], archived: { notes: 0, rows: [] } });
  await open();
  expect($("[data-graph-found]")).toBeNull();
  await type("limit");
  expect(at()).toBe("/brain?q=limit");
  expect(all("[data-folder]")).toEqual([]);
  expect(rows()).toEqual(["short", "limit"]);
  // Also those that are still to bring.
  expect($("[data-graph-found]")!.dataset.graphFound).toBe("3");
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
  expect(all("[data-folder]")).toHaveLength(3);
});

test("with no notes it says that it will write them down, or that learning is off", async () => {
  const none = { cards: [], notes: 0, used: 0, since: undefined, kinds: kinds(0, 0, 0, 0) };
  answers["/brain/vault"] = vault([], [], none);
  await open();
  expect($("[data-empty]")!.textContent).toBe("It has no notes yetIt will write down what it learns from each piece of work.");
  expect(all("[data-brain-kind], [data-folder], [data-graph]")).toEqual([]);
  answers["/brain/vault"] = vault([], [], { ...none, learns: false });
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
  expect(at()).toBe("/brain?work=note:" + monday.path);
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
  await key("k");
  await key("k");
  expect([from().dataset.origin, from().textContent]).toEqual(["computer", expect.stringContaining("Written on desk")]);
  expect(from().querySelector("a")).toBeNull();
  await click(rowOf(monday));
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
  // Those tied to it are in sight, and those that only look like it among the details.
  expect(panel()!.querySelector("[data-more] [data-linked]")!.textContent).toBe("Much alike1The cartThey share sources or tags");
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
  await key("j");
  await key("k");
  expect(history.length).toBe(steps);
});

test("one that is gone says so, and one that never was offers to search for it", async () => {
  answers[noteAt("me/a.md")] = { gone: true, path: "me/a.md", title: "An old one", at: "2026-12-20T10:00:00Z", day: "2026-12-20", by: "desk", changes: [] };
  await open("/brain?work=note:me/a.md");
  expect($("[data-gone]")!.textContent).toContain("An old oneThis note is no longer in the brain");
  expect(head()).toEqual(["An old one", undefined]);
  answers[noteAt("me/b.md")] = { ...(answers[noteAt("me/a.md")] as object), path: "me/b.md", short: "Old" };
  await open("/brain?work=note:me/b.md");
  expect(head()).toEqual(["Old", "An old one"]);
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

test("on a phone the folders take the screen, the graph has its button and a note opens over all", async () => {
  phone = true;
  await open();
  await click($('[data-pop-opens="more"]'));
  expect($('[data-pop] [data-page="brain"]')!.getAttribute("href")).toBe("/brain");
  await key("Escape");
  // The folders take the screen, and the graph has its button at the top.
  expect([$("[data-teach]")!.textContent, $("[data-teach]")!.getAttribute("aria-label")]).toEqual(["Teach", "Teach it something"]);
  expect([rows().length, graph()]).toEqual([5, "hidden"]);
  await click($("[data-graph-button]"));
  expect([graph(), $("[data-graph]")!.dataset.graph]).toEqual(["whole", "5"]);
  await click($("[data-graph-button]"));
  expect(graph()).toBe("hidden");
  await click(rowOf(limit));
  expect(panel()!.className).toContain("fixed inset-0");
  await click($('[data-origin="task"] a'));
  await click($('[aria-label="Back"]'));
  expect(at()).toBe("/brain?work=note:" + limit.path);
  await click($('[aria-label="Back"]'));
  expect(at()).toBe("/brain");
});

// drawn stubs the canvas, which this DOM has not, and says where each note was drawn the last time and with what name.
function drawn() {
  const last = { dots: [] as { x: number; y: number; r: number; alpha: number }[], names: [] as string[], shows: 0 };
  let now = { ...last, dots: [...last.dots] };
  const ctx: Record<string, unknown> = {
    globalAlpha: 1,
    clearRect: () => {
      now = { dots: [], names: [], shows: 0 };
      last.shows++;
    },
    measureText: (text: string) => ({ width: text.length * 6 }),
    fillText: (text: string) => last.names.push(text),
    beginPath: () => (now.dots = []),
    arc: (x: number, y: number, r: number) => now.dots.push({ x, y, r, alpha: 0 }),
    fill: () => last.dots.push(...now.dots.map((d) => ({ ...d, alpha: ctx.globalAlpha as number }))),
  };
  for (const name of ["setTransform", "moveTo", "lineTo", "stroke", "strokeText"]) ctx[name] = () => {};
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(ctx as never);
  vi.spyOn(HTMLCanvasElement.prototype, "getBoundingClientRect").mockReturnValue({ left: 100, top: 50, width: 800, height: 600 } as DOMRect);
  const again = ctx.clearRect as () => void;
  ctx.clearRect = () => {
    [last.dots, last.names] = [[], []];
    again();
  };
  return last;
}
const pointer = async (kind: string, x: number, y: number) => {
  const event = new MouseEvent(kind, { clientX: x + 100, clientY: y + 50, bubbles: true, button: 0 });
  Object.assign(event, { pointerId: 1, pointerType: "mouse" });
  await act(async () => void $("canvas")!.dispatchEvent(event));
  await settle(40);
};

test("the graph draws a point for each note, larger the more links it has, and those with none dimmed and around", async () => {
  const last = drawn();
  calm = true;
  await open();
  await settle(60);
  expect($("[data-graph-ready]")).not.toBeNull();
  expect(last.dots).toHaveLength(5);
  const linked = last.dots.filter((d) => d.alpha > 0.9);
  const alone = last.dots.filter((d) => d.alpha < 0.5);
  expect([linked.length, alone.length]).toEqual([3, 2]);
  const largest = [...last.dots].sort((a, b) => b.r - a.r)[0];
  expect(linked).toContain(largest);
  const far = (d: { x: number; y: number }) => Math.hypot(d.x - largest.x, d.y - largest.y);
  expect(Math.min(...alone.map(far))).toBeGreaterThan(Math.max(...linked.map(far)));
  // The most linked say their name, and all fit.
  expect(last.names).toContain("About limit");
  expect(last.names).not.toContain("About monday");
  expect(last.dots.every((d) => d.x > 0 && d.x < 800 && d.y > 0 && d.y < 600)).toBe(true);

  // Pointed at, it lights those linked to it and says its sentence.
  await pointer("pointermove", largest.x, largest.y);
  expect(last.dots.filter((d) => d.alpha === 1)).toHaveLength(3);
  expect(last.dots.filter((d) => d.alpha < 0.2)).toHaveLength(2);
  expect($("canvas")!.title).toBe("About limit");

  // Dragged, it moves and opens nothing; pressed, it opens the note and looks at it.
  await pointer("pointerdown", 20, 20);
  await pointer("pointermove", 80, 50);
  await pointer("pointerup", 80, 50);
  expect(at()).toBe("/brain");
  const moved = [...last.dots].sort((a, b) => b.r - a.r)[0];
  expect([Math.round(moved.x - largest.x), Math.round(moved.y - largest.y)]).toEqual([60, 30]);
  await click($('[aria-label="Zoom in"]'));
  await settle(30);
  expect([...last.dots].sort((a, b) => b.r - a.r)[0].r).toBeGreaterThan(moved.r);
  await click($('[aria-label="Fit the graph"]'));
  await settle(30);
  await pointer("pointerdown", largest.x, largest.y);
  await pointer("pointerup", largest.x, largest.y);
  expect(at()).toBe("/brain?work=note:" + limit.path);
  await pointer("pointerleave", 0, 0);
  const open_ = [...last.dots].filter((d) => d.alpha === 1).sort((a, b) => b.r - a.r)[0];
  expect([Math.round(open_.x), Math.round(open_.y)]).toEqual([400, 300]);
  vi.restoreAllMocks();
});

test("with reduced motion the graph goes to a note at once, and without it, it glides", async () => {
  for (const still of [true, false]) {
    calm = still;
    const last = drawn();
    await open();
    await settle(60);
    const before = last.shows;
    await click(rowOf(limit));
    await settle(400);
    // Each picture of the way is drawn; at once, only what changed.
    if (still) expect(last.shows - before).toBeLessThan(6);
    else expect(last.shows - before).toBeGreaterThan(8);
    vi.restoreAllMocks();
  }
});

test("coming in by the address of a note, the graph is laid out for all of the room, and fills it once the note closes", async () => {
  const last = drawn();
  calm = true;
  // The folders leave 900 by 600 px, of which a note leaves 324 to the graph.
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1188);
  vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(600);
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(288);
  vi.spyOn(HTMLCanvasElement.prototype, "getBoundingClientRect").mockImplementation(() => ({ left: 0, top: 0, width: graph() === "beside" ? 324 : 900, height: 600 }) as DOMRect);
  // Forty groups of six.
  const many = Array.from({ length: 240 }, (_, i) => row("n" + i, "2026-12-20"));
  answers["/brain/vault"] = vault(
    many,
    many.flatMap((_, i): [number, number][] => (i % 6 ? [[i, i - (i % 6)]] : [])),
  );
  answers[noteAt(many[0].path)] = note(many[0]);
  // As a browser does, it is told its size once at the beginning, while the graph is still being laid out.
  vi.stubGlobal(
    "ResizeObserver",
    class {
      constructor(private hear: () => void) {}
      observe = () => void setTimeout(this.hear);
      disconnect() {}
    },
  );
  await open("/brain?work=note:" + many[0].path);
  await settle(300);
  expect(graph()).toBe("beside");
  // It looks at the note, which is in the middle with those linked to it around.
  const lit = last.dots.filter((d) => d.alpha === 1).sort((a, b) => b.r - a.r);
  expect([lit.length, Math.round(lit[0].x), Math.round(lit[0].y)]).toEqual([6, 162, 300]);
  await click($("[data-graph-all]"));
  await settle(60);
  expect([graph(), last.dots.length]).toEqual(["whole", 240]);
  const size = (at: number[]) => Math.max(...at) - Math.min(...at);
  expect(size(last.dots.map((d) => d.x))).toBeGreaterThan(0.75 * 900);
  expect(size(last.dots.map((d) => d.y))).toBeGreaterThan(0.6 * 600);
  vi.restoreAllMocks();
});

test("a note given the whole page leaves the graph as it was, where the user was looking, for when it is back", async () => {
  const last = drawn();
  calm = true;
  // A wide room, which has no size while the page is hidden.
  let [hidden, top] = [false, 50];
  const seen = (size: number) => () => (hidden ? 0 : size);
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockImplementation(seen(1488));
  vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockImplementation(seen(600));
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockImplementation(seen(288));
  vi.spyOn(HTMLCanvasElement.prototype, "getBoundingClientRect").mockImplementation(() => ({ left: 100, top, width: seen(400)(), height: seen(600)() }) as DOMRect);
  let resized = () => {};
  vi.stubGlobal(
    "ResizeObserver",
    class {
      constructor(hear: () => void) {
        resized = hear;
      }
      observe() {}
      disconnect() {}
    },
  );
  await open("/brain?work=note:" + limit.path);
  await settle(60);
  await pointer("pointerdown", 20, 20);
  await pointer("pointermove", 80, 50);
  await pointer("pointerup", 80, 50);
  const [was, shows] = [[...last.dots], last.shows];
  expect(was).toHaveLength(5);
  // Back, the page is still coming up when the graph is told.
  for ([hidden, top] of [
    [true, 0],
    [false, 57],
  ] as const) {
    await act(async () => resized());
    await settle(60);
  }
  expect(last.dots).toEqual(was);
  expect(last.shows - shows).toBeLessThan(2);
  vi.restoreAllMocks();
});

test("on a medium window with the graph hidden, the types are over the folders and turn them on and off", async () => {
  medium = true;
  await open();
  expect($("[data-vault-side] [data-brain-kind]")).toBeNull();
  await click(rowOf(coupons));
  expect(graph()).toBe("hidden");
  await click($('[data-vault-side] [data-brain-kind="pitfall"]'));
  expect(rowOf(limit)).toBeNull();
  await click($('[data-vault-side] [data-brain-kind="pitfall"]'));
  expect(rowOf(limit)).not.toBeNull();
  // With the graph over the note, they are in the graph.
  await click($("[data-graph-button]"));
  expect([$("[data-vault-side] [data-brain-kind]"), $("[data-graph] [data-brain-kind]") !== null]).toEqual([null, true]);
});

test("on a medium window the graph goes behind a button while a note is open", async () => {
  medium = true;
  await open();
  expect([graph(), $("[data-graph-button]")]).toEqual(["whole", null]);
  await click(rowOf(limit));
  expect(graph()).toBe("hidden");
  await click($("[data-graph-button]"));
  expect(graph()).toBe("beside");
  // What is opened is what is seen.
  await click(rowOf(coupons));
  expect(graph()).toBe("hidden");
  await key("Escape");
  expect(graph()).toBe("whole");
});

test("what is taught to it takes the place of a note, and the graph makes room for it", async () => {
  await open();
  await click($("[data-teach]"));
  expect([$('[data-panel="teach"]') !== null, graph(), $("[data-graph-side]")!.className.includes("w-[36%]")]).toEqual([true, "beside", true]);
  await key("Escape");
  expect([$('[data-panel="teach"]'), graph()]).toEqual([null, "whole"]);
  medium = true;
  await open();
  await click($("[data-teach]"));
  expect(graph()).toBe("hidden");
  await click($("[data-graph-button]"));
  expect(graph()).toBe("beside");
  await click($("[data-graph-button]"));
  await key("Escape");
  expect([graph(), $("[data-graph-button]")]).toEqual(["whole", null]);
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
  answers["/brain/vault"] = vault([row("fresh", today, { path: "me/fresh.md", place: "me" }), ...everyNote]);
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
  await click($("[data-brain-by]"));
  expect(all("[data-by-choice]").map((c) => [c.textContent!.trim(), c.getAttribute("aria-checked")])).toEqual([
    ["Folders", "true"],
    ["The most useful", "false"],
    ["Not used", "false"],
    ["Failing", "false"],
    ["What has changed", "false"],
  ]);
  await click($('[data-by-choice="useful"]'));
  expect(at()).toBe("/brain?by=useful");
  expect($("[data-list] h2")!.textContent).toBe("The most useful2");
  expect($("[data-counted]")!.textContent).toBe("By how many pieces of work each one helped. Counted since December 3, 2026.");
  expect(lines("[data-helped]")).toEqual(["It helped: 12 pieces of work", "It helped: 1 piece of work"]);
  expect(all("[data-folder]")).toEqual([]);
  expect(asked.filter((p) => p.startsWith("/brain"))).toEqual(["/brain/vault", "/brain?by=useful"]);
  for (const off of ["pitfall", "preference", "how"]) await click($(`[data-brain-kind="${off}"]`));
  expect(at()).toBe("/brain?kind=decision&by=useful");
  expect(rows()).toEqual(["coupons"]);
  await click(rowOf(coupons));
  expect(at()).toBe(`/brain?kind=decision&by=useful&work=note:${coupons.path}`);
  await key("Escape");
  await click($("[data-about]"));
  await click($('[data-about-choice="shop"]'));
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
