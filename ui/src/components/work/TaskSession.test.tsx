import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { again } from "~/data/api";
import type { TaskView } from "~/data/work";
import TaskSession from "./TaskSession";

let said: { seq: number; text: string; at: string }[] = [];
let steps: object[] = [];
let root: Root;
let box: HTMLElement;

beforeEach(async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  said = Array.from({ length: 70 }, (_, i) => ({ seq: i, text: `said ${i}.`, at: "" }));
  steps = [];
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal("fetch", async (url: string) => Response.json(url.includes("/messages") ? said : { steps }));
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  const task = { id: "r1", task: "A job", state: "running", can_go_on: true } as TaskView;
  await act(async () => root.render(<TaskSession task={task} />));
  await settle();
});

afterEach(async () => {
  await act(async () => root.unmount());
  box.remove();
  vi.unstubAllGlobals();
});

const settle = () => act(() => new Promise<void>((done) => setTimeout(done, 20)));
const thread = () => box.querySelector<HTMLElement>("[data-session]")!;
const has = (n: number) => thread().textContent!.includes(`said ${n}.`);
const come = async (upTo: number) => {
  said = Array.from({ length: upTo }, (_, i) => ({ seq: i, text: `said ${i}.`, at: "" }));
  await act(async () => again("/tasks/r1/messages"));
  await settle();
};
const scrollTo = (top: number) => {
  const el = thread().parentElement!;
  Object.defineProperty(el, "scrollHeight", { configurable: true, value: 1_000 });
  Object.defineProperty(el, "clientHeight", { configurable: true, value: 100 });
  el.scrollTop = top;
  return act(async () => void el.dispatchEvent(new Event("scroll", { bubbles: true })));
};

test("what comes takes nothing off the top of a session while the user reads above, nor moves it", async () => {
  expect([has(9), has(10), has(69)]).toEqual([false, true, true]);
  await scrollTo(200);
  await come(80);
  expect([has(10), has(79)]).toEqual([true, true]);
  expect(thread().parentElement!.scrollTop).toBe(200);
  // At its end it follows what comes, and has the last ones only.
  await scrollTo(900);
  await come(90);
  expect([has(29), has(30), has(89)]).toEqual([false, true, true]);
  expect(thread().parentElement!.scrollTop).toBe(1_000);
});

test("the session counts apart the findings a second reading did not confirm, and lists them all", async () => {
  const dropped = { severity: "minor", was: "blocker", unconfirmed: "a.go:3 checks it", file: "a.go", problem: "A nil map." };
  const minor = { severity: "minor", file: "b.go", problem: "A typo." };
  const reviews = [[dropped], [dropped, minor], [minor]];
  said = [];
  steps = reviews.map((_, i) => ({ name: `review-${i + 1}`, from: 0, size: 1, events: [] }));
  const rounds = reviews.map((findings, i) => ({ number: i + 1, turns: 9, ended: "2026-01-01T10:02:00Z", review: { approved: true, summary: "Fine.", findings } }));
  const task = { id: "d1", task: "A job", state: "done", ended: "2026-01-01T11:00:00Z", rounds } as unknown as TaskView;
  await act(async () => root.render(<TaskSession key="d1" task={task} />));
  await settle();
  const lists = [...thread().querySelectorAll("ul[aria-label]")];
  expect(lists.map((l) => l.getAttribute("aria-label"))).toEqual(["1 not confirmed", "1 finding unresolved · 1 not confirmed", "1 finding unresolved"]);
  expect(lists.map((l) => l.children.length)).toEqual([1, 2, 1]);
  expect(lists[0].textContent).toContain("did not confirm it: a.go:3 checks it");
});

test("the session says when a review read only what changed since an approval", async () => {
  said = [];
  steps = [1, 2].map((n) => ({ name: `review-${n}`, from: 0, size: 1, events: [] }));
  const rounds = [undefined, "1234567890"].map((since, i) => ({ number: i + 1, turns: 9, ended: "2026-01-01T10:02:00Z", review: { approved: true, summary: "Fine.", since } }));
  const task = { id: "s1", task: "A job", state: "done", ended: "2026-01-01T11:00:00Z", rounds } as unknown as TaskView;
  await act(async () => root.render(<TaskSession key="s1" task={task} />));
  await settle();
  const says = [...thread().querySelectorAll("[data-session-verdict]")].map((v) => v.textContent!.includes("It read only what changed since 1234567, approved before"));
  expect(says).toEqual([false, true]);
});

test("the session says how long the agent thought, in seconds, and only that it did when it was no time", async () => {
  const at = (s: number) => new Date(Date.UTC(2026, 0, 1, 10, 0, s)).toISOString();
  said = [];
  const events = [
    { seq: 1, kind: "text", text: "I look at it.", at: at(0) },
    { seq: 2, kind: "thinking", text: "Where is it?", at: at(12) },
    { seq: 3, kind: "thinking", text: "Here.", at: at(12) },
  ];
  steps = [{ name: "implement-1", from: 0, size: 1, events }];
  const task = { id: "t1", task: "A job", state: "done", ended: at(20), rounds: [{ number: 1, turns: 1, ended: at(20) }] } as unknown as TaskView;
  await act(async () => root.render(<TaskSession key="t1" task={task} />));
  await settle();
  expect([...thread().querySelectorAll("summary")].map((s) => s.textContent)).toEqual(expect.arrayContaining(["Thought for 12 s", "Thought"]));
});

test("the session says a reviewer gave no verdict, and why, and not that it asks for changes", async () => {
  said = [];
  steps = [{ name: "review-1", from: 0, size: 1, events: [] }];
  const review = { approved: false, summary: "", problem: "the reviewer did not finish" };
  const task = { id: "n1", task: "A job", state: "failed", ended: "2026-01-01T11:00:00Z", rounds: [{ number: 1, turns: 9, ended: "2026-01-01T10:02:00Z", review }] };
  await act(async () => root.render(<TaskSession key="n1" task={task as unknown as TaskView} />));
  await settle();
  expect(thread().querySelector("[data-session-verdict]")!.textContent).toBe("The reviewer gave no verdictthe reviewer did not finish");
});

test("why a reviewer gave no verdict is said in the app's language", async () => {
  vi.stubGlobal("navigator", { ...navigator, language: "es-ES" });
  vi.resetModules();
  const react = await import("react");
  const other = (await import("react-dom/client")).createRoot(box.appendChild(document.createElement("div")));
  const { default: Session } = await import("./TaskSession");
  said = [];
  steps = [{ name: "review-1", from: 0, size: 1, events: [] }];
  const review = { approved: false, summary: "", problem: "the reviewer did not finish" };
  const task = { id: "n2", task: "A job", state: "failed", ended: "2026-01-01T11:00:00Z", rounds: [{ number: 1, turns: 9, ended: "2026-01-01T10:02:00Z", review }] };
  await react.act(async () => other.render(<Session task={task as unknown as TaskView} />));
  await react.act(() => new Promise<void>((done) => setTimeout(done, 20)));
  expect(box.querySelector("[data-session-verdict]")!.textContent).toBe("El revisor no dio veredictoel revisor no terminó");
  await react.act(async () => other.unmount());
});
