import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Board, BoardWait } from "./board";
import { answeredOne, goesIn } from "./board";
import type { FrameData } from "./frame";
import type { Did } from "./prs";

const pull = { pull: "acme/shop#1", number: 1, url: "", author: "ana", state: "open", additions: 1, deletions: 1 };
const alone: BoardWait = { key: "pull:1", kind: "pull", title: "The cart stays", pull };
const decided: BoardWait = { ...alone, decisions: { pull: "acme/shop#1", questions: [{ id: "q1" }] } as never };
const asks: BoardWait = { ...alone, key: "ask:t1", kind: "question", task: "t1", question: "Which way?" };

let card: BoardWait;
beforeEach(() => {
  vi.resetModules();
  vi.stubGlobal("fetch", async (url: string) =>
    Response.json(url.endsWith("/frame") ? { waiting: 4, pulls: 2 } : { ideas: [], issues: [], working: [], waiting: [card], ended: [], ended_yesterday: 0 }),
  );
});
afterEach(() => vi.unstubAllGlobals());

// after is the card and the count of the bar as they are seen at once.
async function after(on: BoardWait, what: Did) {
  card = on;
  const { apply, load, peek } = await import("./api");
  const { did } = await import("./prs");
  await load("/board");
  await load("/frame");
  apply(did("acme/shop#1", what));
  return { cards: (peek("/board").data as Board).waiting, waiting: (peek("/frame").data as FrameData).waiting };
}

const auto = (w: BoardWait): BoardWait => ({ ...w, pull: { ...pull, auto: "user" } });

test("a pull request left to go in on its own waits for nobody, unless its work asks for something else", async () => {
  expect([alone, decided, asks].map((w) => goesIn(auto(w)))).toEqual([true, false, false]);
  for (const [on, waiting] of [
    [alone, 3],
    [decided, 4],
    [asks, 4],
  ] as const) {
    vi.resetModules();
    expect((await after(on, "waits")).waiting).toBe(waiting);
    vi.resetModules();
    expect((await after(auto(on), "held")).waiting).toBe(on === alone ? 5 : 4);
  }
});

test("a pull request that waits for its turn waits for nobody, whatever the user does with it", async () => {
  const waits = (w: BoardWait): BoardWait => ({ ...w, pull: { ...w.pull!, waits_turn: { base: "main", behind: 7 } } });
  expect([alone, decided, auto(alone)].map((w) => goesIn(waits(w)))).toEqual([true, false, true]);
  for (const [on, what] of [
    [alone, "waits"],
    [auto(alone), "held"],
    [alone, "merged"],
  ] as const) {
    vi.resetModules();
    expect((await after(waits(on), what)).waiting).toBe(4);
  }
});

test("a pull request that merges leaves with its decisions, and what its task asks stays", async () => {
  for (const [on, waiting, cards] of [
    [alone, 3, []],
    [auto(alone), 4, []],
    [decided, 3, []],
    [asks, 4, [{ ...asks, pull: undefined }]],
  ] as const) {
    vi.resetModules();
    expect(await after(on, "merged")).toEqual({ cards, waiting });
  }
});

test("a question answered leaves one thing less, unless its pull request waits then", () => {
  const count = (w: BoardWait, ends?: boolean) => (answeredOne(w, ends)("/frame", { waiting: 4 }) as FrameData).waiting;
  // Its agent goes on, and there is nothing to review until it ends.
  expect([asks, auto(asks), { ...asks, decisions: decided.decisions }].map((w) => count(w))).toEqual([3, 3, 4]);
  expect([asks, auto(asks)].map((w) => count(w, true))).toEqual([4, 3]);
});
