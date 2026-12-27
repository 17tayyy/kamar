import { readFileSync } from "node:fs";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { endTimers } from "./endTimers";
import type { AppPage } from "./pages";
import { settingsDouble } from "./settingsDouble";

type Root = import("react-dom/client").Root;

const hour = 3_600_000;
const frame = {
  projects: [
    { name: "shop", repos: ["acme/shop"], running: 2 },
    { name: "blog", repos: ["acme/blog", "acme/theme"], running: 0 },
  ],
  waiting: 3,
  pulls: 1,
  computers: [
    { name: "", online: true, slots: 2, running: 1 },
    { name: "desk", online: false, slots: 3, running: 0 },
  ],
  accounts: [
    {
      name: "work",
      email: "work@example.com",
      tasks: true,
      usage: {
        five_hour_used_percent: 54,
        five_hour_resets: new Date(Date.now() + hour).toISOString(),
        week_used_percent: 31,
        week_resets: new Date(Date.now() + 42 * hour).toISOString(),
      },
    },
    { name: "me", email: "me@example.com", usage: { five_hour_used_percent: 38, week_used_percent: 62 } },
  ],
};

let asked: string[] = [];
let sent: { path: string; body: unknown }[] = [];
let answers: Record<string, unknown> = {};
let held: Promise<void> | undefined;
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;
let streams = 0;

endTimers();
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  asked = [];
  sent = [];
  held = undefined;
  phone = false;
  streams = 0;
  answers = { "/me": {}, "/frame": frame, "/test": { says: "first" }, "/other": { says: "other" }, "/settings/window": settingsDouble() };
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: phone && query.includes("820"), addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      constructor() {
        streams++;
      }
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    if (init?.method === "POST") {
      if (path !== "/presence") sent.push({ path, body: JSON.parse(String(init.body)) });
      return Response.json({ id: "t9" });
    }
    asked.push(path);
    await held;
    const found = answers[path] ?? answers[path.split("?")[0]];
    return found instanceof Response ? found.clone() : Response.json(found ?? []);
  });
  history.replaceState(null, "", "/pulls");
});

afterEach(async () => {
  await close();
  vi.unstubAllGlobals();
});

async function close() {
  if (root) await act(async () => root!.unmount());
  root = undefined;
  box?.remove();
}

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

// open opens the app as a browser does: with nothing in memory, and with what the device keeps.
async function open(app: "frame" | "all" = "frame") {
  await close();
  vi.resetModules();
  asked = [];
  act = (await import("react")).act;
  const { createRoot } = await import("react-dom/client");
  const { appPages } = await import("./pages");
  const { NewShell } = await import("./NewShell");
  const { TooltipProvider } = await import("~/components/ui/tooltip");
  const { App } = await import("~/App");
  const show = (data: { says: string }) => <p data-slot="test-page">{data.says}</p>;
  const made: Record<string, AppPage["whole"]> = { pulls: { path: "/test", show }, history: { path: "/other", show } };
  const pages = appPages.map((p) => ({ ...p, whole: made[p.name] }));
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () =>
    root!.render(
      app === "all" ? (
        <App />
      ) : (
        <TooltipProvider>
          <NewShell pages={pages} />
        </TooltipProvider>
      ),
    ),
  );
}

