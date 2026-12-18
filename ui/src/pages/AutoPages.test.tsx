import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { AnyRun, Guard, Schedule } from "~/data/work";

// kamar, as these pages see it: its scheduled tasks and guards, what it was sent, and whether it takes changes.
let schedules: Schedule[];
let guards: Guard[];
let runs: AnyRun[];
let sent: [string, any][];
let read: string[];
let takes: boolean;
let root: Root;
let pages: typeof import("./SchedulesPage") & typeof import("./GuardsPage") & typeof import("./TasksPage");

const schedule = (more = {}): Schedule => ({
  id: "s1",
  name: "Weekly review",
  repo: "acme/api",
  task: "Review production",
  when: { kind: "week", days: ["mon"], at: "09:00" },
  when_text: "",
  zone: "UTC",
  start: "ask",
  machine: "",
  report: false,
  on: true,
  created: "2030-03-01T09:00:00Z",
  ...more,
});
const guard = (more = {}): Guard => ({ id: "g1", name: "Red main", kind: "ci", repos: [], start: "auto", cap: 1, machine: "", on: true, created: "2030-03-01T09:00:00Z", ...more });
const run = (cursor: string, more: Partial<AnyRun>): AnyRun => ({ cursor, at: "2030-03-04T09:00:00Z", id: "s1", name: "Weekly review", zone: "UTC", ...more });
const line = (id: string, more = {}) => ({ id, state: "backlog", repo: "acme/api", task: "Task " + id, start: "manual", created: "2030-03-04T09:00:00Z", ...more });
let tasks: object[];

// ran is how kamar gives the runs of one of them: none at all when it never ran.
const ran = (list: object[]) => (list.length ? { runs: list } : {});

// edit keeps what was sent as kamar does: with no spaces around it, the days from Sunday on and the repositories sorted.
function edit(of: string, id: string, { when, days, day, at, every, ...body }: any) {
  const week = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"];
  const told = { ...body, name: body.name.trim() };
  if (of === "guards") {
    guards = guards.map((g) => (g.id === id ? { ...g, ...told, repos: [...body.repos].sort() } : g));
    return guards.find((g) => g.id === id);
  }
  const kept = { kind: when, day, at, every, days: days && [...days].sort((a, b) => week.indexOf(a) - week.indexOf(b)) };
  schedules = schedules.map((s) => (s.id === id ? { ...s, ...told, task: body.task.trim(), when: kept } : s));
  return schedules.find((s) => s.id === id);
}

function answer(path: string, body?: any): unknown {
  const [page, search] = path.split("?");
  if (body && !takes) return 502;
  if (page === "/schedules" && body) return (schedules = [...schedules, schedule({ ...body, id: "s9", when: { kind: body.when, ...body } })]).at(-1);
  if (page === "/schedules") return schedules;
  if (page === "/guards" && body) return (guards = [...guards, guard({ ...body, id: "g9" })]).at(-1);
  if (page === "/guards") return guards;
  const switched = /^\/(schedules|guards)\/(\w+)\/switch$/.exec(page);
  if (switched?.[1] === "schedules") return (schedules = schedules.map((s) => (s.id === switched[2] ? { ...s, on: body.on } : s)))[0];
  if (switched) return (guards = guards.map((g) => (g.id === switched[2] ? { ...g, on: body.on } : g)))[0];
  const edited = /^\/(schedules|guards)\/(\w+)\/edit$/.exec(page);
  if (edited) return edit(edited[1], edited[2], body);
  if (/^\/schedules\/\w+/.test(page)) return { ...schedules.find((s) => page.includes(s.id)), ...ran(runs.flatMap((r) => r.schedule || [])) };
  if (/^\/guards\/\w+/.test(page)) return { ...guards.find((g) => page.includes(g.id)), ...ran(runs.flatMap((r) => r.guard || [])) };
  if (page === "/runs") return runs.slice(0, Number(new URLSearchParams(search).get("limit")));
  if (page === "/status") return { repos: [{ repo: "acme/api" }, { repo: "acme/web" }], running: [], waiting_for_user: [], ended_last_day: [] };
  if (page === "/settings") return { strange: { zone: "UTC" }, error_trackers: [] };
  if (page === "/tasks") return search.includes("state=ended") ? tasks.filter((x: any) => x.state !== "backlog") : tasks.filter((x: any) => x.state === "backlog");
  if (page === "/issues") return { issues: [], repos: [], linear: { state: "none" }, github: { state: "none" } };
  return page === "/autostart" ? { tasks: [] } : [];
}

