import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { App } from "./App";
import { keep, kept } from "./data/kept";
import { t } from "./i18n";
import { navigate } from "./router";
import { page } from "./version";

const frame = { projects: [], waiting: 0, pulls: 0, computers: [], accounts: [] };
const prs = { yours: [], others: [], bots: [], working: [], merged: [], recent: 0, repos: [], authors: [] };

let answer: (path: string) => Response | Promise<Response>;
let root: Root;
let box: HTMLElement;

const silent = () => new Response("", { status: 502, statusText: "" });
const board = { ideas: [], issues: [], working: [], waiting: [], ended: [], ended_yesterday: 0, github: { state: "ok" }, linear: { state: "none" } };
const works = (path: string) => Response.json({ "/frame": frame, "/prs": prs, "/board": board }[path.split("?")[0]] ?? (path === "/me" ? {} : []));
const settle = (ms = 30) => act(() => vi.advanceTimersByTimeAsync(ms));

async function open(address: string) {
  navigate(address);
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () => root.render(<App />));
  await settle();
}

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.useFakeTimers();
  localStorage.clear();
  sessionStorage.clear();
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string) => answer(url.replace("/api", "")));
});
afterEach(async () => {
  await act(async () => root.unmount());
  box.remove();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("a login in front of kamar that ended goes to it, and what this device kept stays and shows", async () => {
  keep("/frame", frame);
  const reload = vi.spyOn(page, "reload").mockImplementation(() => {});
  answer = () => ({ type: "opaqueredirect", status: 0 }) as Response;
  await open("/pulls");
  expect(reload).toHaveBeenCalledTimes(1);
  expect(kept("/frame")).toEqual(frame);
  expect(box.querySelector('[data-frame="new"]')).not.toBeNull();
});

test("a login that lets the page through and not what it asks for is not gone to again and again: the user goes", async () => {
  const reload = vi.spyOn(page, "reload").mockImplementation(() => {});
  answer = () => ({ type: "opaqueredirect", status: 0 }) as Response;
  await open("/pulls");
  await settle(10 * 60_000);
  expect(reload).toHaveBeenCalledTimes(1);
  expect(box.textContent).toContain(t("gate.signedOutTitle"));
  await act(async () => box.querySelector("button")!.click());
  expect(reload).toHaveBeenCalledTimes(2);
});

test("a device that is not paired any more loses what it kept", async () => {
  keep("/frame", frame);
  answer = () => Response.json({ error: "pair this device" }, { status: 401 });
  await open("/pulls");
  expect(kept("/frame")).toBeUndefined();
  expect(box.querySelector('[data-frame="new"]')).toBeNull();
});

test("without kamar and with nothing kept, an error without words says so, and the app opens by itself once it answers", async () => {
  answer = silent;
  await open("/pulls");
  expect(box.textContent).toContain(t("gate.unreachableTitle"));
  answer = works;
  await settle(6_000);
  expect(box.querySelector('[data-frame="new"]')).not.toBeNull();
  expect(box.textContent).not.toContain(t("gate.unreachableTitle"));
});

test("without kamar, a work that was not opened before says that it needs it, and comes once kamar answers", async () => {
  keep("/frame", frame);
  keep("/prs", prs);
  answer = silent;
  await open("/pulls?work=a1");
  expect(box.querySelector("aside [role=alert]")?.textContent).toContain(t("gate.away"));
  expect(box.querySelector("[data-slot=loading]")).toBeNull();
  expect(box.textContent).toContain(t("live.off"));
  answer = (path) => (path === "/work/a1" ? Response.json({ error: "no such work" }, { status: 404 }) : works(path));
  await settle(6_000);
  expect(box.querySelector("aside [role=alert]")?.textContent).toContain(t("detail.gone"));
  expect(box.textContent).not.toContain(t("live.off"));
});
