import { afterEach, beforeAll, beforeEach, expect, test, vi } from "vitest";
import type { ComputersNow } from "~/data/computers";
import type { SettingsData } from "~/data/settingsWindow";
import type { Accounts } from "~/data/work";
import { endTimers } from "./endTimers";
import { adaAccount, computerDouble, settingsDouble, teamAccount } from "./settingsDouble";

type Root = import("react-dom/client").Root;

const frame = { projects: [], waiting: 0, pulls: 0, computers: [], accounts: [] };
const board = { ideas: [], issues: [], working: [], waiting: [], ended: [], projects: [] };

let asked: string[] = [];
let sent: [string, Record<string, unknown>][] = [];
let now: SettingsData;
let refuses: Record<string, string> = {};
// slow holds the answers to what is sent, for two changes to be made before the first is answered.
let slow = 0;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

endTimers();
beforeAll(() => import("~/App"), 60_000);
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  sessionStorage.clear();
  [asked, sent, refuses, slow] = [[], [], {}, 0];
  now = settingsDouble();
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    if (init?.method === "POST") {
      if (path === "/presence") return Response.json({});
      sent.push([path, JSON.parse(String(init.body)) as Record<string, unknown>]);
      if (slow) await new Promise((done) => setTimeout(done, slow));
      if (refuses[path]) return Response.json({ error: refuses[path] }, { status: 409 });
      if (path === "/machines/accounts") keepAccount(JSON.parse(String(init.body)) as Record<string, unknown>);
      return Response.json(path === "/machines/join" ? { command: "curl https://kamar.example.com/api/join/abc | sh" } : {});
    }
    asked.push(path);
    const page = path.split("?")[0];
    return Response.json(page === "/settings/window" ? now : page === "/frame" ? frame : page === "/board" ? board : page === "/me" ? {} : []);
  });
});

afterEach(async () => {
  if (root) await act(async () => root!.unmount());
  root = undefined;
  box?.remove();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

// keepAccount has what is asked again say the account chosen for the tasks, as kamar does.
function keepAccount({ name, tasks }: Record<string, unknown>) {
  now = structuredClone(now);
  const accounts = name ? now.computers.machines.find((m) => m.name === name)?.accounts : now.computers.server.accounts;
  if (accounts && typeof tasks === "string") accounts.tasks = tasks;
}

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open(address: string) {
  if (root) await act(async () => root!.unmount());
  box?.remove();
  history.replaceState(null, "", address);
  vi.resetModules();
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
const click = async (selector: string, wait = 10) => {
  const el = $(selector);
  expect(el, selector).not.toBeNull();
  await act(async () => el!.click());
  await settle(wait);
};
const row = (id: string) => `[data-row="${id}"]`;
const says = (id: string) => $(row(id))?.textContent ?? "";
const type = (selector: string, words: string) =>
  act(async () => {
    const el = $<HTMLInputElement>(selector)!;
    el.focus();
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(el, words);
    el.dispatchEvent(new Event("input", { bubbles: true }));
  });
const leave = async () => {
  await act(async () => (document.activeElement as HTMLElement).blur());
  await settle(10);
};
const toasts = () => $('[aria-live="polite"]')?.textContent ?? "";
const undo = () =>
  act(async () =>
    all('[aria-live="polite"] button')
      .find((b) => b.textContent!.includes("Undo"))!
      .click(),
  );
const at = () => location.pathname + location.search + location.hash;
const said = (path: string) => sent.filter(([p]) => p === path).map(([, body]) => body);
const slots = (name: string) => `[aria-label="Pieces of work at once on ${name}"]`;
const memory = (name: string) => `[aria-label="Memory at most on ${name}"]`;
// tell is what kamar answers from now on, heard as when something changed there.
const tell = async (to: (c: ComputersNow) => void) => {
  now = structuredClone(now);
  to(now.computers);
  const { again } = await import("~/data/api");
  await act(async () => again("/settings/window"));
  await settle(20);
};
const choose = async (id: string, option: string) => {
  await act(async () => {
    const button = $(`${row(id)} button`)!;
    button.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, button: 0 }));
    button.click();
  });
  await settle(30);
  const one = all('[role="menuitemradio"]').find((o) => o.textContent!.includes(option));
  expect(one, option).toBeDefined();
  await act(async () => one!.click());
  await settle(30);
};

