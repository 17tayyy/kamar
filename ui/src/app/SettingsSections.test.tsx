import { afterEach, beforeAll, beforeEach, expect, test, vi } from "vitest";
import type { SettingsData } from "~/data/settingsWindow";
import type { Alert } from "~/data/work";
import { endTimers } from "./endTimers";
import { settingsDouble } from "./settingsDouble";

type Root = import("react-dom/client").Root;

const frame = { projects: [], waiting: 0, pulls: 0, computers: [], accounts: [] };
const board = { ideas: [], issues: [], working: [], waiting: [], ended: [], projects: [] };
const web = "https://git.example.com";

let asked: string[] = [];
let sent: [string, Record<string, unknown>][] = [];
let now: SettingsData;
let refuses: Record<string, { status: number; body: unknown }> = {};
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

endTimers();
// The app is read once before the tests: on a busy computer that alone could use up the first one's time, and what it left half open failed the rest.
beforeAll(() => import("~/App"), 60_000);
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  [asked, sent, refuses] = [[], [], {}];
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
      const body = JSON.parse(String(init.body)) as Record<string, unknown>;
      sent.push([path, body]);
      if (refuses[path]) return Response.json(refuses[path].body, { status: refuses[path].status });
      if (path === "/settings/one") {
        const { withValue } = await import("~/data/settingsWindow");
        now = withValue(now, String(body.key), body.value);
      }
      return Response.json(path === "/github/connect" ? { url: "#to-github" } : {});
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
  delete (navigator as { serviceWorker?: unknown }).serviceWorker;
});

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
const click = async (selector: string) => {
  const el = $(selector);
  expect(el, selector).not.toBeNull();
  await act(async () => el!.click());
  await settle(10);
};
const row = (id: string) => `[data-row="${id}"]`;
const type = (selector: string, words: string) =>
  act(async () => {
    const el = $<HTMLInputElement>(selector)!;
    el.focus();
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(el, words);
    el.dispatchEvent(new Event("input", { bubbles: true }));
  });
const leave = () => act(async () => (document.activeElement as HTMLElement).blur());
const toasts = () => $('[aria-live="polite"]')?.textContent ?? "";
const undo = () =>
  act(async () =>
    all('[aria-live="polite"] button')
      .find((b) => b.textContent!.includes("Undo"))!
      .click(),
  );
const at = () => location.pathname + location.search + location.hash;
const said = (path: string) => sent.filter(([p]) => p === path).map(([, body]) => body);
const onDevice = () => JSON.stringify({ ...localStorage });
const isOn = (id: string) => $(`${row(id)} [role="switch"]`)!.getAttribute("aria-checked");

// aBrowser is one that takes notifications as each of them does.
function aBrowser({ secure = true, push = true, permission = "default", has = true, agent = "", subscribed = false } = {}) {
  vi.stubGlobal("isSecureContext", secure);
  let sub: object | null = null;
  const made = {
    endpoint: "https://push.example.com/1",
    options: {},
    toJSON: () => ({ endpoint: "https://push.example.com/1", keys: { p256dh: "k", auth: "a" } }),
    unsubscribe: async () => ((sub = null), true),
  };
  if (subscribed) sub = made;
  const shown = vi.fn();
  if (has) vi.stubGlobal("Notification", Object.assign(shown, { permission, requestPermission: async () => "granted" }));
  if (push) {
    vi.stubGlobal("PushManager", class {});
    const reg = { scope: location.origin + "/", pushManager: { getSubscription: async () => sub, subscribe: async () => (sub = made) } };
    Object.defineProperty(navigator, "serviceWorker", { configurable: true, value: { getRegistrations: async () => [reg], register: async () => reg, addEventListener() {} } });
  }
  if (agent) vi.spyOn(navigator, "userAgent", "get").mockReturnValue(agent);
  return shown;
}
const mine = { endpoint: "https://push.example.com/1", service: "push.example.com" };

