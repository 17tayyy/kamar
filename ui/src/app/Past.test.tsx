import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { BrainPage, ChangeLines, NoteChange, NoteGone, NoteWhole, PastRow } from "~/data/brainPage";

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
const today = "2026-12-24";
const limit = "projects/shop/limit.md";
const old = "projects/shop/old.md";
const line = (seq: number, what: PastRow["what"], more: Partial<PastRow> = {}): PastRow => ({
  key: String(seq),
  seq,
  what,
  at: `${today}T10:${String(seq % 60).padStart(2, "0")}:00Z`,
  day: today,
  path: `projects/shop/n${seq}.md`,
  title: `About ${seq}`,
  kind: "pitfall",
  place: "project",
  project: "shop",
  ...more,
});
const night = { path: undefined, seq: undefined, title: undefined, place: "me", project: undefined } as unknown as Partial<PastRow>;
const page = (more: Partial<BrainPage>): BrainPage => ({
  today,
  learns: true,
  notes: 9,
  used: 14,
  cards: [{ place: "project", project: "shop", notes: 9, kinds: { pitfall: 9, decision: 0, preference: 0, other: 0 } }],
  kinds: { pitfall: 9, decision: 0, preference: 0, other: 0 },
  ...more,
});
const first = [
  line(90, "changed", { path: limit, title: "The limit", by: "reviewer" }),
  line(89, "corrected", { path: limit, title: "The limit", by: "user" }),
  line(88, "forgotten", { path: old, title: "The old way", by: "user", gone: true }),
  line(87, "learned", { by: "task", task: "t1", task_title: "Fix the cart" }),
  line(86, "learned", { by: "task", task: "t2" }),
  line(85, "noted", { by: "session", machine: "desk" }),
  line(84, "taught", { by: "user", place: "me", project: undefined }),
  line(83, "archived", { by: "reviewer", into: { path: limit, title: "The limit", place: "project", project: "shop" } }),
  line(82, "unarchived", { by: "user" }),
  line(81, "moved", { by: "user" }),
  line(80, "renamed", { by: "user" }),
  line(79, "undone", { by: "user" }),
  line(78, "recovered", { by: "user" }),
  line(77, "restored", { by: "user" }),
  line(76, "deleted", { by: "session", machine: "desk" }),
];
const nightOf = (day: string, more: Partial<PastRow>) => line(1, "night", { ...night, key: "night:" + day, day, at: day + "T03:00:00Z", count: 14, ...more });
const has = nightOf("2026-12-23", { history: "brain:2026-12-23T03:00:00Z", history_day: "2026-12-23" });
const lacks = nightOf("2026-12-02", {
  count: 2,
  notes: [
    { path: limit, seq: 31, title: "The limit", kind: "pitfall", place: "project", project: "shop" },
    { path: "me/short.md", seq: 30, title: "Short", kind: "preference", place: "me" },
  ],
});
const upload = line(2, "upload", { ...night, key: "upload:2", day: "2026-11-30", at: "2026-11-30T10:00:00Z", count: 340, machine: "desk" });

const change = (seq: number, more: Partial<NoteChange> = {}): NoteChange => ({
  seq,
  at: today + "T10:00:00Z",
  day: today,
  what: "edited",
  is: "changed",
  who: "reviewer",
  path: limit,
  ...more,
});
const note = (more: Partial<NoteWhole> = {}): NoteWhole => ({
  path: limit,
  shelf: "shop",
  place: "project",
  project: "shop",
  title: "The limit",
  kind: "pitfall",
  used: 0,
  name: "limit",
  file: "limit.md",
  body: "Only 100 an hour.",
  content: "x",
  given: { to: "nobody", start: false },
  tasks: [],
  said: { helped: 0, unused: 0, confused: 0, repeated: 0 },
  reads: {},
  changes: [change(90), change(89, { is: "corrected", who: "user" }), change(31, { who: "night" })],
  around: [],
  ...more,
});
const gone: NoteGone = {
  gone: true,
  path: old,
  title: "The old way",
  at: today + "T10:00:00Z",
  day: today,
  place: "project",
  project: "shop",
  kind: "pitfall",
  body: "It was done **by hand**.",
  recovers: 88,
  changes: [change(88, { what: "deleted", is: "forgotten", who: "user", path: old })],
};
const lines = (seq: number, more: Partial<ChangeLines> = {}): ChangeLines => ({
  seq,
  lines: [
    ...Array.from({ length: 8 }, (_, i) => ({ op: "same" as const, text: "line " + i })),
    { op: "removed" as const, text: "Only 100 an hour." },
    { op: "added" as const, text: "Only 200 an hour." },
  ],
  ...more,
});