test("an account in two computers is one row by its email, and without it each folder is its own", async () => {
  const bare = { folder: "~/.claude-old", signed_in: false };
  now.computers.server.accounts!.known.push(bare);
  now.computers.machines[0].accounts!.known.push(bare);
  await open("/?settings=accounts");
  const rows = all('[data-accounts] [data-row^="account-"]');
  expect(rows.map((r) => r.dataset.row)).toEqual(["account-ada@example.com", "account-team@example.com", "account-:~/.claude-old", "account-desk:~/.claude-old"]);
  expect(rows[0].textContent).toContain("On kamar's server and desk");
  expect(rows[0].textContent).toContain("the work spends it on kamar's server and desk");
  expect(rows[1].textContent).toContain("On kamar's server");
  expect(rows[1].textContent).not.toContain("spend it");
  // Its week and its five hours, with when each starts again, as at the foot of the bar.
  expect([...rows[0].querySelectorAll('[role="meter"]')].map((m) => m.getAttribute("aria-valuenow"))).toEqual(["72", "40"]);
  expect(rows[0].textContent).toMatch(/Week · renews on .*72 %Five hours · renews at .*40 %/);
  expect(rows[2].textContent).toContain("Nobody signed in");
  expect(asked.filter((p) => p.startsWith("/settings") || p.startsWith("/machines"))).toEqual(["/settings/window"]);
});

test("the account of the tasks is a fixed one, the one with the most room or the one it started with", async () => {
  await open("/?settings=accounts");
  await choose("claude_config", "team@example.com");
  expect(said("/machines/accounts")).toEqual([{ name: "", tasks: "~/.claude-team" }]);
  expect($(`${row("claude_config")} button`)!.textContent).toBe("team@example.com");
  expect(toasts()).toContain("From their next step: team@example.com");
  await choose("tasks-desk", "The one with the most room");
  expect(said("/machines/accounts")[1]).toEqual({ name: "desk", tasks: "auto" });
  expect(says("tasks-desk")).toContain("Now ada@example.com");
  await choose("tasks-desk", "The one it started with");
  expect(said("/machines/accounts")[2]).toEqual({ name: "desk", tasks: "" });
  expect($("[data-settings]")!.textContent).toContain("What runs now ends with the one it has.");
});

test("what kamar refuses of an account goes back, with why", async () => {
  refuses["/machines/accounts"] = "no such account there";
  await open("/?settings=accounts");
  await choose("claude_config", "team@example.com");
  expect($(`${row("claude_config")} button`)!.textContent).toBe("The one it started with");
  expect(toasts()).toContain("no such account there");
});

const login = (stage: NonNullable<Accounts["login"]>["stage"], more: Partial<NonNullable<Accounts["login"]>> = {}) => ({ stage, at: "2026-12-26T18:00:00Z", ...more });
const page = "https://claude.example.com/login";
const deskLogin = (one?: Accounts["login"]) => tell((c) => void (c.machines[0].accounts!.login = one));
const panel = (part = "") => `[data-login=desk]${part}`;

test("signing in asks on which computer, shows the link, takes the code and says it is done", async () => {
  await open("/?settings=accounts");
  await click(row("sign-in") + " [data-do=sign-in]");
  expect(all("[data-on]").map((b) => b.dataset.on)).toEqual(["server", "desk"]);
  await click("[data-on=desk]");
  expect(said("/machines/accounts/login")).toEqual([{ name: "desk", do: "start" }]);
  await deskLogin(login("code", { url: page }));
  expect($<HTMLAnchorElement>(panel(" [data-do=open]"))!.href).toBe(page);
  await type(panel(" input"), "the-code-of-claude");
  expect(JSON.stringify({ ...localStorage })).not.toContain("the-code-of-claude");
  await click(panel(" [data-do=finish]"));
  expect(said("/machines/accounts/login")[1]).toEqual({ name: "desk", do: "code", code: "the-code-of-claude" });
  await deskLogin(login("checking"));
  expect($(panel())!.textContent).toContain("Checking the code");
  await tell((c) => {
    c.machines[0].accounts!.login = undefined;
    c.machines[0].accounts!.signed_in_at = "2026-12-26T18:05:00Z";
    c.machines[0].accounts!.known.push(teamAccount);
  });
  expect($(panel())).toBeNull();
  expect(toasts()).toContain("Signed in on desk");
  expect(says("account-team@example.com")).toContain("kamar's server and desk");
  expect(JSON.stringify({ ...localStorage })).not.toContain("the-code-of-claude");
});