test.each<[string, Parameters<typeof aBrowser>[0] | undefined, string, string[]]>([
  ["push", { subscribed: true, permission: "granted" }, "Through push.example.com", ["try", "off"]],
  ["open", { push: false, permission: "granted" }, "only arrive while kamar is open", ["try", "off"]],
  ["off", {}, "Turn them on", ["on"]],
  ["offOpen", { push: false }, "will only arrive while kamar is open", ["on"]],
  ["blocked", { permission: "denied" }, "allow them for this page", []],
  ["insecure", { secure: false, permission: "denied" }, "https://", []],
  ["install", { has: false, agent: "Mozilla/5.0 (iPhone; CPU iPhone OS 26_0)" }, "Add to Home Screen", []],
  ["none", { has: false }, "open kamar in another", []],
  ["noKeys", {}, "could not make the keys", []],
])("this device says that it is %s with its notifications, and what can be done", async (taking, browser, words, can) => {
  aBrowser(browser);
  if (taking === "push") now.notices.push.subscriptions = [mine];
  if (taking === "open") localStorage.setItem("kamar.notify.open", "1");
  if (taking === "noKeys") now.notices.push = { ready: false, subscriptions: [] };
  await open("/?settings=notices");
  expect($("[data-taking]")!.dataset.taking).toBe(taking);
  expect($(row("device"))!.textContent).toContain(words);
  expect(all(`${row("device")} [data-do]`).map((b) => b.dataset.do)).toEqual(can);
});

test("notifications are turned on by a press, tried and turned off, and one that fails says why", async () => {
  aBrowser();
  await open("/?settings=notices");
  await click(`${row("device")} [data-do=on]`);
  expect(said("/push/subscribe")).toHaveLength(1);
  // It says so before kamar's next answer has it.
  expect($("[data-taking]")!.dataset.taking).toBe("push");
  await click(`${row("device")} [data-do=try]`);
  expect(said("/push/test")).toHaveLength(1);
  refuses["/push/test"] = { status: 502, body: { error: "the push service said no" } };
  await click(`${row("device")} [data-do=try]`);
  expect(toasts()).toContain("the push service said no");
  await click(`${row("device")} [data-do=off]`);
  expect(said("/push/unsubscribe")).toHaveLength(1);
  expect($("[data-taking]")!.dataset.taking).toBe("off");
});

test("where they only come with kamar open, one is tried on the device itself", async () => {
  const shown = aBrowser({ push: false, permission: "granted" });
  localStorage.setItem("kamar.notify.open", "1");
  await open("/?settings=notices");
  await click(`${row("device")} [data-do=try]`);
  expect([shown.mock.calls.length, said("/push/test").length]).toEqual([1, 0]);
});

test("six types go at once, two switches in a row are both kept, and one kamar refuses goes back", async () => {
  await open("/?settings=notices");
  const types = ["serious", "question", "secret", "pull", "failed", "report"].map((k) => "notify-on-" + k);
  expect(all("[data-row]").map((r) => r.dataset.row)).toEqual(["device", ...types, "notify-summary", "looking"]);
  await act(async () => {
    $(`${row("notify-on-pull")} [role="switch"]`)!.click();
    $(`${row("notify-on-report")} [role="switch"]`)!.click();
  });
  await settle(30);
  expect(said("/settings/one")).toEqual([
    { key: "notify.on.pull", value: false },
    { key: "notify.on.report", value: false },
  ]);
  expect(types.map(isOn)).toEqual(["true", "true", "true", "false", "true", "false"]);
  refuses["/settings/one"] = { status: 400, body: { error: "no", code: "file" } };
  await click(`${row("notify-on-failed")} [role="switch"]`);
  await settle(20);
  expect(isOn("notify-on-failed")).toBe("true");
  expect(toasts()).toContain("kamar.yaml has a mistake");
});

test("the morning summary is turned on with an hour, which it keeps when it is turned off", async () => {
  await open("/?settings=notices");
  const summary = row("notify-summary");
  expect($(summary)!.textContent).toContain("Morning summary");
  expect($(`${summary} input`)).toBeNull();
  await click(`${summary} [role="switch"]`);
  await type(`${summary} input`, "08:15");
  await leave();
  await settle(20);
  await click(`${summary} [role="switch"]`);
  await click(`${summary} [role="switch"]`);
  expect(said("/settings/one").map((b) => b.value)).toEqual(["09:00", "08:15", "off", "08:15"]);
});

test("the webhook says its server and whether it signs, and nothing written in it stays on the device", async () => {
  await open("/?settings=notices");
  await click("[data-fold]");
  await click(`${row("notify-webhook-url")} [data-do=write]`);
  await type(`${row("notify-webhook-url")} input`, "https://hooks.example.com/services/hush");
  await click(`${row("notify-webhook-url")} [data-save]`);
  await settle(30);
  expect($(row("notify-webhook-url"))!.textContent).toContain("hooks.example.com");
  refuses["/settings/one"] = { status: 500, body: { error: "no room" } };
  await click(`${row("notify-webhook-secret")} [data-do=write]`);
  await type(`${row("notify-webhook-secret")} input`, "hush-too");
  await click(`${row("notify-webhook-secret")} [data-save]`);
  // It stays in its field to try again, and nowhere else.
  expect($<HTMLInputElement>(`${row("notify-webhook-secret")} input`)!.value).toBe("hush-too");
  expect(document.body.textContent).not.toContain("hush");
  expect(onDevice()).toContain("hooks.example.com");
  expect(onDevice()).not.toContain("hush");
});