const $ = (selector: string) => document.querySelector<HTMLElement>(selector);
const click = (el: Element | null) => act(async () => (el as HTMLElement).click());
const key = (k: string) => act(async () => void window.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
const button = (words: string, within = "body") =>
  [...document.querySelector(within)!.querySelectorAll<HTMLElement>("button, a")].find((b) => (b.getAttribute("aria-label") || b.textContent || "").includes(words))!;

test("a new page asks for one thing besides the frame, and opens the next time with what the device kept", async () => {
  let answer = () => {};
  held = new Promise((done) => (answer = done));
  await open();
  expect(asked).toEqual(["/frame", "/test"]);
  expect($('[data-slot="loading"]')).not.toBeNull();
  expect($('[data-slot="test-page"]')).toBeNull();
  await act(async () => answer());
  await settle();
  expect($('[data-slot="test-page"]')?.textContent).toBe("first");
  expect($('[data-slot="loading"]')).toBeNull();
  // Behind it, the other page and the settings, once.
  expect(asked).toEqual(["/frame", "/test", "/other", "/settings/window"]);

  answers["/test"] = { says: "second" };
  held = new Promise((done) => (answer = done));
  await open();
  expect(asked.toSorted()).toEqual(["/frame", "/test"]);
  expect($('[data-slot="test-page"]')?.textContent).toBe("first");
  expect($('[data-page="board"]')?.textContent).toContain("3");
  await act(async () => answer());
  await settle();
  expect($('[data-slot="test-page"]')?.textContent).toBe("second");

  // The page loaded behind opens whole, with no animation in between.
  held = new Promise(() => {});
  await click($('[data-page="history"]'));
  expect($('[data-slot="test-page"]')?.textContent).toBe("other");
});

test("a page that does not load says why, and one with something kept keeps showing it", async () => {
  answers["/test"] = Response.json({ error: "no disk" }, { status: 500 });
  await open();
  await settle();
  expect(box.textContent).toContain("no disk");
  answers["/test"] = { says: "back" };
  await click(button("Try again"));
  await settle();
  expect($('[data-slot="test-page"]')?.textContent).toBe("back");
  answers["/test"] = Response.json({ error: "no disk" }, { status: 500 });
  await open();
  await settle();
  expect($('[data-slot="test-page"]')?.textContent).toBe("back");
  expect($('main [role="status"]')?.textContent).toContain("may be old: no disk");
});

test("the frame says why it does not load, with a way to try again and to go back, and that it is old when it had something", async () => {
  localStorage.setItem("kamar.app.new", "on");
  answers["/frame"] = Response.json({ error: "no disk" }, { status: 500 });
  await open();
  await settle();
  expect($("[data-frame]")).toBeNull();
  expect(box.textContent).toContain("no disk");
  answers["/frame"] = frame;
  await click(button("Try again"));
  await settle();
  expect($('[data-page="board"]')?.textContent).toContain("3");
  expect($('main [role="status"]')).toBeNull();
  answers["/frame"] = Response.json({ error: "no disk" }, { status: 500 });
  await open();
  await settle();
  expect($('[data-page="board"]')?.textContent).toContain("3");
  expect($('main [role="status"]')?.textContent).toContain("may be old: no disk");
  localStorage.removeItem("kamar.kept:/frame");
  await open();
  await settle();
  await click(button("Back to the old one"));
  expect(localStorage.getItem("kamar.app.new")).toBeNull();
});

test("without connection it asks whether the device is paired one request at a time, and listens to kamar once", async () => {
  localStorage.setItem("kamar.app.new", "on");
  await open();
  await settle();
  answers["/me"] = Response.json({ error: "restarting" }, { status: 502 });
  history.replaceState(null, "", "/chat/none");
  vi.useFakeTimers();
  try {
    const wait = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
    await open("all");
    await wait(100);
    const before = asked.filter((p) => p === "/me").length;
    let answer = () => {};
    held = new Promise((done) => (answer = done));
    answers["/me"] = {};
    await wait(20_000);
    expect(asked.filter((p) => p === "/me")).toHaveLength(before + 1);
    expect(streams).toBe(0);
    await act(async () => answer());
    await wait(20_000);
    expect(asked.filter((p) => p === "/me")).toHaveLength(before + 1);
    expect(streams).toBe(1);
  } finally {
    vi.useRealTimers();
  }
});

test("what the device keeps goes when it is unpaired", async () => {
  localStorage.setItem("kamar.app.new", "on");
  await open();
  await settle();
  const keptNow = () => Object.keys(localStorage).filter((k) => k.startsWith("kamar.kept:"));
  expect(keptNow().length).toBeGreaterThan(1);
  for (const path of ["/me", "/frame", "/test", "/other"]) answers[path] = Response.json({ error: "not paired" }, { status: 401 });
  await open("all");
  await settle();
  expect(keptNow()).toEqual([]);
  expect($("[data-frame]")).toBeNull();
});

test("with something kept, the new app opens though kamar does not answer, and says so", async () => {
  localStorage.setItem("kamar.app.new", "on");
  await open();
  await settle();
  for (const path of ["/me", "/frame"]) answers[path] = Response.json({ error: "restarting" }, { status: 502 });
  history.replaceState(null, "", "/chat/none");
  await open("all");
  await settle();
  expect($('[data-page="board"]')?.textContent).toContain("3");
  expect($('main [role="status"]')?.textContent).toContain("No connection");
});

test("the switch in today's bar opens the new app at the same address, and the new one goes back", async () => {
  Object.assign(answers, { "/status": { running: [], waiting_for_user: [], ended_last_day: [], repos: [] }, "/inbox/marks": {} });
  await open("all");
  await settle();
  expect($("[data-frame]")).toBeNull();
  expect(document.documentElement.dataset.app).toBeUndefined();
  await click(document.querySelector('[role="switch"]'));
  await settle();
  expect($('[data-frame="new"]')).not.toBeNull();
  // On the page itself, for what is drawn out of the frame.
  expect(document.documentElement.dataset.app).toBe("new");
  expect(location.pathname).toBe("/pulls");
  expect($('[data-page="pulls"]')?.getAttribute("aria-current")).toBe("page");
  expect(localStorage.getItem("kamar.app.new")).toBe("on");
  await click(button("Back to the old one"));
  await settle();
  expect($("[data-frame]")).toBeNull();
  expect(document.documentElement.dataset.app).toBeUndefined();
  expect(location.pathname).toBe("/pulls");
  expect(localStorage.getItem("kamar.app.new")).toBeNull();
});

test("a page there is not leads to the board, or to Now in the old app", async () => {
  Object.assign(answers, { "/status": { running: [], waiting_for_user: [], ended_last_day: [], repos: [] }, "/inbox/marks": {} });
  for (const [on, words] of [
    ["on", "Go to the Board"],
    ["", "Go to Now"],
  ]) {
    localStorage.setItem("kamar.app.new", on);
    history.replaceState(null, "", "/nowhere");
    await open("all");
    await settle();
    expect($("main")?.textContent).toContain("There is no such page");
    expect($('main [data-slot="empty"] a')?.textContent).toBe(words);
    expect($('main [data-slot="empty"] a')?.getAttribute("href")).toBe("/");
  }
});

test("the bar has the six pages, what waits and the projects with what runs", async () => {
  localStorage.setItem("kamar.app.new", "on");
  await open();
  expect([...document.querySelectorAll("[data-page]")].map((p) => p.getAttribute("href"))).toEqual(["/", "/pulls", "/tasks", "/schedules", "/brain", "/settings/performance"]);
  expect($('[data-page="board"]')?.textContent).toContain("3 things wait for you");
  expect($('[data-project="shop"]')?.textContent).toContain("2 running");
  await click($('[data-project="blog"]'));
  expect(localStorage.getItem("kamar.project")).toBe("blog");
  expect($('[data-project="blog"]')?.getAttribute("aria-pressed")).toBe("true");
  expect($("main h1")?.textContent).toBe("PRs");
  await click(button("Take the filter off"));
  expect(localStorage.getItem("kamar.project")).toBeNull();
});

test("the plan's panel says which computer is paused, once it runs nothing", async () => {
  for (const [running, says] of [
    [0, "deskPaused"],
    [1, "desk1 of 3"],
  ] as const) {
    answers["/frame"] = { ...frame, computers: [{ name: "desk", online: true, paused: true, slots: 3, running }] };
    await open();
    await click($('[data-pop-opens="plan"]'));
    expect($('[data-computer="desk"]')!.textContent).toBe(says);
  }
});

test("the foot opens the plan, which closes with another press, with Escape and with a press outside", async () => {
  await open();
  const foot = () => $('[data-pop-opens="plan"]')!;
  expect(foot().textContent).toBe("work31 %me62 %");
  const panel = () => $("[data-pop]");
  const meters = () =>
    [...panel()!.querySelectorAll('[role="meter"]')].map((m) => [
      m.getAttribute("aria-label"),
      m.getAttribute("aria-valuenow"),
      m.querySelector<HTMLElement>('[data-slot="clock"]')?.style.left,
    ]);
  await click(foot());
  expect(meters()).toEqual([
    ["Week", "31", "75%"],
    ["Five hours", "54", "80%"],
    ["Week", "62", undefined],
    ["Five hours", "38", undefined],
  ]);
  expect(panel()!.textContent).toContain("kamar's work uses it");
  expect(panel()!.textContent).toContain("Your sessions use it");
  expect([...panel()!.querySelectorAll("[data-computer]")].map((c) => c.textContent)).toEqual(["kamar's server1 of 2", "deskOff"]);
  await click(foot());
  expect(panel()).toBeNull();
  await click(foot());
  await key("Escape");
  expect(panel()).toBeNull();
  await click(foot());
  const press = (el: Element) => act(async () => void el.dispatchEvent(new Event("pointerdown", { bubbles: true })));
  await press(panel()!.querySelector("h2")!);
  expect(panel()).not.toBeNull();
  await press($("main")!);
  expect(panel()).toBeNull();
});

test("C notes an idea, of a project or of none, and keeps what was written until it is saved", async () => {
  await open();
  const panel = () => $('[data-panel="idea"]');
  await key("c");
  // Its panel is beside the board, with its row marked in the bar.
  expect(location.pathname).toBe("/");
  expect($("main")!.contains(panel())).toBe(true);
  expect($('[role="dialog"]')).toBeNull();
  expect(button("Note an idea").getAttribute("aria-pressed")).toBe("true");
  expect(document.activeElement).toBe($("textarea"));
  const text = $("textarea") as HTMLTextAreaElement;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(text, "Gift cards");
    text.dispatchEvent(new Event("input", { bubbles: true }));
  });
  // It closes with Escape, once what is over it did, and by leaving the board, and keeps what was written.
  await act(async () => void window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true, cancelable: true })));
  await act(async () => void document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true })));
  expect([$('[role="combobox"]'), !!panel()]).toEqual([null, true]);
  await key("Escape");
  expect([panel(), button("Note an idea").getAttribute("aria-pressed")]).toEqual([null, "false"]);
  await key("c");
  await click($('[data-page="history"]'));
  expect(panel()).toBeNull();
  await key("c");
  expect(($("textarea") as HTMLTextAreaElement).value).toBe("Gift cards");
  const inside = (words: string) => [...panel()!.querySelectorAll("button")].find((b) => b.textContent?.includes(words))!;
  await click(inside("blog"));
  await click(inside("Save the idea"));
  expect(sent).toEqual([{ path: "/ideas", body: { text: "Gift cards", project: "blog", files: [] } }]);
  expect(panel()).toBeNull();
  // What it says it saved opens as any other work does.
  answers["/ideas/t9"] = { id: "t9", text: "Gift cards", files: [], from: "app", state: "open", created: new Date().toISOString() };
  await click([...document.querySelectorAll("button")].find((b) => b.textContent?.includes("Open"))!);
  expect(location.pathname + location.search).toBe("/?work=idea:t9");
  await key("c");
  expect(($("textarea") as HTMLTextAreaElement).value).toBe("");
});

