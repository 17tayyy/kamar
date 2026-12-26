import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test } from "vitest";
import { SidebarFoot } from "./SidebarFoot";

let root: Root;
let box: HTMLElement;

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
});

afterEach(() => {
  act(() => root.unmount());
  box.remove();
});

const meters = () => [...box.querySelectorAll('[role="meter"]')].map((m) => `${m.getAttribute("aria-label")} ${m.getAttribute("aria-valuenow")}`);

test("the foot shows the plan of each account by its name when the chats have their own", () => {
  const tasks = { account: "factory@example.com", five_hour_used_percent: 20, week_used_percent: 88, week_pause_percent: 90 };
  const chats = { account: "me@example.com", five_hour_used_percent: 5, week_used_percent: 9 };
  act(() => root.render(<SidebarFoot chatPlans={[chats]} computers={[]} path="/" plan={tasks} />));
  expect([...box.querySelectorAll("[data-plan]")].map((g) => g.getAttribute("aria-label"))).toEqual([
    "Plan usage: Tasks · factory@example.com",
    "Plan usage: Chats · me@example.com",
  ]);
  expect(meters()).toEqual(["Plan usage: Tasks: 5 hours 20", "Plan usage: Tasks: Week 88", "Plan usage: Chats: 5 hours 5", "Plan usage: Chats: Week 9"]);
});

test("with one account the foot names none", () => {
  act(() => root.render(<SidebarFoot computers={[]} path="/" plan={{ five_hour_used_percent: 20, week_used_percent: 88 }} />));
  expect(meters()).toEqual(["Plan usage: 5 hours 20", "Plan usage: Week 88"]);
  expect(box.textContent).not.toContain("Tasks");
});

test("an account of the chats whose plan kamar could not read says so by its name", () => {
  const tasks = { account: "factory@example.com", five_hour_used_percent: 20, week_used_percent: 88 };
  const chats = { account: "me@example.com", five_hour_used_percent: 0, week_used_percent: 0 };
  for (const [plan, says] of [
    [{ ...chats, no_data: true }, "No data"],
    [{ ...chats, stale: true }, "No recent data"],
  ] as const) {
    act(() => root.render(<SidebarFoot chatPlans={[plan]} computers={[]} path="/" plan={tasks} />));
    expect(box.querySelector('[data-plan="Chats"]')?.textContent).toBe(`Chatsme@example.com${says}`);
    expect(meters()).toHaveLength(2);
  }
});

test("a computer in pause says so, and how many tasks it still runs until they end", () => {
  const computers = [
    { name: "", online: true, running: 0 },
    { name: "desk", online: true, running: 0, paused: true },
    { name: "laptop", online: true, running: 1, paused: true },
  ];
  act(() => root.render(<SidebarFoot computers={computers} path="/" />));
  expect([...box.querySelectorAll("[data-computer]")].map((c) => c.textContent)).toEqual(["kamar's serveridle", "deskpaused", "laptop1 task"]);
});
