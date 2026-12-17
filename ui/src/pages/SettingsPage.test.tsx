import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { RepoSetting } from "~/data/work";

// kamar, as the settings see it, and what the pages sent it. refuses says which changes it does not take.
let repos: RepoSetting[];
let secrets: { name: string; updated: string }[];
let refuses: (path: string, body: any) => boolean;
let sent: [string, any][];
let paired: boolean;
let root: Root;
let pages: typeof import("./SettingsPage") & typeof import("./PairPage");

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
  projects: [{ name: "acme", author: "", repos: repos.map((r) => r.name) }],
  repos,
  machine: "",
  memory: "",
  ready_every: 10,
  oom_score_adj: 300,
  automerge: { protected: ["**/migrations/**"], lines: 400 },
  deps: [],
});

function answer(path: string, body?: any): unknown {
  const page = path.split("?")[0];
  if (body && refuses(path, body)) return 502;
  if (page === "/settings/repos/update") {
    repos = repos.map((r) => (r.source === body.source ? { ...r, ...body } : r));
    return settings();
  }
  if (page === "/settings") return settings();
  if (page === "/settings/options") {
    const words = { label: "Memory of the server's tasks", desc: "The most they take together" };
    return [{ key: "memory", page: "computers", en: words, es: words, default: "" }];
  }
  if (page === "/secrets" && body) {
    secrets = secrets.filter((s) => s.name !== body.name);
    if (!body.delete) secrets.push({ name: body.name, updated: "2030-03-04T09:00:00Z" });
    return { name: body.name };
  }
  if (page === "/secrets") return secrets;
  if (page === "/machines") return [{ name: "desk", slots: 2, online: true, worker: true, running: 1, waiting: 0 }];
  if (page === "/machines/server") return { memory: {} };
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
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    const body = init?.body ? JSON.parse(init.body as string) : undefined;
    if (body) sent.push([path, body]);
    const said = answer(path, body);
    return new Response(JSON.stringify(said === 502 ? { error: "bad gateway" } : said), { status: said === 502 ? 502 : 200 });
  });
  document.body.innerHTML = '<div id="root"></div>';
  pages = { ...(await import("./SettingsPage")), ...(await import("./PairPage")) };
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
  await act(async () => root.render(page));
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

test("a page that is not here yet opens in the web of today, also from the search", async () => {
  await show(<pages.SettingsPage page="computers" />);
  const to = (text: string) => [...document.querySelectorAll("nav a")].find((a) => a.textContent!.includes(text))!.getAttribute("href");
  expect(to("Linear")).toBe("/settings/linear");
  expect([to("Scheduled"), to("Guards")]).toEqual(["/schedules", "/guards"]);
  await write(field("Search settings"), "memory");
  expect(to("Memory of the server's tasks")).toBe("/settings/computers#opt-memory");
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