test("the webhook and its secret are removed with a way back", async () => {
  const set = (key: string, value: unknown) =>
    Object.assign(
      now.notices.settings.find((s) => s.key === key)!,
      { value, changed: true },
    );
  set("notify.webhook.url", "hooks.example.com");
  set("notify.webhook.secret", true);
  const [url, secret] = [row("notify-webhook-url"), row("notify-webhook-secret")];
  await open("/?settings=notices");
  await click("[data-fold]");
  await click(url + " [data-do=remove]");
  // The secret goes with the address, and the notice says so.
  expect(toasts()).toContain("The webhook and its secret will be removed");
  expect($(url + " [data-do=remove]")).toBeNull();
  expect($(secret + " [data-do=remove]")).toBeNull();
  await undo();
  expect($(url)!.textContent).toContain("hooks.example.com");
  expect($(secret + " [data-do=remove]")).not.toBeNull();
  await click(secret + " [data-do=remove]");
  expect(toasts()).toContain("The webhook's secret will be removed");
  await settle(5_200);
  // Only the secret went, and not the address that was undone.
  expect(said("/settings/one")).toEqual([{ key: "notify.webhook.secret", value: "" }]);
  expect($(url)!.textContent).toContain("hooks.example.com");
  now.notices.settings.find((s) => s.key === "notify.webhook.secret")!.value = false;
  await click(url + " [data-do=remove]");
  expect(toasts()).toContain("The webhook will be removed");
  await settle(5_200);
  expect(said("/settings/one").slice(1)).toEqual([{ key: "notify.webhook.url", value: "" }]);
}, 20_000);

test("another address written while the webhook goes takes its place without the old secret, and one refused leaves it going", async () => {
  for (const [key, value] of [
    ["notify.webhook.url", "hooks.example.com"],
    ["notify.webhook.secret", true],
  ])
    now.notices.settings.find((s) => s.key === key)!.value = value;
  const [url, secret] = [row("notify-webhook-url"), row("notify-webhook-secret")];
  await open("/?settings=notices");
  await click("[data-fold]");
  await click(url + " [data-do=remove]");
  await click(url + " [data-do=write]");
  await type(url + " input", "http://other.example.com/hush");
  refuses["/settings/one"] = { status: 400, body: { error: "no https", code: "form", data: { form: "address" } } };
  await settle(400);
  expect(toasts()).toContain("will be removed");
  await click(url + " [data-save]");
  // Refused, what was written is still there, and so is the notice, whose time starts again.
  expect($<HTMLInputElement>(url + " input")!.value).toBe("http://other.example.com/hush");
  expect(toasts()).toContain("The webhook and its secret will be removed");
  expect($(secret + " [data-do=remove]")).toBeNull();
  refuses = {};
  await type(url + " input", "https://other.example.com/hush");
  await click(url + " [data-save]");
  await settle(5_200);
  expect(said("/settings/one").slice(1)).toEqual([
    { key: "notify.webhook.url", value: "https://other.example.com/hush" },
    { key: "notify.webhook.secret", value: "" },
  ]);
  expect($(url)!.textContent).toContain("other.example.com");
  expect($(secret + " [data-do=remove]")).toBeNull();
}, 15_000);

test("of two addresses written while the webhook goes, the one taken stays and the old secret goes once", async () => {
  for (const [key, value] of [
    ["notify.webhook.url", "hooks.example.com"],
    ["notify.webhook.secret", true],
  ])
    now.notices.settings.find((s) => s.key === key)!.value = value;
  const url = row("notify-webhook-url");
  await open("/?settings=notices");
  await click("[data-fold]");
  const give: (() => void)[] = [];
  const came: unknown[] = [];
  const answers = fetch;
  vi.stubGlobal("fetch", async (address: string, init?: RequestInit) => {
    const body = init?.method === "POST" && address.endsWith("/settings/one") && JSON.parse(String(init.body));
    if (!body) return answers(address, init);
    came.push(body);
    await new Promise<void>((done) => give.push(done));
    return body.value === "https://bad.example.com" ? Response.json({ error: "no" }, { status: 400 }) : answers(address, init);
  });
  const write = async (address: string) => {
    await click(url + " [data-do=write]");
    await type(url + " input", address);
    await click(url + " [data-save]");
  };
  await click(url + " [data-do=remove]");
  await write("https://bad.example.com");
  await act(async () =>
    all(url + " button")
      .find((b) => b.textContent === "Cancel")!
      .click(),
  );
  await write("https://other.example.com");
  for (let n = 0; n < 3; n++) {
    await act(async () => give[n]());
    await settle(20);
  }
  await settle(5_200);
  expect(came).toEqual([
    { key: "notify.webhook.url", value: "https://bad.example.com" },
    { key: "notify.webhook.url", value: "https://other.example.com" },
    { key: "notify.webhook.secret", value: "" },
  ]);
  expect($(url)!.textContent).toContain("other.example.com");
}, 15_000);

