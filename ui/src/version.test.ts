import { afterEach, beforeEach, expect, test, vi } from "vitest";

const said = vi.hoisted(() => [] as string[]);
vi.mock("./components/Toast", () => ({ toast: (text: string) => said.push(text) }));

// load takes the module afresh, as a page that loads again does, with the version the kamar that served it says.
async function load(built: string, build = "") {
  vi.resetModules();
  const meta = (name: string, content: string) => Object.assign(document.createElement("meta"), { name, content });
  document.head.replaceChildren(meta("kamar-version", built), meta("kamar-build", build));
  const v = await import("./version");
  return { ...v, reload: vi.spyOn(v.page, "reload").mockImplementation(() => {}), open: vi.spyOn(v.page, "open").mockImplementation(() => {}) };
}

// keeps gives the browser a service worker that says what it has kept when told to.
function keeps() {
  let say = (_: object) => {};
  const active = { postMessage: (_: unknown, [port]: MessagePort[]) => void (say = (now) => port.postMessage(now)) };
  const reg = { active, installing: null, waiting: null, update: vi.fn(async () => {}) };
  vi.stubGlobal("isSecureContext", true);
  Object.defineProperty(navigator, "serviceWorker", { configurable: true, value: { getRegistration: async () => reg } });
  stop.push(() => delete (navigator as { serviceWorker?: unknown }).serviceWorker);
  const settle = () => new Promise((done) => setTimeout(done, 20));
  return { reg, says: async (now: object) => (await settle(), say(now), await settle()) };
}

// writes is the user writing in a field.
function writes(el: HTMLElement, text: string) {
  if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) el.value = text;
  else el.textContent = text;
  el.dispatchEvent(new Event("input", { bubbles: true }));
}

function box(text: string) {
  const area = document.body.appendChild(document.createElement("textarea"));
  area.value = text;
  area.focus();
  return area;
}

const missing = () => {
  const e = new Event("vite:preloadError", { cancelable: true });
  window.dispatchEvent(e);
  return e.defaultPrevented;
};

let stop: (() => void)[] = [];
beforeEach(() => {
  said.length = 0;
  sessionStorage.clear();
});
afterEach(() => {
  stop.forEach((f) => f());
  stop = [];
  document.head.replaceChildren();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  document.body.replaceChildren();
});

test("a page of another version than kamar's loads again by itself, and only once for that version", async () => {
  const v = await load("v1");
  for (const server of ["v1", undefined, ""]) v.catchUp(server);
  expect(v.reload).not.toHaveBeenCalled();
  v.catchUp("v2");
  v.catchUp("v2");
  expect(v.reload).toHaveBeenCalledTimes(1);

  // Loaded again and still of the old version, as from a cache: it does not go round.
  const again = await load("v1");
  again.catchUp("v2");
  expect(again.reload).not.toHaveBeenCalled();
  again.catchUp("v3");
  expect(again.reload).toHaveBeenCalledTimes(1);
});

test("a page this device kept from another kamar loads again when the one that answers has no version", async () => {
  const v = await load("v1");
  v.catchUp("dev");
  expect(v.reload).toHaveBeenCalledTimes(1);
});

test("a page built without a version does not load again", async () => {
  const v = await load("");
  v.catchUp("v2");
  expect(v.reload).not.toHaveBeenCalled();
});

test("while the user writes, the page waits until they come back to it with nothing written", async () => {
  const v = await load("v1");
  const box = document.body.appendChild(document.createElement("div"));
  box.setAttribute("contenteditable", "true");
  box.tabIndex = 0;
  box.textContent = "Fix the cart";
  box.focus();
  v.catchUp("v2");
  expect(v.reload).not.toHaveBeenCalled();
  document.dispatchEvent(new Event("visibilitychange"));
  expect(v.reload).not.toHaveBeenCalled();

  box.textContent = "";
  document.dispatchEvent(new Event("visibilitychange"));
  expect(v.reload).toHaveBeenCalledTimes(1);
});

test("kamar's hello brings its version, which the page catches up with", async () => {
  const v = await load("v1");
  const streams: { onmessage?: (m: { data: string }) => void }[] = [];
  vi.stubGlobal(
    "EventSource",
    class {
      static readonly CLOSED = 2;
      onmessage?: (m: { data: string }) => void;
      constructor() {
        streams.push(this);
      }
      close() {}
    },
  );
  const { startLive } = await import("./data/api");
  startLive();
  streams[0].onmessage!({ data: JSON.stringify({ type: "hello", data: { version: "v1" } }) });
  expect(v.reload).not.toHaveBeenCalled();
  streams[0].onmessage!({ data: JSON.stringify({ type: "hello", data: { version: "v2" } }) });
  expect(v.reload).toHaveBeenCalledTimes(1);
});

