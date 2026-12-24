import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Auto, AutoGuard, AutoRun, AutoSchedule } from "~/data/auto";

type Root = import("react-dom/client").Root;

const frame = {
  projects: [
    { name: "shop", repos: ["acme/shop"], running: 0 },
    { name: "blog", repos: ["acme/blog"], running: 0 },
  ],
  waiting: 0,
  pulls: 0,
  stopped: 1,
  computers: [],
  accounts: [],
};
// Today is Tuesday, the 22nd of December.
const moment = (day: number, hour = "09:00") => {
  const date = `2026-12-${String(day).padStart(2, "0")}`;
  return { at: `${date}T${hour}:00Z`, day: date, hour };
};
const run = (key: string, day: number, more: Partial<AutoRun>): AutoRun => ({ key, bar: "good", how: "report", ...moment(day), ...more });
const schedule = (id: string, more: Partial<AutoSchedule>): AutoSchedule => ({
  id,
  name: "Schedule " + id,
  repo: "acme/shop",
  project: "shop",
  text: "Look at the prices",
  when: { kind: "week", days: ["mon"], at: "09:00" },
  start: "auto",
  on: true,
  next: moment(28),
  runs: [],
  ...more,
});
const guard = (id: string, more: Partial<AutoGuard>): AutoGuard => ({
  id,
  name: "Guard " + id,
  kind: "ci",
  repos: [],
  projects: [],
  start: "auto",
  cap: 3,
  on: true,
  runs: [],
  ...more,
});

const weekly = () =>
  schedule("s1", {
    report: true,
    runs: [
      run("r1", 22, { says: "Prices went up", task: "t1" }),
      run("r2", 15, { how: "pull", merged: true, says: "Fix a price", task: "t2" }),
      run("r3", 8, { bar: "nothing", how: "overlap" }),
      run("r4", 1, { bar: "bad", how: "failed", why: "no_changes", task: "t4", hand: true }),
    ],
  });
const hourly = () =>
  schedule("s2", { when: { kind: "every", every: "6h" }, start: "ask", project: "blog", repo: "acme/blog", next: moment(22, "18:00"), busy: { task: "t9", how: "queued" } });
const off = () => schedule("s3", { on: false, next: undefined });
const main = () =>
  guard("g1", {
    runs: [
      run("i1", 21, { how: "told", says: "Checks of main", url: "https://github.com/acme/shop/runs/1" }),
      run("i2", 20, { bar: "nothing", how: "unchanged", subject: "Boom", errors: 3, task: "t5" }),
      run("i3", 19, { how: "told", pull: "acme/shop#7" }),
      run("i4", 18, { bar: "nothing", how: "removed" }),
    ],
    waiting: [run("i5", 22, { bar: "going", how: "waiting", subject: "Late" })],
  });
const halted = () =>
  guard("g2", {
    kind: "errors",
    source: "sentry",
    repos: ["acme/blog"],
    projects: ["blog"],
    stopped: { key: "guard:g2", fix: "token", why: "401 from the tracker", times: 5, since: moment(21) },
  });
const unable = () => guard("g3", { kind: "stale_pulls", days: 3, start: "notify", cap: undefined, repos: ["acme/shop"], projects: ["shop"], problem: "timeout" });

const auto = (): Auto => ({
  today: "2026-12-22",
  turns: new Date(Date.now() + 3_600_000).toISOString(),
  week: [22, 23, 24, 25, 26, 27, 28].map((d) => ({
    day: "2026-12-" + d,
    due: [
      ...(d === 22 ? [{ schedule: "s1", ...moment(22), run: weekly().runs[0] }] : []),
      { schedule: "s2", every: "6h", ...moment(d, "00:00") },
      ...(d === 28 ? [{ schedule: "s1", ...moment(28) }] : []),
    ],
  })),
  schedules: [weekly(), hourly(), off()],
  guards: [main(), halted(), unable()],
});
const view = (id: string, more = {}) => ({
  task: { id, state: "done", task: "Job " + id, asked: "", repo: "acme/shop", source: "", created: "", wants_pr: true, can_go_on: true, ...more },
});

