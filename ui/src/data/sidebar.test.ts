import { expect, test } from "vitest";
import { byProject, computersOf, mergesWaiting, pinnedAndRecent, projectOf, stateOf, waitingFor } from "./sidebar";
import type { Chat, Status } from "./types";

const repos = [{ repo: "acme/api", project: "shop" }, { repo: "acme/web", project: "shop" }, { repo: "me/blog" }];

function chat(id: string, updated: string, more: Partial<Chat> = {}): Chat {
  return { id, title: id, repo: "", updated, ...more };
}

test("the pinned chats go on top and the others by date, newest first", () => {
  const now = new Date(2026, 11, 17, 12);
  const at = (day: number, hour: number) => new Date(2026, 11, day, hour).toISOString();
  const view = pinnedAndRecent(
    [
      chat("old", at(1, 9)),
      chat("pin-old", at(2, 9), { pinned: true }),
      chat("early", at(17, 1)),
      chat("late", at(17, 11)),
      chat("yday", at(16, 23)),
      chat("week", at(12, 9)),
      chat("pin", at(16, 9), { pinned: true }),
    ],
    now,
  );
  expect(view.pinned.map((c) => c.id)).toEqual(["pin", "pin-old"]);
  expect(view.days.map((d) => [d.day, d.chats.map((c) => c.id)])).toEqual([
    ["today", ["late", "early"]],
    ["yesterday", ["yday"]],
    ["week", ["week"]],
    ["earlier", ["old"]],
  ]);
});

test("by project, each group has its pinned first and the chats without a project go last", () => {
  const groups = byProject(
    [
      chat("loose", "2026-12-17T12:00:00Z"),
      chat("api", "2026-12-17T10:00:00Z", { repo: "acme/api" }),
      chat("web", "2026-12-10T10:00:00Z", { repo: "Acme/Web", pinned: true }),
      chat("blog", "2026-12-17T11:00:00Z", { repo: "me/blog" }),
      chat("gone", "2026-12-01T11:00:00Z", { repo: "me/removed" }),
    ],
    repos,
  );
  expect(groups.map((g) => [g.project, g.chats.map((c) => c.id)])).toEqual([
    ["me/blog", ["blog"]],
    ["shop", ["web", "api"]],
    ["", ["loose", "gone"]],
  ]);
});

test("a chat names its repository by where it is, and the lists by its name", () => {
  const demo = [
    { repo: "acme/api", source: "/home/user/src/api", project: "shop" },
    { repo: "me/blog", source: "https://github.com/me/blog.git" },
  ];
  expect(["acme/api", "/home/user/src/api", "https://github.com/me/blog.git", "/elsewhere", ""].map((r) => projectOf(demo, r))).toEqual(["shop", "shop", "me/blog", "", ""]);
});

test("a chat whose state kamar does not tell, or this app does not know, has none", () => {
  const states = [undefined, "answering", "waiting", "idle", "closed", "dreaming"].map((state) => stateOf(chat("a", "2026-12-17T12:00:00Z", { state })));
  expect(states).toEqual([undefined, "running", "waits", "quiet", "quiet", undefined]);
});

test("a draft does not wait for a merge, nor does one that waits for its turn, nor one of a repository kamar no longer has", () => {
  const pulls = [
    { pull: "acme/api#1", state: "open" },
    { pull: "Acme/Web#2", state: "open" },
    { pull: "acme/api#3", state: "draft" },
    { pull: "me/removed#4", state: "open" },
    { pull: "acme/api#5", state: "open", waits_turn: { base: "main", behind: 1, turn: 1 } },
  ];
  expect(mergesWaiting(pulls, repos)).toBe(2);
});

test("each computer says how many tasks it runs, kamar's server first", () => {
  const running = ["", "laptop", "laptop"].map((machine, i) => ({ id: String(i), state: "running", repo: "", task: "", machine }));
  const machines = [
    { name: "laptop", online: true, worker: true },
    { name: "tower", online: false, worker: true },
    { name: "only-sessions", online: true, worker: false },
  ];
  expect(computersOf(running, machines)).toEqual([
    { name: "", online: true, running: 1 },
    { name: "laptop", online: true, running: 2 },
    { name: "tower", online: false, running: 0 },
  ]);
});

test("what waits for the user leaves out what they took off and the repositories kamar no longer has", () => {
  const task = (id: string, more = {}) => ({ id, state: "waiting", repo: "acme/api", task: "", ...more });
  const status: Status = {
    running: [],
    waiting_for_user: [task("asks", { question: "Which?" }), task("removed", { repo: "me/removed" })],
    asking_ok: [task("ok")],
    ended_last_day: [task("person", { state: "needs_human", ended: "x" }), task("done", { state: "done" })],
    // One with notes alone is for kamar to decide.
    proposals_waiting: [
      { id: "p", items: [{ kind: "task" }, { kind: "note" }] },
      { id: "q", items: [{ kind: "note" }] },
    ],
    repos,
  };
  const from = {
    status,
    chats: [chat("c", "2026-12-17T12:00:00Z", { state: "waiting", asks: { request: "r" } }), chat("d", "2026-12-17T12:00:00Z", { state: "idle" })],
    decisions: [{ pull: "acme/api#1", repo: "acme/api", questions: [{ id: "q" }] }],
    suggestions: [
      { source: "s", repo: "acme/web", state: "ready", at: "1" },
      { source: "t", repo: "acme/web", state: "running", at: "1" },
    ],
  };
  expect(waitingFor(from)).toBe(7);
  expect(waitingFor({ ...from, marks: { gone: ["ask:asks:Which?", "chat:c:r"] } })).toBe(5);
});
