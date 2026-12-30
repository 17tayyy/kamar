import { readFileSync } from "node:fs";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { endTimers } from "./endTimers";
import { settingsDouble } from "./settingsDouble";

type Root = import("react-dom/client").Root;

const frame = { projects: [{ name: "shop", repos: ["acme/shop"], running: 0 }], waiting: 0, pulls: 0, computers: [], accounts: [] };
const board = { ideas: [], issues: [], working: [], waiting: [], ended: [], projects: [] };

let asked: string[] = [];
let sent: unknown[] = [];
let answers: Record<string, unknown> = {};
let refuses: { status: number; body: unknown } | "lost" | undefined;
let say: (e: unknown) => void = () => {};
let drop: () => void = () => {};
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

endTimers();
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  asked = [];
  sent = [];
  refuses = undefined;
  phone = false;
  answers = { "/me": {}, "/frame": frame, "/board": board, "/settings/window": settingsDouble() };
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: phone && query.includes("820"), addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      static readonly CLOSED = 2;
      readyState = 1;
      onmessage?: (m: { data: string }) => void;
      onerror?: () => void;
      constructor() {
        say = (e) => this.onmessage?.({ data: JSON.stringify(e) });
        drop = () => this.onerror?.();
      }
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    if (init?.method === "POST") {
      if (path !== "/settings/one") return Response.json({});
      const body = JSON.parse(String(init.body)) as { key: string; value: unknown };
      sent.push([body.key, body.value]);
      if (refuses === "lost") throw new TypeError("Failed to fetch");
      if (refuses) return Response.json(refuses.body, { status: refuses.status });
      keepIn(body.key, body.value);
      return Response.json({});
    }
    asked.push(path);
    const found = answers[path] ?? answers[path.split("?")[0]];
    return found instanceof Response ? found.clone() : Response.json(found ?? []);
  });
});

afterEach(async () => {
  await close();
  vi.unstubAllGlobals();
});

function keepIn(key: string, value: unknown) {
  const all = structuredClone(answers["/settings/window"]) as ReturnType<typeof settingsDouble>;
  for (const s of [all.general, all.agents, all.auto]) for (const one of s.settings) if (one.key === key) one.value = value;
  answers["/settings/window"] = all;
}

async function close() {
  if (root) await act(async () => root!.unmount());
  root = undefined;
  box?.remove();
}

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

// open opens the app at an address as a browser does: with nothing in memory, and with what the device keeps.
async function open(address?: string) {
  await close();
  if (address) history.replaceState(null, "", address);
  vi.resetModules();
  asked = [];
  act = (await import("react")).act;
  const { createRoot } = await import("react-dom/client");
  const { App } = await import("~/App");
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () => root!.render(<App />));
  await settle(20);
}

const $ = <E extends HTMLElement = HTMLElement>(selector: string) => document.querySelector<E>(selector);
const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)];
const click = (el: Element | null) => act(async () => (el as HTMLElement).click());
const key = (k: string, on: EventTarget = document.body, more: KeyboardEventInit = {}) =>
  act(async () => void on.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true, ...more })));
const at = () => location.pathname + location.search + location.hash;
const shown = () => $("[data-settings]")?.dataset.settings;
const field = (row: string) => $<HTMLInputElement>(`[data-row="${row}"] :is(input, textarea)`)!;
const switchOf = (row: string) => $(`[data-row="${row}"] [role="switch"]`)!;
const type = (el: HTMLInputElement, words: string) =>
  act(async () => {
    el.focus();
    const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, "value")!.set!.call(el, words);
    el.dispatchEvent(new Event("input", { bubbles: true }));
  });
const leave = () => act(async () => (document.activeElement as HTMLElement).blur());
const toasts = () => $('[aria-live="polite"]')?.textContent ?? "";
const find = (words: string) => type($<HTMLInputElement>('[aria-label="Find a setting"]')!, words);
const hits = () => all("[data-hit]").map((h) => h.dataset.hit);