test("devices are this one and the others, without the computers, and one is removed with a way back", async () => {
  await open("/?settings=devices");
  expect($(row("device-d1"))!.textContent).toContain("In use now");
  expect($(row("device-d2"))!.textContent).toContain("it gets the notifications");
  expect(all('[data-row^="device-"]')).toHaveLength(2);
  expect($(row("device-d1") + " [data-do=leave]")).not.toBeNull();
  await click(row("device-d2") + " [data-do=remove]");
  expect($(row("device-d2"))).toBeNull();
  await undo();
  expect($(row("device-d2"))).not.toBeNull();
  expect(sent).toEqual([]);
  const copied = vi.fn(async () => {});
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: copied } });
  await click("[data-do=copy]");
  expect(copied).toHaveBeenCalledWith(location.origin + "/");
  delete (navigator as { clipboard?: unknown }).clipboard;
  await click("[data-do=copy]");
  expect(toasts()).toContain("copy it by hand");
});

test("signing out here waits for its time to undo", async () => {
  await open("/?settings=devices");
  await click(row("device-d1") + " [data-do=leave]");
  expect(toasts()).toContain("This device will stop being paired");
  await undo();
  await settle(5_200);
  expect(sent).toEqual([]);
}, 15_000);

test("what is removed goes once there is no undoing it, and comes back when kamar refuses", async () => {
  now.connections.linear = { state: "saved", who: "Ada" };
  now.devices.devices.push({ id: "d3", name: "Tablet", paired: "2026-10-01T10:00:00Z", seen: "2026-10-04T10:00:00Z", this: false, notified: false });
  refuses["/devices/d3/remove"] = { status: 500, body: { error: "it would not go" } };
  await open("/?settings=devices");
  await click(row("device-d2") + " [data-do=remove]");
  await click(row("device-d3") + " [data-do=remove]");
  await click('[data-section="connections"]');
  await click("[data-connection=linear]");
  expect($(row("key-linear"))!.textContent).toContain("as Ada");
  await click(row("key-linear") + " [data-do=remove]");
  expect(toasts()).toContain("The Linear key will be removed");
  expect($(row("key-linear"))!.textContent).toContain("Not connected");
  await click("[data-back]");
  await click("[data-connection=errors]");
  await click(row("tracker-production") + " [data-do=remove]");
  expect($("[data-none]")).not.toBeNull();
  now.devices.devices.splice(1, 1);
  await settle(5_200);
  expect(sent).toEqual([
    ["/devices/d2/remove", {}],
    ["/devices/d3/remove", {}],
    ["/settings/keys", { name: "linear", remove: true }],
    ["/settings/tracker", { was: "production", remove: true }],
  ]);
  expect(toasts()).toContain("it would not go");
  await click('[data-section="devices"]');
  expect($(row("device-d3"))).not.toBeNull();
}, 15_000);

test("with nothing but this device and nothing connected, each says so", async () => {
  now.devices = { devices: [now.devices.devices[0]] };
  now.connections.github = { web, connected: false, accounts: null, keys: [], held: false };
  now.connections.trackers = [];
  await open("/?settings=devices");
  expect($("[data-says=alone]")).not.toBeNull();
  await click('[data-section="connections"]');
  expect(all("[data-connection] [data-mark]").map((m) => m.textContent)).toEqual(["Not connected", "Not connected", "None"]);
  await click("[data-connection=errors]");
  expect($("[data-none]")!.textContent).toBe("No error trackers yet.");
});

test("a window kamar does not answer says why in each of the three", async () => {
  vi.stubGlobal("fetch", async (url: string) =>
    url.includes("/settings/window")
      ? Response.json({ error: "the store is closed" }, { status: 500 })
      : Response.json(url.includes("/frame") ? frame : url.includes("/board") ? board : {}),
  );
  for (const section of ["notices", "devices", "connections/github"]) {
    localStorage.removeItem("kamar.kept:/settings/window");
    await open("/?settings=" + section);
    expect($("[data-settings]")!.textContent, section).toContain("the store is closed");
  }
});