test("while an idea is noted the board under it takes no keys, and keeps its view and its filter", async () => {
  const at = new Date().toISOString();
  const line = { pull: "acme/shop#7", title: "Fix the login", author: "ann", state: "open", created: at, head_sha: "abc", files: 1, additions: 2, deletions: 1 };
  const questions = [{ question: "Which one?", options: [{ label: "Red" }, { label: "Blue" }] }];
  Object.assign(answers, {
    "/status": { repos: [{ repo: "acme/shop" }], running: [], waiting_for_user: [], ended_last_day: [] },
    "/inbox/marks": { read: [], gone: [] },
    "/happened": { tasks_ended: [{ id: "t2", state: "failed", why: "It broke", repo: "acme/shop", task: "Dark mode", created: at, ended: at }], releases: [] },
    "/pulls?state=open&limit=500": [line],
    "/pulls/acme/shop/7": { ...line, body: "", files_touched: [] },
    "/pulls/acme/shop/7/activity": { checks: [] },
    "/chats": [{ id: "c1", title: "Colours", state: "waiting", asks: { request: "r1", tool: "AskUserQuestion", at, permission: { id: "r1", input: { questions } } } }],
  });
  const press = (k: string) => act(async () => void document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  const does = [
    ["/?repo=acme%2Fshop", "pull:", "mm", "/pulls/acme/shop/7/act"],
    ["/?view=notices", "notice:end:t2", "e", "/inbox/marks"],
    ["/?type=questions", "chat:", "1", "/chats/c1/permissions/r1"],
  ];
  history.replaceState(null, "", "/");
  await open();
  for (const [address, row, keys, path] of does) {
    sent = [];
    history.replaceState(null, "", address);
    await act(async () => void window.dispatchEvent(new PopStateEvent("popstate")));
    await settle();
    await click($(`[data-ib^="${row}"]`));
    await press("c");
    expect(location.pathname + location.search).toBe(address);
    // The focus leaves the text for a project, and then for nothing.
    button("blog", '[data-panel="idea"]').focus();
    for (const k of keys) await press(k);
    (document.activeElement as HTMLElement).blur();
    for (const k of keys) await press(k);
    expect(sent).toEqual([]);
    await press("Escape");
    expect($('[data-panel="idea"]')).toBeNull();
    for (const k of keys) await press(k);
    expect(sent.map((s) => s.path)).toEqual([path]);
  }
});

test("/ searches tasks, pull requests, notes, what is automatic and settings, and Enter opens the first", async () => {
  Object.assign(answers, {
    "/tasks": [
      { id: "t1", task: "Appearance of the cart", state: "running", phase: "gates", repo: "acme/shop" },
      { id: "t2", task: "Appearance of the posts", state: "done", pr_state: "merged", repo: "acme/theme" },
    ],
    "/pulls": [{ pull: "acme/shop#7", title: "Fix the login", state: "open" }],
    "/memory/notes": [{ path: "a.md", name: "a", title: "The cart has a cache", description: "Corrected by the user: For a day. It said before: The cart has a cache" }],
    "/schedules": [
      { id: "s1", name: "Linear every Monday", task: "Look at what is new" },
      { id: "s2", name: "Dependencies", task: "Update them" },
    ],
    "/guards": [
      { id: "g1", name: "Red main", kind: "ci", start: "auto", repos: [] },
      { id: "g2", name: "Línear errors", kind: "errors", start: "auto", repos: [] },
    ],
  });
  await open();
  await key("/");
  const box = () => $('[role="combobox"]') as HTMLInputElement;
  const options = () => [...document.querySelectorAll('[role="option"]')].map((o) => o.textContent);
  await settle(20);
  expect(options().slice(0, 2)).toEqual(["BoardGo to", "PRsGo to"]);
  // Each task says its project and its column, by an icon of where it stands.
  const tasks = ["Appearance of the cartshop · Running", "Appearance of the postsblog · Finished"];
  expect(options().slice(6)).toEqual(tasks);
  const icons = () => [...document.querySelectorAll('[role="option"] [role="img"]')].map((i) => i.getAttribute("aria-label"));
  expect(icons()).toEqual(["Check", "Merged"]);
  const type = async (words: string) => {
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(box(), words);
      box().dispatchEvent(new Event("input", { bubbles: true }));
    });
    await settle(220);
  };
  await type("linear");
  const auto = ["Linear every MondayAutomatic", "Línear errorsAutomatic"];
  expect(options()).toEqual([
    ...tasks,
    "Fix the loginshop · PR 7",
    "The cart has a cacheBrain",
    ...auto,
    "Prepare each issue of LinearSettings · Agents",
    "Issues from Linear come in automaticSettings · What it does alone",
    "LinearSettings · Connections",
    "Look for issues everySettings · Connections",
  ]);
  expect(icons()).toEqual(["Check", "Merged", "Someone else's PR"]);
  const enter = () => act(async () => void box().dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true })));
  await enter();
  expect(location.pathname + location.search).toBe("/?work=t1");

  // What is automatic is asked for once each time the search opens, and opens where it is changed.
  Object.assign(answers, { "/tasks": [], "/pulls": [], "/memory/notes": [] });
  asked = [];
  await key("/");
  await type("red");
  await type("red main");
  expect(options()).toEqual(["Red mainAutomatic"]);
  expect(asked.filter((path) => path === "/guards" || path === "/schedules")).toHaveLength(2);
  await enter();
  expect(location.pathname + location.search).toBe("/guards?open=g1");
});

