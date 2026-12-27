import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { gateOf, onAdded, onMoved, onRemoved, onRepo, withKey, withPart, type KeyPart, type RepoPart } from "~/data/projectSettings";
import { windowPath, type SettingsData } from "~/data/settingsWindow";
import type { Alert, Found } from "~/data/work";
import { alertSays } from "~/work/notices";
import { endTimers } from "./endTimers";
import { proposedDouble, repoDouble, settingsDouble, usualDeps } from "./settingsDouble";
import { block } from "./SettingsRow";

type Root = import("react-dom/client").Root;

const board = { ideas: [], issues: [], working: [], waiting: [], ended: [], projects: [] };
const shop = "https://github.com/acme/shop";

let now: SettingsData;
let asked: string[] = [];
let sent: [string, Record<string, unknown>][] = [];
let refuses: { code?: string; data?: unknown; error: string } | "lost" | undefined;
let say: (e: unknown) => void = () => {};
let found: Found | "failed";
let phone = false;
let inbox: Record<string, unknown> = {};
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

// take does what kamar does with a change, over what it has then.
function take(path: string, body: Record<string, unknown>): object {
  now = structuredClone(now);
  const at = body.source as string;
  if (path === "/settings/repos/add") {
    const added = (body.sources as string[]).map((s) => ({ project: s.split("/").pop()!, repo: repoDouble(s, { proposal: "detecting" }) }));
    now = onAdded(added)(windowPath, now) as SettingsData;
    return { added };
  }
  const changed = {
    "/settings/repos/drop": () => onRemoved(at),
    "/settings/repos/detect": () => onRepo(at, (r) => ({ ...r, proposal: "detecting", proposed: undefined })),
    "/settings/repos/suggestion": () =>
      onRepo(at, (r) => {
        const { setup, verify, gates } = body as { setup: string; verify: string; gates: string[] };
        const left = { ...r, proposal: undefined, proposed: undefined };
        return body.action === "accept" ? { ...left, setup, verify, gates: gates.map((g) => gateOf(g)) } : left;
      }),
  }[path];
  const moved = path === "/settings/repo" && body.project ? () => onMoved(at, body.project as string) : changed;
  if (moved) {
    now = moved()(windowPath, now) as SettingsData;
    return {};
  }
  const { projects } = now.projects;
  if (path === "/settings/project") {
    const p = projects.find((x) => x.name === body.name)!;
    if (body.rename) p.name = body.rename as string;
    if (body.author !== undefined) p.author = body.author as string;
    return {};
  }
  const { source, ...part } = body;
  for (const p of projects)
    p.repos = p.repos.map((r) => (r.source !== source ? r : path === "/settings/key" ? withKey(r, part as unknown as KeyPart) : withPart(r, part as RepoPart, usualDeps)));
  return {};
}

endTimers();
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  localStorage.setItem("kamar.app.new", "on");
  now = settingsDouble();
  asked = [];
  sent = [];
  refuses = undefined;
  found = { root: "~", repos: [], github: { state: "ok" } };
  phone = false;
  inbox = {};
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: phone && query.includes("820"), addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      onmessage?: (m: { data: string }) => void;
      constructor() {
        say = (e) => this.onmessage?.({ data: JSON.stringify(e) });
      }
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    if (init?.method === "POST" && !path.startsWith("/settings/")) return Response.json({});
    if (init?.method === "POST") {
      const body = JSON.parse(String(init.body)) as Record<string, unknown>;
      sent.push([path, body]);
      if (refuses === "lost") throw new TypeError("Failed to fetch");
      if (refuses) return Response.json(refuses, { status: 400 });
      return Response.json(take(path, body));
    }
    asked.push(path);
    if (path === "/settings/window") return Response.json(now);
    if (path === "/settings/found") return found === "failed" ? Response.json({ error: "no home" }, { status: 500 }) : Response.json(found);
    if (path === "/frame")
      return Response.json({ projects: now.projects.projects.map((p) => ({ name: p.name, repos: [], running: 0 })), waiting: 0, pulls: 0, computers: [], accounts: [] });
    if (path in inbox) return Response.json(inbox[path]);
    return Response.json(path === "/board" ? board : path === "/me" ? {} : []);
  });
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

async function open(address: string) {
  await close();
  history.replaceState(null, "", address);
  vi.resetModules();
  asked = [];
  act = (await import("react")).act;
  const { createRoot } = await import("react-dom/client");
  const { App } = await import("~/App");
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () => root!.render(<App />));
  await settle(40);
}

const $ = <E extends HTMLElement = HTMLElement>(selector: string) => document.querySelector<E>(selector);
const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)];
const click = (el: Element | null) => act(async () => (el as HTMLElement).click());
const at = () => location.pathname + location.search + location.hash;
const row = (id: string) => $(`[data-row="${id}"]`)!;
const named = (label: string) => $<HTMLInputElement>(`[data-settings] input[aria-label="${label}"]`)!;
const type = (el: HTMLInputElement | HTMLTextAreaElement, words: string) =>
  act(async () => {
    el.focus();
    const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, "value")!.set!.call(el, words);
    el.dispatchEvent(new Event("input", { bubbles: true }));
  });
const leave = () => act(async () => (document.activeElement as HTMLElement).blur());
const write = async (label: string, words: string) => {
  await type(named(label), words);
  await leave();
};
const toasts = () => $('[aria-live="polite"]')?.textContent ?? "";
const inShop = "/pulls?settings=projects&settings-project=shop&settings-repo=acme%2Fshop";

