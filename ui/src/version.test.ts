import { afterEach, beforeEach, expect, test, vi } from "vitest";

// load takes the module afresh, as a page that loads again does, with the version the kamar that served it says.
async function load(built: string) {
  vi.resetModules();
  document.head.replaceChildren(Object.assign(document.createElement("meta"), { name: "kamar-version", content: built }));
  const v = await import("./version");
  return { ...v, reload: vi.spyOn(v.page, "reload").mockImplementation(() => {}) };
}

const missing = () => {
  const e = new Event("vite:preloadError", { cancelable: true });
  window.dispatchEvent(e);
  return e.defaultPrevented;
};

let stop: (() => void)[] = [];
beforeEach(() => sessionStorage.clear());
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
  for (const server of ["v1", undefined, "", "dev"]) v.catchUp(server);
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