test("a connection opens inside, and its arrow and Back go to all of them", async () => {
  await open("/pulls?settings=connections");
  for (const back of [() => click("[data-back]"), () => act(async () => history.back())]) {
    await click("[data-connection=github]");
    expect([at(), $("[data-settings] h1")!.textContent]).toEqual(["/pulls?settings=connections/github", "GitHub"]);
    await back();
    await settle(30);
    expect([at(), $("[data-settings] h1")!.textContent]).toEqual(["/pulls?settings=connections", "Connections"]);
  }
  await click("[data-connection=linear]");
  await click("[data-close]");
  await settle(30);
  expect(at()).toBe("/pulls");
  // Opened by its address there is nothing to go back to: the arrow leads there too.
  await open("/pulls?settings=connections/linear");
  await click("[data-back]");
  expect(at()).toBe("/pulls?settings=connections");
  expect(asked.filter((p) => p.startsWith("/settings") || p.startsWith("/devices") || p.startsWith("/push") || p === "/github").every((p) => p === "/settings/window")).toBe(true);
});

test("a project leads to its connection over the page, whose arrow goes to the connections and not to the projects", async () => {
  now.projects.projects[0].repos[0].issues = "linear";
  await open("/pulls?settings=projects");
  await click('[data-open-project="shop"]');
  await click('[data-says="missing"] a');
  expect([at(), $("[data-settings] h1")!.textContent]).toEqual(["/pulls?settings=connections/linear", "Linear"]);
  await click("[data-back]");
  await settle(30);
  expect([at(), $("[data-settings] h1")!.textContent]).toEqual(["/pulls?settings=connections", "Connections"]);
  await click("[data-connection=errors]");
  await click('[data-section="projects"]');
  await click('[data-open-project="shop"]');
  await click("[data-back]");
  await settle(30);
  expect(at()).toBe("/pulls?settings=projects");
  await click("[data-close]");
  await settle(30);
  expect(at()).toBe("/pulls");
});

test("GitHub says how it is, whose each key is and why its address is held", async () => {
  await open("/?settings=connections/github");
  expect($(row("key-github-acme"))!.textContent).toContain("as octocat");
  expect($(row("key-github-acme") + " [data-mark]")!.textContent).toBe("Connected");
  expect($(row("github") + " [data-mark]")!.textContent).toBe("Not connected");
  await click("[data-fold]");
  // Neither address can be changed with a key kept, and each says why before anything is written in it.
  for (const id of ["github-web", "github-api"]) {
    expect($(row(id) + " [data-says=held]")!.textContent, id).toContain("cannot be changed");
    expect($(row(id) + " [inert] input"), id).not.toBeNull();
  }
  expect(all("[data-row]").map((r) => r.dataset.row)).toEqual([
    "github",
    "key-github-acme",
    "key-new",
    "github-label",
    "github-every",
    "github_token_notice",
    "github-web",
    "github-api",
  ]);
  now.connections.github = { web, connected: true, login: "octocat", accounts: null, keys: [{ name: "github", state: "unknown" }], held: true };
  await open("/?settings=connections/github");
  expect($(row("github"))!.textContent).toContain("not known yet on which accounts");
  expect($(row("key-github"))!.textContent).toContain("asking whose it is");
  await click(row("github") + " [data-do=disconnect]");
  expect($(row("github"))!.textContent).toContain("Connect GitHub");
  await undo();
  expect($(row("github"))!.textContent).toContain("Connected as octocat");
});

test("connecting GitHub leaves with the address of the window, and says how it went as it comes back", async () => {
  await open("/tasks?filter=report&settings=connections/github");
  await click(row("github") + " [data-do=connect]");
  expect(said("/github/connect")).toEqual([{ origin: location.origin, back: "/tasks?filter=report&settings=connections/github" }]);

  now.connections.github = { web, connected: true, login: "octocat", accounts: ["octocat", "acme"], keys: [], held: true };
  await open("/tasks?filter=report&settings=connections/github&github=connected");
  await settle(20);
  expect(at()).toBe("/tasks?filter=report&settings=connections/github");
  expect(toasts()).toContain("GitHub connected");
  expect($(row("github"))!.textContent).toContain("on octocat, acme");
  await click("[data-close]");
  await settle(30);
  expect(at()).toBe("/tasks?filter=report");

  now.connections.github = { web, connected: false, accounts: null, keys: [], held: false };
  for (const address of ["/tasks?settings=connections/github&github=failed", "/settings/github?github=connected"]) {
    await open(address);
    await settle(20);
    expect(at()).toMatch(/\?settings=connections\/github$/);
    expect(toasts()).toContain("GitHub was not connected");
  }
});