test("the list has a project in each row, with its checks, what goes in alone and what is wrong", async () => {
  await open("/pulls?settings=projects");
  const rows = all("[data-open-project]");
  expect(rows.map((r) => r.dataset.openProject)).toEqual(["shop", "blog"]);
  expect(rows[0].textContent).toContain("acme/shop · 2 checks");
  expect(rows[0].querySelector("[data-alone]")!.textContent).toBe("goes in alone");
  expect(rows[1].textContent).toContain("acme/blog, acme/theme · 1 check");
  expect(rows[1].querySelector("[data-alone]")!.textContent).toBe("goes in alone in 1 of 2");
  expect(all("[data-warns]").map((w) => w.textContent)).toEqual(["kamar does not find acme/theme · acme/theme has a proposal waiting"]);
  expect(all('[data-settings] a[href*="/settings/repos"]')).toEqual([]);
  expect(asked.filter((p) => p.startsWith("/settings"))).toEqual(["/settings/window"]);
});

test("a project opens inside the window, and the arrow goes back to the list", async () => {
  await open("/pulls?settings=projects");
  $('[data-open-project="shop"]')!.focus();
  await click($('[data-open-project="shop"]'));
  expect(at()).toBe(inShop);
  expect($("[data-settings]")!.contains(document.activeElement)).toBe(true);
  expect($("[data-settings] h1")!.textContent).toContain("shop");
  expect(all("[data-repo]")).toHaveLength(0);
  expect(all("[data-settings] section h3").map((h) => h.textContent)).toEqual(["Go in alone", "Checks", "Keys", "Work", "The whole project"]);
  expect($("[data-always]")!.textContent).toContain("the reviewer's approval");
  await click($("[data-back]"));
  await settle(30);
  expect([at(), all("[data-open-project]").length]).toEqual(["/pulls?settings=projects", 2]);
  await click($('[data-open-project="shop"]'));
  await click($("[data-close]"));
  await settle(30);
  expect(at()).toBe("/pulls");
});

test("one with several repositories says which is open, and what is of all of it once", async () => {
  await open("/pulls?settings=projects&settings-project=blog");
  expect(at()).toBe("/pulls?settings=projects&settings-project=blog&settings-repo=acme%2Fblog");
  expect(all("[data-repo]").map((r) => [r.dataset.repo, r.getAttribute("aria-pressed")])).toEqual([
    ["acme/blog", "true"],
    ["acme/theme", "false"],
  ]);
  await click($('[data-repo="acme/theme"]'));
  expect(at()).toBe("/pulls?settings=projects&settings-project=blog&settings-repo=acme%2Ftheme");
  expect($('[data-note="no-checks"]')!.textContent).toContain("nothing will go in alone");
  expect([all('[data-row="name"]').length, named("Who signs the commits").value]).toEqual([1, "Ada <ada@example.com>"]);
  expect([$('[data-row="rest"]'), all('[data-settings] a[href*="/settings/repos"]')]).toEqual([null, []]);
  // Off, what depends on it is seen and not touched.
  expect(row("lines").querySelector("[inert]")).not.toBeNull();
  await click(row("automerge").querySelector('[role="switch"]'));
  expect(sent).toEqual([["/settings/repo", { source: "https://github.com/acme/theme", automerge: true }]]);
  expect(row("lines").querySelector("[inert]")).toBeNull();
});