let answers: Record<string, unknown> = {};
let asked: string[] = [];
let posted: [string, unknown][] = [];
let reply: (path: string) => Response = () => Response.json({});
let phone = false;
let root: import("react-dom/client").Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;
const noteAt = (ref: string) => "/brain/note?ref=" + encodeURIComponent(ref);

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  [asked, posted, phone] = [[], [], false];
  reply = () => Response.json({ path: limit, gone: false });
  answers = {
    "/me": {},
    "/frame": frame,
    "/machines": [],
    "/brain": page({ days: [] }),
    "/brain?q=cart": page({ rows: [] }),
    "/brain?view=changes": page({
      past: [
        { day: today, rows: first },
        { day: has.day, rows: [has] },
      ],
      next: "5.1",
    }),
    "/brain?view=changes&after=5.1": page({
      past: [
        { day: has.day, rows: [has] },
        { day: lacks.day, rows: [lacks] },
        { day: upload.day, rows: [upload] },
      ],
    }),
    [noteAt(limit)]: note(),
    [noteAt("change:89")]: note(),
    [noteAt(old)]: gone,
    "/brain/change/90": lines(90, { can: "undo" }),
    "/brain/change/89": lines(89, { can: "back", base: "abc" }),
    "/brain/change/31": lines(31),
    "/brain/change/88": lines(88, { can: "undo" }),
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
      if (path !== "/presence") posted.push([path, JSON.parse(String(init.body))]);
      return reply(path);
    }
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

async function open(address = "/brain?view=changes") {
  await close();
  localStorage.setItem("kamar.app.new", "on");
  history.replaceState(null, "", address);
  vi.resetModules();
  act = (await import("react")).act;
  const { createRoot } = await import("react-dom/client");
  const { NewShell } = await import("./NewShell");
  const { Toaster } = await import("~/components/Toast");
  const { TooltipProvider } = await import("~/components/ui/tooltip");
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () =>
    root!.render(
      <TooltipProvider>
        <NewShell />
        <Toaster />
      </TooltipProvider>,
    ),
  );
  await settle(40);
}

const $ = (selector: string) => document.querySelector<HTMLElement>(selector);
const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)];
const at = () => decodeURIComponent(location.pathname + location.search);
const panel = () => $('[data-panel="work"]');
const click = async (el: Element | null | undefined) => {
  await act(async () => (el as HTMLElement).click());
  await settle(30);
};
const key = async (k: string) => {
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  await settle(20);
};
const did = () => all("[data-past] [data-did]").map((x) => x.textContent);
const unfolded = () => all("[data-unfolded]").map((x) => Number(x.dataset.unfolded));

test("each line says what happened, to which note, whose it is, when and who did it", async () => {
  await open();
  expect(did()).toEqual([
    "Changed · the reviewer",
    "Corrected · you",
    "Forgotten · you",
    "Learned · Fix the cart",
    "Learned · A piece of work that was deleted",
    "Written down · a session on desk",
    "Taught · you",
    "Archived · the reviewer · what it said is now in “The limit”",
    "Taken out of the archive · you",
    "Moved · you",
    "Given another name · you",
    "Undone · you",
    "Recovered · you",
    "Back to an older version · you",
    "Deleted · a session on desk",
  ]);
  const row = $('[data-row="90"]')!;
  expect(row.querySelector("[data-title]")!.textContent).toBe("The limit");
  expect(row.textContent).toContain("shop");
  expect(row.querySelector("time")!.dateTime).toBe(first[0].at);
  expect(all("[data-group] h2").map((h) => h.textContent)).toEqual(["Today", "Yesterday"]);
  // The search and the cards stay, and nothing counts what is new.
  expect($("[data-brain-search]")).not.toBeNull();
  expect(all("[data-card]")).toHaveLength(1);
  expect($("[data-brain-changes]")!.getAttribute("aria-pressed")).toBe("true");
  expect(asked.filter((p) => p.startsWith("/brain"))).toEqual(["/brain?view=changes"]);
});

test("what has changed takes the place of the notes and goes with the filters, and more comes on going down", async () => {
  await open("/brain");
  await click($("[data-brain-changes]"));
  expect(at()).toBe("/brain?view=changes");
  await click($("[data-older]"));
  // The night that came again in the second answer is there once.
  expect(all('[data-past="night"]')).toHaveLength(2);
  expect(all("[data-group] h2").map((h) => h.textContent)).toEqual(["Today", "Yesterday", "Wednesday, December 2", "Monday, November 30"]);
  expect($("[data-older]")).toBeNull();
  await click($('[data-brain-kind="decision"]'));
  expect(at()).toBe("/brain?view=changes&kind=decision");
  expect(asked).toContain("/brain?view=changes&kind=decision");
  await click($('[data-card="shop"]'));
  expect(at()).toBe("/brain?view=changes&kind=decision&about=shop");
  expect(asked.at(-1)).toBe("/brain?view=changes&kind=decision&card=shop");
  await click($("[data-brain-changes]"));
  expect(at()).toBe("/brain?kind=decision&about=shop");
});

