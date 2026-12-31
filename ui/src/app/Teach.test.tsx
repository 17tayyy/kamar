import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { BrainPage, BrainRow, BrainVault, NoteGone, NoteWhole, NoteWords } from "~/data/brainPage";

type Root = import("react-dom/client").Root;

const frame = {
  projects: [
    { name: "shop", repos: ["acme/shop"], running: 0 },
    { name: "blog", repos: ["acme/blog"], running: 0 },
  ],
  waiting: 0,

  computers: [],
  accounts: [],
};
const row = (name: string, more: Partial<BrainRow> = {}): BrainRow => ({
  path: `projects/shop/${name}.md`,
  shelf: "shop",
  place: "project",
  project: "shop",
  title: "About " + name,
  kind: "pitfall",
  used: 0,
  day: "2026-12-24",
  at: "2026-12-24T10:00:00Z",
  ...more,
});
const [limit, coupons, old] = [row("limit"), row("coupons"), row("old", { archived: true })];
const page = (): BrainPage => ({
  today: "2026-12-24",
  learns: true,
  notes: 2,
  used: 0,
  cards: [{ place: "project", project: "shop", notes: 2, kinds: { pitfall: 2, decision: 0, preference: 0, other: 0 } }],
  kinds: { pitfall: 2, decision: 0, preference: 0, other: 0 },
  days: [{ day: "2026-12-24", notes: 2, rows: [limit, coupons] }],
  archived: { notes: 1, rows: [old] },
});
// vault is all the brain, with these notes and the pairs of them that are tied.
const vault = (notes: BrainRow[], links: [number, number][] = [], more: Partial<BrainVault> = {}): BrainVault => ({
  vault: true,
  today: "2026-12-24",
  learns: true,
  notes: notes.length,
  used: 0,
  since: "2026-12-03",
  cards: page().cards,
  kinds: page().kinds,
  items: notes.map(({ path, title, short, kind, used }) => ({ path, title, short, kind, used, in: [0] })),
  links,
  ...more,
});
const note = (r: BrainRow, more: Partial<NoteWhole> = {}): NoteWhole => ({
  ...r,
  name: r.title,
  file: r.path.replace(/^.*\//, ""),
  body: "Only 100 an hour.",
  content: "x",
  given: { to: "nobody", start: false },
  tasks: [],
  said: { helped: 0, unused: 0, confused: 0, repeated: 0 },
  reads: {},
  changes: [],
  around: [],
  ...more,
});
const words = (state: NoteWords["state"], more: Partial<NoteWords> = {}): NoteWords => ({ said: "It is 200 now.", at: "2026-12-03T10:00:00Z", day: "2026-12-03", state, ...more });
const gone = (r: BrainRow, more: Partial<NoteGone> = {}): NoteGone => ({
  gone: true,
  place: r.place,
  project: r.project,
  path: r.path,
  title: r.title,
  at: "2026-12-24T11:00:00Z",
  day: "2026-12-24",
  changes: [],
  ...more,
});

let asked: string[] = [];
let sent: [string, Record<string, unknown>][] = [];
let answers: Record<string, unknown> = {};
let refusal: { status: number; body: unknown } | undefined;
let after: ((path: string) => void) | undefined;
// wait holds the answer to what is sent.
let wait: Promise<void> | undefined;
let told: ((e: { data: string }) => void)[] = [];
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

vi.setConfig({ testTimeout: 20_000 });

const noteAt = (path: string) => "/brain/note?ref=" + encodeURIComponent(path);

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  // It is the day its pages say: a date of another year is written with it.
  vi.setSystemTime(new Date(page().today + "T12:00:00Z"));
  localStorage.clear();
  localStorage.setItem("kamar.brain.open", "shop");
  [asked, sent, told, phone, refusal, after, wait] = [[], [], [], false, undefined, undefined, undefined];
  answers = {
    "/me": {},
    "/frame": frame,
    "/machines": [],
    "/brain/vault": vault([limit, coupons]),
    "/brain/vault?project=blog": vault([limit, coupons]),
    [noteAt(limit.path)]: note(limit),
    [noteAt(coupons.path)]: note(coupons),
    [noteAt(old.path)]: note(old),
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
    if (init?.method === "POST") {
      if (path !== "/presence") sent.push([path, JSON.parse(init.body as string)]);
      await wait;
      if (refusal) return Response.json(refusal.body, { status: refusal.status });
      after?.(path);
      return Response.json({ path: "projects/shop/prices-with-taxes.md", op: "x" });
    }
    asked.push(path);
    const answer = answers[path];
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
  vi.useRealTimers();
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
  (await import("~/data/api")).startLive();
  // A busy computer takes a while to draw it the first time.
  for (let i = 0; i < 500 && !$(address.includes("work=") ? "[data-note-foot], [data-gone]" : "[data-teach]"); i++) await settle(20);
  await settle(30);
}

const $ = <T extends HTMLElement>(selector: string) => document.querySelector<T>(selector);
const at = () => decodeURIComponent(location.pathname + location.search);
const panel = (is = "work") => $(`[data-panel="${is}"]`);
const click = async (el: Element | null | undefined) => {
  await act(async () => (el as HTMLElement).click());
  await settle(10);
};
const press = async (k: string, on: Element = document.body) => {
  await act(async () => void on.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  await settle(10);
};
const write = async (field: HTMLTextAreaElement | null, text: string) => {
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(field, text);
    field!.dispatchEvent(new Event("input", { bubbles: true }));
  });
};
const hear = async () => {
  await act(async () => told.forEach((h) => h({ data: JSON.stringify({ type: "changed" }) })));
  await settle(2_300);
};
const fixing = () => $<HTMLTextAreaElement>("[data-fixing] textarea");
const teaching = () => $<HTMLTextAreaElement>("[data-teach-text]");
const about = () => [...document.querySelectorAll('[data-panel="teach"] [aria-pressed="true"]')].map((b) => b.textContent);
const opened = (r: BrainRow) => "/brain?work=note:" + r.path;
const notice = () => [...document.querySelectorAll('[role="alert"]')].find((e) => !e.closest("[data-panel]"));
const kept = () => JSON.stringify({ ...localStorage });