test.each([
  ["ready", ["acme/theme has a proposal waiting"], "How kamar could set up acme/theme", ["accept", "edit-proposal", "dismiss"], "for you to accept it", ["see-proposal"]],
  ["detecting", [], "An agent is reading acme/theme to propose its checks", [], "Preparing it", []],
  ["failed", [], "An agent could not read acme/theme to propose its checks: no CI", ["propose"], "could not make it", ["propose"]],
  [undefined, [], undefined, [], "An agent reads the repository", ["propose"]],
] as const)("a proposal that is %s says so, and only one that is ready waits in the list", async (proposal, warns, note, deeds, folded, inFold) => {
  const proposed = proposal === "failed" ? { ...proposedDouble, error: "no CI" } : proposal === "ready" ? proposedDouble : undefined;
  now.projects.projects[1].repos = [repoDouble("https://github.com/acme/theme", { proposal, proposed })];
  await open("/pulls?settings=projects");
  expect(all("[data-warns]").map((w) => w.textContent)).toEqual(warns);
  await click($('[data-open-project="blog"]'));
  const said = $('[data-note="proposal"]');
  if (note) expect(said!.textContent).toContain(note);
  else expect(said).toBeNull();
  expect([...(said?.querySelectorAll<HTMLElement>("[data-deed]") ?? [])].map((b) => b.dataset.deed)).toEqual(deeds);
  // It is over all the settings of the repository, and with none it is asked for in the fold.
  if (said) expect(said.compareDocumentPosition(row("automerge")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  // The fold, from where it is out of sight, says how it goes too.
  await click($("[data-fold]"));
  expect(row("propose").textContent).toContain(folded);
  expect([...row("propose").querySelectorAll<HTMLElement>("[data-deed]")].map((b) => b.dataset.deed)).toEqual(inFold);
});

test("several folders with commas are as many", async () => {
  await open(inShop);
  await write("Add a folder", "pay/**, prices/**");
  expect(all("[data-path]").map((p) => p.dataset.path)).toEqual([".github/**", "pay/**", "prices/**"]);
  expect(sent).toEqual([["/settings/repo", { source: shop, protect: "pay/**, prices/**" }]]);
});

test("each change is saved as it is pressed or its field left, and sends only its own", async () => {
  await open(inShop);
  await write("Add a folder", "pay/**");
  await click($('[data-path=".github/**"] button'));
  expect(all("[data-path]").map((p) => p.dataset.path)).toEqual(["pay/**"]);
  expect($('[data-path="pay/**"] button')).toBeNull();
  await write("Largest size", "120");
  await type(row("setup").querySelector("textarea")!, "pnpm install");
  await leave();
  await write("Branch it starts from", "develop");
  await click($('[data-row="issues"] [data-set="linear"]'));
  await write("Team of Linear", "ENG");
  await write("Project of Linear", "Shop");
  await write("Who signs the commits", "Ada <ada@example.com>");
  await settle(20);
  expect(sent).toEqual([
    ["/settings/repo", { source: shop, protect: "pay/**" }],
    ["/settings/repo", { source: shop, unprotect: ".github/**" }],
    ["/settings/repo", { source: shop, lines: 120 }],
    ["/settings/repo", { source: shop, setup: "pnpm install" }],
    ["/settings/repo", { source: shop, base: "develop" }],
    ["/settings/repo", { source: shop, issues: "linear" }],
    ["/settings/repo", { source: shop, linear_team: "ENG" }],
    ["/settings/repo", { source: shop, linear_project: "Shop" }],
    ["/settings/project", { name: "shop", author: "Ada <ada@example.com>" }],
  ]);
  expect($('[data-row="linear-team"] [data-says="missing"], [data-row="issues"] [data-says="missing"]')!.textContent).toBe("Linear is not connected");
  await click($('[data-row="issues"] [data-set="github"]'));
  expect(row("linear-team").querySelector("[inert]")).not.toBeNull();
  expect(row("computers").textContent).toContain("desk");
});

test("the checks are changed, taken out and added, also those of its files", async () => {
  await open(inShop);
  expect($('[data-gate="test"] [data-says="last"] a')!.getAttribute("href")).toBe("/tasks/t1");
  await click($('[data-gate="test"] [data-deed="change"]'));
  // Going from a field to the next one keeps it: the row is the same though its name is another.
  await type(named("Name of the check"), "unit");
  await act(async () => named("Command").focus());
  const command = named("Command");
  expect(document.activeElement).toBe(command);
  await type(command, "pnpm test:unit");
  await leave();
  await settle(20);
  await click($('[data-gate="lint"] [data-deed="remove"]'));
  await click($("[data-found-gate]"));
  expect($("[data-found-gate]")).toBeNull();
  await click($('[data-deed="new-gate"]'));
  expect($<HTMLButtonElement>('[data-new] [data-deed="add"]')!.disabled).toBe(true);
  await type($<HTMLInputElement>('[data-new] input[aria-label="Command"]')!, "make e2e");
  await type($<HTMLInputElement>('[data-new] input[aria-label="Folders it is for"]')!, "web/**, api/**");
  await click($('[data-new] [data-deed="add"]'));
  await settle(20);
  expect($("[data-new]")).toBeNull();
  expect(sent.map(([, b]) => b.gate)).toEqual([
    { was: "test[backend/**]=pnpm test", name: "unit" },
    { was: "unit[backend/**]=pnpm test", command: "pnpm test:unit" },
    { was: "lint=pnpm lint", remove: true },
    { name: "types", command: "pnpm check", paths: [] },
    { name: "", command: "make e2e", paths: ["web/**", "api/**"] },
  ]);
  expect(all("[data-gate]").map((g) => g.dataset.gate)).toEqual(["unit", "types", "make"]);
});

test("what another device changes comes in, and leaves what is being written", async () => {
  await open(inShop);
  await type(named("Branch it starts from"), "rel");
  take("/settings/repo", { source: shop, lines: 77 });
  await act(async () => say({ type: "changed" }));
  await settle(2_300);
  expect([named("Largest size").value, named("Branch it starts from").value]).toEqual(["77", "rel"]);
  await leave();
  await settle(20);
  const r = now.projects.projects[0].repos[0];
  expect([r.lines, r.base]).toEqual([77, "rel"]);
});

test("a key is added, changed and taken out, and its value is never shown nor kept on the device", async () => {
  await open(inShop);
  await click($('[data-deed="new-key"]'));
  await type(named("Name of the key"), "anthropic_api_key");
  expect($('[data-new] [role="note"]')!.textContent).toContain("ANTHROPIC_API_KEY");
  await type(named("Name of the key"), "mail-key");
  expect($('[data-new] [role="note"]')).toBeNull();
  await type(named("Value"), "value-of-mail");
  expect(named("Value").type).toBe("password");

  // What kamar does not take stays in its field.
  refuses = { code: "key_there", data: { name: "MAIL_KEY" }, error: "there" };
  await click($('[data-new] [data-deed="add"]'));
  await settle(20);
  expect([named("Value").value, toasts().includes("There is a key MAIL_KEY already")]).toEqual(["value-of-mail", true]);
  expect($('[data-key="MAIL_KEY"]')).toBeNull();
  expect(JSON.stringify({ ...localStorage })).not.toContain("value-of");
  refuses = undefined;
  await click($('[data-new] [data-deed="add"]'));
  await settle(20);
  expect([$("[data-new]"), $('[data-key="MAIL_KEY"]') !== null]).toEqual([null, true]);
  expect(sent.at(-1)).toEqual(["/settings/key", { source: shop, new: true, name: "MAIL_KEY", value: "value-of-mail" }]);

  await click($('[data-key="PAYMENTS_KEY"] [data-deed="change"]'));
  await write("Header it goes in", "x-api-key");
  await write("Addresses it goes to", "pay.example.com, eu.example.com");
  await type(named("New value"), "value-of-pay");
  await click($('[data-deed="save-value"]'));
  await settle(20);
  expect(sent.slice(-3).map(([, b]) => b)).toEqual([
    { source: shop, name: "PAYMENTS_KEY", header: "x-api-key" },
    { source: shop, name: "PAYMENTS_KEY", hosts: ["pay.example.com", "eu.example.com"] },
    { source: shop, name: "PAYMENTS_KEY", value: "value-of-pay" },
  ]);
  expect(named("New value").value).toBe("");
  await click($('[data-key="PAYMENTS_KEY"] [data-deed="remove"]'));
  await click($('[data-confirm] [data-deed="sure"]'));
  await settle(20);
  expect($('[data-key="PAYMENTS_KEY"]')).toBeNull();
  expect(document.body.innerHTML + JSON.stringify({ ...localStorage })).not.toContain("value-of");
});

test("a key says who gets its value, and is not given to the agents without asking", async () => {
  await open(inShop);
  await click($('[data-deed="new-key"]'));
  const says = (within: string) => $(within + ' [data-says="field"]')!.textContent!;
  expect(says("[data-new]")).toContain("Empty, the agents get its value. With an address they never see it");
  await type(named("Name of the key"), "anthropic_api_key");
  expect(says("[data-new]")).toContain("Empty, the checks and the setup get its value");
  await click(all("[data-new] button").at(-1)!);

  await click($('[data-key="PAYMENTS_KEY"] [data-deed="change"]'));
  expect(says('[data-key="PAYMENTS_KEY"]')).toContain("Empty, the agents get its value");
  // The Enter that leaves the field goes no further: the button of what is asked has the focus by then.
  await type(named("Addresses it goes to"), "");
  let went = true;
  await act(async () => void (went = named("Addresses it goes to").dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }))));
  expect([went, (document.activeElement as HTMLElement).dataset.deed]).toEqual([false, "sure"]);
  expect($("[data-confirm]")!.textContent).toContain("Give PAYMENTS_KEY to the agents?");
  await click(all("[data-confirm] button").find((b) => b.textContent === "Cancel")!);
  await settle(20);
  expect([sent, named("Addresses it goes to").value]).toEqual([[], "pay.example.com"]);
  await write("Addresses it goes to", "");
  await click($('[data-confirm] [data-deed="sure"]'));
  await settle(20);
  expect(sent).toEqual([["/settings/key", { source: shop, name: "PAYMENTS_KEY", hosts: [] }]]);
  expect($('[data-key="PAYMENTS_KEY"]')!.textContent).toContain("The agents get it in their environment");
});