test("while it is on, its button stays in sight where the filter does not fit", async () => {
  const wide = vi.spyOn(HTMLElement.prototype, "scrollWidth", "get").mockReturnValue(680);
  await open("/brain");
  expect($("[data-brain-filters]")!.scrollLeft).toBe(0);
  await click($("[data-brain-changes]"));
  expect($("[data-brain-filters]")!.scrollLeft).toBe(680);
  wide.mockRestore();
});

test("its button stays in sight as the counts of the filter grow", async () => {
  const sizes: { seen: Element[]; tell: () => void }[] = [];
  vi.stubGlobal(
    "ResizeObserver",
    class {
      seen: Element[] = [];
      constructor(readonly tell: () => void) {
        sizes.push(this);
      }
      observe(x: Element) {
        this.seen.push(x);
      }
      unobserve() {}
      disconnect() {}
    },
  );
  const wide = vi.spyOn(HTMLElement.prototype, "scrollWidth", "get").mockReturnValue(680);
  await open();
  const filters = $("[data-brain-filters]")!;
  wide.mockReturnValue(688);
  sizes.filter((s) => s.seen.includes($("[data-brain-kind=all]")!.parentElement!)).forEach((s) => s.tell());
  expect(filters.scrollLeft).toBe(688);
  wide.mockRestore();
  vi.unstubAllGlobals();
});

test("words search the notes again", async () => {
  await open();
  const field = $("[data-brain-search]") as HTMLInputElement;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(field, "cart");
    field.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settle(290);
  expect(at()).toBe("/brain?q=cart");
});

test("a line opens its note with that change unfolded, and J and K go from change to change", async () => {
  await open();
  await click($('[data-row="89"]'));
  expect(at()).toBe(`/brain?view=changes&work=note:${limit}&change=89`);
  expect(panel()!.querySelector("h2")!.textContent).toBe("The limit");
  expect(unfolded()).toEqual([89]);
  expect($('[data-row="89"]')!.getAttribute("aria-current")).toBe("true");
  expect($('[data-row="90"]')!.getAttribute("aria-current")).toBeNull();
  await key("k");
  expect([at(), unfolded()]).toEqual([`/brain?view=changes&work=note:${limit}&change=90`, [90]]);
  await key("j");
  await key("j");
  expect(at()).toBe(`/brain?view=changes&work=note:${old}&change=88`);
  await key("Escape");
  expect(at()).toBe("/brain?view=changes");
});

test("a night opens in the history while that has it, and unfolds with its notes after", async () => {
  await open();
  await click($("[data-older]"));
  const [kept, past] = all('[data-past="night"]');
  expect(kept.textContent).toContain("Put 14 notes in order");
  expect(decodeURIComponent(kept.getAttribute("href")!)).toBe("/tasks?day=2026-12-23&work=brain:2026-12-23T03:00:00Z");
  expect(past.getAttribute("href")).toBeNull();
  expect($("[data-past-notes]")).toBeNull();
  await click(past);
  expect(all("[data-past-note]").map((x) => x.textContent)).toEqual(["The limitSshop", "ShortAbout you"]);
  await click($(`[data-past-note="${limit}"]`));
  expect(at()).toBe(`/brain?view=changes&work=note:${limit}&change=31`);
  expect(unfolded()).toEqual([31]);
  const first = $('[data-past="upload"]')!;
  expect(first.textContent).toContain("340 notes uploaded from desk");
  expect(first.tagName).toBe("DIV");
});

test("a change unfolds with what it took out and put in, asked for then, and the last one is undone with no question", async () => {
  await open("/brain?work=note:" + limit);
  expect(asked.some((p) => p.startsWith("/brain/change/"))).toBe(false);
  expect(all("[data-change]").map((x) => x.textContent!.replace(/Dec.*/, ""))).toEqual([
    "Changed what it says · the reviewer",
    "Corrected · you",
    "Changed what it says · the pass of the night",
  ]);
  await click($('[data-change="90"]'));
  expect(all('[data-unfolded] [data-op="removed"]').map((x) => x.textContent)).toEqual(["−Taken out:Only 100 an hour."]);
  expect(all('[data-unfolded] [data-op="added"]').map((x) => x.textContent)).toEqual(["+Added:Only 200 an hour."]);
  // The lines far from what changed are folded.
  expect(all('[data-unfolded] [data-op="same"]')).toHaveLength(2);
  await click($("[data-fold]"));
  expect(all('[data-unfolded] [data-op="same"]')).toHaveLength(8);
  expect($("[data-turn]")!.textContent).toBe("Undo");
  reply = () => Response.json({ path: "projects/shop/before.md", gone: false });
  answers[noteAt("projects/shop/before.md")] = note({ path: "projects/shop/before.md" });
  await click($("[data-turn]"));
  expect(posted).toEqual([["/brain/change/90/undo", {}]]);
  // Undoing a new name or the archive leaves the note at another path, and the panel goes to it.
  expect(at()).toBe("/brain?work=note:projects/shop/before.md");
  expect(panel()!.querySelector("h2")!.textContent).toBe("The limit");
});