beforeEach(async () => {
  vi.resetModules();
  vi.useFakeTimers();
  localStorage.clear();
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const watcher = class {
    observe() {}
    disconnect() {}
  };
  vi.stubGlobal("IntersectionObserver", watcher);
  vi.stubGlobal("ResizeObserver", watcher);
  schedules = [schedule()];
  guards = [guard()];
  runs = [];
  tasks = [];
  sent = [];
  read = [];
  takes = true;
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    const body = init?.body ? JSON.parse(init.body as string) : undefined;
    if (body) sent.push([path, body]);
    else read.push(path);
    const said = answer(path, body);
    return new Response(JSON.stringify(said === 502 ? { error: "bad gateway" } : (said ?? [])), { status: said === 502 ? 502 : 200 });
  });
  document.body.innerHTML = '<div id="root"></div>';
  pages = { ...(await import("./SchedulesPage")), ...(await import("./GuardsPage")), ...(await import("./TasksPage")) };
  root = createRoot(document.getElementById("root")!);
});
afterEach(async () => {
  await act(async () => root.unmount());
  history.replaceState(null, "", "/");
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const wait = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
const show = async (address: string, page: React.ReactNode) => {
  history.replaceState(null, "", address);
  await act(async () => root.render(page));
  await wait(200);
};
const says = () => document.body.textContent!;
const button = (name: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => (b.getAttribute("aria-label") || b.textContent)!.includes(name))!;
const press = async (name: string) => {
  await act(async () => button(name).click());
  await wait(0);
};
const write = async (id: string, text: string) => {
  const box = document.getElementById(id) as HTMLInputElement;
  const set = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(box), "value")!.set!;
  await act(async () => {
    set.call(box, text);
    box.dispatchEvent(new Event("input", { bubbles: true }));
  });
};
const onNow = () => document.querySelector('[role="switch"]')!.getAttribute("aria-checked");

test("a scheduled task is made from its page, and stays open with what it says", async () => {
  await show("/schedules?open=new", <pages.SchedulesPage />);
  await write("sched-name", "Upgrade");
  await write("sched-task", "Upgrade the dependencies");
  await press("Each month");
  await press("Asks for your OK");
  await press("Create");
  await wait(500);
  expect(sent).toEqual([
    ["/schedules", { name: "Upgrade", repo: "acme/api", task: "Upgrade the dependencies", when: "month", day: 1, at: "09:00", start: "ask", machine: "", report: false, on: true }],
  ]);
  expect(location.search).toBe("?open=s9");
  expect(document.querySelector("aside h2")!.textContent).toBe("Upgrade");
});

test("what kamar does not take stays written, with the reason", async () => {
  await show("/schedules?open=s1", <pages.SchedulesPage />);
  await write("sched-name", "Daily review");
  takes = false;
  await press("Save");
  expect((document.getElementById("sched-name") as HTMLInputElement).value).toBe("Daily review");
  expect(document.querySelector('[role="alert"]')!.textContent).toBe("bad gateway");
});

test("a switch turns at once, and goes back when kamar does not take it", async () => {
  await show("/schedules", <pages.SchedulesPage />);
  await act(async () => button("Turn off").click());
  expect(onNow()).toBe("false");
  await wait(3_000);
  expect(onNow()).toBe("false");
  takes = false;
  await press("Turn on");
  await wait(100);
  expect(onNow()).toBe("false");
  await act(async () => root.render(<pages.GuardsPage />));
  await wait(200);
  takes = true;
  await press("Turn off: Red main");
  expect(sent.at(-1)).toEqual(["/guards/g1/switch", { on: false }]);
  expect(onNow()).toBe("false");
});

test("the latest runs of both come together, each with its task or why it made none", async () => {
  runs = [
    run("guard:2", { id: "g1", name: "Red main", kind: "ci", cap: 1, guard: { seq: 2, at: "2030-03-04T09:00:00Z", repo: "acme/api", outcome: "flaky", subject: "test" } }),
    run("schedule:2", { schedule: { at: "2030-03-04T09:00:00Z", by: "time", skipped: "its task before, abc123, is backlog still" } }),
    run("schedule:1", { schedule: { at: "2030-03-03T09:00:00Z", by: "hand", task: "abc123", state: "backlog", start: "ask" } }),
  ];
  for (const [address, page] of [
    ["/schedules", <pages.SchedulesPage />],
    ["/guards", <pages.GuardsPage />],
  ] as const) {
    await show(address, page);
    const lines = [...document.querySelectorAll('section[aria-label="Latest runs"] li')];
    expect(lines.map((l) => l.querySelector("a")!.getAttribute("href"))).toEqual(["/guards?open=g1", "/schedules?open=s1", "/schedules?open=s1"]);
    expect(lines[0].textContent).toContain("flaky");
    expect(lines[1].textContent).toContain("abc123 had not ended");
    expect(lines[2].textContent).toContain("abc123, waits for your OK");
    expect(lines[2].querySelector('a[href="/tasks/abc123"]')).not.toBeNull();
  }
});

test("Escape closes the editor, but not over what is written and not saved", async () => {
  const escape = () => act(async () => void document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  for (const [address, page, name, was] of [
    ["/schedules?open=s1", <pages.SchedulesPage />, "sched-name", "Weekly review"],
    ["/guards?open=g1", <pages.GuardsPage />, "guard-name", "Red main"],
  ] as const) {
    await show(address, page);
    await write(name, "Half written");
    await escape();
    expect((document.getElementById(name) as HTMLInputElement).value).toBe("Half written");
    await write(name, was);
    await escape();
    expect(document.getElementById(name)).toBeNull();
  }
  await show("/schedules?open=new", <pages.SchedulesPage />);
  await escape();
  expect(location.search).toBe("");
});

test("Escape closes the editor once saved, though kamar writes it in its own way", async () => {
  const escape = () => act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  const task = () => document.getElementById("sched-task") as HTMLTextAreaElement;
  const writeTask = (text: string) =>
    act(async () => {
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(task(), text);
      task().dispatchEvent(new Event("input", { bubbles: true }));
    });
  await show("/schedules?open=s1", <pages.SchedulesPage />);
  await writeTask("Review production\nand staging\n");
  await press("Sun");
  await escape();
  expect(task()).not.toBeNull();
  await press("Save");
  expect(sent.at(-1)![1]).toMatchObject({ task: "Review production\nand staging\n", days: ["mon", "sun"] });
  expect(task().value).toBe("Review production\nand staging");
  await writeTask("Something else");
  await escape();
  expect(task().value).toBe("Something else");
  await press("Save");
  await escape();
  expect(task()).toBeNull();

  await show("/guards?open=g1", <pages.GuardsPage />);
  await write("guard-name", "Red main ");
  await press("web");
  await press("api");
  await press("Save");
  expect(sent.at(-1)![1]).toMatchObject({ name: "Red main ", repos: ["acme/web", "acme/api"] });
  await escape();
  expect(document.getElementById("guard-name")).toBeNull();
});

test("what is written while it is being saved stays", async () => {
  await show("/schedules?open=s1", <pages.SchedulesPage />);
  const name = () => document.getElementById("sched-name") as HTMLInputElement;
  await write("sched-name", "Daily review");
  await act(async () => {
    button("Save").click();
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(name(), "Daily review of all");
    name().dispatchEvent(new Event("input", { bubbles: true }));
  });
  await wait(100);
  expect(sent.at(-1)![1].name).toBe("Daily review");
  expect(name().value).toBe("Daily review of all");
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  expect(name().value).toBe("Daily review of all");
});

test("Escape reaches the editor in the whole app, with the focus in no field", async () => {
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      addEventListener() {}
      close() {}
    },
  );
  // jsdom has no animations to wait for.
  Element.prototype.getAnimations ??= () => [];
  const { App } = await import("~/App");
  await show("/guards?open=g1", <App />);
  await wait(500);
  expect(document.getElementById("guard-name")).not.toBeNull();
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true })));
  expect(document.getElementById("guard-name")).toBeNull();
});

