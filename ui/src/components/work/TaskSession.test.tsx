import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { again } from "~/data/api";
import type { TaskView } from "~/data/work";
import TaskSession from "./TaskSession";

let said: { seq: number; text: string; at: string }[] = [];
let root: Root;
let box: HTMLElement;

beforeEach(async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  said = Array.from({ length: 70 }, (_, i) => ({ seq: i, text: `said ${i}.`, at: "" }));
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal("fetch", async (url: string) => Response.json(url.includes("/messages") ? said : { steps: [] }));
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
