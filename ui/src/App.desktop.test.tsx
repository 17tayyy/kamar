import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { endTimers } from "./app/endTimers";

// The page inside the desktop app, which reaches it by the hooks it leaves in window.kamar and hears what it posts.
const frame = { projects: [], waiting: 0, pulls: 0, computers: [], accounts: [], paused: true };
const status = { running: [], waiting_for_user: [], ended_last_day: [], repos: [], queue_paused_since: "2026-01-01T00:00:00Z" };
const board = { ideas: [], issues: [], working: [], waiting: [], ended: [], ended_yesterday: 0, github: { state: "ok" }, linear: { state: "none" } };
const prs = { yours: [], others: [], bots: [], working: [], merged: [], recent: 0, repos: [], authors: [] };
const proposal = { id: "7", state: "pending", why: "Issues", items: [{ kind: "issue", title: "Trim the logs" }], created: "2026-01-01T00:00:00Z" };
const query = "app=Kamar+desktop&v=dev";

interface Hooks {
  newTask: () => void;
  togglePause: () => void;
  open: (path: string) => void;
  idea?: () => void;
}
const hooks = () => (window as unknown as { kamar?: Hooks }).kamar!;

let posted: string[] = [];
let sent: { path: string; body: unknown }[] = [];
let held: Promise<void> | undefined;
let shown: string[] = [];
let looking = true;
let worker = { running: true };
let login = false;
let tell: (e: object) => void = () => {};
let stream: { onopen?: () => void; onerror?: () => void };
let shut = async () => {};
let act: typeof import("react").act;

endTimers();
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  sessionStorage.clear();
  [posted, sent, shown, held, looking, login, worker] = [[], [], [], undefined, true, false, { running: true }];
  vi.spyOn(document, "hasFocus").mockImplementation(() => looking);
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal("chrome", {
    webview: {
      postMessage(m: string) {
        posted.push(m);
        if (m.startsWith("kamar:worker:")) queueMicrotask(() => window.dispatchEvent(new CustomEvent("kamar:worker", { detail: { state: worker } })));
      },
    },
  });
  vi.stubGlobal(
    "Notification",
    class {
      static permission = "granted";
      constructor(title: string) {
        shown.push(title);
      }
    },
  );
  vi.stubGlobal(
    "EventSource",
    class {
      readyState = 1;
      onopen?: () => void;
      onmessage?: (e: { data: string }) => void;
      constructor() {
        stream = this;
        tell = (e) => this.onmessage?.({ data: JSON.stringify(e) });
      }
      close() {}
    },
  );
  const answers: Record<string, unknown> = {
    "/me": {},
    "/frame": frame,
    "/status": status,
    "/board": board,
    "/prs": prs,
    "/inbox/marks": {},
    "/history": { days: [] },
    "/proposals/7": proposal,
  };
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    if (login) return { type: "opaqueredirect", status: 0 };
    const path = url.replace("/api", "").split("?")[0];
    if (init?.method === "POST") {
      if (path !== "/presence") sent.push({ path, body: JSON.parse(String(init.body)) });
      return Response.json({});
    }
    if (path === "/frame" || path === "/status") await held;
    return Response.json(answers[path] ?? []);
  });
});