test("a key is saved for its owner, and one that does not work stays in its field and nowhere else", async () => {
  await open("/?settings=connections/github");
  await click(row("key-new") + " [data-do=add-key]");
  await type('[aria-label^="Organization"]', "Globex");
  expect($(row("key-new") + " a")!.getAttribute("href")).toBe(web + "/settings/personal-access-tokens/new");
  await type('[aria-label="Key of GitHub"]', "hush-key");
  refuses["/settings/keys"] = { status: 400, body: { error: "the key did not work: 401" } };
  await click(row("key-new") + " [data-save]");
  expect(toasts()).toContain("the key did not work");
  expect($<HTMLInputElement>('[aria-label="Key of GitHub"]')!.value).toBe("hush-key");
  expect(onDevice()).not.toContain("hush");
  refuses = {};
  await click(row("key-new") + " [data-save]");
  expect(said("/settings/keys")[1]).toEqual({ name: "github:globex", key: "hush-key" });
  expect($(row("key-new") + " form")).toBeNull();
  expect(toasts()).toContain("GitHub · globex key saved");

  await open("/?settings=connections/linear");
  await click(row("key-linear") + " [data-do=write]");
  expect($(row("key-linear") + " form a")!.textContent).toContain("Create one in Linear");
  await type(row("key-linear") + " input", "hush-linear");
  await click(row("key-linear") + " [data-save]");
  expect(said("/settings/keys")[2]).toEqual({ name: "linear", key: "hush-linear" });
  expect(toasts()).toContain("Linear key saved");
  expect(onDevice()).not.toContain("hush");
});

test("another key never takes the place of one there is, and starts by whose it is", async () => {
  const add = row("key-new");
  const key = '[aria-label="Key of GitHub"]';
  const enter = () => act(async () => $<HTMLFormElement>(add + " form")!.requestSubmit());
  now.connections.github.keys.push({ name: "github", state: "saved", who: "ada" });
  await open("/?settings=connections/github");
  await click(add + " [data-do=add-key]");
  expect(document.activeElement!.getAttribute("aria-label")).toBe("Organization");
  // Tab goes from whose it is to the key.
  expect(all(add + " input").map((i) => i.getAttribute("aria-label"))).toEqual(["Organization", "Key of GitHub"]);
  await type(key, "hush-key");
  expect($(add + " [data-says=there]")!.textContent).toContain("Yours is there already");
  await enter();
  await type('[aria-label="Organization"]', "Acme");
  expect($(add + " [data-says=there]")!.textContent).toContain("Acme has a key already");
  await enter();
  expect($<HTMLButtonElement>(add + " [data-save]")!.disabled).toBe(true);
  expect(sent).toEqual([]);
  await type('[aria-label="Organization"]', "globex");
  expect($(add + " [data-says=there]")).toBeNull();
  await enter();
  await settle(10);
  expect(said("/settings/keys")).toEqual([{ name: "github:globex", key: "hush-key" }]);

  // With none of the user's own, one with no owner is theirs. Written while the old one was on its way out, it stays.
  await click(row("key-github") + " [data-do=remove]");
  await click(add + " [data-do=add-key]");
  await type(key, "hush-mine");
  await enter();
  await settle(5_200);
  expect(said("/settings/keys").slice(1)).toEqual([{ name: "github", key: "hush-mine" }]);
}, 15_000);

test("a key on its way out waits while kamar checks the one in its place, and goes on its way when that one is refused", async () => {
  const add = row("key-new");
  now.connections.github.keys = [{ name: "github", state: "saved", who: "ada" }];
  await open("/?settings=connections/github");
  await click(row("key-github") + " [data-do=remove]");
  await click(add + " [data-do=add-key]");
  await type('[aria-label="Key of GitHub"]', "hush-bad");
  refuses["/settings/keys"] = { status: 400, body: { error: "the key did not work: 401" } };
  let answer = () => {};
  const answers = fetch;
  vi.stubGlobal("fetch", async (address: string, init?: RequestInit) => {
    if (address.endsWith("/settings/keys")) await new Promise<void>((done) => (answer = done));
    return answers(address, init);
  });
  await click(add + " [data-save]");
  // GitHub takes its time, longer than there is to undo: the old key neither goes meanwhile nor shows again.
  await settle(5_200);
  expect(sent).toEqual([]);
  expect($(row("key-github"))).toBeNull();
  expect($(add + " [data-says=there]")).toBeNull();
  await act(async () => answer());
  await settle(20);
  expect(toasts()).toContain("the key did not work");
  expect(toasts()).toContain("The GitHub key will be removed");
  expect($(add + " [data-says=there]")).toBeNull();
  expect($<HTMLButtonElement>(add + " [data-save]")!.disabled).toBe(false);
  // Undone, it is there again and says so; otherwise it goes, as was asked.
  await undo();
  expect($(row("key-github"))!.textContent).toContain("as ada");
  expect($(add + " [data-says=there]")!.textContent).toContain("Yours is there already");
  vi.stubGlobal("fetch", answers);
  await click(row("key-github") + " [data-do=remove]");
  await click(add + " [data-save]");
  refuses = {};
  await settle(5_200);
  expect(said("/settings/keys")).toEqual([
    { name: "github", key: "hush-bad" },
    { name: "github", key: "hush-bad" },
    { name: "github", remove: true },
  ]);
}, 20_000);