const ways: [string, () => Promise<void>][] = [
  ["the X", () => click($("[data-close]"))],
  ["a press outside", () => act(async () => void $("[data-settings]")!.parentElement!.dispatchEvent(new MouseEvent("mousedown", { bubbles: true })))],
  ["Escape", () => key("Escape")],
  ["Back", () => act(async () => history.back())],
];
test.each(ways)("the gear opens the settings over the page, and %s closes them", async (_, shut) => {
  await open("/tasks?filter=report");
  await click($("[data-opens-settings]"));
  const pages = history.length;
  expect([at(), shown()]).toEqual(["/tasks?filter=report&settings=general", "general"]);
  expect(all("[data-section]").map((s) => s.textContent)).toEqual([
    "General",
    "Notifications",
    "Devices",
    "Projects",
    "Agents",
    "What it does alone",
    "Claude accounts",
    "Computers",
    "Connections",
  ]);
  // Another section takes the place of the one open, so that one Back closes the window.
  await click($('[data-section="agents"]'));
  expect([at(), shown()]).toEqual(["/tasks?filter=report&settings=agents", "agents"]);
  expect(history.length).toBe(pages);
  await shut();
  await settle(30);
  expect([at(), shown()]).toEqual(["/tasks?filter=report", undefined]);
});

test("Ctrl , opens them on a computer, and More on a phone, with the list first and each section over it", async () => {
  await open("/pulls");
  await key(",", document.body, { ctrlKey: true });
  expect(at()).toBe("/pulls?settings=general");

  phone = true;
  await open("/pulls");
  await click(all("[data-pop-opens=more]")[0]);
  await click($("[data-pop] [data-opens-settings]"));
  expect([at(), shown(), all("[data-row]").length]).toEqual(["/pulls?settings=all", "all", 0]);
  await click($('[data-section="auto"]'));
  expect([at(), shown(), all("[data-section]").length]).toEqual(["/pulls?settings=auto", "auto", 0]);
  await click($("[data-back]"));
  await settle(30);
  expect(shown()).toBe("all");
  await click($('[data-section="agents"]'));
  await act(async () => history.back());
  await settle(30);
  expect(shown()).toBe("all");
  await click($('[data-section="agents"]'));
  await click($("[data-close]"));
  await settle(30);
  expect([at(), shown()]).toEqual(["/pulls", undefined]);
});

test.each([
  ["/settings", "/?settings=general"],
  ["/settings/language", "/?settings=general"],
  ["/settings/appearance#opt-fold_lines", "/?settings=general#opt-fold_lines"],
  ["/settings/server", "/?settings=general"],
  ["/settings/app", "/?settings=general"],
  ["/settings/chat", "/?settings=general"],
  ["/settings/inbox", "/?settings=general"],
  ["/settings/review", "/?settings=general"],
  ["/settings/factory", "/?settings=auto"],
  ["/settings/factory#opt-agents-task-model", "/?settings=agents#opt-agents-task-model"],
  ["/settings/factory#opt-rounds", "/?settings=agents#opt-rounds"],
  ["/settings/agents", "/?settings=agents"],
  ["/agents", "/?settings=agents"],
  ["/settings/brain#opt-learn", "/?settings=agents#opt-learn"],
  ["/settings/linear#opt-linear-plan", "/?settings=agents#opt-linear-plan"],
  ["/settings/notifications", "/?settings=notices"],
  ["/settings/notifications#opt-notify-summary", "/?settings=notices#opt-notify-summary"],
  ["/settings/notifications#opt-notify-off", "/?settings=notices#opt-notify-on-serious"],
  ["/settings/notifications#opt-notify-off-tasks", "/?settings=notices#opt-notify-on-question"],
  ["/settings/notifications#opt-notify-off-guards", "/?settings=notices#opt-notify-on-other_guards"],
  ["/settings/notifications#opt-notify-off-proposals", "/?settings=notices#opt-notify-on-proposals"],
  ["/settings/notifications#opt-notify-off-releases", "/?settings=notices#opt-notify-on-releases"],
  ["/settings/devices", "/?settings=devices"],
  ["/settings/github", "/?settings=connections/github"],
  ["/settings/keys", "/?settings=connections/github"],
  ["/settings/github#opt-github-label", "/?settings=connections/github#opt-github-label"],
  ["/settings/github#opt-github_token_notice", "/?settings=connections/github#opt-github_token_notice"],
  ["/settings/linear", "/?settings=connections/linear"],
  ["/settings/linear#opt-linear-every", "/?settings=connections/linear#opt-linear-every"],
  ["/settings/errors", "/?settings=connections/errors"],
  ["/settings/errors#opt-error_trackers", "/?settings=connections/errors#opt-error_trackers"],
])("%s opens the window over the board, at %s", async (from, to) => {
  await open("/pulls");
  const { navigate } = await import("~/router");
  await act(async () => navigate(from));
  expect(at()).toBe(to);
  // And so does the address itself, as from a link in a notice; the first web had the others.
  if (["/agents", "/settings/review", "/settings/keys"].includes(from)) return;
  await open(from);
  expect(at()).toBe(to);
  expect(shown()).toBeDefined();
  expect(asked).not.toContain("/settings");
});