test("what the user says of a note shows at once over its text, and then the note written again, with no reload", async () => {
  await open(opened(limit));
  await click($("[data-fix]"));
  expect(document.activeElement).toBe(fixing());
  expect($<HTMLButtonElement>("[data-fix-send]")!.disabled).toBe(true);
  await write(fixing(), "  ");
  expect($<HTMLButtonElement>("[data-fix-send]")!.disabled).toBe(true);
  await write(fixing(), "It is 200 now.");
  after = () => (answers[noteAt(limit.path)] = note(limit, { words: words("rewriting") }));
  await click($("[data-fix-send]"));
  expect(sent).toEqual([["/wong/notes/correct", { path: limit.path, text: "It is 200 now." }]]);
  expect(fixing()).toBeNull();
  expect($('[data-said="rewriting"]')!.textContent).toContain("It is 200 now.");
  expect($('[data-said="rewriting"]')!.textContent).toContain("Writing it again…");
  expect($("[data-body]")!.textContent).toContain("Only 100 an hour.");
  answers[noteAt(limit.path)] = note(limit, { title: "200 an hour", body: "Up to 200 an hour.", words: words("done") });
  await hear();
  expect($("[data-body]")!.textContent).toContain("Up to 200 an hour.");
  const line = $('[data-said="done"] button')!;
  expect(line.textContent).toBe("You corrected it on December 3");
  expect($('[data-said="done"]')!.textContent).not.toContain("It is 200 now.");
  await click(line);
  expect($('[data-said="done"]')!.textContent).toContain("It is 200 now.");
});

test("without plan it says that it waits, and when it could not it is asked for again; both can be undone", async () => {
  answers[noteAt(limit.path)] = note(limit, { words: words("plan") });
  answers[noteAt(coupons.path)] = note(coupons, { words: words("failed") });
  await open(opened(limit));
  expect($('[data-said="plan"]')!.textContent).toContain("once there is plan. The agents already read what you said.");
  expect($("[data-rewrite]")).toBeNull();
  await click($("[data-undo-fix]"));
  expect(sent).toEqual([["/wong/notes/undo-correction", { path: limit.path }]]);
  expect($("[data-said]")).toBeNull();
  await press("j");
  expect($('[data-said="failed"]')!.textContent).toContain("It could not write it again");
  expect($("[data-undo-fix]")).not.toBeNull();
  await click($("[data-rewrite]"));
  expect(sent.at(-1)).toEqual(["/wong/notes/rewrite", { path: coupons.path }]);
  expect($('[data-said="rewriting"]')).not.toBeNull();
});

