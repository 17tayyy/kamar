// shots.mjs takes every picture of the new app the review looks at: its pages, its panels and its windows, in each size,
// theme and language, and says in shots.md what it measured in each. verify-kamar shots runs it; see features/new-review.md.
import { createRequire } from "node:module";
import { appendFileSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const args = process.argv.slice(2);
const value = (name) => (args.includes(name) ? args[args.indexOf(name) + 1] : "");
const listed = args.includes("--list");
const only = new RegExp(value("--only") || ".");
const as = value("--as") ? value("--as") + "-" : "";

const { BASE, CDP, TOKEN, EVID, NODE_PATH, SEED } = process.env;
const desk = [1440, 900];
const looks = {
  light: { size: desk, scheme: "light", locale: "es-ES" },
  phone: { size: [390, 844], scheme: "light", locale: "es-ES" },
  mid: { size: [1024, 720], scheme: "light", locale: "es-ES" },
  "phone-en": { size: [390, 844], scheme: "light", locale: "en-US" },
  dark: { size: desk, scheme: "dark", locale: "es-ES" },
  "phone-dark": { size: [390, 844], scheme: "dark", locale: "es-ES" },
};
const every = ["light", "phone", "dark"];

// --- The answers the seed has not, made from those kamar gives, so that they keep its shape.

const ago = (minutes) => new Date(Date.now() - minutes * 60_000).toISOString();
const day = (back) => new Date(Date.now() - back * 86_400_000).toISOString().slice(0, 10);
const zero = (o) => Object.fromEntries(Object.keys(o ?? {}).map((k) => [k, 0]));

const running = (id) => (work) => ({
  task: { ...work.task, id, state: "running", started: ago(23), round: 2, phase: "gates", machine: "" },
  doing: { kind: "tool", tool: "Bash", detail: "sh test.sh" },
  lines: { additions: 48, deletions: 12 },
  notes: work.notes,
});
const lacksKey = (work) => ({ ...work, task: { ...work.task, state: "waiting", secret: "SHOP_API_KEY", question: undefined, decision: undefined } });

// lively is the board with a work under way and one in the queue, which the seed has not.
const lively = (ids) => (board) => {
  const own = board.issues.find((i) => i.task === ids.backlog);
  const work = { task: ids.backlog, title: own?.title ?? "Greet in French", repo: own?.repo, project: own?.project, machine: "server" };
  return {
    ...board,
    issues: board.issues.filter((i) => i !== own),
    working: [
      { ...work, state: "running", phase: "gates", round: 2, since: ago(23), additions: 48, deletions: 12, doing: { kind: "tool", tool: "Bash", detail: "sh test.sh" } },
      { ...work, task: "queued0", title: "Greet in Portuguese", state: "queued", additions: 0, deletions: 0, waits: "slot" },
      ...board.working,
    ],
  };
};
const keyOnBoard = (ids) => (board) => ({
  ...board,
  waiting: board.waiting.map((w) => (w.task === ids.asks ? { ...w, kind: "secret", secret: "SHOP_API_KEY", question: undefined, options: undefined } : w)),
});

const empty = {
  "/board": (b) => ({ ...b, ideas: [], issues: [], working: [], waiting: [], ended: [], ended_yesterday: 0, yesterday_by: {} }),
  "/prs": () => ({ yours: [], others: [], bots: [], working: [], merged: [], recent: 0, repos: [], authors: [] }),
  "/history": (h) => ({ bars: Array.from({ length: 14 }, (_, i) => ({ day: day(13 - i), works: 0, alone: 0, failed: 0 })), counts: zero(h.counts), days: [] }),
  "/auto": (a) => ({ ...a, week: a.week.map((d) => ({ ...d, due: [] })), schedules: [], guards: [] }),
  "/brain": (b) => ({ today: b.today, learns: b.learns, notes: 0, used: 0, cards: [], kinds: zero(b.kinds), days: [] }),
  "/performance": (p) => {
    const none = { untouched: { n: 0, of: 0 }, first: { n: 0, of: 0 }, alone: { n: 0, of: 0 }, lead: { n: 0 } };
    return { ...p, first: p.now, weeks: p.weeks.map((w) => ({ week: w.week, ...none })), before: { week: p.before.week, ...none }, rows: [], cost: { works: 0, parts: [] }, top: [], slow: [], agents: p.agents.map(({ cost_usd: _, ...a }) => ({ ...a, works: 0, did: {}, latest: [] })) };
  },
  "/brain/health": (h) => ({ notes: 0, sound: 0, fixed: [], librarian: { ...h.librarian, runs: [] }, idle_weeks: h.idle_weeks, skills: [] }),
  "/frame": (f) => ({ ...f, waiting: 0, pulls: 0, stopped: 0 }),
};

// long gives every title 200 letters, every number five digits and every project a long name.
const words = "Que el saludo de la tienda salga en el idioma de quien la abre también cuando llega desde un enlace compartido y no ha entrado nunca, sin perder lo que ya tenía en el carrito ni la moneda con la que paga";
const titles = new Set(["title", "question", "says", "summary", "task_title", "subject", "said"]);
const names = new Set(["project", "projects"]);
const many = { additions: 12345, deletions: 54321, notes: 12345, used: 23456, helped: 12345, works: 12345, failed: 10234, alone: 11111, recent: 12345, closed_all: 12345, worked: 356400, number: 12345, waiting: 12345, pulls: 11234, ended_yesterday: 12345, rounds: 12, files: 12 };
const longName = (name) => name + "-con-un-nombre-bastante-largo-de-verdad";
function long(at, key = "", kind = "") {
  if (Array.isArray(at)) return at.map((x) => long(x, key, kind));
  if (at && typeof at === "object") {
    if ("n" in at && "of" in at && typeof at.of === "number") return at.of ? { ...at, n: 11234, of: 12345 } : at;
    // A name is that of a project in the frame, and that of a scheduled task or a guard in what is automatic.
    return Object.fromEntries(
      Object.entries(at).map(([k, v]) => {
        if (k === "name" && typeof v === "string") return [k, kind === "/frame" ? (key === "projects" ? longName(v) : v) : kind === "/auto" ? words.slice(0, 200) : longName(v)];
        return [k, long(v, k, kind)];
      }),
    );
  }
  if (typeof at === "string" && titles.has(key)) return at && words.slice(0, 200);
  if (typeof at === "string" && names.has(key)) return at && longName(at);
  if (typeof at === "number" && /usd$/.test(key)) return at && 12345.67;
  return typeof at === "number" && at > 0 && key in many ? many[key] : at;
}

// kept is how the brain stands with a check behind it, what was fixed, runs of the librarian and skills, which the seed has not.
const kept = (h) => ({
  ...h,
  at: ago(180),
  sound: Math.max(0, h.notes - 1),
  fixed: [
    { place: "project", project: "demo", path: "projects/demo/greeting-comments-say-hola.md", title: "The comments of the greeting say hola", kind: "decision", at: ago(300), was: [{ ref: "file:demo/greet.sh", message: "changed on 2026-01-05" }] },
  ],
  librarian: {
    ...h.librarian,
    runs: [
      { at: ago(420), by: "time", shelves: [{ shelf: "demo", keys: ["a", "b"], archived: ["c"], ops: ["one"] }] },
      { at: ago(1860), by: "hand", shelves: [{ shelf: "demo", described: ["a"], ops: ["two"] }], undone: ago(1800) },
    ],
  },
  skills: [
    { name: "release", description: "Prepares a release and its notes", source: "copied into the brain", path: "skills/release/SKILL.md" },
    { name: "lint", description: "Looks over the style of a change", source: "laptop" },
  ],
});

// --- What there is to take.

const pages = {
  "board-columns": { at: "/", wait: "[data-board]" },
  "board-list": { at: "/", wait: "[data-board]", list: true },
  prs: { at: "/pulls", wait: "[data-prs]" },
  history: { at: "/tasks", wait: "[data-history]" },
  auto: { at: "/schedules", wait: "[data-auto]" },
  brain: { at: "/brain", wait: "[data-app=new] main, [data-list], [data-row]" },
  performance: { at: "/settings/performance", wait: "[data-performance]" },
  "brain-health": { at: "/brain?view=health", wait: "[data-brain-health-page]", also: ["phone-en"], answers: { "/brain/health": kept } },
  "performance-agents": { at: "/settings/performance?agent=task", wait: "[data-performance]", also: ["phone-en"] },
};
const sections = ["general", "notices", "devices", "projects", "agents", "auto", "accounts", "computers", "connections"];

function shotsOf(ids) {
  const R = ids.repo;
  const out = [];
  const add = (what, name, on, shot) => on.forEach((look) => out.push({ what, name, look, ...shot }));
  const board = { "/board": lively(ids) };
  for (const [name, page] of Object.entries(pages)) {
    add("page", name, [...every, "mid", "phone-dark", ...(page.also ?? [])], { ...page, whole: true, answers: { ...board, ...page.answers } });
    add("empty", name + "-empty", every, { ...page, answers: empty });
    add("long", name + "-long", every, {
      ...page,
      whole: true,
      answers: Object.fromEntries(["/board", "/prs", "/history", "/auto", "/brain", "/brain/health", "/performance", "/frame"].map((p) => [p, (real) => long(p === "/board" ? lively(ids)(real) : (page.answers?.[p]?.(real) ?? real), "", p)])),
    });
  }
  // On a phone each column of the board is a screen, and it opens on what ended.
  for (const column of ["ideas", "issues", "working", "waiting"])
    add("page", "board-" + column, ["phone", "phone-dark"], { ...pages["board-columns"], then: [["click", `[data-tab=${column}]`]], whole: true, answers: board });
  for (const s of sections) add("settings", "settings-" + s, [...every, "phone-en"], { at: "/?settings=" + s, wait: "[data-settings]", unfold: true, whole: true });

  const panel = (name, at, more = {}) => add("panel", "panel-" + name, [...every, "phone-en"], { at, wait: "[data-panel=work]", whole: true, answers: board, ...more });
  const work = (id, rest = "") => `/?work=${id}${rest}`;
  panel("idea", work("idea:" + ids.idea));
  panel("issue", work("issue:kamar:" + ids.issue));
  panel("running", work(ids.backlog), { answers: { ...board, ["/work/" + ids.backlog]: running(ids.backlog) } });
  panel("asks", work(ids.asks));
  panel("key", work(ids.asks), { answers: { "/board": keyOnBoard(ids), ["/work/" + ids.asks]: lacksKey } });
  panel("ready", work(ids.done));
  const talk = {
    state: { state: "open", draft: true, mergeable: true, merge_state: "clean" },
    checks: [{ name: "test", state: "success", url: "" }],
    reviews: [{ author: "ana", state: "COMMENTED", body: "The second line too, please.", at: ago(50) }],
    comments: [{ author: "ana", body: "Does it greet in the evening as well?", at: ago(70) }],
    line_comments: [],
  };
  for (const tab of ["proofs", "rounds", "changes", "talk", "session"])
    panel("ready-" + tab, work(ids.done, "&tab=" + tab), { answers: { ...board, [`/pulls/${R}/7/activity`]: () => talk } });
  panel("failed", work(ids.failed));
  panel("merged", "/tasks?work=" + ids.merged);
  panel("theirs", `/pulls?work=${R}/8`);
  panel("note", "/brain?work=note:" + ids.note);
  panel("schedule", "/schedules?work=schedule:" + ids.schedule);
  panel("guard", "/schedules?work=watch:" + ids.guard);

  const open = (name, at, then, wait) => add("window", "window-" + name, every, { at, wait: "[data-app=new], [data-frame=new]", then, open: wait, answers: board });
  open("search", "/", [["press", "/"], ["fill", "[role=combobox]", "greet"], ["wait", "[role=option]"]], "[role=combobox]");
  open("idea", "/", [["press", "c"]], "[data-panel=idea]");
  open("new-schedule", "/schedules?work=schedule:new", [], "[data-panel=work]");
  open("new-guard", "/schedules?work=watch:new", [], "[data-panel=work]");
  open("plan", "/", [["click", "[data-pop-opens=plan]"]], "[data-pop]");
  open("menu", "/", [["menu", `[data-card="${ids.asks}"]`]], "[data-does]");

  // What did not work, or waits for something, has words and buttons of its own.
  const state = (name, at, answers, more = {}) => add("state", "state-" + name, ["light", "phone", "phone-en"], { at, wait: "[data-settings]", whole: true, answers, ...more });
  const bad = { why: "401 Unauthorized", times: 5, since: ago(300), at: ago(20) };
  const stopped = (auto) => ({ ...auto, guards: auto.guards.map((g) => (g.id === ids.guard ? { ...g, stopped: { ...bad, since: { at: bad.since, day: bad.since.slice(0, 10), hour: "09:00" }, key: "guard:" + g.id, fix: "token" } } : g)) });
  state("guard-stopped", "/schedules?work=watch:" + ids.guard, { "/auto": stopped }, { wait: "[data-panel=work]" });
  const inWindow = (change) => ({ "/settings/window": (now) => ({ ...now, ...change(now) }) });
  const login = { stage: "failed", error: "The code is not right" };
  state("account-failed", "/?settings=accounts", inWindow(({ computers: c }) => ({ computers: { ...c, server: { ...c.server, accounts: { ...c.server.accounts, login } } } })));
  const proposed = { setup: "sh setup.sh", verify: "", gates: [{ name: "test", command: "sh test.sh", why: "It is what the README says to run." }], at: ago(20) };
  const proposal = (more) => inWindow(({ projects: p }) => ({ projects: { ...p, projects: p.projects.map((x) => ({ ...x, repos: x.repos.map((r) => ({ ...r, ...more })) })) } }));
  state("proposal-ready", "/?settings=projects&settings-project=" + ids.project, proposal({ proposal: "ready", proposed }));
  state("proposal-failed", "/?settings=projects&settings-project=" + ids.project, proposal({ proposal: "failed", proposed: { ...proposed, gates: [], error: "exit status 1" } }));
  const tracker = { name: "production", kind: "sentry", url: "https://errors.example.com", secret_name: "ERRORS_TOKEN", guards: ["New error in production"], alerts: [{ ...bad, key: "guard:" + ids.guard, kind: "guard", fix: "token", name: "New error in production" }] };
  state("connection-failed", "/?settings=connections/errors", inWindow(({ connections: c }) => ({ connections: { ...c, trackers: [tracker] } })));
  const push = (subscriptions) => inWindow(({ notices: n }) => ({ notices: { ...n, push: { ...n.push, subscriptions } } }));
  state("notices-off", "/?settings=notices", push([]), { notices: "off", whole: false });
  state("notices-on", "/?settings=notices", push([{ endpoint: "https://push.example.com/one", service: "push.example.com", sent: ago(60) }]), { notices: "on", whole: false });
  // As long as those of GitHub are.
  const limited = `github: reading ${R}#7: 403 {"message":"API rate limit exceeded. (But here's the good news: Authenticated requests get a higher rate limit. Check out the documentation for more details.)","documentation_url":"https://docs.github.com/rest/overview/resources-in-the-rest-api#rate-limiting"}`;
  state("talk-failed", work(ids.done, "&tab=talk"), { [`/pulls/${R}/7/activity`]: () => limited }, { wait: "[data-talk] [role=alert]" });
  const wrong = { said: "It goes before the greeting, not after it.", at: ago(90), day: day(0), state: "failed" };
  state("note-failed", "/brain?work=note:" + ids.note, { "/brain/note": (note) => ({ ...note, words: wrong }) }, { wait: "[data-rewrite]" });
  // GitHub opens outside only from the app of the desktop, which then says that kamar goes on by itself.
  state("github-opened", "/?settings=connections/github", { "/github/connect": () => ({ url: "https://github.example.com/apps/new" }) }, { desktop: true, then: [["click", "[data-do=connect]"]], open: "text=/kamar (se actualiza solo|updates by itself)/i", whole: false });
  // One that is not as kamar comes says what it came with, which the seed's never do.
  const touched = (now) => (Array.isArray(now) ? now.map(touched) : now && typeof now === "object" ? { ...Object.fromEntries(Object.entries(now).map(([k, v]) => [k, touched(v)])), ...("key" in now && "default" in now && { changed: true }) } : now);
  for (const s of ["general", "notices", "agents", "auto", "computers", "connections"]) state("changed-" + s, "/?settings=" + s, { "/settings/window": touched }, { unfold: true });
  state("page-failed", "/tasks",{ "/history": () => undefined }, { wait: "[data-app=new], [data-frame=new]" });
  state("brain-health-failed", pages["brain-health"].at, { "/brain/health": () => undefined }, { wait: "[data-app=new], [data-frame=new]" });
  // With all of it on, as it checks and the librarian goes through it.
  const busy = (h) => ({ ...kept(h), off: undefined, checking: true, librarian: { ...kept(h).librarian, on: true, working: true } });
  state("brain-health-busy", pages["brain-health"].at, { "/brain/health": busy }, { wait: pages["brain-health"].wait });
  // A project with open pull requests and no work ended yet.
  const idle = (a) => (a.agent === "briefs" ? a : { ...a, works: 0, did: {}, cost_usd: undefined, latest: [] });
  const nothing = (p) => ({ ...p, weeks: p.weeks.map(({ week }) => ({ week, untouched: { n: 0, of: 0 }, first: { n: 0, of: 0 }, alone: { n: 0, of: 0 }, lead: { n: 0 } })), agents: p.agents.map(idle), rows: [], top: [], slow: undefined });
  state("performance-nothing", "/settings/performance?agent=briefs", { "/performance": nothing }, { wait: "[data-agent-inside=briefs]" });
  state("older-failed", "/pulls", { "/prs": (now) => ({ ...now, more: true, others: [] }), "/prs/merged": () => undefined }, { wait: "[data-older]" });
  // Pages without what goes first in them, whose next thing takes its place.
  const guardsAlone = (a) => ({ ...a, week: a.week.map((d) => ({ ...d, due: [] })), schedules: [] });
  add("state", "state-auto-guards", ["light", "phone"], { ...pages.auto, answers: { ...board, "/auto": guardsAlone } });
  const older = (h) => ({ ...h, bars: h.bars.map((b) => ({ ...b, works: 0, alone: 0, failed: 0 })), days: h.days.filter((d) => d.day < day(13)) });
  add("state", "state-history-older", ["light", "phone"], { ...pages.history, answers: { ...board, "/history": older } });
  // One of the queue has an edge of its own, which the one chosen changes.
  const queued = (now) => ({ ...lively(ids)(now), working: lively(ids)(now).working.filter((w) => w.state === "queued").map((w) => ({ ...w, task: ids.backlog })) });
  const inQueue = (w) => ({ ...w, task: { ...w.task, state: "queued" } });
  add("state", "state-queued-open", ["light", "dark"], { at: work(ids.backlog), wait: "[data-panel=work]", answers: { "/board": queued, ["/work/" + ids.backlog]: inQueue } });

  // What is open can take the whole page, where its title is larger.
  for (const [name, at] of [
    ["ready", work(ids.done)],
    ["issue", work("issue:kamar:" + ids.issue)],
    ["note", "/brain?work=note:" + ids.note],
    ["schedule", "/schedules?work=schedule:" + ids.schedule],
    ["guard", "/schedules?work=watch:" + ids.guard],
  ])
    add("wide", `panel-${name}-wide`, ["light"], { at, wait: "[data-panel=work]", then: [["press", "f"]], open: "[data-wide]", answers: board });

  // A row beside a panel is where its title has the least room.
  for (const name of ["board-list", "prs", "history", "auto", "brain", "performance", "brain-health", "performance-agents"])
    add("beside", name + "-beside", ["light", "mid", ...(pages[name].also ? ["dark"] : [])], {
      ...pages[name],
      at: { "board-list": work(ids.done), prs: `/pulls?work=${R}/8`, history: "/tasks?work=" + ids.merged, auto: "/schedules?work=watch:" + ids.guard, brain: "/brain?work=note:" + ids.note, performance: "/settings/performance?work=" + ids.merged, "brain-health": "/brain?view=health&work=note:" + ids.note, "performance-agents": `/settings/performance?agent=task&work=${ids.merged}&in=task` }[name],
      answers: { ...board, ...pages[name].answers },
    });
  return out.filter((s) => only.test(`${s.name}-${s.look}`));
}

if (listed) {
  const ids = new Proxy({}, { get: (_, k) => `<${String(k)}>` });
  const all = shotsOf(ids);
  for (const s of all) console.log(`${s.name}-${s.look}`.padEnd(40), looks[s.look].size.join("x").padEnd(9), looks[s.look].scheme.padEnd(5), looks[s.look].locale, s.at);
  console.log(`\n${all.length} pictures, and one more for each screen a long panel or section goes down`);
  process.exit(0);
}

// --- What the seed lacks and is made as a person would.

async function api(method, path, body) {
  const r = await fetch(BASE + "/api" + path, { method, headers: { Authorization: "Bearer " + TOKEN, "Content-Type": "application/json" }, body: body && JSON.stringify(body) });
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${(await r.text()).slice(0, 200)}`);
  return r.json();
}

async function ready() {
  const seed = JSON.parse(readFileSync(SEED, "utf8"));
  const before = await api("GET", "/board");
  const project = (await api("GET", "/frame")).projects[0]?.name;
  const called = "Say hello in Welsh too";
  const defined = "Greet by the hour of the day";
  const idea = before.ideas.find((i) => i.text === called)?.id ?? (await api("POST", "/ideas", { text: called, project })).id;
  const issue =
    before.issues.find((i) => i.title === defined)?.issue ??
    (
      await api("POST", "/issues", {
        title: defined,
        text: "Good morning, good afternoon and good night.",
        project,
        labels: ["greeting"],
        priority: 2,
        definition: {
          why: "At night it says good morning.",
          what: ["greet.sh looks at the hour", "It says good morning, good afternoon or good night"],
          done_when: [{ point: "At 23:00 it says good night", proof: "A test with the hour given" }],
          out: ["The hours of other countries"],
          decided: [{ what: "Night begins at 21:00", by: "person" }],
        },
      })
    ).ref;
  const auto = await api("GET", "/auto");
  const weekly = "Look over the greetings";
  const schedule =
    auto.schedules.find((s) => s.name === weekly)?.id ??
    (await api("POST", "/schedules", { name: weekly, repo: seed.repo.split("/")[1], task: "Read greet.sh and say what is out of date.", when: "week", days: ["mon"], at: "09:00", start: "ask", report: true })).id;
  return {
    ...seed.tasks,
    merged: seed.tasks.first_pass ?? seed.tasks.done,
    repo: seed.repo,
    project,
    note: seed.decision,
    guard: Object.values(seed.guards)[0],
    idea,
    issue,
    schedule,
  };
}

// --- What a picture is measured for, in the page itself.

function measure() {
  const found = new Set();
  const name = (el) => (el.closest("[data-row],[data-card],[data-pr],[data-panel],[data-settings]")?.getAttributeNames().find((a) => a.startsWith("data-")) ?? el.tagName.toLowerCase()) + ` «${(el.textContent || "").trim().replace(/\s+/g, " ").slice(0, 50)}»`;
  const seen = (el) => {
    const b = el.getBoundingClientRect();
    return b.width > 0 && b.height > 0 && b.right > 0 && b.left < innerWidth && b.bottom > 0 && b.top < innerHeight && el.checkVisibility({ opacityProperty: true, visibilityProperty: true });
  };
  const rgb = (c) => {
    const [r, g, b, a = 1] = (c.match(/[\d.]+/g) ?? []).map(Number);
    return [r, g, b, a];
  };
  const canvas = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
  // A color may come in any space: the canvas gives it in sRGB.
  const plain = (c) => {
    if (c.startsWith("rgb")) return rgb(c);
    canvas.clearRect(0, 0, 1, 1);
    canvas.fillStyle = c;
    canvas.fillRect(0, 0, 1, 1);
    const [r, g, b, a] = canvas.getImageData(0, 0, 1, 1).data;
    return [r, g, b, a / 255];
  };
  const over = ([r, g, b, a], [x, y, z]) => [r * a + x * (1 - a), g * a + y * (1 - a), b * a + z * (1 - a), 1];
  const behind = (el) => {
    const layers = [];
    for (let e = el; e; e = e.parentElement) {
      const s = getComputedStyle(e);
      if (s.backgroundImage !== "none") return undefined;
      const c = plain(s.backgroundColor);
      if (c[3]) layers.push(c);
      if (c[3] === 1) break;
    }
    return layers.reverse().reduce((under, c) => over(c, under), document.documentElement.dataset.theme === "dark" ? [0, 0, 0, 1] : [255, 255, 255, 1]);
  };
  const light = (c) => {
    const [r, g, b] = c.map((v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  if (document.documentElement.scrollWidth > innerWidth + 1) found.add(`the page is ${document.documentElement.scrollWidth - innerWidth} px wider than the window`);
  for (const el of document.querySelectorAll("body *")) {
    if (el.closest("svg, .sr-only") || !seen(el)) continue;
    const s = getComputedStyle(el);
    if (el.scrollWidth > el.clientWidth + 1 && el.clientWidth && /auto|scroll/.test(s.overflowX) && s.scrollbarWidth !== "none" && !el.matches("pre, code, [data-code] *")) found.add(`goes sideways: ${name(el)}`);
    const says = [...el.childNodes].some((n) => n.nodeType === 3 && n.data.trim());
    if (!says) continue;
    const box = el.getBoundingClientRect();
    if (el.matches("[data-title]") && Math.min(box.width, el.parentElement.getBoundingClientRect().width) < 60 && el.textContent.length > 9) found.add(`a title with ${Math.round(box.width)} px: ${name(el)}`);
    if (s.overflowX === "hidden" && s.textOverflow !== "ellipsis" && s.webkitLineClamp === "none" && el.scrollWidth > el.clientWidth + 1) found.add(`cut with no sign of it: ${name(el)}`);
    const under = behind(el);
    const ink = plain(s.color);
    // What cannot be pressed now is dim on purpose.
    if (!under || !ink[3] || el.closest(":disabled, [aria-disabled=true]")) continue;
    for (let e = el; e; e = e.parentElement) ink[3] *= getComputedStyle(e).opacity;
    const [a, b] = [light(over(ink, under)), light(under)].sort((x, y) => y - x);
    const ratio = (a + 0.05) / (b + 0.05);
    if (ratio < (parseFloat(s.fontSize) >= 18.66 ? 3 : 4.5)) found.add(`contrast ${ratio.toFixed(1)}: ${name(el)}`);
  }
  const jump = window.verifyMoved ?? 0;
  if (jump > 0.02) found.add(`moved ${jump.toFixed(2)} as it loaded or opened: ${window.verifyMost?.what}`);
  return [...found];
}

// --- Taking them, the light ones first: two themes at once in one browser change each other's.

const { chromium } = createRequire(NODE_PATH + "/")("playwright-core");
const browser = await chromium.connectOverCDP(CDP);
// kamar takes its zone from the first browser that opens it, and what is scheduled before that goes by the server's.
const first = await browser.newContext({ timezoneId: "Europe/Madrid", locale: "es-ES" });
await first.addCookies([{ name: "kamar_token", value: TOKEN, url: BASE }]);
await (await first.newPage()).goto(BASE, { waitUntil: "load" });
await new Promise((done) => setTimeout(done, 1500));
await first.close();
const ids = await ready();
const all = shotsOf(ids);
const rows = [];
const failed = [];

async function take(shot) {
  const { size, scheme, locale } = looks[shot.look];
  const phone = size[0] < 820;
  const file = `${as}${shot.name}-${shot.look}`;
  const context = await browser.newContext({ viewport: { width: size[0], height: size[1] }, locale, colorScheme: scheme, hasTouch: phone, isMobile: phone, timezoneId: "Europe/Madrid", reducedMotion: "reduce" });
  try {
    await context.addCookies([{ name: "kamar_token", value: TOKEN, url: BASE }]);
    const page = await context.newPage();
    page.setDefaultTimeout(8_000);
    const errors = [];
    page.on("pageerror", (e) => errors.push("page error: " + e.message));
    await page.addInitScript(
      ([theme, list]) => {
        localStorage.setItem("kamar.app.new", "on");
        localStorage.setItem("kamar:theme", theme);
        if (list) localStorage.setItem("kamar.board.view", "list");
        window.verifyMoved = 0;
        window.verifyMost = { value: 0 };
        // The one that moved most says what it was and from where to where.
        const box = (r) => [r.x, r.y, r.width, r.height].map(Math.round).join(" ");
        const said = (s) => `«${(s.node?.textContent ?? "").trim().slice(0, 40)}» (${box(s.previousRect)} to ${box(s.currentRect)})`;
        new PerformanceObserver((l) =>
          l.getEntries().forEach((e) => {
            if (e.hadRecentInput) return;
            window.verifyMoved += e.value;
            if (e.value > window.verifyMost.value) window.verifyMost = { value: e.value, what: e.sources.slice(0, 2).map(said).join("; ") };
          }),
        ).observe({ type: "layout-shift", buffered: true });
      },
      [scheme, !!shot.list],
    );
    for (const [path, change] of Object.entries(shot.answers ?? {}))
      await page.route(
        (u) => u.pathname === "/api" + path,
        async (route) => {
          const ask = () => route.fetch().then((r) => (r.ok() ? r.json() : undefined)).catch(() => undefined);
          // One that kamar did not answer, busy as it starts, is asked again; then only that picture is lost and not the run.
          const data = (await ask()) ?? (await ask()) ?? {};
          let json;
          try {
            json = change(data, new URL(route.request().url()));
          } catch (e) {
            errors.push(`${path} did not come: ${e.message}`);
          }
          // A text is the error it fails with, and nothing a short one.
          const failed = typeof json === "string" ? json : json ? "" : "kamar could not read it";
          await route.fulfill(failed ? { status: 500, json: { error: failed } } : { json }).catch(() => {});
        },
      );
    if (shot.desktop)
      await page.addInitScript(() => {
        sessionStorage.setItem("kamar.desktop", JSON.stringify({ version: "dev" }));
        window.open = () => null;
      });
    if (shot.notices) {
      await context.grantPermissions(["notifications"], { origin: BASE });
      // Headless Chromium has no push service: whether this device takes notices is said for it.
      await page.addInitScript((on) => {
        PushManager.prototype.getSubscription = async () => (on ? { endpoint: "https://push.example.com/one", options: {} } : null);
      }, shot.notices === "on");
    }
    await page.goto(BASE + shot.at, { waitUntil: "domcontentloaded" });
    await page.locator(shot.wait).first().waitFor();
    await page.locator("[data-slot=loading]").first().waitFor({ state: "detached" });
    for (const [verb, sel, text] of shot.then ?? []) {
      const on = page.locator(sel).filter({ visible: true }).first();
      if (verb === "press") await page.keyboard.press(sel);
      else if (verb === "fill") await on.fill(text);
      else if (verb === "wait") await on.waitFor();
      else if (verb === "click") await on.click();
      else if (phone) {
        // On a phone the column of the card is another screen, and its menu opens with a long press.
        const tab = page.locator("[data-tab=waiting]");
        await tab.click();
        await page.waitForTimeout(300);
        const box = await page.locator(`[data-board-column=waiting] ${sel}`).first().boundingBox();
        const cdp = await context.newCDPSession(page);
        await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: box.x + 40, y: box.y + 20 }] });
        await page.waitForTimeout(700);
        await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
      } else await on.click({ button: "right" });
    }
    if (shot.open) await page.locator(shot.open).filter({ visible: true }).first().waitFor();
    if (shot.unfold) for (const fold of await page.locator("[data-settings] [data-fold][aria-expanded=false]").all()) await fold.click();
    // A fold out of sight is scrolled to before it is pressed, and what was opened may stay halfway down.
    if (shot.whole)
      await page.evaluate(() => {
        for (const el of document.querySelectorAll("[data-settings] *, [data-panel=work] *")) if (el.scrollTop) el.scrollTop = 0;
      });
    await page.evaluate(() => document.fonts.ready);
    // What opens takes 120 ms, and a drawing that lasts would come out halfway.
    await page.waitForTimeout(400);
    const found = new Set(errors);
    const theme = await page.evaluate(() => document.documentElement.dataset.theme);
    if (theme !== scheme) throw new Error(`it came out ${theme}, not ${scheme}`);
    for (let part = 1; part <= 20; part++) {
      await page.screenshot({ path: join(EVID, `${file}${part > 1 ? "-" + part : ""}.png`) });
      for (const x of await page.evaluate(measure)) found.add(x);
      const more =
        shot.whole &&
        (await page.evaluate(() => {
          const root = document.querySelector("[data-settings]") ?? document.querySelector("[data-panel=work]") ?? document.body;
          // The columns of the board that are not on the screen of a phone go down too.
          const here = (e) => ((b) => b.left < innerWidth && b.right > 1)(e.getBoundingClientRect());
          const goes = [...root.querySelectorAll("*")].filter((e) => here(e) && /auto|scroll/.test(getComputedStyle(e).overflowY) && e.scrollHeight > e.clientHeight + 1);
          const el = goes.sort((a, b) => b.clientHeight * b.clientWidth - a.clientHeight * a.clientWidth)[0];
          if (!el || el.scrollTop + el.clientHeight >= el.scrollHeight - 1) return false;
          el.scrollTop += el.clientHeight - 48;
          return true;
        }));
      if (!more) break;
      await page.waitForTimeout(120);
    }
    rows.push([file, [...found]]);
  } catch (e) {
    failed.push(file);
    rows.push([file, ["NOT TAKEN: " + e.message.split("\n")[0]]]);
  } finally {
    await context.close();
  }
}

for (const scheme of ["light", "dark"]) {
  const left = all.filter((s) => looks[s.look].scheme === scheme);
  await Promise.all(
    Array.from({ length: 4 }, async () => {
      for (let s = left.shift(); s; s = left.shift()) await take(s);
    }),
  );
}
await browser.close().catch(() => {});

rows.sort(([a], [b]) => a.localeCompare(b));
const clean = rows.filter(([, found]) => !found.length).map(([file]) => file);
writeFileSync(
  join(EVID, as + "shots.md"),
  `# The pictures of the new app\n\n${rows.length - failed.length} taken of ${rows.length}. What was measured is a lead and not a verdict: look at each picture.\n\n` +
    rows.filter(([, found]) => found.length).map(([file, found]) => `## ${file}\n\n${found.map((x) => "- " + x).join("\n")}\n`).join("\n") +
    `\n## With nothing to say\n\n${clean.join(", ") || "none"}\n`,
);
appendFileSync(join(EVID, "log.md"), `- shots: ${rows.length - failed.length} of ${rows.length} pictures, ${rows.length - clean.length} with something measured, in ${as}shots.md\n`);
console.log(`${rows.length - failed.length} of ${rows.length} pictures taken; ${rows.length - clean.length} have something to look at, in ${join(EVID, as + "shots.md")}`);
for (const f of failed) console.log("NOT TAKEN  " + f);
process.exit(failed.length ? 1 : 0);
