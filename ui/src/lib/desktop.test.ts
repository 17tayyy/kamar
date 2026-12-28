import { afterEach, expect, test, vi } from "vitest";

const said: { text: string; o?: { sub?: string; kind?: string } }[] = [];
vi.mock("~/components/Toast", () => ({ toast: (text: string, o?: { sub?: string; kind?: string }) => said.push({ text, o }) }));

const { startTray, trayAsked } = await import("./desktop");
const hooks = () => (window as unknown as { kamar: Record<string, (x?: unknown) => void> }).kamar;

afterEach(() => {
  said.length = 0;
  history.replaceState(null, "", "/");
});

test("the tray's idea and pause reach the page, also from a desktop app of before, and its update says how it goes", () => {
  const tray = { idea: vi.fn(), newTask: vi.fn(), togglePause: vi.fn(), open: vi.fn() };
  const stop = startTray(tray);
  hooks().idea();
  hooks().newTask();
  hooks().togglePause();
  expect([tray.idea, tray.newTask, tray.togglePause].map((hook) => hook.mock.calls.length)).toEqual([1, 1, 1]);
  hooks().updateWaits(2);
  hooks().updateFailed("no room on the disk");
  expect(said).toEqual([
    expect.objectContaining({ text: "The desktop app updates when its 2 pieces of work end" }),
    { text: "The desktop app could not update itself", o: { sub: "no room on the disk", kind: "error" } },
  ]);
  stop();
  expect((window as unknown as { kamar?: object }).kamar).toBeUndefined();
});

test("a window opened for a tray action says which once, and its address keeps the rest", () => {
  history.replaceState(null, "", "/tasks?tray=newTask&repo=api#top");
  expect(trayAsked()).toBe("newTask");
  expect(location.pathname + location.search + location.hash).toBe("/tasks?repo=api#top");
  expect(trayAsked()).toBe("");
});