test.each(["/", "/brain", "/schedules", "/settings/performance", "/brain?view=health", "/settings/performance?agent=task"])(
  "a setting opens over %s, which stays behind",
  async (page) => {
    await open(page);
    const { openSettings } = await import("./settingsNav");
    await act(async () => openSettings("agents", "learn"));
    await settle(20);
    expect(at()).toBe(`${page}${page.includes("?") ? "&" : "?"}settings=agents#opt-learn`);
    await key("Escape");
    await settle(30);
    expect([at(), shown()]).toEqual([page, undefined]);
  },
);

test("what is not in the window keeps its address", async () => {
  const { settingsMoved } = await import("~/data/settingsAt");
  for (const same of ["/settings/performance?week=2026-10-05", "/settings/brain", "/settings/brain?view=health", "/pulls"]) expect(settingsMoved(same), same).toBeUndefined();
});

test.each([
  ["/settings/agents?view=week", "/settings/performance"],
  ["/settings/agents?agent=task", "/settings/performance?agent=task"],
  ["/settings/agents?agent=notes&view=week", "/settings/performance?agent=notes"],
  ["/settings/agents?agent=nobody", "/settings/performance"],
])("how each agent does, which %s had, is in the performance", async (from, to) => {
  const { settingsMoved } = await import("~/data/settingsAt");
  expect(settingsMoved(from)).toBe(to);
});

// The entries the settings had before the window, and where each opens in the new app.
const before: [string, string][] = [
  ["repos", "/?settings=projects"],
  ["secrets", "/?settings=projects"],
  ["projects", "/?settings=projects"],
  ["computers", "/?settings=computers"],
  ["server", "/?settings=general"],
  ["chat", "/?settings=general"],
  ["factory", "/?settings=auto"],
  ["schedules", "/schedules"],
  ["guards", "/guards"],
  ["automerge", "/?settings=projects"],
  ["agents", "/?settings=agents"],
  ["performance", "/settings/performance"],
  ["brain", "/settings/brain"],
  ["github", "/?settings=connections/github"],
  ["linear", "/?settings=connections/linear"],
  ["errors", "/?settings=connections/errors"],
  ["devices", "/?settings=devices"],
  ["appearance", "/?settings=general"],
  ["notifications", "/?settings=notices"],
  ["language", "/?settings=general"],
  ["inbox", "/?settings=general"],
  ["app", "/?settings=general"],
];
test("the 22 entries of before have their place", async () => {
  const { settingsMoved } = await import("~/data/settingsAt");
  // Those that were pages of their own keep their address.
  const own = (name: string) => (name === "schedules" || name === "guards" ? "/" + name : "/settings/" + name);
  expect(before.map(([name]) => [name, settingsMoved(own(name)) ?? own(name)])).toEqual(before);
});