test("half a key is let go with the window", async () => {
  await open(inShop);
  await click($('[data-deed="new-key"]'));
  await type(named("Name of the key"), "HALF");
  await type(named("Value"), "value-of-half");
  await click($("[data-close]"));
  await settle(30);
  expect(sent).toEqual([]);
  expect(JSON.stringify({ ...localStorage })).not.toContain("value-of");
});

test("what kamar does not take goes back, with why", async () => {
  await open(inShop);
  refuses = { code: "path", data: { path: "a/[b" }, error: "bad" };
  await write("Add a folder", "a/[b");
  await settle(20);
  expect(all("[data-path]").map((p) => p.dataset.path)).toEqual([".github/**"]);
  expect(toasts()).toContain("a/[b is not a folder kamar understands");
  refuses = "lost";
  await write("Branch it starts from", "develop");
  await settle(20);
  expect(named("Branch it starts from").value).toBe("");
  expect(toasts()).toContain("kamar did not answer");
  sent = [];
  await write("Largest size", "0");
  expect([sent, named("Largest size").value]).toEqual([[], "400"]);
});

test("the window stays in a project whose name changes, and one that is taken is refused", async () => {
  localStorage.setItem("kamar.project", "shop");
  await open(inShop);
  await write("Name of the project", "Shop / Web");
  await settle(30);
  expect(at()).toBe("/pulls?settings=projects&settings-project=Shop%20%2F%20Web&settings-repo=acme%2Fshop");
  expect($("[data-settings] h1")!.textContent).toContain("Shop / Web");
  expect(localStorage.getItem("kamar.project")).toBe("Shop / Web");
  refuses = { code: "project_there", data: { name: "blog" }, error: "there" };
  await write("Name of the project", "blog");
  await settle(30);
  expect(at()).toContain("settings-project=Shop%20%2F%20Web");
  expect(localStorage.getItem("kamar.project")).toBe("Shop / Web");
  expect([named("Name of the project").value, toasts().includes("There is a project named blog already")]).toEqual(["Shop / Web", true]);
});

const inBlog = "/?settings=projects&settings-project=blog&settings-repo=acme%2Ftheme";
test.each([
  ["/settings/projects", "/?settings=projects"],
  ["/settings/automerge", "/?settings=projects"],
  ["/settings/secrets", "/?settings=projects"],
  ["/settings/repos/theme/quality", inBlog],
  ["/settings/repos/acme%2Ftheme/secrets", inBlog + "#opt-keys"],
  ["/settings/repos/https%3A%2F%2Fgithub.com%2Facme%2Ftheme/quality", inBlog],
  ["/settings/secrets?repo=https%3A%2F%2Fgithub.com%2Facme%2Ftheme", inBlog + "#opt-keys"],
  ["/settings/repos", "/?settings=projects"],
  ["/settings/repos?open=https%3A%2F%2Fgithub.com%2Facme%2Ftheme", inBlog],
  ["/settings/repos/https%3A%2F%2Fgithub.com%2Facme%2Ftheme", inBlog],
  ["/settings/repos/theme/general", inBlog],
  ["/settings/repos/theme/agents", inBlog + "#opt-setup"],
  ["/settings/repos/theme/deploy", inBlog + "#opt-sections"],
])("%s opens the window at %s", async (from, to) => {
  await open(from);
  expect(at()).toBe(to);
  await open("/pulls");
  const { navigate } = await import("~/router");
  await act(async () => navigate(from));
  await settle(10);
  expect(at()).toBe(to);
});

test("what an alert opens is in the window, and a repository that is gone says so", async () => {
  const alert: Alert = { key: "k", kind: "guard", times: 3, since: "2026-12-20T10:00:00Z", at: "2026-12-20T10:00:00Z", why: "no", fix: "secret", source: shop };
  await open(alertSays(alert).to);
  expect(at()).toBe("/?settings=projects&settings-project=shop&settings-repo=acme%2Fshop#opt-keys");
  // kamar says the repository by its short name too, which another one has.
  now.projects.projects.push({ name: "other", author: "", repos: [repoDouble("https://github.com/other/shop")] });
  const leak: Alert = { ...alert, kind: "secret_leak", fix: "leak", name: "shop" };
  await open(alertSays(leak).to);
  expect(at()).toBe("/?settings=projects&settings-project=shop&settings-repo=acme%2Fshop#opt-keys");
  await open(alertSays({ ...leak, source: "https://github.com/other/shop" }).to);
  expect(at()).toBe("/?settings=projects&settings-project=other&settings-repo=other%2Fshop#opt-keys");
  now.projects.projects.pop();
  await open("/settings/repos/gone/quality");
  expect($("[data-settings]")!.textContent).toContain("kamar no longer has gone");
  await click($("[data-to-projects]"));
  expect(all("[data-open-project]")).toHaveLength(2);
});