test("an older change goes back to what it left, and one that cannot be turned back has no button", async () => {
  await open(`/brain?view=changes&work=note:${limit}&change=89`);
  expect($("[data-turn]")!.textContent).toBe("Go back to this one");
  await click($("[data-turn]"));
  expect(posted).toEqual([["/brain/change/89/back", { base: "abc" }]]);
  expect(at()).toBe(`/brain?view=changes&work=note:${limit}`);
  // With no change in the address, the open line is the last one of the note, and no other of it.
  expect(all('[data-row][aria-current="true"]').map((x) => x.getAttribute("data-row"))).toEqual(["90"]);
  await click($('[data-change="31"]'));
  expect(unfolded()).toEqual([31]);
  expect($("[data-turn]")).toBeNull();
});

test("when the note changes just as it is pressed, it says so and shows the new one", async () => {
  await open(`/brain?work=note:${limit}&change=90`);
  reply = () => Response.json({ error: "The note changed meanwhile" }, { status: 409 });
  answers[noteAt(limit)] = note({ title: "The limit of now", changes: [change(91), change(90)] });
  answers["/brain/change/90"] = lines(90, { can: "back", base: "def" });
  await click($("[data-turn]"));
  expect(document.body.textContent).toContain("The note changed meanwhile. This is how it is now.");
  expect(panel()!.querySelector("h2")!.textContent).toBe("The limit of now");
  expect(at()).toBe(`/brain?work=note:${limit}&change=90`);
  expect($("[data-turn]")!.textContent).toBe("Go back to this one");
});

test("when another note has the name a change had, it says that and not that the note changed", async () => {
  await open(`/brain?work=note:${limit}&change=89`);
  reply = () => Response.json({ error: "There is already a note at projects/shop/rows.md", code: "taken" }, { status: 409 });
  await click($("[data-turn]"));
  expect(document.body.textContent).toContain("Another note has that name now, so this one stays as it is.");
  expect(document.body.textContent).not.toContain("The note changed meanwhile");
});

test("beside the list, the note says how many changes there are, and not how many came", async () => {
  answers["/brain?view=changes"] = page({ past: [{ day: today, rows: first }], next: "5.1", changes: 86 });
  await open(`/brain?view=changes&work=note:${limit}&change=89`);
  expect(panel()!.textContent).toContain("2 of 86");
});

test("a note that is gone shows what it said, and comes back", async () => {
  await open();
  await click($('[data-row="88"]'));
  const shown = $("[data-gone]")!;
  expect(shown.textContent).toContain("This note is no longer in the brain");
  expect(shown.querySelector("[data-body]")!.textContent).toContain("It was done by hand.");
  expect(unfolded()).toEqual([88]);
  // One button does it.
  expect($("[data-turn]")).toBeNull();
  reply = () => Response.json({ path: old, gone: false });
  answers[noteAt(old)] = note({ path: old, title: "The old way", changes: [change(92, { is: "recovered", who: "user" })] });
  await click($("[data-recover]"));
  expect(posted).toEqual([["/brain/change/88/undo", {}]]);
  expect(at()).toBe(`/brain?view=changes&work=note:${old}`);
  expect($("[data-gone]")).toBeNull();
  expect($("[data-forget]")).not.toBeNull();
});

test("the addresses of before open what has changed, and a change its note", async () => {
  for (const from of ["/settings/brain?view=history", "/memory/history"]) {
    await open(from);
    expect(at()).toBe("/brain?view=changes");
    expect($("[data-brain-past]")).not.toBeNull();
  }
  for (const from of ["/settings/brain?view=history&change=89", "/memory/changes/89"]) {
    await open(from);
    expect(at()).toBe(`/brain?view=changes&work=note:${limit}&change=89`);
    expect(unfolded()).toEqual([89]);
  }
  await open("/memory/changes/7");
  expect($("[data-find]")!.getAttribute("href")).toBe("/brain?view=changes");
});

test("with nothing changed it says so", async () => {
  answers["/brain?view=changes"] = page({ past: [] });
  await open();
  expect($("[data-empty]")!.textContent).toBe("Nothing has changed yet");
});

test("on a phone a line opens its note over the whole of it", async () => {
  phone = true;
  await open();
  await click($('[data-row="90"]'));
  expect(panel()!.className).toContain("fixed inset-0");
  expect(unfolded()).toEqual([90]);
});