test("signing in that fails says why and is tried again, or left", async () => {
  now.computers.machines[0].accounts!.login = login("failed", { error: "the code is not right" });
  await open("/?settings=accounts");
  expect($(panel(" [data-says=why]"))!.textContent).toBe("the code is not right");
  await click(panel(" [data-do=again]"));
  expect(said("/machines/accounts/login")).toEqual([{ name: "desk", do: "start" }]);
  await deskLogin(login("failed", { error: "nobody finished signing in within 10m0s" }));
  await click(panel(" [data-do=cancel]"));
  expect(said("/machines/accounts/login")[1]).toEqual({ name: "desk", do: "cancel" });
  await deskLogin();
  expect($(panel())).toBeNull();
  expect(toasts()).not.toContain("Signed in");
});

test("closing the window half way does not cut signing in: it is there on coming back, and can be cancelled", async () => {
  now.computers.machines[0].accounts!.login = login("code", { url: page });
  await open("/?settings=accounts");
  expect($(panel())!.dataset.stage).toBe("code");
  await click("[data-close]", 40);
  expect($("[data-settings]")).toBeNull();
  expect(sent).toEqual([]);
  await open("/?settings=accounts");
  expect($(panel())!.dataset.stage).toBe("code");
  await click(panel(" [data-do=cancel]"));
  expect(said("/machines/accounts/login")).toEqual([{ name: "desk", do: "cancel" }]);
  await deskLogin();
  expect($(panel())).toBeNull();
  expect(toasts()).not.toContain("Signed in");
});

test("signing in that is gone while its code is checked is not said to be done", async () => {
  // Another one ended well there before.
  const accounts = now.computers.machines[0].accounts!;
  [accounts.login, accounts.signed_in_at] = [login("checking"), "2026-12-26T17:00:00Z"];
  await open("/?settings=accounts");
  expect($(panel())!.dataset.stage).toBe("checking");
  // Cancelled from another device, or kept no longer.
  await deskLogin();
  expect($(panel())).toBeNull();
  expect(toasts()).not.toContain("Signed in");
  // kamar started again: it knows of none.
  await deskLogin(login("checking"));
  await tell((c) => {
    [c.machines[0].accounts!.login, c.machines[0].accounts!.signed_in_at] = [undefined, undefined];
  });
  expect($(panel())).toBeNull();
  expect(toasts()).not.toContain("Signed in");
});

test("signing in is followed by itself, with nothing pressed", async () => {
  now.computers.machines[0].accounts!.login = login("opening");
  await open("/?settings=accounts");
  now = structuredClone(now);
  now.computers.machines[0].accounts!.login = login("code", { url: page });
  await settle(2_400);
  expect($(panel())!.dataset.stage).toBe("code");
}, 10_000);

test("how many at once is saved alone, and so is the memory", async () => {
  await open("/?settings=computers");
  expect(says("computer-desk")).toContain("As its own file says");
  await type(slots("desk"), "5");
  await leave();
  expect(said("/machines/settings")).toEqual([{ name: "desk", slots: 5 }]);
  expect($<HTMLInputElement>(memory("desk"))!.value).toBe("10G");
  expect(says("computer-desk")).toContain("Its memory, by its own file");
  await type(memory("desk"), "6g");
  await leave();
  expect(said("/machines/settings")[1]).toEqual({ name: "desk", memory: "6G" });
  expect(says("computer-desk")).toContain("Set here, over its own file");
  for (const bad of ["0", "33", "2.5", "many"]) {
    await type(slots("desk"), bad);
    await leave();
  }
  await type(memory("desk"), "100M");
  await leave();
  expect(said("/machines/settings")).toHaveLength(2);
  expect(toasts()).toContain("a whole number from 1 to 32");
  await type(memory("desk"), "");
  await leave();
  expect(said("/machines/settings")[2]).toEqual({ name: "desk", memory: "" });
  await click(row("computer-desk") + " [data-do=forget]");
  expect(said("/machines/settings/forget")).toEqual([{ name: "desk" }]);
  expect(toasts()).toContain("goes back to what its own file says");
});

test("only the memory changed leaves how many at once to its file, and the server's are only read", async () => {
  await open("/?settings=computers");
  await type(memory("desk"), "8G");
  await leave();
  expect(said("/machines/settings")).toEqual([{ name: "desk", memory: "8G" }]);
  expect(says("computer-desk")).toContain("How many at once, by its own file");
  expect(says("server")).toContain("4 at once");
  expect($(row("server") + " input")).toBeNull();
});