test("each setting of kamar's catalog that is in the window opens there by its old address", async () => {
  const { sectionOfRow } = await import("~/data/settingsAt");
  const catalog = readFileSync("../internal/settings/options.go", "utf8");
  const found = [...catalog.matchAll(/\{Key: "([^"]+)"[^\n]*\n(?:\s*Section: Section(\w+))?/g)].map(([, name, section]) => [name, section] as const);
  expect(found.length).toBeGreaterThan(60);
  for (const [name, section] of found) {
    if (!section) continue;
    const here = ["General", "Notices", "Agents", "Auto", "Accounts", "Computers", "Connections"].includes(section) ? section.toLowerCase() : undefined;
    expect(sectionOfRow(name.replaceAll(".", "-")), name).toBe(here);
  }
});

test("a reload leaves the window as it was over the page, with its filter and its open work, and asks for one thing", async () => {
  answers["/work/t1"] = {};
  await open("/tasks?filter=report&work=t1&settings=general");
  expect(at()).toBe("/tasks?filter=report&work=t1&settings=general");
  expect(shown()).toBe("general");
  expect(asked.filter((p) => p.startsWith("/settings"))).toEqual(["/settings/window"]);
  // Its calendar is asked for apart.
  expect(asked.filter((p) => p.startsWith("/history?"))).toEqual(["/history?filter=report"]);
  expect(all("[data-row]").map((r) => r.dataset.row)).toEqual(["look", "strange-language", "strange-zone", "version", "windows"]);

  // The next time it opens with what the device kept, while kamar answers.
  answers["/settings/window"] = new Response("{}", { status: 503 });
  await open();
  expect(all("[data-row]")).toHaveLength(5);
  // Its page stays behind it in the browser: Back closes it.
  await act(async () => history.back());
  await settle(30);
  expect(at()).toBe("/tasks?filter=report&work=t1");
});

test("the search finds each setting by its name or its phrase, the folded ones too, and projects and keys by their name", async () => {
  await open("/pulls?settings=auto");
  await find("waits for its work to end");
  expect(hits()).toEqual(["update.machine_hold"]);
  await find("whose diff");
  expect(hits()).toEqual(["generated"]);
  await find("payments_key");
  expect(hits()).toEqual(["key:https://github.com/acme/shop:PAYMENTS_KEY"]);
  await find("theme");
  expect(hits()).toContain("repo:https://github.com/acme/theme");
  await find("secrets");
  expect(hits()).toEqual(["section:/settings/secrets"]);
  await find("push services");
  expect(hits()).toEqual(["notify.contact"]);
  await find("nothing has this");
  expect($("[data-none]")?.textContent).toBe("No setting with that name");
  // Escape takes the words out first.
  await key("Escape", document.activeElement!);
  expect([shown(), all("[data-row]").length > 0]).toEqual(["auto", true]);

  await find("fit");
  await click($('[data-hit="prompt_notes.min_score"]'));
  await settle(20);
  expect(at()).toBe("/pulls?settings=agents#opt-prompt_notes-min_score");
  expect($("[data-fold]")!.getAttribute("aria-expanded")).toBe("true");
  expect($('[data-row="prompt_notes-min_score"]')!.dataset.marked).toBe("");
  await find("off meanwhile");
  await find("computer is off");
  await click($('[data-hit="autostart.fallback"]'));
  expect(at()).toBe("/pulls?settings=computers#opt-autostart-fallback");
});

test("the search of the app finds them too, and opens them over the page", async () => {
  await open("/pulls");
  await key("/");
  await type($<HTMLInputElement>('[role="combobox"]')!, "waits for its work to end");
  await settle(220);
  await click(all('[role="option"]').find((o) => o.textContent!.includes("Waits for its work"))!);
  await settle(20);
  expect(at()).toBe("/pulls?settings=general#opt-update-machine_hold");
  expect($('[data-row="update-machine_hold"]')!.dataset.marked).toBe("");
});

test("a section that is pressed, or a setting the search of the app opens, takes the place of what was found", async () => {
  await open("/pulls?settings=agents");
  const heading = () => $("[data-settings] h1")!.textContent;
  await find("theme");
  expect([heading(), hits().length > 0]).toEqual(["Results", true]);
  await click($('[data-section="general"]'));
  expect([heading(), hits(), shown()]).toEqual(["General", [], "general"]);
  expect($<HTMLInputElement>('[aria-label="Find a setting"]')!.value).toBe("");
  // The one that was open already, too: its address does not change.
  await find("theme");
  await click($('[data-section="general"]'));
  expect([heading(), hits()]).toEqual(["General", []]);

  const fromTheApp = async () => {
    await find("theme");
    await key("k", document.activeElement!, { ctrlKey: true });
    await type($<HTMLInputElement>('[role="combobox"]')!, "waits for its work to end");
    await settle(220);
    await click(all('[role="option"]').find((o) => o.textContent!.includes("Waits for its work"))!);
    await settle(20);
    expect([heading(), hits(), at()]).toEqual(["General", [], "/pulls?settings=general#opt-update-machine_hold"]);
    expect($('[data-row="update-machine_hold"]')!.dataset.marked).toBe("");
  };
  await fromTheApp();
  await fromTheApp();
});

test("the pages of before with no section yet are found by their name in both searches", async () => {
  answers["/auto"] = { schedules: [], guards: [] };
  await open("/?settings=general");
  await find("github");
  expect(hits()).toContain("connection:github");
  // Both are in Automatic.
  for (const [name, page] of [
    ["Scheduled", "page:/schedules"],
    ["Guards", "page:/guards"],
  ]) {
    await find(name);
    expect(hits()).toEqual([page]);
    await click($(`[data-hit="${page}"]`));
    expect([at(), shown()]).toEqual(["/schedules", undefined]);
    history.replaceState(null, "", "/");
    await open();
    await key("/");
    await type($<HTMLInputElement>('[role="combobox"]')!, name);
    await settle(220);
    await click(all('[role="option"]').find((o) => o.textContent === name + "Automatic")!);
    expect(at()).toBe("/schedules");
    await key(",", document.body, { ctrlKey: true });
  }
});

test("what a setting came with is said as its list says it", async () => {
  const now = settingsDouble();
  for (const [key, was, value] of [
    ["agents.task.effort", "medium", "low"],
    ["agents.task.model", "claude-opus-5-5", "claude-haiku-5-5"],
  ]) {
    const s = now.agents.settings.find((o) => o.key === key)!;
    // Their words are the value, as kamar answers them.
    Object.assign(s, { default: was, value, changed: true, en: { ...s.en, default: was } });
  }
  const rounds = now.agents.settings.find((o) => o.key === "rounds")!;
  Object.assign(rounds, { changed: true, en: { ...rounds.en, default: "Two of them" } });
  answers["/settings/window"] = now;
  await open("/?settings=agents");
  expect($('[data-row="agents-task-effort"] [data-says="default"]')!.textContent).toBe("As kamar comes: Medium");
  expect($('[data-row="agents-task-model"] [data-says="default"]')!.textContent).toBe("As kamar comes: Opus 5.5");
  // What has words of its own goes on after the colon, as "on" and "off" do.
  expect($('[data-row="rounds"] [data-says="default"]')!.textContent).toBe("As kamar comes: two of them");
});

test("a fold says how many settings it has and how many are not as kamar comes", async () => {
  await open("/?settings=general");
  expect($("[data-fold]")!.textContent).toContain("2 settings · 1 changed");
  expect($('[data-row="file"]')).toBeNull();
  await click($("[data-fold]"));
  expect($('[data-row="file"]')!.textContent).toContain("~/.config/kamar/kamar.yaml");
  expect($('[data-row="update-machine_hold"] [data-says="default"]')!.textContent).toBe("As kamar comes: 30m");
  await click($('[data-section="auto"]'));
  expect($("[data-fold]")!.textContent).toContain("1 setting · all as kamar comes");
  expect($('[data-row="pauses"]')!.textContent).toContain("90 % of five hours · 80 % of the week");
  expect($('[data-row="automatic"] a')!.getAttribute("href")).toBe("/schedules");
});

test("a setting of each type is saved alone: a press at once, and what is written once it is left", async () => {
  await open("/?settings=agents");
  await click(switchOf("learn"));
  expect(switchOf("learn").getAttribute("aria-checked")).toBe("false");
  await type(field("rounds"), "4");
  expect(sent).toEqual([["learn", false]]);
  await leave();
  await type(field("librarian-at"), "05:30");
  await leave();
  await click(all('[data-row="pull_decisions-kinds"] button')[2]);
  await click($("[data-fold]"));
  await type(field("prompt_notes-min_score"), "7,5");
  await key("Enter", document.activeElement!);
  await type(field("prompt_notes-best_share"), "70");
  await leave();
  await click($('[data-section="general"]'));
  await type(field("strange-zone"), "Europe/Lisbon");
  await leave();
  await click($("[data-fold]"));
  await type(field("generated"), "**/a.lock\n\n **/b.lock ");
  await leave();
  expect(sent.slice(1)).toEqual([
    ["rounds", 4],
    ["librarian.at", "05:30"],
    ["pull_decisions.kinds", ["product", "design", "technical"]],
    ["prompt_notes.min_score", 7.5],
    ["prompt_notes.best_share", 0.7],
    ["strange.zone", "Europe/Lisbon"],
    ["generated", ["**/a.lock", "**/b.lock"]],
  ]);
});

test("what the agents work with goes in a group of its own, folded, and its lists are written one per line", async () => {
  const said = { en: { label: "Tools denied in the work", desc: "More uses of a tool." }, es: { label: "Herramientas", desc: "Más usos." } };
  const now = answers["/settings/window"] as ReturnType<typeof settingsDouble>;
  const denied = { key: "agents.harness.denied", type: "list" as const, value: [], default: [], changed: false, folded: true, ...said };
  answers["/settings/window"] = { ...now, agents: { ...now.agents, settings: [...now.agents.settings, denied] } };
  await open("/?settings=agents");
  await click($("[data-fold]"));
  expect($('[data-row="agents-harness-denied"]')!.closest("section")!.textContent).toContain("What the agents work with");
  await type(field("agents-harness-denied"), "WebFetch\n\n Bash(docker *) ");
  await leave();
  expect(sent).toEqual([["agents.harness.denied", ["WebFetch", "Bash(docker *)"]]]);
});

test("a setting in sight says its short phrase, and a folded one the first sentence of all kamar says of it", async () => {
  await open("/?settings=agents");
  const says = (row: string) => $(`[data-row="${row}"] [data-says], [data-row="${row}"] [title]`)!;
  expect(says("rounds").textContent).toBe("How many times it tries on its own before it asks you");
  expect(says("rounds").title).toBe("The most rounds a task takes. More rounds spend more.");
  await click($("[data-fold]"));
  expect(says("prompt_notes-min_score").textContent).toBe("More brings fewer notes");
  await find("before it asks you");
  expect(hits()).toEqual(["rounds"]);
});

test("the effort is said in words, and what it comes with too, and is saved as kamar calls it", async () => {
  await open("/?settings=agents");
  const row = () => $('[data-row="agents-task-effort"]')!;
  expect(row().querySelector("button")!.textContent).toBe("Medium");
  expect(row().querySelector('[data-says="default"]')!.textContent).toContain("High");
  expect(row().textContent).not.toMatch(/medium|high/);
  await act(async () => {
    for (const kind of ["pointerdown", "mousedown", "pointerup", "mouseup", "click"])
      row()
        .querySelector("button")!
        .dispatchEvent(new MouseEvent(kind, { bubbles: true, button: 0 }));
  });
  await settle(30);
  expect(all('[role="menuitemradio"]').map((o) => o.textContent)).toEqual(["Low", "Medium", "High", "Very high", "Maximum"]);
  await click(all('[role="menuitemradio"]')[3]);
  expect(sent).toEqual([["agents.task.effort", "xhigh"]]);
});

test("what a row of the settings that is not of kamar's catalog says is short in both languages", async () => {
  const [set, computers] = [await import("~/strings/set"), await import("~/strings/computers")];
  const [en, es]: Record<string, string>[] = [
    { ...set.en, ...computers.en },
    { ...set.es, ...computers.es },
  ];
  // All the words of the window are, but for these, which no row says of itself.
  const others = [
    // How to fill in a field of a form.
    "set.p.mcpPairsSays",
    "set.p.keyHostsSays",
    "set.p.keyHostsChecks",
    // What taking a repository out does, in its question too, where all that is lost is said.
    "set.p.removeSays",
    // A paragraph under a group, and what a proposal does once accepted.
    "set.p.always",
    "set.p.pReplaces",
    // What pausing a computer does, and how to connect one, in the steps of doing it.
    "set.m.pause.note",
    "set.m.connect.paste",
    // Why kamar did not take what was written.
    "set.p.no.source",
    "set.p.no.project_there",
  ];
  const long = Object.keys(en).filter((k) => k.startsWith("set.") && (en[k].length > 90 || es[k].length > 90));
  expect(long.toSorted()).toEqual(others.toSorted());
});

test("a model is one of the usual ones, or another that is written", async () => {
  await open("/?settings=agents");
  const trigger = () => $('[data-row="agents-task-model"] button')!;
  const pick = async (words: string) => {
    await act(async () => {
      for (const kind of ["pointerdown", "mousedown", "pointerup", "mouseup", "click"]) trigger().dispatchEvent(new MouseEvent(kind, { bubbles: true, button: 0 }));
    });
    await settle(30);
    await click(all('[role="menuitemradio"]').find((o) => o.textContent === words)!);
    await settle(30);
  };
  expect(trigger().textContent).toBe("Opus 5.5");
  await pick("Sonnet");
  expect([sent, shown()]).toEqual([[["agents.task.model", "sonnet"]], "agents"]);
  await pick("Other…");
  await type(field("agents-task-model"), "claude-opus-9");
  await leave();
  expect(sent[1]).toEqual(["agents.task.model", "claude-opus-9"]);
  expect(trigger().textContent).toBe("Opus 9");
  // Left with nothing written, the list is back.
  await pick("Other…");
  expect(document.activeElement).toBe(field("agents-task-model"));
  await leave();
  expect([trigger().textContent, sent.length]).toEqual(["Opus 9", 2]);
});

test.each([
  [{ status: 400, body: { error: "between 1 and 10", code: "limits", data: { min: 1, max: 10 } } }, "It has to be between 1 and 10"],
  [{ status: 400, body: { error: "cannot read it", code: "file", data: { problem: "x" } } }, "kamar.yaml has a mistake"],
  [{ status: 500, body: { error: "no room on the disk" } }, "kamar does not take it: no room on the disk"],
  ["lost" as const, "kamar did not answer: it was not saved"],
])("what kamar does not take goes back to how it was, with why: %j", async (how, why) => {
  refuses = how;
  await open("/?settings=agents");
  await type(field("rounds"), "11");
  await leave();
  await settle(20);
  expect(sent).toEqual([["rounds", 11]]);
  expect(field("rounds").value).toBe("2");
  expect(toasts()).toContain(why);
  expect(toasts()).toContain("Rounds before a task needs you");
  await click(switchOf("learn"));
  await settle(20);
  expect(switchOf("learn").getAttribute("aria-checked")).toBe("true");
});

test("what is no number is not sent", async () => {
  await open("/?settings=agents");
  await type(field("rounds"), "many");
  await leave();
  expect([sent, field("rounds").value]).toEqual([[], "2"]);
  expect(toasts()).toContain("It has to be a whole number");
});

test("Escape drops what is half written and leaves its field, and the next one closes the window", async () => {
  await open("/pulls");
  await click($("[data-opens-settings]"));
  await type(field("strange-language"), "Port");
  await key("Escape", document.activeElement!);
  expect([shown(), field("strange-language").value, document.activeElement === field("strange-language")]).toEqual(["general", "", false]);
  await key("Escape");
  await settle(30);
  expect([at(), sent]).toEqual(["/pulls", []]);
});

test.each(ways.filter(([name]) => name !== "Escape"))("a field half written is saved when %s closes the window", async (_, shut) => {
  await open("/pulls");
  await click($("[data-opens-settings]"));
  await type(field("strange-language"), "português");
  await shut();
  await settle(30);
  expect([shown(), sent]).toEqual([undefined, [["strange.language", "português"]]]);
});

test("what another device changes shows by itself, and leaves what is being written", async () => {
  await open("/?settings=agents");
  await type(field("rounds"), "5");
  keepIn("rounds", 7);
  keepIn("learn", false);
  await act(async () => say({ type: "changed" }));
  await settle(2_300);
  expect(switchOf("learn").getAttribute("aria-checked")).toBe("false");
  expect(field("rounds").value).toBe("5");
  await key("Escape", document.activeElement!);
  expect(field("rounds").value).toBe("7");
  expect(sent).toEqual([]);
});

test("a question over the window takes Escape for itself, and pressing a notice does not close it", async () => {
  await open("/?settings=general");
  const { askSure } = await import("./askSure");
  const { toast } = await import("~/components/Toast");
  await act(async () => askSure({ title: "Take it out?", says: "It cannot be undone", yes: "Take it out", run: () => {} }));
  await key("Escape");
  expect([$("[data-confirm]"), shown()]).toEqual([null, "general"]);
  const undone = vi.fn();
  await act(async () => void toast("Taken out", { undo: undone }));
  const undo = all('[aria-live="polite"] button').find((b) => b.textContent!.includes("Undo"))!;
  await act(async () => void undo.dispatchEvent(new MouseEvent("mousedown", { bubbles: true })));
  await click(undo);
  expect([undone.mock.calls.length, shown()]).toEqual([1, "general"]);
});

test("a mistake in kamar.yaml is said at the top, on the list of a phone too", async () => {
  answers["/settings/window"] = { ...settingsDouble(), problem: "line 3: mapping values are not allowed" };
  await open("/?settings=auto");
  expect($("[data-problem]")!.textContent).toContain("line 3");
  phone = true;
  await open("/?settings=all");
  expect([shown(), $("[data-problem]")!.textContent]).toEqual(["all", expect.stringContaining("line 3")]);
});

test("without kamar, or with an error of its own, the window says so over what the device kept", async () => {
  const notice = () => $('[data-settings] > [role="status"]')?.textContent;
  await open("/?settings=general");
  expect(notice()).toBeUndefined();
  answers["/settings/window"] = new Response("", { status: 502 });
  await open("/?settings=general");
  expect(notice()).toBe("No connection with kamar: what you see may be old.");
  answers["/settings/window"] = Response.json({ error: "disk full" }, { status: 500 });
  await open("/?settings=general");
  expect(notice()).toBe("kamar answered with an error, so what you see may be old: disk full");
  answers["/settings/window"] = settingsDouble();
  await open("/?settings=general");
  expect(notice()).toBeUndefined();
  // It does not wait to ask again for what it shows.
  await act(async () => drop());
  expect(notice()).toBe("No connection with kamar: what you see may be old.");
});

test("the version says what waits and what went wrong", async () => {
  const now = settingsDouble();
  Object.assign(now.general.update!, { waiting: "v1.5.0", here: { tasks: 2 }, problem: "the signature is not right", failed: ["v1.4.9"] });
  answers["/settings/window"] = now;
  await open("/?settings=general");
  const row = $('[data-row="version"]')!.textContent!;
  for (const words of ["v1.4.0", "v1.5.0 is out", "Waits for 2 tasks on the server", "the signature is not right", "v1.4.9"]) expect(row).toContain(words);
  expect($('[data-row="windows"] a')!.getAttribute("href")).toBe("/api/app/windows/download");
});