let sent: { path: string; body: Record<string, unknown> }[] = [];
let asked: string[] = [];
let answers: Record<string, unknown> = {};
let posts: Record<string, unknown> = {};
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  [sent, asked, posts, phone] = [[], [], {}, false];
  answers = {
    "/me": {},
    "/frame": frame,
    "/machines": [],
    "/auto": auto(),
    "/work/t1": view("t1", { scheduled: { id: "s1", name: "Schedule s1" } }),
    "/work/t2": view("t2", { scheduled: { id: "gone" } }),
    "/work/t9": view("t9", { state: "queued" }),
  };
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: phone && query.includes("820"), addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    if (init?.method === "POST") {
      if (path !== "/presence") sent.push({ path, body: JSON.parse(String(init.body)) });
      return Response.json(posts[path] ?? {});
    }
    asked.push(path);
    const answer = answers[path.split("?")[0]];
    return answer ? Response.json(answer) : new Promise(() => {});
  });
});

async function close() {
  if (root) await act(async () => root!.unmount());
  root = undefined;
  box?.remove();
}

afterEach(async () => {
  await close();
  vi.unstubAllGlobals();
});

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open(address = "/schedules") {
  await close();
  localStorage.setItem("kamar.app.new", "on");
  history.replaceState(null, "", address);
  vi.resetModules();
  act = (await import("react")).act;
  const { createRoot } = await import("react-dom/client");
  const { NewShell } = await import("./NewShell");
  const { TooltipProvider } = await import("~/components/ui/tooltip");
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () =>
    root!.render(
      <TooltipProvider>
        <NewShell />
      </TooltipProvider>,
    ),
  );
  await settle(30);
}

const $ = (selector: string) => document.querySelector<HTMLElement>(selector);
const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)];
const at = () => location.pathname + location.search;
const panel = () => $('[data-panel="work"]');
const click = async (el: Element | null | undefined) => {
  await act(async () => (el as HTMLElement).click());
  await settle(5);
};
const key = async (k: string) => {
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  await settle(5);
};
const rowOf = (k: string) => $(`[data-row="${k}"]`);
const menuOf = async (k: string) => {
  await act(async () => void rowOf(k)!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 5, clientY: 5 })));
  await settle();
  return all("[data-does]").map((b) => b.dataset.does);
};

const text = (selector: string) => $(selector)?.textContent;

test("the page comes whole with one request: the week and the two lists", async () => {
  await open();
  expect(asked.filter((p) => /^\/(auto|schedules|guards|tasks|work|history)/.test(p))).toEqual(["/auto"]);
  expect(all("[data-day]")).toHaveLength(7);
  expect(all('[data-day="2026-12-22"] [data-due]').map((d) => d.dataset.due)).toEqual(["s1", "s2"]);
  // What already went says how, and what comes round within a day is there once.
  expect($('[data-day="2026-12-22"] [data-due="s1"]')?.title).toBe("Schedule s1\n9:00: Prices went up");
  expect(text('[data-day="2026-12-23"]')).toBe("Wed 23every 6 hSchedule s2");
  expect(all("[data-row]").map((r) => r.dataset.row)).toEqual(["schedule:s1", "schedule:s2", "schedule:s3", "watch:g1", "watch:g2", "watch:g3"]);
});

test("a row says its last times, how the last one went and when the next is", async () => {
  await open();
  const s1 = rowOf("schedule:s1")!;
  expect([...s1.querySelectorAll<HTMLElement>("[data-bars] [data-bar]")].map((b) => b.dataset.bar)).toEqual(["bad", "nothing", "good", "good"]);
  expect(s1.querySelector("[data-bars]")?.getAttribute("title")).toBe("Last 4 times\n2 went well\n1 with nothing to do\n1 did not work out");
  expect(s1.querySelector("[data-last]")?.textContent).toBe("Prices went uptoday, 9:00 · next, Mon 28, 9:00");
  expect(s1.querySelector("[data-start]")).toBeNull();
  expect(rowOf("schedule:s2")!.querySelector("[data-start]")?.textContent).toBe("Asks you");
  expect(rowOf("schedule:s2")!.querySelector("[data-last]")?.textContent).toContain("It has not run yet");
  expect(rowOf("watch:g1")!.textContent).toContain("all");
  expect(rowOf("watch:g1")!.querySelector("[data-when]")?.textContent).toBe("The checks of the main branch go red");
  expect(rowOf("watch:g2")!.querySelector("[data-when]")?.textContent).toBe("Stopped: it kept failing");
  expect(rowOf("watch:g3")!.querySelector("[data-when]")?.textContent).toBe("It could not look this time");
  expect(rowOf("watch:g3")!.querySelector("[data-start]")?.textContent).toBe("Only tells");
});