test("one that goes back to its own file does not give what was forgotten as its own until it answers", async () => {
  now.computers.machines[0] = computerDouble("desk", { slots: 5, memory: { limit: "6G" }, settings: { slots: 5, memory: "6G" } });
  await open("/?settings=computers");
  const fields = () => [$<HTMLInputElement>(slots("desk"))!.value, $<HTMLInputElement>(memory("desk"))!.value];
  expect(fields()).toEqual(["5", "6G"]);
  slow = 60;
  await click(row("computer-desk") + " [data-do=forget]");
  // As the user presses, and as kamar says it then.
  expect(fields()).toEqual(["", ""]);
  expect(says("computer-desk")).toContain("It goes back to what its own file says once it answers");
  const answers = (more: Partial<ComputersNow["machines"][number]>) =>
    tell((c) => {
      c.machines[0] = computerDouble("desk", { slots: 5, memory: { limit: "6G" }, ...more });
    });
  await settle(80);
  await answers({ going_back: true, online: false });
  expect(fields()).toEqual(["", ""]);
  expect(says("computer-desk")).not.toContain("As its own file says");
  expect(says("computer-desk")).not.toContain("are the last it said");
  // Only one of the two set again meanwhile: the other still goes back.
  await answers({ going_back: true, settings: { slots: 3, memory: "6G", own_memory: true } });
  expect(fields()).toEqual(["3", ""]);
  expect(says("computer-desk")).toContain("Its memory goes back to what its own file says once it answers");
  await answers({ slots: 1, memory: {} });
  expect(fields()).toEqual(["1", ""]);
  expect(says("computer-desk")).toContain("As its own file says");
});

test("a computer is paused for a while, until a time or until it is started, and started again", async () => {
  const pausing = "[data-pausing]";
  await open("/?settings=computers");
  await click(row("computer-desk") + " [data-do=pause]");
  await type(pausing + " input", "2");
  await click(pausing + " [data-set=stop]");
  const before = Date.now();
  await click(pausing + " [data-do=pause-now]");
  const [first] = said("/machines/pause");
  expect(first).toMatchObject({ machine: "desk", stop: true });
  expect(Math.round((Date.parse(String(first.until)) - before) / 60_000)).toBe(120);
  expect(says("computer-desk")).toContain("Paused");
  expect(says("computer-desk")).toContain("Takes nothing until");
  await click(row("computer-desk") + " [data-do=resume]");
  expect(said("/machines/resume")).toEqual([{ machine: "desk" }]);
  expect($(row("computer-desk") + " [data-says=paused]")).toBeNull();
  await click(row("computer-desk") + " [data-do=pause]");
  await click(pausing + " [data-set=forever]");
  await click(pausing + " [data-do=pause-now]");
  expect(said("/machines/pause")[1]).toEqual({ machine: "desk", stop: false });
  expect(says("computer-desk")).toContain("until you start it again");
});

test("a pause until a time ends the next time it is that", async () => {
  const { pauseEnds } = await import("~/data/computers");
  const from = new Date(2026, 11, 26, 18, 0);
  expect(pauseEnds("until", 0, "20:30", from)).toBe(new Date(2026, 11, 26, 20, 30).toISOString());
  expect(pauseEnds("until", 0, "08:00", from)).toBe(new Date(2026, 11, 27, 8, 0).toISOString());
  expect(pauseEnds("forever", 1, "08:00", from)).toBeUndefined();
});

test("two changes in a row of the order, and of what one takes, are both kept", async () => {
  now.computers.machines.push(computerDouble("attic"));
  now.computers.places.push({ name: "attic", repos: null, names: null, any: true });
  slow = 40;
  await open("/?settings=computers");
  const order = () => all('[data-order] [data-row^="place-"]').map((r) => r.dataset.row!.slice("place-".length));
  expect(order()).toEqual(["desk", "server", "attic"]);
  await click(row("place-attic") + " [data-do=up]", 0);
  await click(row("place-attic") + " [data-do=up]", 0);
  expect(order()).toEqual(["attic", "desk", "server"]);
  await settle(120);
  expect(said("/machines/order")).toEqual([
    { move: "attic", by: -1 },
    { move: "attic", by: -1 },
  ]);

  expect($(row("place-desk") + " [data-says=takes]")!.textContent).toBe("Every repository, also those to come");
  await click(row("place-desk") + " [data-do=repos]");
  await click(row("place-desk") + ' [data-check="acme/shop"]', 0);
  await click(row("place-desk") + ' [data-check="acme/blog"]', 0);
  expect($(row("place-desk") + " [data-says=takes]")!.textContent).toBe("acme/theme");
  await settle(120);
  expect(said("/machines/repos")).toEqual([
    { name: "desk", drop: ["https://github.com/acme/shop"] },
    { name: "desk", drop: ["https://github.com/acme/blog"] },
  ]);
});