afterEach(async () => {
  await shut();
  shut = async () => {};
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open(app: "new" | "old", at = "/pulls?" + query) {
  await shut();
  if (app === "new") localStorage.setItem("kamar.app.new", "on");
  history.replaceState(null, "", at);
  vi.resetModules();
  act = (await import("react")).act;
  const { createRoot } = await import("react-dom/client");
  const { App } = await import("./App");
  const box = document.body.appendChild(document.createElement("div"));
  const root = createRoot(box);
  shut = async () => {
    await act(async () => root.unmount());
    box.remove();
  };
  await act(async () => root.render(<App />));
  await settle();
}

const here = () => location.pathname + location.search;

test("a notification of Windows opens what it is about in the page that is open, and nothing of another site", async () => {
  for (const app of ["new", "old"] as const) {
    await open(app);
    const page = hooks();
    await act(async () => page.open("/chat/c1?from=notice"));
    expect(here()).toBe("/chat/c1?from=notice");
    for (const bad of ["//evil.example.org/x", "/\\evil.example.org", "/\t/evil.example.org", "https://evil.example.org", "chat/c2", ""]) await act(async () => page.open(bad));
    expect(here()).toBe("/chat/c1?from=notice");
    localStorage.clear();
  }
});

test("an address with a query of its own opens the same with the desktop app's beside it", async () => {
  await open("new", "/?work=wait:proposal:7&" + query);
  expect(location.pathname).toBe("/");
  expect(new URLSearchParams(location.search).get("work")).toBe("wait:proposal:7");
  expect(document.querySelector('[data-deed="create"]')).not.toBeNull();
  localStorage.clear();
  await open("old", "/?work=wait:proposal:7&" + query);
  expect(here()).toBe("/inbox?open=proposal:7");
});

test("the tray notes an idea in the new app as the key c does, and has a new task in the old one", async () => {
  const panel = () => document.querySelector('[data-panel="idea"]');
  await open("new");
  expect(panel()).toBeNull();
  await act(async () => hooks().idea!());
  await settle();
  expect(location.pathname).toBe("/");
  expect(panel()).not.toBeNull();

  localStorage.clear();
  await open("old");
  expect(hooks().idea).toBeUndefined();
  await act(async () => hooks().newTask());
  expect(document.querySelector('[role="dialog"]')).not.toBeNull();
});

test("an idea asked while the new app loads opens once it has", async () => {
  let answer = () => {};
  held = new Promise((done) => (answer = done));
  await open("new", "/?" + query);
  await act(async () => hooks().idea!());
  expect(document.querySelector('[data-panel="idea"]')).toBeNull();
  await act(async () => answer());
  await settle();
  expect(document.querySelector('[data-panel="idea"]')).not.toBeNull();
});

test("the tray's pause waits for kamar to say whether the queue is paused, and goes once", async () => {
  for (const app of ["new", "old"] as const) {
    let answer = () => {};
    held = new Promise((done) => (answer = done));
    sent = [];
    await open(app);
    await act(async () => hooks().togglePause());
    await settle();
    expect(sent).toEqual([]);
    await act(async () => answer());
    await settle();
    expect(sent).toEqual([{ path: "/queue", body: { paused: false } }]);
    localStorage.clear();
  }
});

test("a desktop app of before opens its window for the pause, which the page does", async () => {
  await open("new", "/?" + query + "&tray=togglePause");
  expect(sent).toEqual([{ path: "/queue", body: { paused: false } }]);
  expect(location.search).not.toContain("tray");
});

const words = (what: string) => document.body.textContent!.includes(what);
// said is what the page told the app of whether it shows the user what kamar tells.
const said = () => posted.filter((m) => m.startsWith("kamar:looking:")).map((m) => JSON.parse(m.slice("kamar:looking:".length)));

async function notify(key: string, command?: string) {
  await act(async () => {
    tell({ type: "desktop", data: { title: key, body: "", key, path: "/tasks/1", command } });
    tell({ type: "notify", data: { kind: "tasks", tag: key, url: "/tasks/1", title: key, body: "" } });
  });
  await settle();
}

test("a notification shows once: in the page while the user looks at it, and else by Windows", async () => {
  localStorage.setItem("kamar.notify.open", "1");
  await open("new");
  const page = performance.timeOrigin;
  expect(said()).toEqual([{ is: true, page, n: 1 }]);
  await notify("In front");
  expect(words("In front")).toBe(true);

  looking = false;
  await act(async () => void window.dispatchEvent(new Event("blur")));
  expect(said().at(-1)).toEqual({ is: false, page, n: 2 });
  await notify("Behind");
  expect(words("Behind")).toBe(false);
  expect(shown).toEqual([]);

  // With a command of the user's, or no worker here, Windows shows nothing of the app's, and the page does as before.
  await notify("By a command", "my-notifier");
  worker = { running: false };
  await notify("No worker");
  expect(shown).toEqual(["By a command", "No worker"]);
});

test("Windows shows the notifications while kamar's events do not reach the page in front", async () => {
  await open("new");
  expect(said().at(-1).is).toBe(true);
  await act(async () => stream.onerror?.());
  expect(said().at(-1).is).toBe(false);
  await act(async () => stream.onopen?.());
  expect(said().at(-1).is).toBe(true);
});

test("Windows shows the notifications once the login in front of kamar ended, while the user writes", async () => {
  await open("new", "/?" + query);
  await act(async () => hooks().idea!());
  await settle();
  const idea = document.querySelector<HTMLTextAreaElement>('[data-panel="idea"] textarea')!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(idea, "Say hello in Welsh");
    idea.dispatchEvent(new Event("input", { bubbles: true }));
  });
  login = true;
  await act(async () => hooks().togglePause());
  await settle();
  expect(idea.isConnected && idea.value).toBe("Say hello in Welsh");
  expect(said().at(-1).is).toBe(false);

  // Its events may still come: the page leaves to Windows what the app shows there, and shows what it does not.
  await notify("By Windows");
  expect(words("By Windows")).toBe(false);
  worker = { running: false };
  await notify("By the page");
  expect(words("By the page")).toBe(true);

  login = false;
  await act(async () => stream.onopen?.());
  expect(said().at(-1).is).toBe(true);
});
