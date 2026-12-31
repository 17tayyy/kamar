import { readFileSync } from "node:fs";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { App } from "./App";
import { endTimers } from "./app/endTimers";
import { settingsDouble } from "./app/settingsDouble";
import { moved } from "./router";

// Each address kamar's server writes, which internal/address/address.go builds, and its own test holds to this file.
const written: Record<string, string> = JSON.parse(readFileSync("../internal/address/testdata/addresses.json", "utf8"));

const has = (selector: string) => !!document.querySelector(selector);
const at = () => location.pathname + location.search;
const work = (id: string) => has(`[data-panel="work"][data-work="${id}"]`);
const settings = (section: string) => document.querySelector<HTMLElement>("[data-settings]")?.dataset.settings === section;

// What each one opens. One that is not here has no place in the app until somebody says which.
const opens: Record<string, () => boolean> = {
  Task: () => work("t1"),
  Pull: () => work("acme/shop/7") && has('[data-look="pulls"]'),
  Page: () => has('main iframe[src^="/p/p1/"]'),
  Guard: () => work("watch:g1"),
  Proposal: () => has('[data-deed="create"]'),
  Board: () => has("[data-board]"),
  Yesterday: () => at() === "/tasks?day=yesterday" && has('[data-page="history"][aria-current="page"]'),
  NextRelease: () => at() === "/tasks?filter=to_release" && has('[data-page="history"][aria-current="page"]'),
  Notices: () => settings("notices"),
  Computers: () => settings("computers"),
  GitHub: () => at() === "/?settings=connections/github" && document.querySelector("[data-settings] h1")?.textContent === "GitHub",
  Keys: () => settings("projects") && at().includes("settings-repo="),
};

const answers: Record<string, unknown> = {
  "/me": {},
  "/frame": { projects: [{ name: "shop", repos: ["acme/shop"], running: 0 }], waiting: 0, computers: [], accounts: [] },
  "/board": { ideas: [], issues: [], working: [], waiting: [], ended: [], ended_yesterday: 0, github: { state: "ok" }, linear: { state: "none" } },
  "/prs": { today: "2026-12-22", counts: { open: 0, merged: 0, closed: 0 }, open: [], days: [], repos: [], authors: [] },
  "/history": { days: [], pulls: 0 },
  "/settings/window": settingsDouble(),
  "/work/t1": {
    task: { id: "t1", state: "running", task: "A job", asked: "A job", repo: "acme/shop", source: "", created: "2026-01-01T00:00:00Z", started: "2026-01-01T00:00:00Z" },
  },
  "/proposals/7": { id: "7", state: "pending", why: "Issues", items: [{ kind: "issue", title: "Trim the logs" }], created: "2026-01-01T00:00:00Z" },
  "/pages/p1": {
    page: { id: "p1", title: "Plan", version: 1, updated: "2026-12-17T12:00:00Z" },
    versions: [{ version: 1, frame: "/p/p1/1/x-y/", files: ["index.html"] }],
    comments: [],
  },
};

let root: Root;
let box: HTMLElement;

endTimers();
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string) => {
    const answer = answers[url.replace("/api", "").split("?")[0]];
    return answer ? Response.json(answer) : new Promise(() => {});
  });
});
afterEach(async () => {
  await act(async () => root.unmount());
  box.remove();
  vi.unstubAllGlobals();
});

test.each(Object.entries(written))("what the server writes as %s opens its own: %s", async (name, address) => {
  // The address as it is, and not one the app has to take elsewhere because it changed.
  expect(moved(address)).toBe(address);
  history.replaceState(null, "", address);
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () => root.render(<App />));
  expect(opens[name], `${name} has no place in the app: say in opens what it opens`).toBeDefined();
  for (let i = 0; i < 50 && !opens[name](); i++) await act(() => new Promise<void>((done) => setTimeout(done, 20)));
  expect(opens[name](), `${address} leads to ${at()}`).toBe(true);
  expect(box.textContent).not.toContain("There is no such page");
});