test("no repository, every one and nobody having said it are three things", async () => {
  await open("/?settings=computers");
  const takes = (name: string) => $(row("place-" + name) + " [data-says=takes]")!.textContent;
  expect(takes("server")).toBe("Only what is sent to it, and nothing of the others");
  await click(row("place-server") + " [data-do=repos]");
  await click(row("place-server") + " [data-check=all]");
  expect([takes("server"), said("/machines/repos")[0]]).toEqual(["Every repository, also those to come", { name: "server", repos: null, any: true }]);
  await click(row("place-server") + " [data-check=all]");
  expect([takes("server"), said("/machines/repos")[1]]).toEqual(["No repository", { name: "server", repos: [], any: false }]);
  await click(row("place-server") + " [data-check=own]");
  expect([takes("server"), said("/machines/repos")[2]]).toEqual(["Only what is sent to it, and nothing of the others", { name: "server", repos: null, any: false }]);
});

test("another is connected with a command, and one is removed after saying what it was doing, with a way back", async () => {
  await open("/?settings=computers");
  await click(row("connect") + " [data-do=connect]");
  await type(row("connect") + " input", "laptop");
  await click(row("connect") + " [data-do=make]");
  expect(said("/machines/join")).toEqual([{ name: "laptop" }]);
  expect($("[data-command] code")!.textContent).toContain("/api/join/abc");
  expect($("[data-command]")!.textContent).toContain("terminal of laptop");

  await click(row("computer-desk") + " [data-do=remove]");
  expect($("[data-removing]")!.textContent).toContain("«Fix the cart»");
  expect($("[data-removing]")!.textContent).toContain("2 pieces of work wait for it");
  await click("[data-do=remove-now]");
  expect([$(row("computer-desk")), $(row("place-desk"))]).toEqual([null, null]);
  await undo();
  expect($(row("computer-desk"))).not.toBeNull();
  expect(said("/devices/d-desk/remove")).toEqual([]);
  await click(row("computer-desk") + " [data-do=remove]");
  await click("[data-do=remove-now]");
  now = structuredClone(now);
  now.computers.machines = [];
  now.computers.places.shift();
  await settle(5_200);
  expect(said("/devices/d-desk/remove")).toEqual([{}]);
  expect($(row("computer-desk"))).toBeNull();
}, 15_000);

test("one that is off, one paused, one with an old kamar and one only for sessions say so", async () => {
  now.computers.machines = [
    computerDouble("attic", { online: false }),
    computerDouble("desk", { paused: { since: "2026-12-26T18:00:00Z" } }),
    computerDouble("old", { accounts: { takes: false, known: [adaAccount] } }),
    computerDouble("laptop", { worker: false, slots: 0, memory: undefined, accounts: undefined }),
    computerDouble("shed", { memory: { limit: "10G", problem: { kind: "manager", user: "ada" } } }),
  ];
  await open("/?settings=computers");
  expect(says("computer-attic")).toContain("Off");
  expect(says("computer-attic")).toContain("are the last it said");
  expect(says("computer-desk")).toContain("until you start it again");
  expect(says("computer-laptop")).toContain("Only for your sessions: it takes no work");
  expect($(row("computer-laptop") + " input")).toBeNull();
  expect($(row("computer-shed") + " [data-problem=memory]")!.textContent).toContain("sudo loginctl enable-linger ada");
  expect(says("autostart-fallback")).toContain("One that is paused is not off");

  await click('[data-section="accounts"]');
  expect(says("account-ada@example.com")).toContain("attic, off");
  expect(says("tasks-attic")).toContain("these are the accounts it last said");
  expect(says("tasks-old")).toContain("Its kamar is old");
  expect($(row("tasks-old") + " [inert]")).not.toBeNull();
  expect($(row("tasks-laptop"))).toBeNull();
  await click(row("sign-in") + " [data-do=sign-in]");
  expect(all("[data-on]:disabled").map((b) => b.dataset.on)).toEqual(["attic", "old"]);
});