test("Adjust in a proposal of the inbox and Open in the alert of a setup lead to their repository in the window", async () => {
  const when = new Date().toISOString();
  const theme = "https://github.com/acme/theme";
  const alert: Alert = {
    key: "setup:server:" + theme,
    kind: "setup",
    name: "acme/theme",
    repo: "acme/theme",
    source: theme,
    fix: "setup",
    why: "exit status 1",
    times: 3,
    since: when,
    at: when,
  };
  inbox = {
    "/status": { repos: [{ repo: "acme/shop" }, { repo: "acme/theme" }], running: [], waiting_for_user: [], ended_last_day: [], pending_merge: {}, alerts: [alert] },
    "/inbox/marks": { read: [], gone: [] },
    "/happened": { tasks_ended: [], releases: [] },
    "/suggestions": [{ source: shop, repo: "acme/shop", state: "ready", setup: "make deps", gates: [], at: when }],
  };
  const press = (words: string) => click(all("main button, main a").find((b) => b.textContent?.trim() === words) ?? null);
  await open("/inbox?view=waits");
  await click($(`[data-ib*="${shop}"]`));
  await press("Adjust");
  await settle(20);
  expect($("[data-repo-open]")!.dataset.repoOpen).toBe("acme/shop");
  expect(at()).toMatch(/^\/\?settings=projects&settings-project=shop/);

  await open("/inbox?view=notices");
  await click($('[data-ib^="notice:alert:setup:"]'));
  await press("Open");
  await settle(20);
  expect($("[data-repo-open]")!.dataset.repoOpen).toBe("acme/theme");
  expect(at()).toMatch(/^\/\?settings=projects&settings-project=blog/);
});

test("two repositories with one name are told by their owner", async () => {
  now.projects.projects.push({ name: "theme", author: "", repos: [repoDouble("https://github.com/other/theme")] });
  await open("/settings/repos/theme/quality");
  expect(all("[data-open-project]")).toHaveLength(3);
  await open("/settings/repos/other%2Ftheme/quality");
  expect($("[data-repo-open]")!.dataset.repoOpen).toBe("other/theme");
});

test("the search finds a setting of a project by its name and that of the project, and a key by its own", async () => {
  await open("/pulls?settings=general");
  const find = (words: string) => type(named("Find a setting"), words);
  await find("branch starts shop");
  expect(all("[data-hit]").map((h) => h.dataset.hit)).toEqual([shop + ":base"]);
  await click($("[data-hit]"));
  await settle(20);
  expect(at()).toBe(inShop + "#opt-base");
  expect(row("base").dataset.marked).toBe("");
  // Each says of which project it is.
  await find("branch it starts");
  expect(all("[data-hit]").map((h) => h.lastElementChild!.previousElementSibling!.lastElementChild!.textContent)).toEqual(["shop", "blog · acme/blog", "blog · acme/theme"]);
  await find("theme");
  expect(all("[data-hit]").map((h) => h.dataset.hit)).toEqual(["repo:https://github.com/acme/theme"]);
  await find("payments");
  await click($("[data-hit]"));
  await settle(20);
  expect(at()).toBe(inShop + "#opt-key-PAYMENTS_KEY");
});

test("on a phone the list, a project and Back are a step each", async () => {
  phone = true;
  await open("/pulls?settings=all");
  await click($('[data-section="projects"]'));
  await click($('[data-open-project="blog"]'));
  expect($("[data-project-open]")).not.toBeNull();
  await click($("[data-back]"));
  await settle(30);
  expect(at()).toBe("/pulls?settings=projects");
  await click($("[data-back]"));
  await settle(30);
  expect(at()).toBe("/pulls?settings=all");
});

test("a change of a check is shown as kamar writes it", () => {
  const r = repoDouble("a/b", { gates: [gateOf("make lint"), gateOf("a=make a")] });
  const specs = (part: RepoPart) => withPart(r, part).gates.map((g) => g.spec);
  expect(specs({ gate: { was: "make lint", paths: ["web/**"] } })).toEqual(["make[web/**]=make lint", "a=make a"]);
  expect(specs({ gate: { was: "make lint", name: "lint" } })).toEqual(["lint=make lint", "a=make a"]);
  expect(specs({ gate: { name: "a", command: "make a" } })).toEqual(["make lint", "a=make a"]);
});

const openFold = () => click($("[data-fold]"));
const area = (label: string) => $<HTMLTextAreaElement>(`[data-settings] textarea[aria-label="${label}"]`)!;
const writeIn = async (label: string, words: string) => {
  await type(area(label), words);
  await leave();
};
const parts = () => sent.filter(([path]) => path === "/settings/repo").map(([, { source: _, ...part }]) => part);