test("a part of the app that does not load, as one of a build kamar no longer has, loads the page again once", async () => {
  const v = await load("v1");
  stop.push(v.reloadOnMissingFiles());
  expect(missing()).toBe(true);
  expect(v.reload).toHaveBeenCalledTimes(1);

  // Loaded again and still failing: the error goes on to the page, which says so, rather than going round.
  const again = await load("v1");
  stop.push(again.reloadOnMissingFiles());
  expect(missing()).toBe(false);
  expect(again.reload).not.toHaveBeenCalled();
});

test("a new version loads from this device once it has it whole, and once", async () => {
  const worker = keeps();
  const v = await load("v1");
  v.catchUp("v2");
  v.catchUp("v2");
  expect([v.open.mock.calls.length, v.reload.mock.calls.length]).toEqual([0, 0]);
  await worker.says({ version: "v2", build: "b2", whole: true });
  expect([v.open.mock.calls.length, v.reload.mock.calls.length]).toEqual([1, 0]);
  expect(worker.reg.update).toHaveBeenCalledTimes(1);
});

test("a new version that this device cannot keep loads from kamar", async () => {
  for (const now of [
    { version: "v2", build: "b2", whole: false },
    { version: "v1", build: "b1", whole: true },
  ]) {
    sessionStorage.clear();
    const worker = keeps();
    const v = await load("v1");
    v.catchUp("v2");
    await worker.says(now);
    expect([v.open.mock.calls.length, v.reload.mock.calls.length]).toEqual([0, 1]);
  }
});

test("what the user starts to write while the new version is kept is not lost, nor with the window hidden", async () => {
  const worker = keeps();
  vi.spyOn(document, "hidden", "get").mockReturnValue(true);
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
  const v = await load("v1");
  v.catchUp("v2");
  const area = box("Fix the c");
  await worker.says({ version: "v2", build: "b2", whole: true });
  document.dispatchEvent(new Event("visibilitychange"));
  expect(v.open).not.toHaveBeenCalled();
  area.value = "";
  document.dispatchEvent(new Event("visibilitychange"));
  document.dispatchEvent(new Event("visibilitychange"));
  expect(v.open).toHaveBeenCalledTimes(1);
});

test("a page of another build than the worker that took it over loads again once, also of the same version", async () => {
  const now = { version: "v1", build: "b2", whole: true };
  const same = await load("v1", "b2");
  same.catchUpBuild(now);
  expect(same.open).not.toHaveBeenCalled();
  const v = await load("v1", "b1");
  v.catchUpBuild(now);
  v.catchUpBuild(now);
  expect(v.open).toHaveBeenCalledTimes(1);
  const again = await load("v1", "b1");
  again.catchUpBuild(now);
  expect(again.open).not.toHaveBeenCalled();
});

test("an address asks for kamar's page and is left as it was", async () => {
  const v = await load("v1");
  for (const search of ["", "?work=owner/name/3&tab=a%20b", "?q=x+y"]) {
    const asks = v.withFresh(search);
    expect(new URLSearchParams(asks).get("kamar-fresh")).toBeTruthy();
    expect(v.withoutFresh(asks)).toBe(search);
    expect(v.withFresh(asks).match(/kamar-fresh/g)).toHaveLength(1);
    history.replaceState({ kept: 1 }, "", "/pulls" + asks + "#here");
    v.tidyAddress();
    expect([location.pathname + location.search + location.hash, history.state]).toEqual(["/pulls" + search + "#here", { kept: 1 }]);
  }
  expect(v.withoutFresh("?kamar-fresh=x&a=1")).toBe("?a=1");
  history.replaceState(null, "", "/");
});

test("the login in front of kamar is gone to once, and not round and round", async () => {
  const v = await load("v1");
  v.signIn();
  v.signIn();
  expect(v.reload).toHaveBeenCalledTimes(1);
  const now = vi.spyOn(Date, "now");
  const at = Date.now();
  const back = await load("v1");
  now.mockReturnValue(at + 10 * 60_000);
  back.signIn();
  expect(back.reload).not.toHaveBeenCalled();
});

test("a login that ends after kamar answered is gone to again, but not while the login lets only some things through", async () => {
  const v = await load("v1");
  const at = Date.now();
  const now = vi.spyOn(Date, "now").mockReturnValue(at);
  v.signIn();
  now.mockReturnValue(at + 1_000);
  v.letIn();
  v.signIn();
  expect(v.reload).toHaveBeenCalledTimes(1);
  now.mockReturnValue(at + 61_000);
  v.letIn();
  v.signIn();
  expect(v.reload).toHaveBeenCalledTimes(2);
});