test("a computer with no room for new work says so, also as it is started again", async () => {
  const gb = 1024 ** 3;
  const none = { total: 147 * gb, free: 5.28 * gb, low: true, none: true, enough: 12 * gb };
  now.computers.server.disk = none;
  now.computers.machines = [
    computerDouble("desk", { disk: none, paused: { since: "2030-03-04T09:00:00Z" } }),
    computerDouble("laptop", { disk: none }),
    computerDouble("attic", { online: false, disk: none }),
  ];
  await open("/?settings=computers");
  const words = (name: string) => $(row(name) + " [data-problem=no-room]")!.textContent!.replace(/\u00a0/g, " ");
  for (const name of ["server", "computer-laptop"]) {
    expect(says(name)).toContain("No room");
    expect(words(name)).toContain("No room for new work on its disk: 5.2 GB of 147 GB left");
    expect(words(name)).toContain("with 12 GB free it starts work again by itself");
  }
  expect(words("computer-attic")).toContain("the last it said");
  await click(row("computer-desk") + " [data-do=resume]");
  expect(said("/machines/resume")).toEqual([{ machine: "desk" }]);
  expect(document.body.textContent).toContain("desk is no longer paused, but it still starts no work");
  expect(document.body.textContent!.replace(/\u00a0/g, " ")).toContain("Its disk has no room: 5.2 GB left, and it needs 12 GB");
});

test("each computer and the server say the room left on their disk, and little of it stands out", async () => {
  const gb = 1024 ** 3;
  now.computers.server.disk = { total: 147 * gb, free: 34.9 * gb };
  now.computers.machines = [
    computerDouble("desk", { disk: { total: 147 * gb, free: 12.4 * gb, low: true } }),
    computerDouble("shed", { disk: { total: 4 * gb, free: 0.2 * gb, low: true } }),
    computerDouble("attic", { online: false, disk: { total: 2000 * gb, free: 19 * gb, low: true } }),
    computerDouble("old"),
  ];
  await open("/?settings=computers");
  // A figure stays with its unit.
  const words = (name: string, at: string) => $(row(name) + " " + at)!.textContent!.replace(/(\d)\u00a0GB/g, "$1 GB");
  expect($(row("server") + " [data-says=disk]")!.textContent).toContain("34\u00a0GB");
  expect(words("server", "[data-says=disk]")).toBe("Free on its disk: 34 GB of 147 GB");
  expect($(row("server") + " [data-problem=disk]")).toBeNull();
  const low = (name: string) => words("computer-" + name, "[data-problem=disk]");
  expect(low("desk")).toContain("Little room on its disk: 12 GB of 147 GB");
  expect(low("desk")).toContain("Go's build cache");
  expect(low("shed")).toContain("less than 1 GB of 4 GB");
  expect(low("attic")).toBe("Little room on its disk, the last it said: 19 GB of 2,000 GB");
  // One with an older kamar says nothing of its disk, and the rest is the same.
  expect(says("computer-old")).not.toContain("disk");
  expect(says("computer-old")).toContain("Doing nothing now");
});

test("one that is off says as its own only what is not set here, which counts once it is on", async () => {
  const off = (name: string, settings?: ComputersNow["machines"][number]["settings"], going_back?: boolean) => computerDouble(name, { online: false, settings, going_back });
  now.computers.machines = [
    off("file"),
    off("slots", { slots: 5, memory: "10G", own_memory: true }),
    off("memory", { slots: 3, memory: "6G", own_slots: true }),
    off("both", { slots: 5, memory: "6G" }),
    off("back", { slots: 5, memory: "10G", own_memory: true }, true),
  ];
  await open("/?settings=computers");
  const last = (name: string) => $(row("computer-" + name) + " [data-says=last]")!.textContent!.replace(/^Last seen .*?\. /, "");
  const once = ". What is set here counts once it is on";
  expect(last("file")).toBe("Off: how many at once, the memory and the accounts are the last it said");
  expect(last("slots")).toBe("Off: the memory and the accounts are the last it said" + once);
  expect(last("memory")).toBe("Off: how many at once and the accounts are the last it said" + once);
  expect(last("both")).toBe("Off: the accounts are the last it said" + once);
  expect(last("back")).toBe(once.slice(2));
  // Changed while it is off.
  await type(slots("file"), "4");
  await leave();
  expect(last("file")).toBe("Off: the memory and the accounts are the last it said" + once);
});