test("what the user started leaves out what a scheduled task or a guard made", async () => {
  tasks = [line("t1", { scheduled: { id: "s1", name: "Weekly review" } }), line("t2", { guard: { id: "g1", name: "Red main" } }), line("t3")];
  await show("/tasks", <pages.TasksPage />);
  await press("Started by me");
  expect([...document.querySelectorAll("[data-list-row]")].map((r) => r.getAttribute("href"))).toEqual(["/tasks/t3"]);
});

test("one for any computer says so where its tasks run", async () => {
  schedules = [schedule({ machine: "any" })];
  guards = [guard({ machine: "any" })];
  await show("/schedules?open=s1", <pages.SchedulesPage />);
  expect(document.querySelector("aside")!.textContent).toContain("Any computer");
  await show("/guards?open=g1", <pages.GuardsPage />);
  expect(document.querySelector("aside")!.textContent).toContain("Any computer");
});

test("one that never ran says so where its runs go", async () => {
  await show("/schedules?open=s1", <pages.SchedulesPage />);
  expect(document.querySelector("aside section")!.textContent).toContain("Never ran");
  await show("/guards?open=g1", <pages.GuardsPage />);
  expect(document.querySelector("aside section")!.textContent).toContain("Never went off");
});

test("only a few runs show until all are asked for", async () => {
  runs = Array.from({ length: 8 }, (_, i) => run("schedule:" + i, { schedule: { at: "2030-03-04T09:00:00Z", by: "time", skipped: "why " + i } }));
  await show("/schedules", <pages.SchedulesPage />);
  const count = () => document.querySelectorAll('section[aria-label="Latest runs"] li').length;
  expect(count()).toBe(5);
  await press("Show all");
  await wait(200);
  expect(count()).toBe(8);
  await press("Show fewer");
  expect(count()).toBe(5);
});