test("an archived note has the same foot, and what is written of a note is there on coming back", async () => {
  await open(opened(old));
  expect($("[data-note-foot]")!.textContent).toBe("This is not soForget it");
  await click($("[data-fix]"));
  await write(fixing(), "Half of it");
  await press("j", fixing()!);
  expect(at()).toBe(opened(old));
  await press("Escape", fixing()!);
  expect(document.activeElement).not.toBe(fixing());
  expect(panel()).not.toBeNull();
  await press("Escape");
  expect(panel()).toBeNull();
  await open(opened(old));
  expect(fixing()!.value).toBe("Half of it");
});

test("a secret is not saved: it says so in words and what was written stays in its field", async () => {
  await open(opened(limit));
  await click($("[data-fix]"));
  await write(fixing(), "The key is x");
  refusal = { status: 422, body: { error: "holds a secret", code: "secret" } };
  await click($("[data-fix-send]"));
  expect(fixing()!.value).toBe("The key is x");
  expect($("[data-fixing] [role=alert]")!.textContent).toContain("password or a key");
  expect($("[data-said]")).toBeNull();
  expect(notice()).toBeUndefined();
  expect(kept()).not.toContain("The key is");
  await write(fixing(), "The key is y");
  await press("Escape", fixing()!);
  await press("Escape");
  expect(kept()).not.toContain("The key is");
  await click($(`[data-row="${limit.path}"]`));
  expect(fixing()!.value).toBe("The key is y");
  await open();
  await click($("[data-teach]"));
  await write(teaching(), "The key is x");
  await click($("[data-teach-save]"));
  expect(teaching()!.value).toBe("The key is x");
  expect(panel("teach")!.querySelector("[role=alert]")!.textContent).toContain("password or a key");
  expect(kept()).not.toContain("The key is");
  // Without it, it is saved, and what is written next stays on this device again.
  refusal = undefined;
  await write(teaching(), "The key is in the safe");
  await click($("[data-teach-save]"));
  expect(sent.at(-1)![1].text).toBe("The key is in the safe");
  await click($("[data-teach]"));
  expect(teaching()!.value).toBe("");
  await write(teaching(), "Short mails");
  expect(kept()).toContain("Short mails");
});

test("a note deleted while the user writes says so, and offers to teach it", async () => {
  await open(opened(limit));
  await click($("[data-fix]"));
  await write(fixing(), "It is 200 now.");
  refusal = { status: 404, body: { error: "There is no note" } };
  answers[noteAt(limit.path)] = gone(limit);
  answers["/brain/vault"] = vault([coupons]);
  await click($("[data-fix-send]"));
  await settle(2_300);
  expect($(`[data-row="${limit.path}"]`)).toBeNull();
  expect($("[data-gone-written]")!.textContent).toContain("It is 200 now.");
  await click($("[data-teach-instead]"));
  expect(teaching()!.value).toBe("It is 200 now.");
  expect(about()).toEqual(["Sshop"]);
  expect(at()).toBe("/brain");
});

test("what was written of a note that is gone is taught about what the note was, wherever it was opened from", async () => {
  for (const [was, taught] of [
    [gone(limit), "Sshop"],
    [gone(limit, { place: "me", project: undefined }), "About you"],
    // Of a repository kamar no longer has: the project of the bar.
    [gone(limit, { place: "others", project: undefined }), "Bblog"],
  ] as const) {
    localStorage.clear();
    localStorage.setItem("kamar.project", "blog");
    localStorage.setItem("kamar.draft:note-fix:" + limit.path, "It is 200 now.");
    answers[noteAt(limit.path)] = was;
    await open("/?work=note:" + limit.path);
    await click($("[data-teach-instead]"));
    expect(teaching()!.value).toBe("It is 200 now.");
    expect(about()).toEqual([taught]);
    expect(kept()).not.toContain("note-fix");
  }
});