test("where what is new goes, and what is automatic while its computer is off, are chosen there", async () => {
  now.computers.machines[0].accounts!.known.push(teamAccount);
  await open("/?settings=computers");
  expect($(`${row("machine")} button`)!.textContent).toBe("Any with room");
  await choose("machine", "desk");
  await choose("autostart-fallback", "The server");
  expect(said("/settings/one")).toEqual([
    { key: "machine", value: "desk" },
    { key: "autostart.fallback", value: "server" },
  ]);
  await click("[data-fold]");
  expect(all("[data-folded] [data-row]").map((r) => r.dataset.row)).toEqual(["memory", "ready_every", "oom_score_adj"]);
  await click('[data-section="accounts"]');
  await click("[data-fold]");
  expect(all("[data-folded] [data-row]").map((r) => r.dataset.row)).toEqual(["chats-desk"]);
  await choose("chats-desk", "team@example.com");
  expect(said("/machines/accounts")).toEqual([{ name: "desk", chats: "~/.claude-team" }]);
});

test("with only the server there is no order, and another can be connected", async () => {
  now.computers.machines = [];
  now.computers.places = [{ name: "server", repos: null, names: null, any: false }];
  await open("/?settings=computers");
  expect($("[data-order]")).toBeNull();
  expect([$(row("server")), $(row("connect"))]).not.toContain(null);
});

test("the addresses of before and an alert open their section, with the accounts apart", async () => {
  const { alertSays } = await import("~/work/notices");
  const { to } = alertSays({ key: "no_computer:t1", kind: "no_computer", machine: "desk", name: "Fix the cart", since: "2026-12-26T18:00:00Z", times: 1, why: "" } as Parameters<
    typeof alertSays
  >[0]);
  await open(to);
  expect(at()).toBe("/?settings=computers");
  const opens = async (address: string) => {
    await open(address);
    return at();
  };
  expect(await opens("/settings/computers#opt-claude_config")).toBe("/?settings=accounts#opt-claude_config");
  expect(await opens("/settings/computers#opt-memory")).toBe("/?settings=computers#opt-memory");
  // What is folded opens for the one that is asked for.
  expect($(row("memory"))).not.toBeNull();
  expect(await opens("/settings/factory#opt-autostart-fallback")).toBe("/?settings=computers#opt-autostart-fallback");
});

// inDesktopApp has the page run in the desktop app, which answers with what answer gives, and returns what it was asked.
function inDesktopApp(answer: () => object) {
  const posted: Record<string, unknown>[] = [];
  vi.stubGlobal("chrome", {
    webview: {
      postMessage(m: string) {
        if (!m.startsWith("kamar:worker:")) return;
        posted.push(JSON.parse(m.slice("kamar:worker:".length)));
        setTimeout(() => window.dispatchEvent(new CustomEvent("kamar:worker", { detail: answer() })));
      },
    },
  });
  sessionStorage.setItem("kamar.desktop", JSON.stringify({ version: "dev" }));
  return posted;
}

test("this computer, stopped, starts again with the tasks at once of its own file", async () => {
  const state = { enabled: false, machine: "desk", hostname: "desk-pc", running: false };
  const posted = inDesktopApp(() => ({ state }));
  const field = row("computer-desk") + " [data-this-on] input";
  const starts = async (more: Partial<ComputersNow["machines"][number]>, write?: string) => {
    now.computers.machines[0] = computerDouble("desk", { online: false, slots: 5, ...more });
    await open("/?settings=computers");
    const shown = $<HTMLInputElement>(field)?.value;
    if (write) await type(field, write);
    await click(row("computer-desk") + " [data-do=this-on]", 30);
    const { action, slots, keepSlots } = posted.at(-1)!;
    expect(action).toBe("enable");
    return { shown, slots, keepSlots };
  };
  expect(await starts({})).toEqual({ shown: "5", slots: 5, keepSlots: true });
  expect(await starts({ slots: 20 })).toEqual({ shown: "20", slots: 20, keepSlots: true });
  expect(await starts({}, "2")).toEqual({ shown: "5", slots: 2, keepSlots: false });
  // Set in the settings, or not known while it goes back to its file, there is nothing to write here.
  expect(await starts({ settings: { slots: 7, memory: "10G", own_memory: true } })).toEqual({ shown: undefined, slots: 7, keepSlots: true });
  expect(await starts({ going_back: true })).toEqual({ shown: undefined, slots: 5, keepSlots: true });
  // One that has only been of the user's sessions has said none.
  expect(await starts({ slots: 0, worker: false })).toEqual({ shown: "3", slots: 3, keepSlots: false });
});

