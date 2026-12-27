import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { BrainHealth } from "~/data/brainHealth";
import type { LibrarianRun } from "~/data/work";

type Root = import("react-dom/client").Root;

const page = "/brain?view=health";
const frame = {
  projects: [{ name: "shop", repos: ["acme/shop"], running: 0 }],
  waiting: 0,
  pulls: 0,
  computers: [],
  accounts: [],
};
const ago = (hours: number) => new Date(Date.now() - hours * 3_600_000).toISOString();
const runs: LibrarianRun[] = [
  { at: ago(5), by: "time", shelves: [{ shelf: "shop", described: ["a.md"], archived: ["b.md", "c.md"], ops: ["w1", "w2"] }] },
  { at: ago(29), by: "hand", shelves: [], held: "the plan has no room" },
  { at: ago(53), by: "time", shelves: [{ shelf: "shop", archived: ["d.md"], ops: ["w3"] }], undone: ago(50) },
];
const health = (more: Partial<BrainHealth> = {}): BrainHealth => ({
  at: ago(3),
  notes: 41,
  sound: 38,
  fixed: [
    {
      place: "project",
      project: "shop",
      path: "projects/shop/limit.md",
      title: "The limit of the shop",
      kind: "pitfall",
      at: ago(6),
      was: [{ ref: "store/read.ts", message: "no such file" }],
    },
    { place: "me", path: "me/short.md", title: "Short texts", at: ago(30), was: [] },
  ],
  librarian: { on: true, at: "04:00", next: new Date(Date.now() + 3_600_000).toISOString(), working: false, runs },
  idle_weeks: 8,
  skills: [
    { name: "release", description: "Makes a release", source: "copied into the brain", path: "skills/release/SKILL.md" },
    { name: "lint", source: "desk" },
  ],
  ...more,
});
const note = (path: string, title: string) => ({
  path,
  shelf: "shop",
  place: "project",
  project: "shop",
  title,
  says: "",
  kind: "pitfall",
  used: 0,
  name: title,
  file: title,
  body: "What it says",
  content: "What it says",
  given: { to: "repos", repos: [], start: true, files: [] },
  tasks: [],
  said: { helped: 0, unused: 0, confused: 0, repeated: 0 },
  reads: {},
  changes: [],
  around: [],
});

let asked: string[] = [];
let answers: Record<string, unknown> = {};
let posted: [string, unknown][] = [];
let failing: string[] = [];
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  [asked, posted, failing, phone] = [[], [], [], false];
  answers = { "/me": {}, "/frame": frame, "/machines": [], "/brain/health": health() };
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
      if (path.startsWith("/brain/")) posted.push([path, JSON.parse(String(init.body))]);
      return Response.json({});
    }
    asked.push(path);
    if (failing.includes(path)) return Response.json({ error: "the disk is full" }, { status: 500 });
    if (path.startsWith("/brain/note?ref=")) return Response.json(note(decodeURIComponent(path.slice(16)), "The limit"));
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
const off = (selector: string) => ($(selector) as HTMLButtonElement).disabled;
const text = (selector: string) => $(selector)?.textContent;

test("it says how many notes agree, what kamar fixed, the librarian and the skills with one request and of all of the brain", async () => {
  localStorage.setItem("kamar.project", "shop");
  await open();
  expect(asked.filter((p) => p.startsWith("/brain"))).toEqual(["/brain/health"]);
  expect(text("[data-sound] [data-value]")).toBe("38 of 41");
  expect(text("[data-checked]")).toContain("Checked");
  expect(all("[data-fixed] [data-row]").map((r) => r.querySelector("[data-title]")!.textContent)).toEqual(["The limit of the shop", "Short texts"]);
  expect(text("[data-fixed] [data-row]")).toContain("store/read.ts");
  expect(text("[data-when]")).toContain("04:00");
  expect(all("[data-run]")).toHaveLength(3);
  expect(all("[data-run]")[1].textContent).toContain("the plan has no room");
  // Only the one that changed something and is not undone can be.
  expect(all("[data-run]").map((r) => !!r.querySelector("[data-undo]"))).toEqual([true, false, false]);
  expect(all("[data-skill]").map((k) => k.dataset.skill)).toEqual(["release", "lint"]);
  expect(text('[data-skill="release"]')).toContain("Makes a release");
  expect($("[data-health-settings]")!.getAttribute("href")).toBe("/brain?view=health&settings=agents#opt-brain-on");
  expect($("[data-to-notes]")!.getAttribute("href")).toBe("/brain");
});

