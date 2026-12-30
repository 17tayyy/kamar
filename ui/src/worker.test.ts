import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { expect, test, vi } from "vitest";

// The service worker as the browser runs it, with the windows that are open.
function worker(open: string[]) {
  const handlers: Record<string, (e: unknown) => void> = {};
  const windows = open.map((url) => ({ url, focus: vi.fn(async () => {}), postMessage: vi.fn() }));
  const self = {
    addEventListener: (type: string, run: (e: unknown) => void) => void (handlers[type] = run),
    location: { origin: "https://kamar.example" },
    registration: { scope: "https://kamar.example/", showNotification: vi.fn(async () => {}) },
    clients: { matchAll: async () => windows, openWindow: vi.fn(async () => {}), claim: async () => {} },
    skipWaiting: () => {},
  };
  runInNewContext(readFileSync("public/sw.js", "utf8"), { self, URL });
  const send = async (type: string, event: object) => {
    let done: Promise<unknown> | undefined;
    handlers[type]({ ...event, waitUntil: (p: Promise<unknown>) => (done = p) });
    await done;
  };
  return { self, windows, send };
}

const pressed = { notification: { close: () => {}, data: { url: "/tasks/1a2b" } } };

test("a push shows its notification, with the page it is about", async () => {
  const { self, send } = worker([]);
  await send("push", { data: { json: () => ({ title: "Task done", body: "Greet", tag: "task:1a2b", url: "/tasks/1a2b" }) } });
  expect(self.registration.showNotification).toHaveBeenCalledWith("Task done", expect.objectContaining({ body: "Greet", tag: "task:1a2b", data: { url: "/tasks/1a2b" } }));
});

test("a notification opens its page in the app when no window of it is open", async () => {
  const { self, send } = worker([]);
  await send("notificationclick", pressed);
  expect(self.clients.openWindow).toHaveBeenCalledWith("/tasks/1a2b");
});

test("a notification takes the window of this app to its page", async () => {
  const { self, windows, send } = worker(["https://kamar.example/pulls"]);
  await send("notificationclick", pressed);
  expect(windows[0].focus).toHaveBeenCalled();
  expect(windows[0].postMessage).toHaveBeenCalledWith({ type: "open", path: "/tasks/1a2b" });
  expect(self.clients.openWindow).not.toHaveBeenCalled();
});

test("a notification leaves a tab with one of kamar's files alone, and goes to the app", async () => {
  const file = "https://kamar.example/api/tasks/1a2b/evidence/6/page.png";
  const alone = worker([file]);
  await alone.send("notificationclick", pressed);
  expect(alone.self.clients.openWindow).toHaveBeenCalledWith("/tasks/1a2b");
  expect(alone.windows[0].focus).not.toHaveBeenCalled();

  const beside = worker([file, "https://kamar.example/pulls"]);
  await beside.send("notificationclick", pressed);
  expect(beside.windows[1].postMessage).toHaveBeenCalledWith({ type: "open", path: "/tasks/1a2b" });
  expect(beside.windows[0].postMessage).not.toHaveBeenCalled();
  expect(beside.self.clients.openWindow).not.toHaveBeenCalled();
});