test("of two keys written while the old one goes, the first refused and the second taken, the second stays", async () => {
  const add = row("key-new");
  now.connections.github.keys = [{ name: "github", state: "saved", who: "ada" }];
  await open("/?settings=connections/github");
  // Each answer waits for the test to give it.
  const give: ((r: Response) => void)[] = [];
  const answers = fetch;
  vi.stubGlobal("fetch", (address: string, init?: RequestInit) => {
    if (!address.endsWith("/settings/keys")) return answers(address, init);
    sent.push(["/settings/keys", JSON.parse(String(init!.body))]);
    return new Promise<Response>((done) => give.push(done));
  });
  const write = async (key: string) => {
    await click(add + " [data-do=add-key]");
    await type('[aria-label="Key of GitHub"]', key);
    await click(add + " [data-save]");
  };
  const refused = () => Response.json({ error: "the key did not work: 401" }, { status: 400 });
  await click(row("key-github") + " [data-do=remove]");
  await write("hush-bad");
  await act(async () =>
    all(add + " button")
      .find((b) => b.textContent === "Cancel")!
      .click(),
  );
  await write("hush-good");
  await act(async () => give[0](refused()));
  await settle(20);
  expect(toasts()).toContain("the key did not work");
  // The second is still being checked: nothing goes meanwhile.
  await settle(5_200);
  expect(sent).toHaveLength(2);
  now.connections.github.keys = [{ name: "github", state: "saved", who: "grace" }];
  await act(async () => give[1](Response.json({})));
  await settle(5_200);
  expect(said("/settings/keys")).toEqual([
    { name: "github", key: "hush-bad" },
    { name: "github", key: "hush-good" },
  ]);
  expect($(row("key-github"))!.textContent).toContain("as grace");

  // One left while it was checked and taken later does not close the form opened since.
  await click(add + " [data-do=add-key]");
  await type('[aria-label="Organization"]', "globex");
  await type('[aria-label="Key of GitHub"]', "hush-globex");
  await click(add + " [data-save]");
  await act(async () =>
    all(add + " button")
      .find((b) => b.textContent === "Cancel")!
      .click(),
  );
  await click(add + " [data-do=add-key]");
  await type('[aria-label="Organization"]', "initech");
  await act(async () => give[2](Response.json({})));
  await settle(20);
  expect($<HTMLInputElement>(add + ' [aria-label="Organization"]')!.value).toBe("initech");
}, 20_000);

test("the row of GitHub is as the user's own key or, with keys only for owners, as one that works", async () => {
  const bad = { state: "saved", problem: "it expired" };
  const works = { state: "saved", who: "octocat" };
  const [acme, globex] = [
    { name: "github:acme", owner: "acme" },
    { name: "github:globex", owner: "globex" },
  ];
  for (const [keys, mark, says] of [
    [
      [
        { ...acme, ...bad },
        { ...globex, ...works },
      ],
      "good",
      "as octocat",
    ],
    [
      [
        { ...acme, ...bad },
        { ...globex, state: "unknown" },
      ],
      "bad",
      "it expired",
    ],
    [
      [
        { name: "github", ...bad },
        { ...acme, ...works },
      ],
      "bad",
      "it expired",
    ],
  ] as [SettingsData["connections"]["github"]["keys"], string, string][]) {
    now.connections.github.keys = keys;
    await open("/?settings=connections");
    expect($("[data-connection=github] [data-mark]")!.dataset.mark, says).toBe(mark);
    expect($("[data-connection=github]")!.textContent).toContain(says);
  }
  // Inside, each says how it is.
  await click("[data-connection=github]");
  expect(all("[data-row^=key-github] [data-mark]").map((m) => m.dataset.mark)).toEqual(["bad", "good"]);
});