test("the latest runs are those of the project chosen, also all of them", async () => {
  runs = Array.from({ length: 8 }, (_, i) => run("schedule:" + i, { schedule: { at: "2030-03-04T09:00:00Z", by: "time", skipped: "why " + i } }));
  localStorage.setItem("kamar.project", "Acme & co");
  await show("/guards", <pages.GuardsPage />);
  await press("Show all");
  await wait(200);
  const asked = read.filter((path) => path.startsWith("/runs"));
  expect(new Set(asked.map((path) => new URLSearchParams(path.split("?")[1]).get("project")))).toEqual(new Set(["Acme & co"]));
  expect(asked.some((path) => path.includes("limit=60"))).toBe(true);
});

test("a task an agent made from a conversation says so, and opens it", async () => {
  tasks = [line("t1", { chat: "c1" }), line("t2")];
  await show("/tasks", <pages.TasksPage />);
  expect(says().match(/From a conversation/g)!.length).toBe(document.querySelectorAll('a[href="/tasks/t1"] button[title="From a conversation"]').length);
  await press("From a conversation");
  expect(location.pathname).toBe("/chat/c1");
});

test("a guard of errors asks for a tracker, and one of idle pull requests sends no cap", async () => {
  await show("/guards?open=new", <pages.GuardsPage />);
  await write("guard-name", "Sleepy");
  await press("New error");
  expect(button("Create").disabled).toBe(true);
  await press("Idle pull request");
  await press("Create");
  await wait(300);
  expect(sent).toEqual([["/guards", { name: "Sleepy", kind: "stale_pulls", repos: [], start: "notify", machine: "", on: true, days: 3 }]]);
  expect(location.search).toBe("?open=g9");
});

test("a task says which one made it, and those that came to nothing say what they are", async () => {
  tasks = [line("t1", { start: "ask", scheduled: { id: "s1", name: "Weekly review" } }), line("t2", { state: "failed", guard: { id: "g1", name: "Red main" } })];
  await show("/tasks", <pages.TasksPage />);
  expect(says()).toContain("Scheduled: Weekly review");
  expect(says()).toContain("Asks for your OK");
  await press("Unsuccessful");
  expect(says()).toContain("The tasks that failed");
  expect(says()).not.toContain("Weekly review");
  await press("Guard: Red main");
  expect(location.pathname + location.search).toBe("/guards?open=g1");
});