test("a brain with nothing says so in each part", async () => {
  answers["/brain/health"] = health({ at: undefined, notes: 0, sound: 0, fixed: [], skills: [], librarian: { on: true, at: "04:00", working: false, runs: [] } });
  await open();
  expect(text("[data-sound] [data-value]")).toBe("–");
  expect(text("[data-sound]")).toContain("It has no notes yet");
  expect(text("[data-checked]")).toBe("Not checked yet");
  expect(all("[data-none]")).toHaveLength(3);
  // Not checked yet, whether any had something to fix is not known.
  expect(text("[data-fixed] [data-none]")).toBe("kamar has not fixed any note in the last 7 days");
});

test("with the check off neither comes on its own, and both lead to the setting of the check", async () => {
  // The librarian's own setting may well be on: turning it on again would change nothing.
  answers["/brain/health"] = health({ off: true, librarian: { on: false, at: "04:00", working: false, runs } });
  await open();
  expect(text("[data-off]")).toBe("kamar does not check them on its own: it is off. Turn it on in the settings");
  expect(text("[data-when]")).toBe("It does not come on its own: the check of the notes is off. Turn it on in the settings");
  for (const says of ["[data-off]", "[data-when]"]) expect($(says + " a")!.getAttribute("href")).toContain("#opt-brain-on");
  // They can still be asked for by hand.
  expect(off("[data-check]")).toBe(false);
  expect(off("[data-run-now]")).toBe(false);
});

test("with only the librarian off, it alone says so and leads to its own setting", async () => {
  answers["/brain/health"] = health({ librarian: { on: false, at: "04:00", working: false, runs } });
  await open();
  expect($("[data-off]")).toBeNull();
  expect(text("[data-when]")).toBe("It does not come on its own: it is off. Turn it on in the settings");
  expect($("[data-when] a")!.getAttribute("href")).toContain("#opt-librarian-on");
  expect(off("[data-run-now]")).toBe(false);
});

test("before the first check it says of how many notes, and a librarian whose time has come is due", async () => {
  answers["/brain/health"] = health({ at: undefined, librarian: { ...health().librarian, next: ago(0) } });
  await open();
  expect(text("[data-sound] [data-value]")).toBe("– of 41");
  expect(text("[data-when]")).toBe("It comes each day at 04:00. It is due: it comes as soon as the plan has room.");
});

test("a check that is under way says so, and one that failed says why", async () => {
  answers["/brain/health"] = health({ checking: true });
  await open();
  expect(off("[data-check]")).toBe(true);
  expect(text("[data-checked]")).toContain("It goes on even if you leave this page");
  answers["/brain/health"] = health({ failed: "git is not there" });
  await open();
  expect(text("[data-failed]")).toContain("git is not there");
});

test("when kamar does not answer the page says so and asks again", async () => {
  failing = ["/brain/health"];
  await open();
  expect($("[data-brain-health-page]")).toBeNull();
  expect(document.body.textContent).toContain("the disk is full");
});

test("checking asks kamar for it and shows at once", async () => {
  await open();
  // What was asked for shows until kamar tells how it stands.
  answers["/brain/health"] = health({ checking: true });
  await click($("[data-check]"));
  expect(posted).toEqual([["/brain/health/check", {}]]);
  expect(off("[data-check]")).toBe(true);
});

test("the librarian comes when asked to, and says that it is at it", async () => {
  await open();
  answers["/brain/health"] = health({ librarian: { ...health().librarian, working: true } });
  await click($("[data-run-now]"));
  expect(posted).toEqual([["/brain/librarian", {}]]);
  expect(off("[data-run-now]")).toBe(true);
  expect(text("[data-when]")).toContain("It is at it now");
});

test("a run of the librarian is undone by when it was", async () => {
  await open();
  answers["/brain/health"] = health({ librarian: { ...health().librarian, runs: [{ ...runs[0], undone: ago(0) }, ...runs.slice(1)] } });
  await click($("[data-undo]"));
  expect(posted).toEqual([["/brain/librarian/undo", { at: runs[0].at }]]);
  expect($("[data-undo]")).toBeNull();
  expect(all("[data-undone]")).toHaveLength(2);
});

test("a note that was fixed opens beside, and J goes to the next one", async () => {
  await open();
  await click($("[data-fixed] [data-row]"));
  expect(at()).toBe("/brain?view=health&work=note:projects/shop/limit.md");
  expect(all('[data-row][aria-current="true"]')).toHaveLength(1);
  await key("j");
  expect(at()).toBe("/brain?view=health&work=note:me/short.md");
  expect(asked.filter((p) => p === "/brain/health")).toHaveLength(1);
});

test("a skill with a copy in the brain opens to be read, without what its file says of itself", async () => {
  answers["/wong/skill?path=skills%2Frelease%2FSKILL.md"] = { content: "---\nname: release\n---\nFirst the **notes**." };
  await open();
  expect($('div[data-skill="lint"]')).not.toBeNull();
  await click($('[data-skill="release"]'));
  expect(text("[data-skill-text]")).toBe("First the notes.");
  await click($('[data-skill="release"]'));
  expect($("[data-skill-text]")).toBeNull();
});