test("one of a repository with no project says the repository, and not that it is of all", async () => {
  answers["/auto"] = { ...auto(), schedules: [{ ...weekly(), project: undefined, repo: "acme/tools" }, hourly()] };
  await open();
  expect(rowOf("schedule:s1")!.textContent).toContain("Schedule s1tools");
});

test("on a phone a row has its switch, its name and when, and the mark is on More and in it", async () => {
  phone = true;
  await open();
  const row = rowOf("watch:g2")!;
  expect(row.querySelector("[data-last], [data-bars]")).toBeNull();
  expect(row.querySelector('[role="switch"]')).not.toBeNull();
  expect(row.querySelector("[data-when]")?.textContent).toBe("Stopped: it kept failing");
  expect(text("[data-new-auto]")).toBe("New");
  expect($("[data-phone-project]")).toBeNull();
  expect(text('[data-pop-opens="more"] [data-stopped]')).toBe("1 guard is stopped");
  await click($('[data-pop-opens="more"]'));
  expect($('[data-pop] [data-page="auto"] [data-stopped]')).not.toBeNull();
});

test("a switch turns it on and off without opening it, and what is off leaves the week", async () => {
  await open();
  // With kamar not answering yet, what was pressed already shows.
  delete answers["/auto"];
  await click(rowOf("schedule:s1")!.querySelector('[role="switch"]'));
  expect(rowOf("schedule:s1")!.querySelector('[role="switch"]')?.getAttribute("aria-checked")).toBe("false");
  expect(all('[data-due="s1"]')).toHaveLength(0);
  expect(sent).toEqual([{ path: "/schedules/s1/switch", body: { on: false } }]);
  expect(at()).toBe("/schedules");
  await click(rowOf("watch:g1")!.querySelector('[role="switch"]'));
  expect(sent[1]).toEqual({ path: "/guards/g1/switch", body: { on: false } });
});

test("a scheduled task opens with what it says, and one of its times opens its work and goes back", async () => {
  await open();
  await click(rowOf("schedule:s1")!.querySelector("[data-title]"));
  expect(at()).toBe("/schedules?work=schedule:s1");
  expect(text("[data-says]")).toBe(
    "WhenEvery Monday at 9:00What it doesLook at the pricesHow it startsStarts on its ownEnds withA reportRepositoryacme/shopComputerThe one in Settings",
  );
  expect(all("[data-time]").map((r) => [r.dataset.time, r.tagName])).toEqual([
    ["report", "A"],
    ["pull", "A"],
    ["overlap", "DIV"],
    ["failed", "A"],
  ]);
  expect(all("[data-time]")[3].textContent).toContain("by hand");
  await click($('[data-time="report"]'));
  expect(at()).toBe("/schedules?work=t1&of=schedule:s1");
  expect(panel()?.dataset.work).toBe("t1");
  // The work says which one it comes from, and the next of the list is the next time.
  expect($('a[data-from="schedule"]')?.getAttribute("href")).toBe("/schedules?work=schedule:s1");
  await key("j");
  expect(at()).toBe("/schedules?work=t2&of=schedule:s1");
  expect($('[data-from="schedule"]')?.tagName).toBe("SPAN");
  await key("Escape");
  expect(at()).toBe("/schedules?work=schedule:s1");
  await key("j");
  expect(at()).toBe("/schedules?work=schedule:s2");
  await key("Escape");
  expect(at()).toBe("/schedules");
});

