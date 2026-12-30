import { afterEach, expect, test, vi } from "vitest";
import { followNotifications, startNotices } from "./notifications";

test("a notification pressed with the app open takes the window to its page, and to no other site", () => {
  const worker = new EventTarget();
  const opened: string[] = [];
  followNotifications(worker, (url) => opened.push(url));
  const say = (data: unknown) => worker.dispatchEvent(new MessageEvent("message", { data }));

  say({ type: "open", path: "/tasks/1a2b?tab=changes" });
  expect(opened).toEqual(["/tasks/1a2b?tab=changes"]);
  for (const data of [null, "open", { type: "other", path: "/" }, { type: "open" }, { type: "open", path: "//example.com/x" }, { type: "open", path: "/\\example.com" }]) say(data);
  expect(opened).toHaveLength(1);
});

test("a browser with no service worker has nothing to listen to", () => {
  expect(() => followNotifications(undefined)).not.toThrow();
});

// A device that turned notifications on while the app was at /next/ has a service worker there, which the browser never
// updates again now that its script answers with a redirect.
function oldDevice(subscribed: boolean) {
  const calls: { url: string; body?: unknown }[] = [];
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    calls.push({ url, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    return Response.json(url === "/api/push" ? { ready: true, key: "AQAB", subscriptions: [] } : {});
  });
  vi.stubGlobal("isSecureContext", true);
  vi.stubGlobal("PushManager", class {});
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  vi.stubGlobal("Notification", Object.assign(class {}, { permission: "granted", requestPermission: async () => "granted" }));
  const before = { endpoint: "https://push.example/old", unsubscribe: vi.fn(async () => true) };
  const now = { endpoint: "https://push.example/new", options: {}, toJSON: () => ({ endpoint: "https://push.example/new", keys: { p256dh: "k", auth: "a" } }) };
  const old = { scope: "https://kamar.example/next/", pushManager: { getSubscription: async () => (subscribed ? before : null) }, unregister: vi.fn(async () => true) };
  const here = { scope: "https://kamar.example/", pushManager: { getSubscription: async () => null, subscribe: vi.fn(async () => now) }, unregister: vi.fn(async () => true) };
  Object.defineProperty(navigator, "serviceWorker", {
    configurable: true,
    value: { getRegistrations: async () => [old, here], register: async () => here, addEventListener() {} },
  });
  return { calls, before, old, here };
}

afterEach(() => {
  vi.unstubAllGlobals();
  delete (navigator as { serviceWorker?: unknown }).serviceWorker;
});

test("the app unregisters the service worker of its old address, and the notifications that came through it come here", async () => {
  const { calls, before, old, here } = oldDevice(true);
  const stop = startNotices();
  await vi.waitFor(() => expect(old.unregister).toHaveBeenCalled());
  stop();
  expect(here.unregister).not.toHaveBeenCalled();
  expect(here.pushManager.subscribe).toHaveBeenCalledTimes(1);
  const pushed = calls.filter((c) => c.url.startsWith("/api/push/"));
  expect(pushed.map((c) => c.url)).toEqual(["/api/push/subscribe", "/api/push/unsubscribe"]);
  expect(pushed[0].body).toMatchObject({ endpoint: "https://push.example/new" });
  expect(pushed[1].body).toEqual({ endpoint: "https://push.example/old" });
  expect(before.unsubscribe).toHaveBeenCalled();
});

test("a service worker of the old address that took no notifications is only unregistered", async () => {
  const { calls, old, here } = oldDevice(false);
  const stop = startNotices();
  await vi.waitFor(() => expect(old.unregister).toHaveBeenCalled());
  stop();
  expect(here.pushManager.subscribe).not.toHaveBeenCalled();
  expect(calls.filter((c) => c.url.startsWith("/api/push"))).toEqual([]);
});

// A browser that takes notifications, before a kamar that knows the subscriptions given.
function subscribed(known: string[], permission = "granted") {
  const calls: { url: string; body?: unknown }[] = [];
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    calls.push({ url, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    return Response.json(url === "/api/push" ? { ready: true, key: "AQAB", subscriptions: known.map((endpoint) => ({ endpoint })) } : {});
  });
  vi.stubGlobal("isSecureContext", true);
  vi.stubGlobal("PushManager", class {});
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  vi.stubGlobal("Notification", Object.assign(class {}, { permission, requestPermission: async () => permission }));
  const sub = (endpoint: string) => ({
    endpoint,
    options: {},
    toJSON: () => ({ endpoint, keys: { p256dh: "k", auth: "a" } }),
    unsubscribe: vi.fn(async () => ((has = null), true)),
  });
  const first = sub("https://push.example/first");
  let has: ReturnType<typeof sub> | null = first;
  const here = { scope: "https://kamar.example/", pushManager: { getSubscription: async () => has, subscribe: vi.fn(async () => (has = sub("https://push.example/second"))) } };
  Object.defineProperty(navigator, "serviceWorker", { configurable: true, value: { getRegistrations: async () => [here], register: async () => here, addEventListener() {} } });
  return { first, here, pushes: () => calls.filter((c) => c.url.startsWith("/api/push")) };
}

test("a device kamar forgot, removed and paired again, takes notifications again by itself", async () => {
  vi.resetModules();
  const { startNotices } = await import("./notifications");
  const { first, pushes } = subscribed([]);
  const stop = startNotices();
  await vi.waitFor(() => expect(pushes().map((c) => c.url)).toContain("/api/push/subscribe"));
  stop();
  expect(first.unsubscribe).toHaveBeenCalled();
  expect(pushes().at(-1)?.body).toMatchObject({ endpoint: "https://push.example/second" });
});

test.each([
  ["kamar knows it", ["https://push.example/first"], "granted", ["/api/push"]],
  ["the user took its permission away", [], "denied", []],
])("a device's subscription stays as it is when %s", async (_, known, permission, asked) => {
  vi.resetModules();
  const { startNotices } = await import("./notifications");
  const { first, here, pushes } = subscribed(known, permission);
  const stop = startNotices();
  await new Promise((r) => setTimeout(r, 50));
  stop();
  expect(first.unsubscribe).not.toHaveBeenCalled();
  expect(here.pushManager.subscribe).not.toHaveBeenCalled();
  expect(pushes().map((c) => c.url)).toEqual(asked);
});