test("the login in front of kamar is not gone to over what the user is writing", async () => {
  const v = await load("v1");
  const area = box("Fix the c");
  v.signIn();
  expect(v.reload).not.toHaveBeenCalled();
  area.value = "";
  v.signIn();
  expect(v.reload).toHaveBeenCalledTimes(1);
});

test("a login that ends the day after is gone to again when kamar only answered right after the last time", async () => {
  const v = await load("v1");
  const at = Date.now();
  const now = vi.spyOn(Date, "now").mockReturnValue(at);
  v.signIn();
  // The user signs in, looks for some seconds and leaves the window hidden, which asks for nothing.
  now.mockReturnValue(at + 5_000);
  const back = await load("v1");
  back.letIn();
  back.signIn();
  expect(back.reload).not.toHaveBeenCalled();
  now.mockReturnValue(at + 24 * 3_600_000);
  back.signIn();
  back.signIn();
  expect(back.reload).toHaveBeenCalledTimes(1);
});

for (const [what, tag] of [
  ["a box", "textarea"],
  ["a field", "input"],
  ["a message", "div"],
])
  test(`what was written in ${what} holds the page once the focus is elsewhere, until it is empty or gone`, async () => {
    const v = await load("v1");
    const [one, other] = [tag, tag].map((name) => document.body.appendChild(document.createElement(name)));
    if (tag === "div") [one, other].forEach((el) => el.setAttribute("contenteditable", "true"));
    writes(one, "Half a thought");
    writes(other, "Another");
    box("");
    v.signIn();
    v.catchUp("v2");
    expect(v.reload).not.toHaveBeenCalled();
    writes(one, "");
    v.signIn();
    expect(v.reload).not.toHaveBeenCalled();
    other.remove();
    v.signIn();
    expect(v.reload).toHaveBeenCalledTimes(1);
  });

test("what only looks for something, and what is kept as its field is left, hold the page with the focus alone", async () => {
  document.body.innerHTML = '<input type="search"><div role="search"><input></div><input role="combobox"><input data-passing="">';
  const v = await load("v1");
  const all = [...document.querySelectorAll("input")];
  all.forEach((el) => writes(el, "coupons"));
  for (const el of all) {
    el.focus();
    v.signIn();
  }
  expect(v.reload).not.toHaveBeenCalled();
  all.at(-1)!.blur();
  v.signIn();
  expect(v.reload).toHaveBeenCalledTimes(1);
});

test("the page waits for what the user sent to get to kamar", async () => {
  const v = await load("v1");
  const [one, other] = [v.hold(), v.hold()];
  one();
  one();
  v.signIn();
  expect(v.reload).not.toHaveBeenCalled();
  other();
  v.signIn();
  expect(v.reload).toHaveBeenCalledTimes(1);
});

// moment is what what waits takes to go, once nothing holds the page.
const moment = () => new Promise((done) => setTimeout(done, 150));

test("a new version that comes while something is sent loads once it is over, with nothing said of writing", async () => {
  const v = await load("v1");
  const over = v.hold();
  v.catchUp("v2");
  over();
  // The next step of the same action.
  const next = v.hold();
  await moment();
  expect(v.reload).not.toHaveBeenCalled();
  next();
  await moment();
  expect(v.reload).toHaveBeenCalledTimes(1);
  v.hold()();
  await moment();
  expect(v.reload).toHaveBeenCalledTimes(1);
  expect(said).toEqual([]);
});

test("a new version that comes while something is sent waits for what kamar did not take, back in its field", async () => {
  const v = await load("v1");
  const area = box("");
  writes(area, "Fix the cart");
  const over = v.hold();
  v.catchUp("v2");
  writes(area, "");
  over();
  area.value = "Fix the cart";
  await moment();
  expect(v.reload).not.toHaveBeenCalled();
  expect(said).toHaveLength(1);
  area.value = "";
  document.dispatchEvent(new Event("visibilitychange"));
  expect(v.reload).toHaveBeenCalledTimes(1);
});

test("of all that waits for the page to be free, only the first that goes does", async () => {
  const v = await load("v1");
  const went: string[] = [];
  const goes = (name: string, does: boolean) => () => (went.push(name), does);
  const stop = v.whenFreed(goes("gone", true));
  stop();
  v.whenFreed(goes("not now", false));
  v.whenFreed(goes("one", true));
  v.whenFreed(goes("other", true));
  v.hold()();
  await moment();
  expect(went).toEqual(["not now", "one"]);
});
