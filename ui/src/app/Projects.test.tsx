import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { gateOf, withKey, withPart, type KeyPart, type RepoPart } from "~/data/projectSettings";
import type { SettingsData } from "~/data/settingsWindow";
import type { Alert } from "~/data/work";
import { alertSays } from "~/work/notices";
import { endTimers } from "./endTimers";
import { repoDouble, settingsDouble } from "./settingsDouble";

type Root = import("react-dom/client").Root;

const board = { ideas: [], issues: [], working: [], waiting: [], ended: [], projects: [] };
const shop = "https://github.com/acme/shop";

let now: SettingsData;
let asked: string[] = [];
let sent: [string, Record<string, unknown>][] = [];
let refuses: { code?: string; data?: unknown; error: string } | "lost" | undefined;
let say: (e: unknown) => void = () => {};
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

// take does what kamar does with a change, over what it has then.
function take(path: string, body: Record<string, unknown>) {
  now = structuredClone(now);
  const { projects } = now.projects;
  if (path === "/settings/project") {
    const p = projects.find((x) => x.name === body.name)!;
    if (body.rename) p.name = body.rename as string;
    if (body.author !== undefined) p.author = body.author as string;
    return;
  }
  const { source, ...part } = body;
  for (const p of projects)
    p.repos = p.repos.map((r) => (r.source !== source ? r : path === "/settings/key" ? withKey(r, part as unknown as KeyPart) : withPart(r, part as RepoPart)));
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
  phone = false;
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
      take(path, body);
      return Response.json({});
    }
    asked.push(path);
    if (path === "/settings/window") return Response.json(now);
    if (path === "/frame")
      return Response.json({ projects: now.projects.projects.map((p) => ({ name: p.name, repos: [], running: 0 })), waiting: 0, pulls: 0, computers: [], accounts: [] });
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
  expect(row("add-project").querySelector("a")!.getAttribute("href")).toBe("/settings/repos");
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
  expect($('[data-note="proposal"] a')!.getAttribute("href")).toBe("/settings/repos/https%3A%2F%2Fgithub.com%2Facme%2Ftheme/agents");
  expect([all('[data-row="name"]').length, named("Who signs the commits").value]).toEqual([1, "Ada <ada@example.com>"]);
  expect(row("rest").querySelector("a")!.getAttribute("href")).toBe("/settings/repos/https%3A%2F%2Fgithub.com%2Facme%2Ftheme");
  // Off, what depends on it is seen and not touched.
  expect(row("lines").querySelector("[inert]")).not.toBeNull();
  await click(row("automerge").querySelector('[role="switch"]'));
  expect(sent).toEqual([["/settings/repo", { source: "https://github.com/acme/theme", automerge: true }]]);
  expect(row("lines").querySelector("[inert]")).toBeNull();
});

test.each([
  ["ready", ["acme/theme has a proposal waiting"], "acme/theme has a proposal waiting See it"],
  ["detecting", [], "An agent is reading acme/theme to propose its checks "],
  ["failed", [], "An agent could not read acme/theme to propose its checks See why"],
  [undefined, [], undefined],
] as const)("a proposal that is %s says so, and only one that is ready waits in the list", async (proposal, warns, note) => {
  now.projects.projects[1].repos = [repoDouble("https://github.com/acme/theme", { proposal })];
  await open("/pulls?settings=projects");
  expect(all("[data-warns]").map((w) => w.textContent)).toEqual(warns);
  await click($('[data-open-project="blog"]'));
  expect($('[data-note="proposal"]')?.textContent).toBe(note);
  expect($('[data-note="proposal"] a') !== null).toBe(proposal === "ready" || proposal === "failed");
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
