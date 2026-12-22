import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Accounts, Device, Place, RepoSetting } from "~/data/work";

// kamar, as the settings see it, and what the pages sent it. refuses says which changes it does not take.
let repos: RepoSetting[];
let secrets: { name: string; updated: string; hosts?: string[]; header?: string }[];
let refuses: (path: string, body: any) => boolean;
let sent: [string, any][];
let paired: boolean;
let problem: string | undefined;
let places: Place[];
let devices: Device[];
let accounts: Accounts | undefined;
let notice: number;
let root: Root;
let pages: typeof import("./SettingsPage") & typeof import("./PairPage") & typeof import("~/components/Toast");

const repo = (name: string, more = {}): RepoSetting => ({
  source: "/src/" + name,
  project: "acme",
  shown: "~/src/" + name,
  name,
  local: true,
  base: "",
  gates: ["test=go test ./..."],
  linear: { team: "", project: "", started: "", review: "" },
  release: { tags: "v*", branch: "" },
  ships_on_merge: false,
  briefs: "",
  automerge: "",
  automerge_lines: 0,
  ...more,
});
const settings = () => ({
  file: "kamar.yaml",
  problem,
  projects: [{ name: "acme", author: "", repos: repos.map((r) => r.name) }],
  repos,
  machine: "",
  memory: "",
  ready_every: 10,
  oom_score_adj: 300,
  automerge: { protected: ["**/migrations/**"], lines: 400 },
  deps: [],
  github: { web: "https://github.example.com", api: "", label: "kamar", every: "2m", plan: true },
  keys: { github: { state: "saved" } },
  github_token_notice: notice,
});

function answer(path: string, body?: any): unknown {
  const page = path.split("?")[0];
  if (body && refuses(path, body)) return 502;
  if (page === "/settings/repos/update") {
    repos = repos.map((r) => (r.source === body.source ? { ...r, ...body } : r));
    return settings();
  }
  if (page === "/settings") {
    notice = body?.github_token_notice ?? notice;
    return settings();
  }
  if (page === "/settings/options") {
    const words = { label: "Memory of the server's tasks", desc: "The most they take together" };
    const days = { label: "Notice before a token expires", desc: "How many days before", unit: "days" };
    return [
      { key: "memory", page: "computers", en: words, es: words, default: "" },
      { key: "github_token_notice", page: "github", en: days, es: days, default: 7 },
    ];
  }
  if (page === "/secrets" && body) {
    const { hosts, header } = body.hosts ? body : secrets.find((s) => s.name === body.name) || {};
    secrets = secrets.filter((s) => s.name !== body.name);
    if (!body.delete) secrets.push({ name: body.name, updated: "2030-03-04T09:00:00Z", hosts, header });
    return { name: body.name };
  }
  if (page === "/secrets") return secrets;
  if (page === "/machines")
    return [
      {
        name: "desk",
        slots: 2,
        online: true,
        worker: true,
        running: 1,
        waiting: 0,
        chats: { folder: "~/.claude-chats", signed_in: true, email: "chats@example.com", takes: true },
        accounts,
      },
      { name: "laptop", slots: 1, online: true, worker: true, running: 0, waiting: 0, chats: { signed_in: false, takes: true } },
    ];
  if (page === "/machines/order") return (places = body.names.map((name: string) => places.find((p) => p.name === name)));
  if (page === "/machines/repos")
    return (places = places.map((p) => (p.name === body.name ? { ...p, repos: body.repos, names: body.repos, any: p.name !== "server" || !!body.repos || !!body.any } : p)));
  if (page === "/machines/places") return places;
  if (page === "/devices") return devices;
  const gone = /^\/devices\/(\w+)\/remove$/.exec(page);
  if (gone) return (devices = devices.filter((d) => d.id !== gone[1])) && {};
  if (page === "/machines/server") return { memory: {} };
  if (page === "/machines/accounts" && accounts) {
    if (body.tasks !== undefined) accounts = { ...accounts, tasks: body.tasks, next: body.tasks === "auto" ? "~/.claude" : body.tasks };
    if (body.chats !== undefined) accounts = { ...accounts, chats: body.chats };
    return accounts;
  }
  if (page === "/machines/accounts/paid" && accounts) {
    const others = accounts.known.filter((k) => k.folder !== body.folder);
    accounts = { ...accounts, known: body.delete ? others : [...others, { folder: body.folder, kind: body.kind, region: body.region, signed_in: true }] };
    return { folder: body.folder };
  }
  if (page === "/machines/join") return { command: "curl -fsS https://kamar.example/join | sh" };
  if (page === "/pair") return { id: "p1", code: "ABCD-EFGH", approve: "kamar pair ABCD-EFGH", expires: new Date(Date.now() + 60_000).toISOString() };
  if (page === "/pair/p1") return { state: paired ? "paired" : "waiting" };
  return {};
}