test("a guard opens with what sets it off, and each time opens its work, its pull request or its address", async () => {
  await open("/guards?open=g1");
  expect(at()).toBe("/schedules?work=watch:g1");
  expect(text("[data-stands]")).toBe("Watching");
  expect(text("[data-says]")).toContain("At most3 tasks a day in each repository");
  expect(text("[data-waiting]")).toContain("Late");
  const times = all("[data-time]").filter((x) => !x.closest("[data-waiting]"));
  expect(times.map((x) => x.getAttribute("href"))).toEqual([
    "https://github.com/acme/shop/runs/1",
    "/schedules?work=t5&of=watch:g1",
    "/schedules?work=acme/shop/7&of=watch:g1",
    null,
  ]);
  expect(times[1].textContent).toContain("Boom and 2 more");
});

test("one that only tells has neither a computer nor tasks a day", async () => {
  await open("/guards?open=g3");
  expect(text("[data-says]")).not.toContain("At most");
  expect(text("[data-says]")).not.toContain("Computer");
  expect(text("[data-says]")).toContain("3 days without moving");
  expect($('[data-trouble="problem"]')?.textContent).toContain("timeout");
  expect($("[data-deed=retry]")).toBeNull();
});

test("a stopped guard says why and is tried again, which takes the mark off", async () => {
  await open("/guards?open=g2");
  expect($('nav [data-page="auto"] [data-stopped]')).not.toBeNull();
  expect($('[data-trouble="stopped"]')?.textContent).toContain("It failed 5 times in a row since yesterday, 9:00");
  expect($('[data-trouble="stopped"]')?.textContent).toContain("401 from the tracker");
  answers["/frame"] = { ...frame, stopped: 0 };
  answers["/auto"] = { ...auto(), guards: [main(), { ...halted(), stopped: undefined }] };
  await click($("[data-deed=retry]"));
  await settle(30);
  expect(sent).toHaveLength(1);
  expect(sent[0].path).toContain("retry");
  expect(JSON.stringify(sent[0])).toContain("guard:g2");
  expect($("[data-trouble]")).toBeNull();
});

test("a scheduled task is done now, or leads to its task when that has not ended", async () => {
  posts["/schedules/s1/run"] = { run: { task: "t1", start: "auto" } };
  await open("/schedules?open=s1");
  await click($("[data-deed=run]"));
  expect(sent).toEqual([{ path: "/schedules/s1/run", body: {} }]);
  expect(document.body.textContent).toContain("Its task is the next in the queue");
  await open("/schedules?open=s2");
  expect($("[data-deed=run]")).toBeNull();
  expect(text("[data-busy]")).toBe("In the queue");
  await click($("[data-busy]"));
  expect(at()).toBe("/schedules?work=t9&of=schedule:s2");
});

test("the menu has what can be done, and a deleted one comes back when undone", async () => {
  await open();
  expect(await menuOf("schedule:s2")).toEqual(["open", "off", "delete"]);
  await key("Escape");
  expect(await menuOf("schedule:s3")).toEqual(["open", "start", "on", "delete"]);
  await click($("[data-does=delete]"));
  expect(rowOf("schedule:s3")).toBeNull();
  expect(sent).toEqual([]);
  await click(all("button").find((b) => b.textContent!.trim().startsWith("Undo")));
  expect(rowOf("schedule:s3")).not.toBeNull();
  expect(sent).toEqual([]);
});

test("the addresses of before open here, but for the editor", async () => {
  await open("/schedules?open=s1");
  expect(at()).toBe("/schedules?work=schedule:s1");
  await open("/guards");
  expect(at()).toBe("/schedules");
  for (const address of ["/schedules?open=new", "/guards?open=new", "/schedules?open=s1&edit=1"]) {
    await open(address);
    expect(at()).toBe(address);
    expect($("[data-auto]")).toBeNull();
  }
  await open("/schedules?open=nobody");
  expect(panel()?.textContent).toContain("kamar no longer has it");
});