test("a tracker is added and changed whole, says what a new name leaves, and what is wrong with it", async () => {
  await open("/?settings=connections/errors");
  await click("[data-do=add-tracker]");
  await type("[name=name]", "staging");
  await type("[name=url]", "https://staging.example.com");
  await type("[name=secret_name]", "the key itself");
  refuses["/settings/tracker"] = { status: 400, body: { error: "token", code: "tracker", data: { number: 2, field: "secret_name" } } };
  await click("[data-tracker-form] [data-save]");
  expect($("[data-tracker-form] [role=alert]")!.textContent).toContain("and not the key");
  expect($("[name=secret_name]")!.getAttribute("aria-invalid")).toBe("true");
  refuses = {};
  await type("[name=secret_name]", "STAGING_TOKEN");
  await click("[data-tracker-form] [data-save]");
  expect(said("/settings/tracker")[1]).toEqual({ was: "", tracker: { name: "staging", url: "https://staging.example.com", secret_name: "STAGING_TOKEN" } });
  expect($("[data-tracker-form]")).toBeNull();

  await click(row("tracker-production") + " [data-do=write]");
  expect($("[data-renamed]")).toBeNull();
  await type("[name=name]", "prod");
  expect($("[data-renamed]")!.textContent).toContain("New errors");
  await click("[data-tracker-form] [data-save]");
  expect(said("/settings/tracker")[2]).toEqual({ was: "production", tracker: { name: "prod", url: "https://errors.example.com", secret_name: "ERRORS_TOKEN" } });
});

test("a tracker whose guard stopped shows its alert, with what to do and a way to try again", async () => {
  const alert: Alert = {
    key: "guard:g1",
    kind: "guard",
    ref: "g1",
    name: "New errors",
    fix: "token",
    why: "401",
    times: 3,
    since: "2026-10-05T10:00:00Z",
    at: "2026-10-05T10:20:00Z",
  };
  now.connections.trackers[0].alerts = [alert];
  await open("/?settings=connections");
  expect($("[data-connection=errors] [data-mark]")!.dataset.mark).toBe("bad");
  await click("[data-connection=errors]");
  expect($("[data-alert=token]")!.textContent).toContain("make a new one in the tracker");
  await click("[data-alert] [data-do=again]");
  expect(sent).toHaveLength(1);
  // What the Inbox says of an alert leads to its place here.
  const { alertSays } = await import("~/work/notices");
  const { navigate } = await import("~/router");
  for (const [a, to] of [
    [{ ...alert, fix: "tracker" }, "/?settings=connections/errors"],
    [{ ...alert, fix: "search" }, "/?settings=connections/errors"],
    [{ ...alert, fix: "github" }, "/?settings=connections/github"],
    [{ ...alert, kind: "github_token", ref: "2026-10-09T10:00:00Z", fix: "renew" }, "/?settings=connections/github"],
  ] as [Alert, string][]) {
    await act(async () => navigate("/pulls"));
    await act(async () => navigate(alertSays(a).to));
    expect(at()).toBe(to);
  }
});

test("the devices say how to have kamar as an app where it is put by hand, and not inside the app nor on Windows", async () => {
  const chrome = "AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36";
  const mac = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) ";
  const safari = mac + "AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.6 Safari/605.1.15";
  const iphone = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.6 Mobile/15E148 Safari/604.1";
  const says = async (agent: string, standalone = false) => {
    vi.spyOn(navigator, "userAgent", "get").mockReturnValue(agent);
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: standalone && query.includes("standalone"), addEventListener() {}, removeEventListener() {} }));
    await open("/?settings=devices");
    return $('[data-add] [data-says="install"]')?.textContent;
  };
  expect(await says(safari)).toBe("To have kamar as an app on this Mac: File, Add to Dock.");
  for (const other of [mac + chrome, mac + chrome + " Edg/141.0.0.0", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:143.0) Gecko/20100101 Firefox/143.0"])
    expect(await says(other)).toBe("To have it as an app on this Mac, open it in Safari: File, Add to Dock.");
  expect(await says(iphone)).toBe("To have kamar as an app on this device: Share, Add to Home Screen.");
  for (const agent of [safari, iphone]) expect(await says(agent, true)).toBeUndefined();
  for (const agent of ["Mozilla/5.0 (Windows NT 10.0; Win64; x64) " + chrome, "Mozilla/5.0 (X11; Linux x86_64) " + chrome]) expect(await says(agent)).toBeUndefined();
});
