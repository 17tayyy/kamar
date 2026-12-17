import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { BrainChange } from "~/data/brain";

// kamar, as the pages of the brain see it, and what they sent it.
let changes: BrainChange[];
let sent: [string, unknown][];
let library: object[];
let checkedAt: string | undefined;
let root: Root;
let page: typeof import("../SettingsPage") & typeof import("~/components/Toast");

const at = "2030-03-04T09:00:00Z";
const path = "projects/api/use-the-cache.md";
const change = (seq: number, more: Partial<BrainChange> = {}): BrainChange => ({
  seq,
  path,
  name: "use-the-cache",
  shelf: "api",
  action: "changed",
  machine: "desk",
  at,
  plus: 2,
  minus: 1,
  latest: true,
  ...more,
});
const note = {
  path,
  shelf: "api",
  name: "use-the-cache",
  description: "When the cache of api is stale",
  kind: "pitfall",
  written: at,
  status: "review",
  findings: [{ severity: "review", ref: "a.go", message: "x" }],
};

function settings() {
  return {
    file: "kamar.yaml",
    projects: [],
    repos: [],
    learn: true,
    learn_notes: 3,
    review_notes: true,
    brain: { on: true, fixes_per_day: 5, index_kb: 8, most_read: 20 },
    librarian: { on: true, at: "04:00", notes_per_day: 20, idle_weeks: 8 },
    prompt_notes: { on: true, max: 3, min_score: 6, best_share: 0.5 },
    note_use: { search_off: false, search_weight: 0.1, unused_weeks: 4, repeat_score: 60, half_life_weeks: 8, ignored_after: 3 },
  };
}

function answer(asked: string, body?: unknown): unknown {
  const [where, search = ""] = asked.split("?");
  if (where === "/settings") return settings();
  if (where === "/settings/options") return [];
  if (body && where === "/wong/changes/7/undo") {
    changes = [change(8, { action: "undone" }), ...changes.map((c) => ({ ...c, latest: false }))];
    return { op: "o1" };
  }
  if (where === "/wong/changes") return { changes };
  if (where === "/wong/changes/7")
    return {
      change: changes.find((c) => c.seq === 7),
      files: [
        {
          path,
          lines: [
            { op: "removed", text: "old words" },
            { op: "added", text: "new words" },
          ],
        },
      ],
    };
  if (where === "/wong/library") return { notes: library };
  if (where === "/wong/note") return { note, content: "---\nname: x\n---\nAsk for it with [[other-note]].", body: "Ask for it with [[other-note]].", history: [change(7)] };
  if (where === "/memory/notes") return search.includes("cache") ? [note] : [];
  if (where === "/brain/upkeep") return { at: checkedAt, notes: 1, items: [note], fixes_left: 5, fixes_per_day: 5, off: false };
  if (where === "/wong/week") return { since: at, changed: [], fixed: [] };
  if (where === "/brain/librarian") return { on: true, at: "04:00", working: false, runs: [{ at, by: "time", shelves: [{ shelf: "api", merges: 2, ops: [] }] }] };
  return [];
}

beforeEach(async () => {
  vi.resetModules();
  library = [note];
  checkedAt = at;
  vi.useFakeTimers();
  localStorage.clear();
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  changes = [change(7)];
  sent = [];
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const body = init?.body ? JSON.parse(init.body as string) : undefined;
    const asked = url.replace("/api", "");
    if (body) sent.push([asked, body]);
    return new Response(JSON.stringify(answer(asked, body)));
  });
  document.body.innerHTML = '<div id="root"></div>';
  page = { ...(await import("../SettingsPage")), ...(await import("~/components/Toast")) };
  root = createRoot(document.getElementById("root")!);
});
afterEach(async () => {
  await act(async () => root.unmount());
  history.replaceState(null, "", "/");
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const wait = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
async function open(search = "") {
  history.replaceState(null, "", import.meta.env.BASE_URL + "settings/brain" + search);
  await act(async () =>
    root.render(
      <>
        <page.SettingsPage page="brain" />
        <page.Toaster />
      </>,
    ),
  );
  await wait(50);
}
const text = () => document.querySelector("#root")!.textContent!;
const button = (name: string) => [...document.querySelectorAll("button")].find((b) => (b.getAttribute("aria-label") || b.textContent)!.trim() === name);

test("the history lists the changes, and undoing one shows at once and reaches kamar", async () => {
  await open("?view=history");
  expect(text()).toContain("use-the-cache");
  await act(async () => button("Undo the change of use-the-cache")!.click());
  expect(sent).toEqual([["/wong/changes/7/undo", {}]]);
  await wait(100);
  expect(text()).toContain("Undone");
  await wait(3000);
  expect(button("Undo the change of use-the-cache")).toBeDefined();
  expect(changes[0].action).toBe("undone");
});

test("a change shows what it did line by line", async () => {
  await open("?view=history&change=7");
  expect(text()).toContain("old words");
  expect(text()).toContain("new words");
});

test("the search finds a note, and the note is there to read, with no way to write it", async () => {
  await open("?view=notes");
  const box = document.querySelector<HTMLInputElement>('[aria-label="Search the notes…"]')!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(box, "cache");
    box.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await wait(400);
  const found = [...document.querySelectorAll("a")].find((a) => a.textContent!.includes("When the cache of api is stale"))!;
  await act(async () => found.click());
  await wait(50);
  expect(text()).toContain("Ask for it with");
  expect([...document.querySelectorAll("a")].find((a) => a.textContent === "other-note")!.getAttribute("href")).toContain("find=other-note");
  expect(document.querySelector("textarea")).toBeNull();
});

const another = (name: string, status?: string) => ({ ...note, path: `projects/api/${name}.md`, name, status });

test("the health counts as sound the notes the check found nothing in", async () => {
  library = [another("verified-by-hand", "verified"), another("found-wrong", "review"), another("gone-stale", "stale"), another("nothing-found")];
  await open("?view=health");
  await wait(300);
  expect(text()).toContain("50 %of its notes were checked and agree with what they cite");
});

test("the health says nothing of how sound the notes are before the check ever ran", async () => {
  checkedAt = undefined;
  library = [another("not-checked-yet", "verified"), another("nor-this-one")];
  await open("?view=health");
  await wait(300);
  expect(text()).toContain("–of its notes were checked");
});

test("the health says nothing of how sound the notes are when the brain has none, also once checked", async () => {
  library = [{ ...another("archived-long-ago"), archived: true }];
  await open("?view=health");
  await wait(300);
  expect(text()).toContain("–of its notes were checked");
  expect(text()).not.toContain("NaN");
});

test("no page of the brain asks the user to review or approve anything", async () => {
  for (const view of ["", "?view=history", "?view=health", "?view=notes", "?view=notes&note=" + encodeURIComponent(path)]) {
    await open(view);
    await wait(300);
    expect(text()).not.toMatch(/to review|waiting for you|waits for you|approve|reject|proposes/i);
    expect([...document.querySelectorAll("button")].map((b) => b.textContent)).not.toContain("Approve");
  }
});