test("on a phone there are five tabs, and all of the frame that is pressed is at least 40 px high", async () => {
  phone = true;
  // A page of before keeps the project's menu on top, where a new one has its title.
  history.replaceState(null, "", "/guards");
  await open();
  const tabs = $('nav[aria-label="Pages"]')!;
  expect([...tabs.querySelectorAll("a, button")].map((b) => b.querySelector("span:not(.sr-only)")?.textContent || b.textContent)).toEqual([
    "Board",
    "PRs",
    "History",
    "Brain",
    "More",
  ]);
  const css = readFileSync("src/index.css", "utf8");
  const px = (name: string) => Number(new RegExp(`--spacing-${name}: (\\d+)px`).exec(css)?.[1]);
  const high = (el: Element) => {
    const size = /(?:^| )(?:min-h|h|size)-(app-[a-z-]+)(?: |$)/.exec(el.className)?.[1];
    return size ? px(size) : el.className.includes("h-full") ? px(/ h-(app-tabs) /.exec(` ${el.parentElement!.className} `)![1]) : 0;
  };
  const all = () => [
    ...document.querySelectorAll("[data-frame] > header button, nav a, nav button, [data-pop] a, [data-pop] button, [data-panel] button, [role=dialog] button, [role=option]"),
  ];
  const check = (least: number) => {
    expect(all().length).toBeGreaterThanOrEqual(least);
    for (const el of all()) expect(high(el), el.textContent || el.getAttribute("aria-label") || "").toBeGreaterThanOrEqual(40);
  };
  check(9);
  await click($('[data-pop-opens="more"]'));
  expect($("[data-pop]")!.textContent).toBe("AutomaticPerformancePlan usageSettingsBack to the old one");
  check(14);
  await click(button("Plan usage"));
  expect($("[data-pop]")!.querySelectorAll('[role="meter"]')).toHaveLength(4);
  await click($('[data-pop-opens="projects"]'));
  check(12);
  await click(button("Note an idea"));
  check(12);
  await key("Escape");
  await click(document.querySelector('[data-frame] > header [aria-label="Search"]'));
  check(12);
});