test("in the desktop app its computer has it in its row, and one that does not work for kamar yet can start", async () => {
  const state = { enabled: true, machine: "desk", hostname: "desk-pc", running: true };
  let answer: object = { state };
  const posted = inDesktopApp(() => answer);
  await open("/?settings=computers");
  expect(says("computer-desk")).toContain("This computer");
  expect($(row("this"))).toBeNull();
  answer = { state: { ...state, enabled: false } };
  await click(row("computer-desk") + " [data-do=this-off]", 30);
  expect(posted.at(-1)).toMatchObject({ action: "disable" });
  // Stopped, it is still the computer of its row, which has it work again.
  expect($(row("this"))).toBeNull();
  expect(says("computer-desk")).toContain("This computer");
  expect($(row("computer-desk") + " [data-do=this-off]")).toBeNull();
  answer = { state };
  await click(row("computer-desk") + " [data-do=this-on]", 30);
  expect(said("/machines/connect")).toEqual([{ name: "desk" }]);
  expect(posted.at(-1)).toMatchObject({ action: "enable", machine: "desk", slots: 3 });
  expect($(row("computer-desk") + " [data-do=this-off]")).not.toBeNull();
  expect(asked.filter((p) => p.startsWith("/machines"))).toEqual([]);
  // One that is not in the list has a row of its own, where it is given a name.
  answer = { state: { ...state, enabled: false, machine: "" } };
  await open("/?settings=computers");
  expect(says("computer-desk")).not.toContain("This computer");
  expect($<HTMLInputElement>(row("this") + ' [aria-label="Name"]')!.value).toBe("desk-pc");
});

test("a computer that joined from a terminal is proposed with the name it joined with", async () => {
  const state = { enabled: false, machine: "", hostname: "desk-pc", running: false };
  // The name is in WSL, which the app reads only when asked to.
  const posted = inDesktopApp(() => ({ state: posted.at(-1)!.joined ? { ...state, machine: "desk" } : state }));
  await open("/?settings=computers");
  await vi.waitFor(() => expect(says("computer-desk")).toContain("This computer"));
  expect($(row("this"))).toBeNull();
  await click(row("computer-desk") + " [data-do=this-on]", 30);
  expect(posted.at(-1)).toMatchObject({ action: "enable", machine: "desk" });
});

test("what runs there on its own stops before the server drops its connection, for its work to go on", async () => {
  const state = { enabled: false, machine: "desk", hostname: "desk-pc", running: false };
  const order: unknown[] = [];
  const posted = inDesktopApp(() => {
    order.push([posted.at(-1)!.action, said("/machines/connect").length]);
    return { state };
  });
  await open("/?settings=computers");
  order.length = 0;
  await click(row("computer-desk") + " [data-do=this-on]", 30);
  expect(order).toEqual([
    ["makeWay", 0],
    ["enable", 1],
  ]);
});

test.each([
  ["en-US", "It works on its own in WSL, and has not reached kamar yet.", "It still works on its own in WSL. To stop that service there:"],
  ["es-ES", "Trabaja por su cuenta en WSL, y aún no ha llegado a kamar.", "Sigue trabajando por su cuenta en WSL. Para parar allí ese servicio:"],
])("one that works on its own as a service is told of in the language of the page, not as an error: %s", async (language, alone, goesOn) => {
  const reads = vi.spyOn(navigator, "language", "get").mockReturnValue(language);
  const state = { enabled: true, machine: "desk", hostname: "desk-pc", running: false, alone: true };
  let answer: object = { state };
  const posted = inDesktopApp(() => answer);
  now.computers.machines[0] = computerDouble("desk", { online: false });
  await open("/?settings=computers");
  // While the app uses the computer it knows its name, and has no need to start WSL to read it.
  expect(posted.every((m) => !m.joined)).toBe(true);
  expect(says("computer-desk")).toContain(alone);
  answer = { state: { ...state, enabled: false } };
  await click(row("computer-desk") + " [data-do=this-off]", 30);
  expect($(row("computer-desk") + " [data-says=goes-on]")?.textContent).toBe(goesOn + " systemctl --user disable --now kamar-worker");
  expect($(row("computer-desk") + " [data-says=wrong]")).toBeNull();
  reads.mockRestore();
});