test("what hardly anyone touches is folded, with how many there are and how many are changed, and each is saved alone", async () => {
  now.projects.projects[0].repos[0].setup = "pnpm install";
  await open(inShop);
  expect($("[data-fold]")!.textContent).toContain("16 settings · all as kamar comes");
  expect($("[data-folded]")).toBeNull();
  await openFold();
  expect(all("[data-folded] h3").map((h) => h.textContent)).toEqual(["The repository", "The working copy", "MCP servers", "Production"]);
  for (const id of ["public", "fixes", "ready", "notify"]) await click(row(id).querySelector('[role="switch"]'));
  await click($('[data-row="briefs"] [data-set="ask"]'));
  await write("State of Linear when it starts", "Doing");
  await write("State of Linear in review", "Review");
  await writeIn("How to try it", "pnpm dev");
  await write("Tags of its releases", "app-*");
  await write("Branch of production", "live");
  await writeIn("Sections it shows", "Deploy\nRisks");
  await writeIn("Sections it shows", "Risks\nNotes");
  await writeIn("Files it points out", "db/**");
  const ofNextRelease = () => ["sections", "files"].map((id) => !!row(id).querySelector("[inert]"));
  expect(ofNextRelease()).toEqual([false, false]);
  await click(row("on-merge").querySelector('[role="switch"]'));
  // One that ships with each merge has no next release to tell about, nor to show anything in.
  expect($('[data-row="notify"]')).toBeNull();
  expect(ofNextRelease()).toEqual([true, true]);
  await settle(20);
  expect(parts()).toEqual([
    { public: true },
    { fixes: false },
    { ready: false },
    { release: { notify: false } },
    { briefs: "ask" },
    { linear_started: "Doing" },
    { linear_review: "Review" },
    { verify: "pnpm dev" },
    { release: { tags: "app-*" } },
    { release: { branch: "live" } },
    { release: { sections: { add: ["Deploy", "Risks"], drop: [] } } },
    { release: { sections: { add: ["Notes"], drop: ["Deploy"] } } },
    { release: { files: { add: ["db/**"], drop: [] } } },
    { release: { on_merge: true } },
  ]);
  expect($("[data-fold]")!.textContent).toContain("15 settings · 12 changed");
  expect(row("deps").querySelector("[inert]")).not.toBeNull();
});

test("the files that make the copy again come back to the usual ones when emptied, and it says so", async () => {
  now.projects.projects[0].repos[0].setup = "pnpm install";
  await open(inShop);
  await openFold();
  await writeIn("Files that make the copy again", "go.sum\nmise.toml");
  expect(area("Files that make the copy again").value).toBe("go.sum\nmise.toml");
  await writeIn("Files that make the copy again", "");
  await settle(20);
  expect(parts()).toEqual([{ deps: { add: ["mise.toml"], drop: ["pnpm-lock.yaml"] } }, { deps: { add: [], drop: ["go.sum", "mise.toml"] } }]);
  expect([area("Files that make the copy again").value, toasts().includes("Those kamar comes with are back")]).toEqual([usualDeps.join("\n"), true]);
});

test("a repository goes to another project, and the window stays in it", async () => {
  await open("/pulls?settings=projects&settings-project=blog&settings-repo=acme%2Ftheme");
  await openFold();
  await write("Project it belongs to", " ");
  expect([sent, toasts().includes("A project needs a name")]).toEqual([[], true]);
  await write("Project it belongs to", "shop");
  await settle(30);
  expect(parts()).toEqual([{ project: "shop" }]);
  expect([at(), $("[data-settings] h1")!.textContent]).toEqual(["/pulls?settings=projects&settings-project=shop&settings-repo=acme%2Ftheme", expect.stringContaining("shop")]);
});

test("an MCP server is added, changed and taken out, and only the names of its headers are known", async () => {
  await open(inShop);
  await openFold();
  await click($('[data-deed="new-mcp"]'));
  await type(named("Name of the server"), "errors");
  await type(named("Address"), "https://errors.example.com/mcp");
  await type(area("Headers"), "Authorization");
  await click($('[data-new] [data-deed="add"]'));
  expect([sent, toasts().includes("Write each one whole")]).toEqual([[], true]);
  await type(area("Headers"), "Authorization: Bearer value-of-errors\nX-Team: a:b");
  refuses = { code: "mcp_there", data: { name: "errors" }, error: "there" };
  await click($('[data-new] [data-deed="add"]'));
  await settle(20);
  expect([area("Headers").value.includes("value-of-errors"), toasts().includes("There is an MCP server errors already")]).toEqual([true, true]);
  refuses = undefined;
  await click($('[data-new] [data-deed="add"]'));
  await settle(20);
  expect(parts().at(-1)).toEqual({
    mcp: { name: "errors", type: "http", url: "https://errors.example.com/mcp", set: { Authorization: "Bearer value-of-errors", "X-Team": "a:b" } },
  });
  expect($('[data-mcp="errors"] [data-says="names"]')!.textContent).toBe("Headers: Authorization, X-Team");

  sent = [];
  await click($('[data-mcp="errors"] [data-deed="change"]'));
  await write("Address", "https://eu.example.com/mcp");
  await write("Name of the server", "faults");
  await type(area("Add a header, or write one again"), "authorization: Bearer value-again");
  await click($('[data-deed="save-pairs"]'));
  await settle(20);
  await click($('[data-pair="X-Team"] button'));
  await settle(20);
  expect(parts()).toEqual([
    { mcp: { was: "errors", url: "https://eu.example.com/mcp" } },
    { mcp: { was: "errors", name: "faults" } },
    { mcp: { was: "faults", set: { authorization: "Bearer value-again" } } },
    { mcp: { was: "faults", unset: ["X-Team"] } },
  ]);
  expect([area("Add a header, or write one again").value, all("[data-pair]").map((p) => p.dataset.pair)]).toEqual(["", ["authorization"]]);
  expect(document.body.innerHTML + JSON.stringify({ ...localStorage })).not.toContain("value-");

  await click($('[data-mcp="faults"] [data-deed="remove"]'));
  await click($('[data-confirm] [data-deed="sure"]'));
  await settle(20);
  expect([$('[data-mcp="faults"]'), parts().at(-1)]).toEqual([null, { mcp: { was: "faults", remove: true } }]);
});

test("one that starts with a command has variables, says which key is missing, and half of a new one goes with the window", async () => {
  now.projects.projects[0].repos[0].mcp = [{ name: "docs", type: "stdio", command: "npx", args: ["-y", "a docs"], names: ["DOCS_KEY"], missing: ["DOCS_KEY"] }];
  await open(inShop);
  await openFold();
  expect($('[data-mcp="docs"]')!.textContent).toContain('npx -y "a docs"');
  expect($('[data-mcp="docs"] [data-says="missing"]')!.textContent).toContain("no key DOCS_KEY");
  await click($('[data-mcp="docs"] [data-deed="change"]'));
  await write("What goes after the command", '"a docs" --read-only');
  expect(parts()).toEqual([{ mcp: { was: "docs", args: ["a docs", "--read-only"] } }]);
  await click($('[data-deed="new-mcp"]'));
  await click($('[data-new] [data-set="stdio"]'));
  await type($<HTMLInputElement>('[data-new] [aria-label="Name of the server"]')!, "half");
  await click($("[data-close]"));
  await settle(30);
  expect(parts()).toHaveLength(1);
});

