import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { App } from "./App";

// A device kamar does not know, which asks for a code and waits for the user to approve it.
let paired: boolean;
let approved: boolean;
let sent: [string, unknown][];
let root: Root;

const answers: Record<string, unknown> = {
  "/frame": { projects: [], waiting: 0, pulls: 0, computers: [], accounts: [] },
  "/board": { ideas: [], issues: [], working: [], waiting: [], ended: [], ended_yesterday: 0, github: { state: "ok" }, linear: { state: "none" } },
};

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.useFakeTimers();
  localStorage.clear();
  [paired, approved, sent] = [false, false, []];
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "").split("?")[0];
    if (path === "/pair") {
      sent.push([path, JSON.parse(String(init!.body))]);
      return Response.json({ id: "p1", code: "ABCD-EFGH", approve: "kamar pair ABCD-EFGH", expires: new Date(Date.now() + 60_000).toISOString() });
    }
    if (path === "/pair/p1") return Response.json({ state: (paired = approved) ? "paired" : "waiting" });
    if (!paired) return Response.json({ error: "pair this device" }, { status: 401 });
    return Response.json(answers[path] ?? (path === "/me" ? {} : []));
  });
  document.body.innerHTML = '<div id="root"></div>';
  root = createRoot(document.getElementById("root")!);
});
afterEach(async () => {
  await act(async () => root.unmount());
  history.replaceState(null, "", "/");
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const wait = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
const says = () => document.body.textContent!;

test("a device pairs once its code is approved, and the app opens where it was going", async () => {
  history.replaceState(null, "", "/?view=notices");
  await act(async () => root.render(<App />));
  await wait(50);
  expect(says()).toContain("ABCD-EFGH");
  expect(document.querySelector("[data-frame]")).toBeNull();
  await wait(3_000);
  expect(says()).toContain("ABCD-EFGH");
  approved = true;
  await wait(2_000);
  expect(says()).toContain("Paired");
  await wait(1_500);
  expect(document.querySelector('[data-frame="new"]')).not.toBeNull();
  expect(document.querySelector("[data-inbox]")).not.toBeNull();
  expect(location.pathname + location.search).toBe("/");
});

test("a device is called as the desktop app says", async () => {
  history.replaceState(null, "", "/?app=Desktop%20app");
  await act(async () => root.render(<App />));
  await wait(50);
  expect(sent).toEqual([["/pair", { name: "Desktop app" }]]);
});
