import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { setDraft } from "~/data/drafts";
import { StopTask, stopTask, stopTasks } from "./StopTask";

const task = { id: "r1", task: "Search with typos", state: "running" } as const;
let sent: { path: string; body: unknown }[] = [];
let refuse = "";
let root: Root;
let box: HTMLElement;

beforeEach(async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  [sent, refuse] = [[], ""];
  setDraft("stop:r1", "");
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    sent.push({ path: url.replace("/api", ""), body: JSON.parse(String(init?.body)) });
    return refuse ? Response.json({ error: refuse }, { status: 409 }) : Response.json({});
  });
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () => root.render(<StopTask />));
});

afterEach(async () => {
  await act(async () => root.unmount());
  box.remove();
  vi.unstubAllGlobals();
});

const field = () => document.querySelector<HTMLTextAreaElement>('[role="dialog"] textarea');
const ask = () => act(async () => stopTask(task));
const press = (el: Element, key: string) => act(async () => void el.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true })));
const write = (text: string) =>
  act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(field(), text);
    field()!.dispatchEvent(new Event("input", { bubbles: true }));
  });

test("the reason written stays when the window closes without stopping, and Enter stops with it", async () => {
  await ask();
  await write("It goes the wrong way");
  await act(async () => [...document.querySelectorAll<HTMLElement>('[role="dialog"] button')].find((b) => b.textContent === "Cancel")!.click());
  expect(field()).toBeNull();
  expect(sent).toEqual([]);
  await ask();
  expect(field()?.value).toBe("It goes the wrong way");
  await press(field()!, "Enter");
  expect(sent).toEqual([{ path: "/tasks/r1/cancel", body: { reason: "It goes the wrong way" } }]);
  expect(field()).toBeNull();
  await ask();
  expect(field()?.value).toBe("");
});

test("the reason is not lost when the page leaves before kamar answers", async () => {
  vi.stubGlobal("fetch", () => new Promise(() => {}));
  await ask();
  await write("Not needed");
  await act(async () => document.querySelector<HTMLElement>('[data-deed="stop-sure"]')!.click());
  window.dispatchEvent(new Event("pagehide"));
  expect(JSON.parse(sessionStorage.getItem("kamar.tabDrafts") || "[]")).toContainEqual(["stop:r1", "Not needed"]);
  sessionStorage.clear();
});

test("the reason comes back to its field when kamar does not stop it", async () => {
  refuse = "it just ended";
  await ask();
  await write("Not needed");
  await act(async () => document.querySelector<HTMLElement>('[data-deed="stop-sure"]')!.click());
  await act(async () => {});
  await ask();
  expect(field()?.value).toBe("Not needed");
});

test("one that waits for a person or for an answer is cancelled, in words of its own", async () => {
  for (const state of ["needs_human", "waiting"] as const) {
    sent = [];
    await act(async () => stopTask({ ...task, id: state, state }));
    const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!;
    expect(dialog.getAttribute("aria-label"), state).toBe("Cancel the work");
    expect([...dialog.querySelectorAll("button")].map((b) => b.textContent)).toContain("Keep it");
    await write("Not worth it");
    await act(async () => document.querySelector<HTMLElement>('[data-deed="stop-sure"]')!.click());
    expect(sent, state).toEqual([{ path: `/tasks/${state}/cancel`, body: { reason: "Not worth it" } }]);
  }
});

test("several are stopped together, with one reason", async () => {
  await act(async () => stopTasks([task, { ...task, id: "w1", state: "waiting" }]));
  expect(document.querySelector('[role="dialog"]')!.getAttribute("aria-label")).toBe("Stop 2 pieces of work");
  await write("Not now");
  await act(async () => document.querySelector<HTMLElement>('[data-deed="stop-sure"]')!.click());
  expect(sent.map((s) => s.path)).toEqual(["/tasks/r1/cancel", "/tasks/w1/cancel"]);
  expect(sent.map((s) => s.body)).toEqual([{ reason: "Not now" }, { reason: "Not now" }]);
});