test("a proposal is seen beside what there is, says which checks are lost, and is accepted as it was left", async () => {
  const r = now.projects.projects[0].repos[0];
  Object.assign(r, { proposal: "ready", proposed: { ...proposedDouble, gates: [...proposedDouble.gates, { name: "lint", command: "pnpm lint", why: "" }] }, setup: "npm ci" });
  await open(inShop);
  const part = (name: string, side: string) => $(`[data-part="${name}"] [data-side="${side}"]`)!.textContent;
  expect([part("setup", "now"), part("setup", "next"), part("verify", "now")]).toEqual(["Nownpm ci", "Proposedpnpm install", "NowNothing"]);
  // Its test ran only in one folder: it is another one.
  expect(all("[data-lost]").map((l) => l.dataset.lost)).toEqual(["test"]);
  expect($("[data-replaces]")!.textContent).toContain("These will be lost: test.");
  await click($('[data-deed="edit-proposal"]'));
  await type($<HTMLTextAreaElement>('[data-part="setup"] textarea')!, "pnpm install --frozen-lockfile");
  await click(all('[data-deed="drop-gate"]')[1]);
  expect($("[data-replaces]")!.textContent).toContain("These will be lost: test, lint.");
  await type($<HTMLInputElement>("[data-draft-gate] input")!, "two words");
  await click($('[data-deed="accept"]'));
  expect([sent, toasts().includes("A name is one word")]).toEqual([[], true]);
  await type($<HTMLInputElement>("[data-draft-gate] input")!, "unit");

  // What was changed stays when kamar does not take it.
  refuses = "lost";
  await click($('[data-deed="accept"]'));
  await settle(20);
  expect($<HTMLTextAreaElement>('[data-part="setup"] textarea')!.value).toBe("pnpm install --frozen-lockfile");
  refuses = undefined;
  await click($('[data-deed="accept"]'));
  await settle(30);
  expect(sent.at(-1)).toEqual([
    "/settings/repos/suggestion",
    { source: shop, action: "accept", setup: "pnpm install --frozen-lockfile", verify: "pnpm dev, and open the shop", gates: ["unit=pnpm test"] },
  ]);
  expect([$('[data-note="proposal"]'), all("[data-gate]").map((g) => g.dataset.gate)]).toEqual([null, ["unit"]]);
});

test("a proposal is dismissed, and another one is asked for in the fold", async () => {
  Object.assign(now.projects.projects[0].repos[0], { proposal: "ready", proposed: proposedDouble });
  await open(inShop);
  $('[data-deed="dismiss"]')!.focus();
  await click($('[data-deed="dismiss"]'));
  await settle(20);
  expect($("[data-settings]")!.contains(document.activeElement)).toBe(true);
  expect([$('[data-note="proposal"]'), sent]).toEqual([null, [["/settings/repos/suggestion", { source: shop, action: "dismiss" }]]]);
  await openFold();
  await click($('[data-deed="propose"]'));
  await settle(20);
  expect($('[data-note="proposal"]')!.textContent).toBe("An agent is reading acme/shop to propose its checks");
  expect(sent.at(-1)).toEqual(["/settings/repos/detect", { source: shop }]);
  // It is said where it was pressed, as the notice is over all the settings, and what comes is reached from there.
  expect(row("propose").querySelector('[role="status"]')!.textContent).toBe("Preparing it");
  expect($("[data-settings]")!.contains(document.activeElement)).toBe(true);
  Object.assign(now.projects.projects[0].repos[0], { proposal: "ready", proposed: proposedDouble });
  await act(async () => say({ type: "changed" }));
  await settle(2_100);
  await click($('[data-deed="see-proposal"]'));
  await settle(20);
  expect([at(), row("proposal").dataset.marked]).toEqual([inShop + "#opt-proposal", ""]);
});

test("a check left with no name whose command begins with a variable takes one", async () => {
  Object.assign(now.projects.projects[0].repos[0], { proposal: "ready", proposed: { ...proposedDouble, gates: [{ name: "", command: "CI=1 pnpm test", why: "" }] } });
  await open(inShop);
  await click($('[data-deed="accept"]'));
  await settle(30);
  expect((sent.at(-1)![1] as { gates: string[] }).gates).toEqual(["gate=CI=1 pnpm test"]);
  expect(all("[data-gate]").map((g) => g.dataset.gate)).toEqual(["gate"]);
});

const github = (name: string, more = {}) => ({ source: "https://github.com/acme/" + name, shown: "acme/" + name, name, kind: "github" as const, added: false, ...more });