test("on a phone the chosen project is its mark alone, beside the button of a new one", async () => {
  phone = true;
  localStorage.setItem("kamar.project", "blog");
  await open();
  expect($("[data-phone-project]")?.getAttribute("aria-label")).toContain("blog");
  expect(text("[data-phone-project]")).toBe("B");
});

test("the page is of the chosen project, with the guards of every repository", async () => {
  localStorage.setItem("kamar.project", "blog");
  await open();
  expect(all("[data-row]").map((r) => r.dataset.row)).toEqual(["schedule:s2", "watch:g1", "watch:g2"]);
  expect([...new Set(all("[data-due]").map((d) => d.dataset.due))]).toEqual(["s2"]);
});

test("with nothing it says so, and with none on there is no week", async () => {
  answers["/auto"] = { ...auto(), schedules: [off()], guards: [] };
  await open();
  expect($("[data-week]")).toBeNull();
  answers["/auto"] = { ...auto(), schedules: [], guards: [] };
  await open();
  expect(text("[data-empty]")).toContain("Nothing automatic yet");
  expect(all("[data-row]")).toHaveLength(0);
});

test("a long text comes cut until it is asked for whole", async () => {
  answers["/auto"] = { ...auto(), schedules: [{ ...weekly(), text: "One line\n".repeat(12) }, hourly(), off()] };
  await open("/schedules?open=s1");
  expect(all("[data-day]")).toHaveLength(7);
  expect($("[data-cut]")).not.toBeNull();
  await click($("[data-whole]"));
  expect($("[data-cut]")).toBeNull();
});

test("what comes due of one that is not in the list is left out, and the page is still there", async () => {
  answers["/auto"] = { ...auto(), schedules: [weekly()] };
  await open();
  expect([...new Set(all("[data-due]").map((d) => d.dataset.due))]).toEqual(["s1"]);
  expect(rowOf("schedule:s1")).not.toBeNull();
});

test("why a time did not work out is said in kamar's own words, in the reader's language", async () => {
  vi.stubGlobal("navigator", { ...navigator, language: "es-ES" });
  const failed = (key: string, day: number, why?: string) => run(key, day, { bar: "bad", how: "failed", why, task: key });
  const runs = [
    failed("f1", 22, "writing the config of its MCP servers: open /x: permission denied"),
    failed("f2", 21, "the agent did not finish: exit status 2"),
    failed("f3", 20, "the gates still fail after 3 rounds: lint, test"),
    failed("f4", 19, "it broke; updating its pull request: refused"),
    failed("f5", 18),
  ];
  const week = auto().week.map((d, i) => (i ? d : { ...d, due: [{ schedule: "s1", ...moment(22), run: runs[0] }] }));
  answers["/auto"] = { ...auto(), week, schedules: [{ ...weekly(), runs }, hourly(), off()] };
  await open("/schedules?open=s1");
  expect(all("[data-time] .line-clamp-2").map((x) => x.textContent)).toEqual([
    "No salió",
    "No salió: el agente no terminó",
    "No salió: las comprobaciones siguen fallando tras 3 rondas: lint, test",
    "No salió: no se pudo actualizar su pull request",
    "No salió",
  ]);
  expect(rowOf("schedule:s1")!.querySelector("[data-last]")?.textContent).toContain("No salió");
  expect($('[data-day="2026-12-22"] [data-due="s1"]')?.title).toBe("Schedule s1\n9:00: No salió");
  expect(document.body.textContent).not.toMatch(/MCP servers|exit status|it broke|refused/);
});

test("an hour is written the same in when it comes due and in its next time", async () => {
  await open("/schedules?open=s1");
  expect(rowOf("schedule:s1")!.querySelector("[data-when]")?.textContent).toBe("Every Monday at 9:00");
  expect(text("[data-stands]")).toBe("Next: Mon 28, 9:00");
  expect(text("[data-says]")).toContain("Every Monday at 9:00");
});

test("at midnight the page is asked for again", async () => {
  answers["/auto"] = { ...auto(), turns: new Date(Date.now() - 500).toISOString() };
  await open();
  asked = [];
  await settle(1_100);
  expect(asked).toContain("/auto");
});
