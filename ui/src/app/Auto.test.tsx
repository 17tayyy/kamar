import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Auto, AutoGuard, AutoRun, AutoSchedule } from "~/data/auto";

type Root = import("react-dom/client").Root;

const frame = {
  projects: [
    { name: "shop", repos: ["acme/shop"], running: 0 },
    { name: "blog", repos: ["acme/blog"], running: 0 },
  ],
  waiting: 0,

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
  options: {
    repos: [{ repo: "acme/shop", project: "shop" }, { repo: "acme/blog", project: "blog" }, { repo: "acme/tools" }],
    machines: ["desk"],
    trackers: ["sentry", "glitch"],
    kinds: [
      { kind: "ci", start: "auto", cap: 1 },
      { kind: "errors", start: "ask", cap: 3 },
      { kind: "stale_pulls", start: "notify", days: 3 },
    ],
  },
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
      const answer = posts[path] ?? {};
      return typeof answer === "function" ? answer() : Response.json(answer);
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

// Each test loads the page anew, and some do a dozen times: seconds, on a busy computer.
vi.setConfig({ testTimeout: 20_000 });

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open(address = "/schedules") {
  await close();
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
const pressed = (selector: string) => all(`${selector} [aria-pressed="true"]`).map((b) => b.dataset.set ?? b.dataset.weekday ?? b.dataset.repo);
const field = (label: string) => $(`[data-panel="work"] [aria-label="${label}"]:is(input, textarea)`) as HTMLInputElement;
const write = async (el: HTMLInputElement, value: string) => {
  await act(async () => {
    el.focus();
    const proto = el.tagName === "TEXTAREA" ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, "value")!.set!.call(el, value);
    el.dispatchEvent(new Event("input", { bubbles: true }));
  });
};
const leave = async () => {
  await act(async () => (document.activeElement as HTMLElement).blur());
  await settle(5);
};
const says = async (label: string, value: string) => {
  await write(field(label), value);
  await leave();
};
// opened turns a text into its field, by pressing it.
const opened = (label: string) => click($(`[data-shown="${label}"]`));
const day = (d: string) => $(`[data-weekday="${d}"]`)!;
const set = (value: string) => $(`[data-set="${value}"]`);
const picks = async (label: string, value: string) => {
  await click($(`[data-picks="${label}"]`));
  await click($(`[data-pick="${value}"]`));
};
const edits = () => sent.map((s) => s.body);
const refuse =
  (error: string, status = 400) =>
  () =>
    Response.json({ error }, { status });
// held is an answer that waits until it is let go.
function held(answer: () => Response = () => Response.json({})) {
  let go = () => {};
  const wait = new Promise<void>((done) => (go = done));
  const done = async () => {
    await act(async () => {
      go();
      await wait;
    });
    await settle(5);
  };
  return { answer: () => wait.then(answer), go: done };
}
// silent has kamar not say the page again, for what is seen to be what the user did.
const silent = () => delete answers["/auto"];

test("the page comes whole with one request: the week and the two lists", async () => {
  await open();
  // Behind it comes the history, as every page of the bar does.
  expect(asked.filter((p) => /^\/(auto|schedules|guards|tasks|work|history)/.test(p))).toEqual(["/auto", "/history"]);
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
  // Its projects and what it does instead of starting on its own are beside its name.
  expect(row.querySelector('[title="blog"]')).not.toBeNull();
  expect(rowOf("schedule:s2")!.querySelector("[data-start]")?.textContent).toBe("Asks you");
  expect(rowOf("watch:g3")!.querySelector("[data-start]")?.textContent).toBe("Only tells");
  expect(rowOf("watch:g1")!.textContent).toContain("all");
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
  expect(all("[data-says] dt").map((x) => x.textContent)).toEqual(["When", "What it does", "How it starts", "Ends with", "Repository", "Computer"]);
  expect(pressed("[data-says]")).toEqual(["week", "mon", "auto", "report"]);
  expect(field("Hour").value).toBe("09:00");
  for (const said of ["Look at the prices", "acme/shop", "The one in Settings"]) expect(text("[data-says]")).toContain(said);
  expect($("[data-deed=change]")).toBeNull();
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
  expect(field("At most").value).toBe("3");
  expect(text("[data-says]")).toContain("pieces of work a day in each repository");
  expect(pressed("[data-says]")).toEqual(["auto", ""]);
  expect($("[data-foot]")).toBeNull();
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
  expect(field("Waits").value).toBe("3");
  expect(text("[data-says]")).toContain("days without moving");
  // It is someone else's pull request: kamar does nothing but tell.
  expect($("[data-says] [data-set]")).toBeNull();
  expect($('[data-trouble="problem"]')?.textContent).toContain("timeout");
  expect($("[data-deed=retry]")).toBeNull();
});

test("a stopped guard says where to fix it by its name of now, which opens it", async () => {
  await open("/guards?open=g2");
  const place = () => $("[data-trouble] [data-place]");
  expect($("[data-trouble]")?.textContent).toContain("put it in the repository's key, in Settings › Projects › Keys.");
  expect(place()?.textContent).toBe("Settings › Projects › Keys");
  await click(place());
  expect(new URLSearchParams(location.search).get("settings")).toBe("projects");
  for (const [stopped, to] of [
    [{ fix: "token", source: "https://github.com/acme/blog" }, "settings=projects&settings-repo=https%3A%2F%2Fgithub.com%2Facme%2Fblog#opt-keys"],
    [{ fix: "github" }, "settings=connections/github"],
    [{ fix: "tracker" }, "settings=connections/errors"],
    [{ fix: "retry" }, undefined],
  ] as const) {
    await close();
    answers["/auto"] = { ...auto(), guards: [{ ...halted(), stopped: { ...halted().stopped!, ...stopped } }] };
    await open("/guards?open=g2");
    expect(place()?.getAttribute("href")?.split("&").slice(1).join("&") ?? place()?.getAttribute("href")).toBe(to);
  }
});

test("a time whose title has marks says it without them", async () => {
  answers["/auto"] = { ...auto(), guards: [guard("g1", { runs: [run("i1", 21, { how: "pull", says: "Fix the CI of `main` in task_replies" })] })] };
  await open("/guards?open=g1");
  expect(document.body.textContent).toContain("Fix the CI of main in task_replies");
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
  expect(document.body.textContent).toContain("Its work is the next in the queue");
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

test("the addresses of before open here, and those of the editor too", async () => {
  await open("/schedules?open=s1");
  expect(at()).toBe("/schedules?work=schedule:s1");
  await open("/guards");
  expect(at()).toBe("/schedules");
  for (const [address, to] of [
    ["/schedules?open=new", "schedule:new"],
    ["/guards?open=new", "watch:new"],
    ["/schedules?open=s1&edit=1", "schedule:s1"],
    ["/guards?open=g1&edit=1", "watch:g1"],
  ]) {
    await open(address);
    expect(at()).toBe("/schedules?work=" + to);
    expect($("[data-auto]")).not.toBeNull();
    expect(panel()?.dataset.work).toBe(to);
  }
  await open("/guards?open=new");
  expect($('[data-sort="watch"]')?.getAttribute("aria-pressed")).toBe("true");
  expect(text("[data-deed=make]")).toBe("Create it");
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
  // Then the first list is the first of the page, and begins where that of the other pages does.
  expect($("[data-row]")?.closest("section")?.matches(".\\[\\&\\:first-child\\>h2\\]\\:mt-0:first-child")).toBe(true);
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
    "No salió: no se pudo subir el cambio a su PR",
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
});

test("at midnight the page is asked for again", async () => {
  answers["/auto"] = { ...auto(), turns: new Date(Date.now() - 500).toISOString() };
  await open();
  asked = [];
  await settle(1_100);
  expect(asked).toContain("/auto");
});

test("each thing a scheduled task says is changed where it is read, one at a time", async () => {
  await open("/schedules?open=s1");
  silent();
  await opened("Name");
  await says("Name", "Prices of the week");
  await opened("What it does");
  await says("What it does", "Compare the prices");
  await click(day("wed"));
  await says("Hour", "18:30");
  await click(set("ask"));
  await click(set("pull"));
  await picks("Repository", "acme/blog");
  await picks("Computer", "desk");
  expect([...new Set(sent.map((s) => s.path))]).toEqual(["/schedules/s1/edit"]);
  expect(edits()).toEqual([
    { name: "Prices of the week" },
    { task: "Compare the prices" },
    { when: "week", days: ["mon", "wed"] },
    { when: "week", at: "18:30" },
    { start: "ask" },
    { report: false },
    { repo: "acme/blog" },
    { machine: "desk" },
  ]);
  // All of it is seen at once, in its row too.
  const row = rowOf("schedule:s1")!;
  expect(row.querySelector("[data-title]")?.textContent).toBe("Prices of the week");
  expect(row.querySelector("[data-when]")?.textContent).toBe("Every Monday and Wednesday at 18:30");
  expect(row.querySelector("[data-start]")?.textContent).toBe("Asks you");
  expect(row.querySelector('[title="blog"]')).not.toBeNull();
  expect(text("[data-says]")).toContain("desk");
});

test("when it goes is changed whole from one sort to another, and its next time is seen at once", async () => {
  await open("/schedules?open=s1");
  silent();
  expect(text("[data-stands]")).toBe("Next: Mon 28, 9:00");
  await click(day("thu"));
  expect(text("[data-stands]")).toBe("Next: Thu 24, 9:00");
  expect($('[data-day="2026-12-24"] [data-due="s1"]')).not.toBeNull();
  await click(set("month"));
  expect(text("[data-stands]")).toBe("Next: Fri 1, 9:00");
  await says("Day of the month", "31");
  expect(text("[data-stands]")).toBe("Next: Thu 31, 9:00");
  await click(set("every"));
  await says("Every", "2");
  await click(set("h"));
  expect(rowOf("schedule:s1")!.querySelector("[data-when]")?.textContent).toBe("Every 2 hours");
  await click(set("week"));
  expect(edits()).toEqual([
    { when: "week", days: ["mon", "thu"] },
    { when: "month", day: 1, at: "09:00" },
    { when: "month", day: 31 },
    { when: "every", every: "1d" },
    { when: "every", every: "2d" },
    { when: "every", every: "2h" },
    { when: "week", days: ["mon"], at: "09:00" },
  ]);
});

test("the days go on top of what is seen, and the last one stays", async () => {
  await open("/schedules?open=s1");
  const first = held();
  posts["/schedules/s1/edit"] = first.answer;
  silent();
  await click(day("tue"));
  await click(day("fri"));
  await click(day("mon"));
  expect(pressed("[data-says]").filter((d) => d !== "week")).toEqual(["tue", "fri", "auto", "report"]);
  // Those of one field go in the order they were made.
  expect(edits()).toEqual([{ when: "week", days: ["mon", "tue"] }]);
  await first.go();
  expect(edits().slice(1)).toEqual([
    { when: "week", days: ["mon", "tue", "fri"] },
    { when: "week", days: ["tue", "fri"] },
  ]);
  await click(day("tue"));
  await click(day("fri"));
  expect(sent).toHaveLength(4);
  expect(day("fri").getAttribute("aria-pressed")).toBe("true");
  expect(document.body.textContent).toContain("It needs at least one day");
});

test("two changes at once are both sent, and the one kamar refuses goes back alone", async () => {
  await open("/schedules?open=s1");
  const both = [held(refuse("it cannot be")), held()];
  let n = 0;
  posts["/schedules/s1/edit"] = () => both[n++].answer();
  silent();
  await click(set("ask"));
  await click(set("pull"));
  expect(edits()).toEqual([{ start: "ask" }, { report: false }]);
  await both[1].go();
  await both[0].go();
  expect(pressed("[data-says]")).toEqual(["week", "mon", "auto", "pull"]);
  expect(document.body.textContent).toContain("kamar did not take it: it cannot be");
});

test("what kamar refuses is as it was, with why in the reader's words", async () => {
  await open("/schedules?open=s1");
  await click(set("month"));
  answers["/auto"] = { ...auto(), schedules: [{ ...weekly(), when: { kind: "month", day: 1, at: "09:00" } }, hourly(), off()] };
  await open("/schedules?open=s1");
  silent();
  posts["/schedules/s1/edit"] = refuse("day 45: give a day of the month from 1 to 31; one past a month's last day comes due on its last");
  await says("Day of the month", "45");
  expect(field("Day of the month").value).toBe("1");
  expect(document.body.textContent).toContain("The day of the month goes from 1 to 31");
  expect($("[data-unsaved]")).toBeNull();
  posts["/schedules/s1/edit"] = refuse('kamar knows no computer named "desk"; it knows shed');
  await picks("Computer", "desk");
  expect(text('[data-picks="Computer"]')).toBe("The one in Settings");
  expect(document.body.textContent).toContain("That computer takes no work now");
});

test("what is written is not lost when it fails, nor with the panel closed", async () => {
  await open("/schedules?open=s1");
  silent();
  posts["/schedules/s1/edit"] = () => Promise.reject(new TypeError("Failed to fetch"));
  await opened("What it does");
  await says("What it does", "Compare the prices");
  await says("Hour", "10:15");
  expect(document.body.textContent).toContain("kamar did not answer, so it is not saved");
  expect(rowOf("schedule:s1")!.querySelector("[data-when]")?.textContent).toBe("Every Monday at 9:00");
  answers["/auto"] = auto();
  await open("/schedules?open=s1");
  expect(field("What it does").value).toBe("Compare the prices");
  expect(field("Hour").value).toBe("10:15");
  expect(all("[data-unsaved]")).toHaveLength(2);
  posts = {};
  sent = [];
  await click(all("[data-unsaved] button")[0]);
  expect(edits()).toEqual([{ when: "week", at: "10:15" }]);
  await click(all("[data-unsaved] button").at(-1));
  expect(text("[data-says]")).toContain("Look at the prices");
  expect(sent).toHaveLength(1);
});

test("what cannot be empty has again what it had, and nothing is sent", async () => {
  await open("/schedules?open=s1");
  await opened("Name");
  await says("Name", "");
  expect(text("[data-panel] h2")).toBe("Schedule s1");
  await opened("What it does");
  await says("What it does", "  ");
  expect(text("[data-says]")).toContain("Look at the prices");
  await says("Hour", "");
  expect(field("Hour").value).toBe("09:00");
  await open("/guards?open=g1");
  await says("At most", "");
  expect(field("At most").value).toBe("3");
  await open("/guards?open=g3");
  await says("Waits", "");
  expect(field("Waits").value).toBe("3");
  expect(sent).toEqual([]);
});

const goes = (when: AutoSchedule["when"]) => ({ ...auto(), schedules: [{ ...weekly(), when }, hourly(), off()] });

// A test for each field: each opens the page three times.
test.each([
  ["At most", "/guards?open=g1", "3", "It makes from 1 to 20 pieces of work a day in each repository", auto()],
  ["Waits", "/guards?open=g3", "3", "It waits from 1 to 90 days", auto()],
  ["Day of the month", "/schedules?open=s1", "4", "The day of the month goes from 1 to 31", goes({ kind: "month", day: 4, at: "09:00" })],
  ["Every", "/schedules?open=s1", "6", "It takes a whole number of hours or days, from 1", goes({ kind: "every", every: "6h" })],
])("a number of «%s» that is not a whole one from 1 is as it was, with why, and nothing is sent", async (label, address, had, why, page) => {
  for (const bad of ["0", "2.5", "-3"]) {
    answers["/auto"] = page;
    await open(address);
    expect(document.body.textContent).not.toContain(why);
    await says(label, bad);
    expect([label, bad, field(label).value]).toEqual([label, bad, had]);
    expect(document.body.textContent).toContain(why);
    expect($("[data-unsaved]")).toBeNull();
  }
  expect(sent).toEqual([]);
});

test("a new one is made with the numbers it shows, and never with one that is not good", async () => {
  await open("/guards?open=new");
  for (const bad of ["0", "2.5", "-3", "21"]) {
    await says("At most", bad);
    expect([bad, field("At most").value]).toEqual([bad, "1"]);
  }
  expect(document.body.textContent).toContain("It makes from 1 to 20 pieces of work a day in each repository");
  // What it goes back to is what it had, and not what a part of what was written says.
  await says("At most", "4");
  await write(field("At most"), "2");
  await says("At most", "2.5");
  expect(field("At most").value).toBe("4");
  posts["/guards"] = { id: "n1" };
  silent();
  await click($("[data-deed=make]"));
  expect(sent.pop()).toMatchObject({ path: "/guards", body: { kind: "ci", cap: 4 } });

  await open("/guards?open=new");
  await click(set("stale_pulls"));
  for (const bad of ["0", "2.5", "-3", "91"]) {
    await says("Waits", bad);
    expect([bad, field("Waits").value]).toEqual([bad, "3"]);
  }
  expect(document.body.textContent).toContain("It waits from 1 to 90 days");
  posts["/guards"] = { id: "n2" };
  await click($("[data-deed=make]"));
  expect(sent.pop()).toMatchObject({ path: "/guards", body: { kind: "stale_pulls", days: 3 } });

  await open("/schedules?open=new");
  await write(field("What it does"), "Check the links");
  await click(set("month"));
  for (const bad of ["0", "2.5", "-3", "32"]) {
    await says("Day of the month", bad);
    expect([bad, field("Day of the month").value]).toEqual([bad, "1"]);
  }
  expect(document.body.textContent).toContain("The day of the month goes from 1 to 31");
  await click(set("every"));
  await says("Every", "6");
  for (const bad of ["0", "2.5", "-3"]) {
    await says("Every", bad);
    expect([bad, field("Every").value]).toEqual([bad, "6"]);
  }
  expect(document.body.textContent).toContain("It takes a whole number of hours or days, from 1");
  posts["/schedules"] = { id: "n3" };
  await click($("[data-deed=make]"));
  expect(sent.pop()).toMatchObject({ path: "/schedules", body: { when: "every", every: "6d" } });
});

test("each thing a guard says is changed where it is read, but its kind", async () => {
  await open("/guards?open=g1");
  silent();
  await opened("Name");
  await says("Name", "Red main");
  await says("At most", "5");
  await click(set("ask"));
  await picks("Computer", "server");
  await click($('[data-repo="acme/shop"]'));
  await click($('[data-repo="acme/tools"]'));
  await click($('[data-repo="acme/shop"]'));
  // The last repository stays: all of them are chosen apart.
  await click($('[data-repo="acme/tools"]'));
  expect(pressed('[data-says] [aria-label="Repositories"]')).toEqual(["acme/tools"]);
  expect(document.body.textContent).toContain("press All of them");
  await click($('[data-repo=""]'));
  await click(set("notify"));
  expect([...new Set(sent.map((s) => s.path))]).toEqual(["/guards/g1/edit"]);
  expect(edits()).toEqual([
    { name: "Red main" },
    { cap: 5 },
    { start: "ask" },
    { machine: "server" },
    { repos: ["acme/shop"] },
    { repos: ["acme/shop", "acme/tools"] },
    { repos: ["acme/tools"] },
    { repos: [] },
    { start: "notify" },
  ]);
  expect($('[data-says] [aria-label="At most"]')).toBeNull();
  expect($('[data-says] [data-set="errors"]')).toBeNull();
  sent = [];
  answers["/auto"] = auto();
  await open("/guards?open=g3");
  await says("Waits", "7");
  expect(edits()).toEqual([{ days: 7 }]);
  expect(rowOf("watch:g3")!.textContent).toContain("Guard g3");
});

test("a stopped guard is tried again with another tracker or repository, and not with another name", async () => {
  await open("/guards?open=g2");
  silent();
  await opened("Name");
  await says("Name", "Errors of the blog");
  expect($('[data-trouble="stopped"]')).not.toBeNull();
  await picks("Error tracker", "glitch");
  expect($("[data-trouble]")).toBeNull();
  expect(text("[data-stands]")).toBe("Watching");
  await picks("Repository", "acme/shop");
  expect(edits()).toEqual([{ name: "Errors of the blog" }, { source: "glitch" }, { repos: ["acme/shop"] }]);
  sent = [];
  answers["/auto"] = auto();
  posts["/guards/g2/edit"] = refuse('"glitch" is not an error tracker of kamar.yaml, which are sentry');
  await open("/guards?open=g2");
  await picks("Error tracker", "glitch");
  expect($('[data-trouble="stopped"]')).not.toBeNull();
  expect(text('[data-picks="Error tracker"]')).toBe("sentry");
  expect(document.body.textContent).toContain("kamar no longer has that error tracker");
});

test("a new one asks first when it acts, and a scheduled task is there once it is made", async () => {
  localStorage.setItem("kamar.project", "blog");
  await open();
  await click($("[data-new-auto]"));
  expect(at()).toBe("/schedules?work=new");
  expect(all("[data-sort]").map((x) => x.dataset.sort)).toEqual(["schedule", "watch"]);
  expect($("[data-says], [data-foot]")).toBeNull();
  await click($('[data-sort="schedule"]'));
  expect(pressed("[data-says]")).toEqual(["week", "mon", "auto", "pull"]);
  expect(field("Hour").value).toBe("09:00");
  expect(text("[data-says]")).toContain("acme/blog");
  expect(($("[data-deed=make]") as HTMLButtonElement).disabled).toBe(true);
  await write(field("What it does"), "Check the links. Fix those that broke.");
  expect((field("Name") as HTMLInputElement).placeholder).toBe("Check the links");
  await click(day("fri"));
  await click(set("report"));
  await write(field("Hour"), "");
  await leave();
  expect(field("Hour").value).toBe("09:00");
  await write(field("Hour"), "22:00");
  expect(sent).toEqual([]);
  expect(all("[data-row]").map((r) => r.dataset.row)).not.toContain("schedule:n1");
  // Closed halfway, what was written is still there.
  await leave();
  await key("Escape");
  expect(at()).toBe("/schedules");
  await click($("[data-new-auto]"));
  expect($('[data-sort="schedule"] [data-half]')).not.toBeNull();
  await click($('[data-sort="schedule"]'));
  expect(field("What it does").value).toBe("Check the links. Fix those that broke.");
  expect(field("Hour").value).toBe("22:00");
  posts["/schedules"] = { id: "n1" };
  silent();
  await click($("[data-deed=make]"));
  expect(sent).toEqual([
    {
      path: "/schedules",
      body: {
        name: "Check the links",
        task: "Check the links. Fix those that broke.",
        when: "week",
        days: ["mon", "fri"],
        at: "22:00",
        start: "auto",
        report: true,
        repo: "acme/blog",
        machine: "",
        on: true,
      },
    },
  ]);
  expect(at()).toBe("/schedules?work=schedule:n1");
  expect(text("[data-panel] h2")).toBe("Check the links");
  expect(text("[data-stands]")).toBe("Next: Fri 25, 22:00");
  expect(rowOf("schedule:n1")).not.toBeNull();
  expect(localStorage.getItem("kamar.draft:auto:new:schedule")).toBeNull();
});

test("a new guard has what kamar gives its kind, and its name from it", async () => {
  await open("/guards?open=new");
  expect(pressed("[data-says]")).toEqual(["ci", "auto", ""]);
  expect(field("At most").value).toBe("1");
  await click(set("errors"));
  expect(pressed("[data-says]")).toEqual(["errors", "ask"]);
  expect(field("At most").value).toBe("3");
  expect(text('[data-picks="Error tracker"]')).toBe("sentry");
  posts["/guards"] = refuse('"sentry" is not an error tracker of kamar.yaml, which are glitch');
  await click($("[data-deed=make]"));
  expect(at()).toBe("/schedules?work=watch:new");
  expect(document.body.textContent).toContain("kamar no longer has that error tracker");
  expect(pressed("[data-says]")).toEqual(["errors", "ask"]);
  await click(set("stale_pulls"));
  await write(field("Waits"), "5");
  await click($('[data-repo="acme/shop"]'));
  posts["/guards"] = { id: "n2" };
  sent = [];
  silent();
  await click($("[data-deed=make]"));
  expect(sent).toEqual([{ path: "/guards", body: { name: "An idle pull request", kind: "stale_pulls", start: "notify", days: 5, repos: ["acme/shop"], machine: "", on: true } }]);
  expect(at()).toBe("/schedules?work=watch:n2");
  expect(text("[data-stands]")).toBe("Watching");
});

test("a new guard of errors without a tracker says where one is added, and is not made", async () => {
  answers["/auto"] = { ...auto(), options: { ...auto().options, trackers: [] } };
  await open("/guards?open=new");
  await click(set("errors"));
  expect($("[data-no-trackers]")?.getAttribute("href")).toBe("/schedules?work=watch:new&settings=connections/errors");
  expect(($("[data-deed=make]") as HTMLButtonElement).disabled).toBe(true);
});