test("a field open by itself, for what was left in it, takes no key: J and K go on through the notes", async () => {
  localStorage.setItem("kamar.draft:note-fix:" + coupons.path, "Only one each.");
  await open(opened(limit));
  await click($("[data-fix]"));
  expect(document.activeElement).toBe(fixing());
  await press("Escape", fixing()!);
  await press("j");
  expect(at()).toBe(opened(coupons));
  expect(fixing()!.value).toBe("Only one each.");
  expect(document.activeElement).not.toBe(fixing());
  await press("k");
  expect(at()).toBe(opened(limit));
  expect(document.activeElement).not.toBe(fixing());
  await press("j");
  await click([...document.querySelectorAll("[data-note-foot] button")].find((b) => b.textContent === "Cancel"));
  await click($("[data-fix]"));
  expect(document.activeElement).toBe(fixing());
});

test("what kamar does not take once the panel is closed is said in a notice, which goes back to the field", async () => {
  let answer = () => {};
  const slow = () => (wait = new Promise((done) => (answer = done)));
  refusal = { status: 500, body: { error: "the disk is full" } };
  await open(opened(limit));
  await click($("[data-fix]"));
  await write(fixing(), "It is 200 now.");
  slow();
  await click($("[data-fix-send]"));
  await press("Escape");
  expect(panel()).toBeNull();
  expect(notice()).toBeUndefined();
  answer();
  await settle(20);
  expect(notice()!.textContent).toContain("It was not saved: the disk is full");
  expect(notice()!.textContent).toContain(limit.title);
  await click(notice()!.querySelector("button"));
  expect(at()).toBe(opened(limit));
  expect(fixing()!.value).toBe("It is 200 now.");
  expect(document.activeElement).toBe(fixing());

  // Passing to another note is the same as closing it.
  slow();
  await click($("[data-fix-send]"));
  await press("j");
  answer();
  await settle(20);
  expect($("[data-fixing]")).toBeNull();
  await settle(200);
  await click(notice()!.querySelector("button"));
  expect(at()).toBe(opened(limit));
  expect(document.activeElement).toBe(fixing());

  await click($("[data-teach]"));
  await write(teaching(), "Prices with taxes");
  slow();
  await click($("[data-teach-save]"));
  await press("Escape");
  expect(panel("teach")).toBeNull();
  answer();
  await settle(200);
  expect(notice()!.textContent).toContain("It was not saved: the disk is full");
  await click(notice()!.querySelector("button"));
  expect(teaching()!.value).toBe("Prices with taxes");
  expect(document.activeElement).toBe(teaching());
});

test("what is written goes with a note that takes another path, and with the one it was taken into", async () => {
  await open(opened(limit));
  await click($("[data-fix]"));
  await write(fixing(), "It is 200 now.");
  answers[noteAt(limit.path)] = note({ ...limit, path: "projects/shop/quota.md" });
  await hear();
  expect(at()).toBe("/brain?work=note:projects/shop/quota.md");
  expect(fixing()!.value).toBe("It is 200 now.");
  expect(document.activeElement).toBe(fixing());
  await click($("[data-fix-send]"));
  expect(sent.at(-1)).toEqual(["/wong/notes/correct", { path: "projects/shop/quota.md", text: "It is 200 now." }]);
});

test("a note that goes into another one leaves what was written of both, joined", async () => {
  localStorage.setItem("kamar.draft:note-fix:" + coupons.path, "Only one each.");
  await open(opened(limit));
  await click($("[data-fix]"));
  await write(fixing(), "It is 200 now.");
  answers[noteAt(limit.path)] = note(coupons);
  await hear();
  expect(at()).toBe(opened(coupons));
  expect(fixing()!.value).toBe("It is 200 now.\n\nOnly one each.");
  expect(kept()).not.toContain("note-fix:" + limit.path);
});

test("a forgotten note goes without asking, and comes back if the user regrets it in time", async () => {
  await open(opened(limit));
  await click($("[data-forget]"));
  expect(panel()).toBeNull();
  expect($(`[data-row="${limit.path}"]`)).toBeNull();
  expect($('[data-brain-kind="pitfall"]')!.getAttribute("aria-label")).toContain("1");
  expect(document.body.textContent).toContain("Forgotten");
  expect(sent).toEqual([]);
  await click([...document.querySelectorAll("button")].find((b) => b.textContent?.includes("Undo")));
  expect($(`[data-row="${limit.path}"]`)).not.toBeNull();
  await click($(`[data-row="${coupons.path}"]`));
  await click($("[data-forget]"));
  await settle(5_100);
  expect(sent).toEqual([["/wong/notes/forget", { path: coupons.path }]]);
});