test("one repository is added and opens, and several are and the list has them", async () => {
  found = { root: "~", repos: [github("shop", { added: true }), github("api"), github("docs", { about: "The manual" })], github: { state: "ok" } };
  await open("/pulls?settings=projects");
  expect(asked).not.toContain("/settings/found");
  await click($('[data-deed="add-project"]'));
  await settle(20);
  expect(asked.filter((p) => p === "/settings/found")).toHaveLength(1);
  expect($<HTMLButtonElement>(`[data-found-repo="${shop}"]`)!.disabled).toBe(true);
  await type(named("Find a repository"), "manual");
  expect(all("[data-found-repo]").map((r) => r.dataset.foundRepo)).toEqual(["https://github.com/acme/docs"]);
  await click($("[data-found-repo]"));
  await type(named("Find a repository"), "");
  await click($('[data-found-repo="https://github.com/acme/api"]'));
  await click($('[data-deed="add-picked"]'));
  await settle(30);
  expect(sent).toEqual([["/settings/repos/add", { sources: ["https://github.com/acme/docs", "https://github.com/acme/api"] }]]);
  expect([$("[data-add-project]"), all("[data-open-project]").map((p) => p.dataset.openProject)]).toEqual([null, ["shop", "blog", "docs", "api"]]);

  await click($('[data-deed="add-project"]'));
  await settle(20);
  refuses = { code: "repo_there", data: { name: "acme/api" }, error: "there" };
  await type(named("Its address"), "https://github.com/acme/api");
  await click($('[data-deed="add-typed"]'));
  await settle(20);
  expect([$("[data-why]")!.textContent, named("Its address").value]).toEqual(["kamar has acme/api already", "https://github.com/acme/api"]);
  refuses = undefined;
  await type(named("Its address"), "https://github.com/acme/web");
  await click($('[data-deed="add-typed"]'));
  await settle(30);
  expect(at()).toBe("/pulls?settings=projects&settings-project=web&settings-repo=acme%2Fweb");
  expect($('[data-note="proposal"]')!.textContent).toContain("is reading acme/web");
});

test("without GitHub it says so and leads to Connections, and with nothing yet it is how to add the first", async () => {
  now.projects.projects = [];
  found = { root: "~", repos: [], github: { state: "none" } };
  await open("/pulls?settings=projects");
  expect($("[data-add-project] h3")!.textContent).toBe("Add the first one");
  // It opens the section, so it leaves over its title what any other that does.
  expect($("[data-add-project]")!.className).toBe(block);
  expect(asked).not.toContain("/settings/found");
  await click($('[data-deed="look"]'));
  await settle(20);
  const connect = $<HTMLAnchorElement>('[data-github="none"] a')!;
  expect(connect.getAttribute("href")).toBe("/pulls?settings=connections/github");
  await click(connect);
  await settle(20);
  expect([at(), $("[data-settings]")!.dataset.settings]).toEqual(["/pulls?settings=connections/github", "connections"]);
  await open("/pulls?settings=projects");
  await click($('[data-deed="look"]'));
  await settle(20);
  await type(named("Its address"), "~/code/api");
  expect($<HTMLButtonElement>('[data-deed="add-typed"]')!.disabled).toBe(false);
  found = "failed";
  await open("/pulls?settings=projects");
  await click($('[data-deed="look"]'));
  await settle(20);
  expect($("[data-failed]")!.textContent).toContain("no home");
});

test("a repository is taken out saying what goes with it, and it can be undone", async () => {
  now.projects.projects[0].repos[0].keys.push({ name: "MAIL_KEY", hosts: [], header: "", updated: "2026-12-20T10:00:00Z" });
  await open(inShop);
  const says = $('[data-says="remove"]')!.textContent!;
  expect(says).toContain("The keys with addresses are forgotten: PAYMENTS_KEY.");
  expect(says).toContain("The others are still there if you add it again: MAIL_KEY.");
  expect(says).toContain("It is the only one of shop, which goes too.");
  await click($('[data-deed="remove-repo"]'));
  await settle(20);
  expect([at(), all("[data-open-project]").map((p) => p.dataset.openProject), sent]).toEqual(["/pulls?settings=projects", ["blog"], []]);
  await click(all("button").find((b) => b.textContent!.includes("Undo"))!);
  await settle(20);
  expect([all("[data-open-project]").length, sent]).toEqual([2, []]);

  // One of several takes only itself.
  await open("/pulls?settings=projects&settings-project=blog&settings-repo=acme%2Ftheme");
  expect($('[data-says="remove"]')!.textContent).not.toContain("the only one");
  await click($('[data-deed="remove-repo"]'));
  await settle(5_200);
  expect(sent).toEqual([["/settings/repos/drop", { source: "https://github.com/acme/theme" }]]);
  expect(all("[data-open-project]")[1].textContent).toContain("acme/blog · 1 check");
}, 12_000);

test("who signs in a project is said to go before its only repository is moved or taken out", async () => {
  const says = () => [row("project").textContent, $('[data-says="remove"]')!.textContent];
  now.projects.projects[0].author = "Bo <bo@example.com>";
  await open(inShop + "#opt-project");
  expect(says()).toEqual([
    expect.stringContaining("If it moves, shop goes away and kamar forgets who signs there, Bo <bo@example.com>"),
    expect.stringContaining("It is the only one of shop, which goes too with who signs there, Bo <bo@example.com>."),
  ]);
  // With nobody signing, or with another repository in its project, nobody is forgotten.
  now.projects.projects[0].author = "";
  await open(inShop + "#opt-project");
  expect(says().join()).not.toContain("who signs");
  expect(says()[1]).toContain("It is the only one of shop, which goes too.");
  await open("/pulls?settings=projects&settings-project=blog&settings-repo=acme%2Ftheme#opt-project");
  expect(says().join()).not.toMatch(/who signs|the only one/);
});

test("the search finds what is folded by its name and that of the project, and unfolds it", async () => {
  await open("/pulls?settings=general");
  await type(named("Find a setting"), "each merge ships shop");
  expect(all("[data-hit]").map((h) => h.dataset.hit)).toEqual([shop + ":on-merge"]);
  await click($("[data-hit]"));
  await settle(20);
  expect([at(), row("on-merge").dataset.marked]).toEqual([inShop + "#opt-on-merge", ""]);
});

test("what an alert about how a copy is readied opens is in the window", async () => {
  const alert: Alert = { key: "k", kind: "setup", name: "acme/shop", times: 3, since: "2026-12-20T10:00:00Z", at: "2026-12-20T10:00:00Z", why: "no", fix: "setup", source: shop };
  await open(alertSays(alert).to);
  expect(at()).toBe("/?settings=projects&settings-project=shop&settings-repo=acme%2Fshop");
  await open(alertSays({ ...alert, source: undefined }).to);
  expect(at()).toBe("/?settings=projects");
});