beforeEach(async () => {
  vi.resetModules();
  vi.useFakeTimers();
  localStorage.clear();
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  repos = [repo("api"), repo("web")];
  secrets = [{ name: "API_TOKEN", updated: "2030-03-04T09:00:00Z" }];
  refuses = () => false;
  sent = [];
  paired = false;
  problem = undefined;
  places = [
    { name: "desk", repos: null, names: null, any: true },
    { name: "server", repos: null, names: null, any: false },
  ];
  const at = "2030-03-04T09:00:00Z";
  accounts = undefined;
  notice = 7;
  devices = [
    { id: "d1", name: "Chrome · Linux", paired: at, seen: at, this: true, notified: false },
    { id: "d2", name: "iPhone", paired: at, seen: at, this: false, notified: true },
  ];
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    const body = init?.body ? JSON.parse(init.body as string) : undefined;
    if (body) sent.push([path, body]);
    const said = answer(path, body);
    return new Response(JSON.stringify(said === 502 ? { error: "bad gateway" } : said), { status: said === 502 ? 502 : 200 });
  });
  document.body.innerHTML = '<div id="root"></div>';
  pages = { ...(await import("./SettingsPage")), ...(await import("./PairPage")), ...(await import("~/components/Toast")) };
  root = createRoot(document.getElementById("root")!);
});
afterEach(async () => {
  await act(async () => root.unmount());
  history.replaceState(null, "", "/");
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const wait = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
const show = async (page: React.ReactNode) => {
  await act(async () =>
    root.render(
      <>
        {page}
        <pages.Toaster />
      </>,
    ),
  );
  await wait(200);
};
const says = () => document.body.textContent!;
const field = (label: string) => document.querySelector<HTMLInputElement>(`[aria-label="${label}"]`)!;
const button = (name: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => (b.getAttribute("aria-label") || b.textContent)!.includes(name))!;
const press = async (name: string) => {
  await act(async () => button(name).click());
  await wait(0);
};
const write = (box: HTMLInputElement, text: string) =>
  act(async () => {
    box.focus();
    Object.getOwnPropertyDescriptor(Object.getPrototypeOf(box), "value")!.set!.call(box, text);
    box.dispatchEvent(new Event("input", { bubbles: true }));
  });

test("a secret goes to its repository, and its value stays in its box until kamar has it", async () => {
  await show(<pages.SettingsPage page="repos" repo="api" tab="secrets" />);
  await write(field("NAME"), "deploy-key");
  await write(field("Value"), "s3cret");
  expect(field("NAME").value).toBe("DEPLOY_KEY");
  const listed = () => [...document.querySelectorAll("code")].map((c) => c.textContent);
  refuses = () => true;
  await press("Add a secret");
  expect(field("Value").value).toBe("s3cret");
  expect(listed()).not.toContain("DEPLOY_KEY");
  refuses = () => false;
  await press("Add a secret");
  expect(listed()).toContain("DEPLOY_KEY");
  await wait(500);
  expect(listed().filter((name) => name === "DEPLOY_KEY")).toHaveLength(1);
  expect(sent.at(-1)).toEqual(["/secrets", { repo: "/src/api", name: "DEPLOY_KEY", value: "s3cret" }]);
  expect(field("Value").value).toBe("");
  expect(says()).toContain("DEPLOY_KEY");
  expect(document.body.innerHTML).not.toContain("s3cret");
});

test("a secret says whether the agent can read it, and takes hosts without its value", async () => {
  await show(<pages.SettingsPage page="repos" repo="api" tab="secrets" />);
  expect(document.body.textContent).toContain("The agent can read it");
  await press("Hosts of API_TOKEN");
  await write(field("Hosts it goes to, such as api.example.com (optional)"), "api.example.com, eu.example.com");
  await write(field("Header (Authorization: Bearer)"), "x-api-key");
  await press("Save hosts");
  expect(sent.at(-1)).toEqual(["/secrets", { repo: "/src/api", name: "API_TOKEN", hosts: ["api.example.com", "eu.example.com"], header: "x-api-key" }]);
  await wait(500);
  expect(document.body.textContent).toContain("Only to api.example.com, eu.example.com, in x-api-key");
  expect(document.body.textContent).not.toContain("The agent can read it");
});

test("a secret leaves the list as it is forgotten, and kamar hears it once there is no undoing it", async () => {
  await show(<pages.SettingsPage page="secrets" />);
  await press("Remove API_TOKEN");
  expect([...document.querySelectorAll("code")].map((c) => c.textContent)).not.toContain("API_TOKEN");
  expect(sent).toEqual([]);
  await wait(6_000);
  expect(sent).toEqual([["/secrets", { repo: "/src/api", name: "API_TOKEN", delete: true }]]);
});

test("a change of a repository shows at once, and one kamar does not take goes without spoiling the next", async () => {
  refuses = (_, body) => body.base === "nope";
  await show(<pages.SettingsPage page="repos" repo="api" />);
  const base = field("Base branch");
  await write(base, "nope");
  await act(async () => {
    base.blur();
    field("Write as public").click();
  });
  expect(field("Write as public").getAttribute("aria-checked")).toBe("true");
  await wait(500);
  expect(sent.map(([, b]) => [b.base, b.public])).toEqual([
    ["nope", false],
    ["", true],
  ]);
  expect(field("Base branch").value).toBe("");
  expect(field("Write as public").getAttribute("aria-checked")).toBe("true");
  expect(says()).toContain("Not saved");
});

test("each page of the settings opens from the menu, and each setting from the search", async () => {
  await show(<pages.SettingsPage page="computers" />);
  const to = (text: string) => [...document.querySelectorAll("nav a")].find((a) => a.textContent!.includes(text))!.getAttribute("href");
  expect(to("Linear")).toBe("/settings/linear");
  expect([to("Scheduled"), to("Guards")]).toEqual(["/schedules", "/guards"]);
  await write(field("Search settings"), "memory");
  expect(to("Memory of the server's tasks")).toBe("/settings/computers#opt-memory");
});

test("how long before a GitHub token expires kamar says so is a number of days beside its tokens", async () => {
  await show(<pages.SettingsPage page="github" />);
  const box = () => field("Notice before a token expires");
  const leave = async (days: string) => {
    await write(box(), days);
    await act(async () => box().blur());
    await wait(500);
  };
  expect([box().value, box().type, box().min, box().max]).toEqual(["7", "number", "1", "90"]);
  expect(document.querySelector("#opt-github_token_notice")!.textContent).toContain("days");
  await leave("14");
  expect(sent).toEqual([["/settings", { github_token_notice: 14 }]]);
  expect(box().value).toBe("14");
  await leave("400");
  expect(sent[1]).toEqual(["/settings", { github_token_notice: 90 }]);
  refuses = (path) => path === "/settings";
  await leave("3");
  expect(box().value).toBe("90");
  expect(says()).toContain("bad gateway");
});

test("the Claude account of the chats has its place among the computers, with a link to the web of today", async () => {
  await show(<pages.SettingsPage page="computers" />);
  expect(document.querySelector("#opt-chat-claude_config a")!.getAttribute("href")).toBe("/settings/computers#opt-chat-claude_config");
  const rows = [...document.querySelectorAll("[data-chat-account]")].map((r) => [r.textContent, r.querySelector("a")!.getAttribute("href")]);
  expect(rows).toEqual([
    ["Chats: with the Claude account of chats@example.com~/.claude-chatsChange account", "/settings/computers"],
    ["Chats: with the Claude account of its tasksConnect an account for the chats", "/settings/computers"],
  ]);
});

test("a computer lists its Claude accounts, and a click sends its tasks or its chats to another", async () => {
  const later = (days: number) => new Date(Date.now() + days * 86_400_000).toISOString();
  const usage = (five: number, week: number) => ({ five_hour_used_percent: five, week_used_percent: week, week_resets: later(2), as_of: later(0), week_pause_percent: 90 });
  accounts = {
    in_use: "~/.claude-work",
    takes: true,
    known: [
      { folder: "~/.claude-work", signed_in: true, email: "work@example.com", plan: "max", usage: usage(40, 95) },
      { folder: "~/.claude", signed_in: true, email: "me@example.com", usage: usage(5, 20) },
    ],
  };
  await show(<pages.SettingsPage page="computers" />);
  const row = (folder: string) => document.querySelector(`[data-accounts="desk"] [data-account="${folder}"]`)!;
  const chips = (folder: string) => [...row(folder).querySelectorAll("span.rounded-md")].map((c) => c.textContent);
  const click = async (folder: string, name: string) => {
    await act(async () => [...row(folder).querySelectorAll("button")].find((b) => b.textContent === name)!.click());
    await wait(200);
  };
  // The laptop, whose kamar tells no accounts yet, still says the one of its chats.
  expect(document.querySelectorAll("[data-chat-account]")).toHaveLength(1);
  expect([chips("~/.claude-work"), chips("~/.claude")]).toEqual([["Tasks", "Chats"], []]);
  expect(row("~/.claude").querySelectorAll('[role="meter"]')).toHaveLength(2);
  expect(row("~/.claude").textContent).toContain("starts over in 2 days");

  await click("~/.claude", "Use for the tasks");
  expect(sent.at(-1)).toEqual(["/machines/accounts", { name: "desk", tasks: "~/.claude" }]);
  expect(says()).toContain("The tasks go with me@example.com from their next step");
  expect([chips("~/.claude-work"), chips("~/.claude")]).toEqual([[], ["Tasks", "Chats"]]);

  await click("~/.claude-work", "Use for the chats");
  expect(sent.at(-1)).toEqual(["/machines/accounts", { name: "desk", chats: "~/.claude-work" }]);
  expect([chips("~/.claude-work"), chips("~/.claude")]).toEqual([["Chats"], ["Tasks"]]);

  await act(async () => field("The one with the most room").click());
  await wait(200);
  expect(sent.at(-1)).toEqual(["/machines/accounts", { name: "desk", tasks: "auto" }]);
  expect(field("The one with the most room").getAttribute("aria-checked")).toBe("true");
});

test("an API key, Bedrock or Vertex is added as one more account, counted in dollars", async () => {
  accounts = {
    in_use: "~/.claude",
    takes: true,
    known: [
      { folder: "~/.claude", signed_in: true, email: "me@example.com", plan: "max", unread: true },
      { folder: "~/.claude-api", signed_in: true, kind: "api_key", spent: { month: "2030-03", month_usd: 12.5, total_usd: 40 } },
      { folder: "~/.claude-console", signed_in: true, email: "dev@example.com", spent: { month: "2030-03", month_usd: 1.5, total_usd: 4 } },
    ],
  };
  await show(<pages.SettingsPage page="computers" />);
  const box = document.querySelector('[data-accounts="desk"]')!;
  const row = (folder: string) => box.querySelector(`[data-account="${folder}"]`)!;
  const click = async (name: string, within: Element = box) => {
    await act(async () => [...within.querySelectorAll("button")].find((b) => b.textContent === name || b.getAttribute("aria-label") === name)!.click());
    await wait(200);
  };
  expect(row("~/.claude-api").textContent).toContain("API key");
  expect(row("~/.claude-api").textContent).toContain("$12.50 this month · $40.00 in all");
  expect(row("~/.claude-api").querySelector('[role="meter"]')).toBeNull();
  // A sign-in with no plan is paid by use too, and stays when the keys go.
  expect(row("~/.claude-console").textContent).toContain("dev@example.comPaid by use");
  expect(row("~/.claude-console").textContent).toContain("$1.50 this month · $4.00 in all");
  expect(row("~/.claude-console").textContent).not.toContain("has not read its plan");
  expect(row("~/.claude").textContent).not.toContain("Paid by use");
  expect(row("~/.claude").textContent).toContain("no longer reads this subscription");
  expect(row("~/.claude").textContent).toContain("/login");

  await click("Add an API key, Bedrock or Vertex");
  const add = () => [...box.querySelectorAll("button")].find((b) => b.textContent === "Add")!;
  expect(add().disabled).toBe(true);
  await write(box.querySelector<HTMLInputElement>("#paid-desk-key")!, "sk-test");
  await click("Add");
  expect(sent.at(-1)).toEqual(["/machines/accounts/paid", { folder: "~/.claude-api-2", kind: "api_key", secrets: { ANTHROPIC_API_KEY: "sk-test" } }]);

  await click("Add an API key, Bedrock or Vertex");
  await click("Amazon Bedrock");
  await write(box.querySelector<HTMLInputElement>("#paid-desk-region")!, "us-east-1");
  expect(add().disabled).toBe(true);
  await write(box.querySelector<HTMLInputElement>("#paid-desk-profile")!, "claude");
  await click("Add");
  expect(sent.at(-1)).toEqual(["/machines/accounts/paid", { folder: "~/.claude-bedrock", kind: "bedrock", region: "us-east-1", profile: "claude" }]);
  await click("Use for the tasks", row("~/.claude-bedrock"));
  expect(sent.at(-1)).toEqual(["/machines/accounts", { name: "desk", tasks: "~/.claude-bedrock" }]);

  // With no key it signs in with gcloud, and a key the folder had goes.
  await click("Add an API key, Bedrock or Vertex");
  await click("Google Vertex AI");
  expect(box.textContent).toContain("kamar writes it unsealed in its folder");
  await write(box.querySelector<HTMLInputElement>("#paid-desk-region")!, "global");
  await write(box.querySelector<HTMLInputElement>("#paid-desk-project")!, "my-project");
  await click("Add");
  expect(sent.at(-1)).toEqual([
    "/machines/accounts/paid",
    { folder: "~/.claude-vertex", kind: "vertex", region: "global", project: "my-project", secrets: { GOOGLE_CREDENTIALS_JSON: "" } },
  ]);
});

test("an account paid by use leaves at once, with time to undo it", async () => {
  accounts = {
    in_use: "~/.claude",
    takes: true,
    known: [
      { folder: "~/.claude", signed_in: true, email: "me@example.com", plan: "max" },
      { folder: "~/.claude-api", signed_in: true, kind: "api_key" },
    ],
  };
  await show(<pages.SettingsPage page="computers" />);
  const box = document.querySelector('[data-accounts="desk"]')!;
  const there = () => !!box.querySelector('[data-account="~/.claude-api"]');
  const remove = "Remove the account and its key";
  await act(async () => button(remove).click());
  expect(there()).toBe(false);
  expect(says()).toContain("Removing ~/.claude-api, with its key");

  // One added meanwhile takes another folder: what is removed would take it along.
  await act(async () => button("Add an API key, Bedrock or Vertex").click());
  await write(box.querySelector<HTMLInputElement>("#paid-desk-key")!, "sk-test");
  expect(box.querySelector<HTMLInputElement>("#paid-desk-folder")!.placeholder).toBe("~/.claude-api-2");
  await write(box.querySelector<HTMLInputElement>("#paid-desk-folder")!, "~/.claude-api");
  expect([...box.querySelectorAll("button")].find((b) => b.textContent === "Add")!.disabled).toBe(true);
  expect(sent).toEqual([]);

  await press("Undo");
  expect(there()).toBe(true);
  await wait(6_000);
  expect(sent).toEqual([]);
  await act(async () => button(remove).click());
  await wait(6_000);
  expect(sent).toEqual([["/machines/accounts/paid", { folder: "~/.claude-api", delete: true }]]);
});

test("another computer connects with the command kamar gives for its name", async () => {
  await show(<pages.SettingsPage page="computers" />);
  expect(says()).toContain("desk");
  await press("Connect");
  await write(field("Its name, such as laptop"), "laptop");
  await press("Make the command");
  expect(sent).toEqual([["/machines/join", { name: "laptop" }]]);
  expect(says()).toContain("curl -fsS https://kamar.example/join | sh");
});

const order = () =>
  [...document.querySelectorAll('section[aria-label="Order and repositories"] button[aria-label$=" up"]')].map((b) => b.getAttribute("aria-label")!.split(" ")[1]);
const check = (name: string) => [...document.querySelectorAll("label")].find((l) => l.textContent === name)!.querySelector("input")!;

test("the computers change places as one is moved, and go back when kamar does not take it", async () => {
  await show(<pages.SettingsPage page="computers" />);
  expect(order()).toEqual(["desk", "Server"]);
  await act(async () => button("Move desk down").click());
  expect(order()).toEqual(["Server", "desk"]);
  await wait(3_000);
  expect(sent).toEqual([["/machines/order", { names: ["server", "desk"] }]]);
  expect(order()).toEqual(["Server", "desk"]);
  refuses = () => true;
  await press("Move Server down");
  await wait(200);
  expect(order()).toEqual(["Server", "desk"]);
  expect(says()).toContain("bad gateway");
});

test("each computer takes the repositories chosen for it, and the server those of any computer once told", async () => {
  await show(<pages.SettingsPage page="computers" />);
  const open = async (n: number) => {
    await act(async () => [...document.querySelectorAll<HTMLButtonElement>("button[aria-expanded]")].filter((b) => /Repositories|Close/.test(b.textContent!))[n].click());
  };
  await open(0);
  expect(check("Every repository, also those you add later").checked).toBe(true);
  await act(async () => check("web").click());
  expect(check("web").checked).toBe(false);
  expect(check("api").checked).toBe(true);
  await wait(3_000);
  await open(0);
  await open(1);
  expect(check("Only its own tasks, and nothing of “any computer”, as it comes").checked).toBe(true);
  expect(check("api").checked).toBe(false);
  await act(async () => check("Every repository, also those you add later").click());
  expect(check("Only its own tasks, and nothing of “any computer”, as it comes").checked).toBe(false);
  await wait(500);
  expect(sent).toEqual([
    ["/machines/repos", { name: "desk", repos: ["/src/api"] }],
    ["/machines/repos", { name: "server", repos: null, any: true }],
  ]);
});

test("a mistake in kamar.yaml shows on every page, also on a repository's", async () => {
  problem = "line 3: mapping values are not allowed";
  for (const page of [<pages.SettingsPage page="computers" />, <pages.SettingsPage page="repos" repo="api" tab="deploy" />]) {
    await show(page);
    expect(document.querySelector('[role="alert"]')!.textContent).toContain(problem);
  }
});

test("another device leaves the list at once, with time to undo it", async () => {
  await show(<pages.SettingsPage page="devices" />);
  await press("Unpair");
  expect([...document.querySelectorAll('section[aria-label="Devices"] button')].map((b) => b.textContent)).toEqual(["Sign out here"]);
  expect(sent).toEqual([]);
  await press("Undo");
  expect([...document.querySelectorAll('section[aria-label="Devices"] button')].map((b) => b.textContent)).toEqual(["Sign out here", "Unpair"]);
  await wait(6_000);
  expect(sent).toEqual([]);
  await press("Unpair");
  await wait(6_000);
  expect(sent).toEqual([["/devices/d2/remove", {}]]);
});

test("signing out here waits for its time to undo", async () => {
  await show(<pages.SettingsPage page="devices" />);
  await press("Sign out here");
  await wait(2_000);
  expect(sent).toEqual([]);
  await press("Undo");
  await wait(6_000);
  expect(sent).toEqual([]);
});

test("the tabs of a repository keep what its agents, its checks and its releases are told", async () => {
  const keep = async (tab: string, label: string, text: string) => {
    await show(<pages.SettingsPage page="repos" repo="api" tab={tab} />);
    const box = document.querySelector<HTMLInputElement | HTMLTextAreaElement>(`[aria-label="${label}"]`)!;
    await act(async () => {
      box.focus();
      Object.getOwnPropertyDescriptor(Object.getPrototypeOf(box), "value")!.set!.call(box, text);
      box.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => box.blur());
    await wait(500);
    return sent.at(-1)![1];
  };
  expect((await keep("agents", "Worktree setup", "cp .env.example .env")).setup).toBe("cp .env.example .env");
  expect((await keep("quality", "Command", "go test ./internal/...")).gates).toEqual(["test=go test ./internal/..."]);
  expect((await keep("deploy", "Sections", "Steps to deploy")).release.sections).toEqual(["Steps to deploy"]);
});

test("the GitHub page works with the address kamar has", async () => {
  await show(<pages.SettingsPage page="github" />);
  const button = (text: string) => [...document.querySelectorAll("button")].find((b) => b.textContent === text)!;
  await act(async () => button("Change").click());
  const link = document.querySelector<HTMLAnchorElement>('form a[target="_blank"]')!;
  expect(link.href).toBe("https://github.example.com/settings/personal-access-tokens/new");
  const web = document.querySelector<HTMLInputElement>('input[value="https://github.example.com"]')!;
  expect(web).not.toBeNull();
});

test("a repository says where its issues come from, and hides its team of Linear when they come from GitHub", async () => {
  await show(<pages.SettingsPage page="repos" repo="api" />);
  const from = (label: string) =>
    [...document.querySelectorAll<HTMLButtonElement>('[aria-label="Where its issues come from"] [role="radio"]')].find((b) => b.textContent === label)!;
  const picked = (label: string) => from(label).getAttribute("aria-checked");
  expect(picked("Automatic")).toBe("true");
  expect(document.querySelector('[aria-label="Team (ENG)"]')).not.toBeNull();
  await act(async () => from("GitHub").click());
  expect(picked("GitHub")).toBe("true");
  expect(document.querySelector('[aria-label="Team (ENG)"]')).toBeNull();
  await wait(500);
  await act(async () => from("Automatic").click());
  await wait(500);
  expect(sent.map(([, b]) => b.issues)).toEqual(["github", ""]);
});

test("a device is called as the desktop app says", async () => {
  history.replaceState(null, "", "/?app=Desktop%20app");
  await show(<pages.PairPage onPaired={() => {}} />);
  expect(sent).toEqual([["/pair", { name: "Desktop app" }]]);
});

test("a device pairs once its code is approved", async () => {
  const onPaired = vi.fn();
  await show(<pages.PairPage onPaired={onPaired} />);
  expect(says()).toContain("ABCD-EFGH");
  await wait(3_000);
  expect(onPaired).not.toHaveBeenCalled();
  paired = true;
  await wait(2_000);
  expect(says()).toContain("Paired");
  await wait(1_000);
  expect(onPaired).toHaveBeenCalledOnce();
});