test("what the user teaches is of the project of the bar, or of them, and its note opens as it was written", async () => {
  await open();
  await click($("[data-teach]"));
  expect(about()).toEqual(["About you"]);
  expect(document.activeElement).toBe(teaching());
  await write(teaching(), "Prices with taxes");
  await press("Escape", teaching()!);
  expect(panel("teach")).not.toBeNull();
  await press("Escape");
  expect(panel("teach")).toBeNull();
  localStorage.setItem("kamar.project", "blog");
  await open();
  await click($("[data-teach]"));
  expect(teaching()!.value).toBe("Prices with taxes");
  expect(about()).toEqual(["Bblog"]);
  await click([...document.querySelectorAll('[data-panel="teach"] [aria-pressed]')].find((b) => b.textContent === "Sshop"));
  const made = row("prices-with-taxes", { title: "Prices with taxes", kind: "preference" });
  answers[noteAt(made.path)] = note(made, {
    body: "Prices with taxes",
    origin: { from: "user", day: "2026-12-24" },
    words: words("plan", { taught: true, said: "Prices with taxes" }),
  });
  await click($("[data-teach-save]"));
  expect(sent).toEqual([["/wong/notes/teach", { text: "Prices with taxes", project: "shop" }]]);
  expect(at()).toBe(opened(made));
  expect(panel("teach")).toBeNull();
  expect($('[data-origin="user"]')!.textContent).toContain("You taught it");
  expect($('[data-said="plan"]')!.textContent).toBe("It will put it in order once there is plan. The agents already read it as you wrote it.");
  expect($("[data-undo-fix]")).toBeNull();
  // It was known: the panel passes to the note it went into.
  answers[noteAt(made.path)] = note(limit, { words: words("rewriting", { said: "Prices with taxes" }) });
  await hear();
  expect(at()).toBe(opened(limit));
  expect($('[data-said="rewriting"]')!.textContent).toContain("Prices with taxes");
});

test("what it is about stays with what is written, and with nothing written the next time is of the bar's project", async () => {
  const pick = (name: string) => click([...document.querySelectorAll('[data-panel="teach"] [aria-pressed]')].find((b) => b.textContent === name));
  const shut = async () => {
    await press("Escape");
    expect(panel("teach")).toBeNull();
  };
  localStorage.setItem("kamar.project", "blog");
  await open();
  for (const [name, text] of [
    ["Sshop", ""],
    ["About you", "  "],
  ] as const) {
    await click($("[data-teach]"));
    expect(about()).toEqual(["Bblog"]);
    await pick(name);
    if (text) await write(teaching(), text);
    expect(about()).toEqual([name]);
    await shut();
  }
  // The app closes with the panel open.
  await click($("[data-teach]"));
  await pick("Sshop");
  const left = { ...localStorage };
  await open();
  for (const [key, value] of Object.entries(left)) localStorage.setItem(key, value);
  await click($("[data-teach]"));
  expect(about()).toEqual(["Bblog"]);

  await pick("Sshop");
  await write(teaching(), "Prices with taxes");
  await shut();
  await open();
  await click($("[data-teach]"));
  expect(about()).toEqual(["Sshop"]);
});

test("teaching and noting an idea are never open at once, on a phone either", async () => {
  for (phone of [false, true]) {
    await open();
    await click($("[data-teach]"));
    expect(panel("teach")).not.toBeNull();
    await press("c", document.body);
    if (!panel("idea")) await press("Escape");
    expect(!!panel("idea") && !!panel("teach")).toBe(false);
    await open(opened(limit));
    await click($("[data-teach]"));
    expect(panel()).toBeNull();
    expect(panel("teach")).not.toBeNull();
    expect(panel("teach")!.className.includes("fixed inset-0")).toBe(phone);
  }
});

test("the page and a note still take one request each", async () => {
  await open(opened(limit));
  expect(asked.filter((p) => p.startsWith("/brain"))).toEqual(["/brain/vault", noteAt(limit.path), noteAt(coupons.path)]);
});
