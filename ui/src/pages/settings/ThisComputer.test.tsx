import { act, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ThisComputer } from "./ThisComputer";

const state = { enabled: false, machine: "", hostname: "desk", running: false };
const asked: { action: string; force?: boolean; machine?: string; token?: string }[] = [];
let answer: (m: { action: string; force?: boolean }) => object;

vi.mock("~/lib/desktop", () => ({
  askWorker: (m: { action: string }) => {
    asked.push(m);
    return Promise.resolve(answer(m));
  },
}));

let root: ReturnType<typeof createRoot>;
let box: HTMLElement;
async function show(page: ReactNode) {
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () => root.render(page));
}
const press = (name: string) => act(async () => [...box.querySelectorAll("button")].find((b) => b.textContent === name)!.click());

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => new Response(JSON.stringify(url.endsWith("/machines/connect") ? { token: "made-up" } : {}))),
  );
  asked.length = 0;
});
afterEach(async () => {
  await act(async () => root.unmount());
  box.remove();
  vi.unstubAllGlobals();
});

test("the desktop app's computer is connected and starts to run tasks", async () => {
  answer = (m) => ({ state: m.action === "enable" ? { ...state, enabled: true, machine: "desk" } : state });
  await show(<ThisComputer machines={[]} />);
  expect(box.querySelector<HTMLInputElement>('[aria-label="Name"]')!.value).toBe("desk");
  await press("Use this computer for work");
  expect(asked.at(-1)).toMatchObject({ action: "enable", machine: "desk", token: "made-up", slots: 3 });
  expect(box.textContent).toContain("Starting as desk");
});

test("stopping it says first which tasks it would cancel", async () => {
  const on = { ...state, enabled: true, machine: "desk" };
  answer = (m) => ({ state: m.action === "disable" ? (m.force ? state : { ...on, tasks: 2 }) : on });
  await show(<ThisComputer machines={[]} />);
  await press("Stop using it");
  expect(box.textContent).toContain("It is running 2 pieces of work");
  await press("Cancel them and stop");
  expect(asked.at(-1)).toMatchObject({ action: "disable", force: true });
  expect(box.textContent).toContain("Use this computer for work");
});
