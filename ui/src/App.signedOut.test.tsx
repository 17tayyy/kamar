import { afterEach, beforeEach, expect, test, vi } from "vitest";

// The login in front of kamar ends while the app is open, and nothing is asked for then: only kamar's events stop.
const frame = { projects: [], waiting: 0, pulls: 0, computers: [], accounts: [] };
const prs = { yours: [], others: [], bots: [], working: [], merged: [], recent: 0, repos: [], authors: [] };

class Stream {
  static readonly CLOSED = 2;
  static last: Stream;
  readyState = 1;
  onopen?: () => void;
  onerror?: () => void;
  constructor() {
    Stream.last = this;
    // As a browser does with a redirect to another site.
    if (login) queueMicrotask(() => this.lose());
    else queueMicrotask(() => this.onopen?.());
  }
  lose() {
    this.readyState = Stream.CLOSED;
    this.onerror?.();
  }
  close() {}
}

// A task that waits for an answer.
const asks = { id: "w1", state: "waiting", task: "Waiting list", asked: "Waiting list", repo: "acme/shop", source: "", created: "", can_go_on: true, question: "Who first?" };
const board = {
  ideas: [],
  issues: [],
  working: [],
  waiting: [{ repo: "acme/shop", project: "shop", machine: "", key: "task:w1", kind: "question", task: "w1", title: "Waiting list" }],
  ended: [],
  ended_yesterday: 0,
  github: { state: "ok" },
  linear: { state: "none" },
};
const answers: Record<string, unknown> = {
  "/frame": frame,
  "/prs": prs,
  "/board": board,
  "/history": { days: [] },
  "/work/w1": { task: asks },
  "/me": {},
  "/status": { running: [], waiting_for_user: [], ended_last_day: [], repos: [] },
};

let login = false;
let hidden = false;
let asked: string[] = [];
let told = 0;
let shut: () => Promise<void>;

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.useFakeTimers();
  localStorage.clear();
  sessionStorage.clear();
  [login, hidden, asked] = [false, false, []];
  vi.spyOn(document, "hidden", "get").mockImplementation(() => hidden);
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal("EventSource", Stream);
  vi.stubGlobal("fetch", async (url: string) => {
    if (url === "/api/presence") told++;
    if (login) return { type: "opaqueredirect", status: 0 };
    const path = url.replace("/api", "");
    asked.push(path);
    return Response.json(answers[path.split("?")[0]] ?? []);
  });
});
afterEach(async () => {
  await shut();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

// open loads the app afresh, as the browser does with a page.
async function open(isNew = true, at = "/pulls") {
  vi.resetModules();
  localStorage.setItem("kamar.app.new", isNew ? "on" : "");
  history.replaceState(null, "", at);
  const [{ act }, { createRoot }, { App }, { page }, { t }] = await Promise.all([
    import("react"),
    import("react-dom/client"),
    import("./App"),
    import("./version"),
    import("./i18n"),
  ]);
  const reload = vi.spyOn(page, "reload").mockImplementation(() => {});
  const box = document.body.appendChild(document.createElement("div"));
  const root = createRoot(box);
  const listened = vi.spyOn(document, "addEventListener");
  const settle = (ms = 30) => act(() => vi.advanceTimersByTimeAsync(ms));
  await act(async () => root.render(<App />));
  await settle(500);
  shut = async () => {
    await act(async () => root.unmount());
    box.remove();
    // The page left takes what it listened to with it.
    listened.mock.calls.forEach(([type, listener]) => document.removeEventListener(type, listener));
  };
  const comeBack = async () => {
    hidden = false;
    await act(async () => void document.dispatchEvent(new Event("visibilitychange")));
    await settle();
  };
  const press = () => act(async () => box.querySelector<HTMLElement>("[data-sign-in]")!.click());
  return { reload, box, settle, comeBack, press, t };
}

const ends = () => {
  login = true;
  Stream.last.lose();
};

for (const isNew of [true, false])
  test(`with the app ${isNew ? "" : "of before "}open and nothing touched, a login that ends is gone to once`, async () => {
    const { reload, settle, box, t } = await open(isNew);
    expect(box.textContent).not.toContain(t("live.signedOut"));
    ends();
    await settle();
    expect(reload).toHaveBeenCalledTimes(1);
    await settle(10 * 60_000);
    expect(reload).toHaveBeenCalledTimes(1);
  });

test("a window nobody looks at goes to the login once the user is back to it", async () => {
  const { reload, settle, comeBack } = await open();
  hidden = true;
  ends();
  await settle(60_000);
  expect(reload).not.toHaveBeenCalled();
  await comeBack();
  expect(reload).toHaveBeenCalledTimes(1);
});

test("back from the login without signing in, the app says so over what it kept and offers it, until kamar answers", async () => {
  const first = await open();
  ends();
  await first.settle();
  await shut();

  const { reload, settle, box, press, t } = await open();
  expect(box.querySelector('[data-frame="new"]')).not.toBeNull();
  expect(box.querySelector("[role=status]")!.textContent).toContain(t("live.signedOut"));
  await settle(10 * 60_000);
  expect(reload).not.toHaveBeenCalled();
  await press();
  expect(reload).toHaveBeenCalledTimes(1);

  // As when they sign in from another window.
  login = false;
  await settle(6_000);
  expect(box.textContent).not.toContain(t("live.signedOut"));
  expect(box.textContent).not.toContain(t("live.off"));
});

// Chrome holds a connection for each one the login redirects as its page goes, until nothing else reaches kamar.
test("once the login ended, kamar is not told whether the user looks until it answers again", async () => {
  const { settle } = await open();
  ends();
  await settle();
  told = 0;
  window.dispatchEvent(new Event("pagehide"));
  expect(told).toBe(0);
  login = false;
  window.dispatchEvent(Object.assign(new Event("pageshow"), { persisted: true }));
  await settle(6_000);
  window.dispatchEvent(new Event("pagehide"));
  expect(told).toBeGreaterThan(0);
});

test("a login that ends while the user writes waits for them, and says so", async () => {
  const { reload, settle, box, t } = await open();
  const area = document.body.appendChild(document.createElement("textarea"));
  area.value = "Half a thought";
  area.focus();
  ends();
  await settle(20_000);
  expect(reload).not.toHaveBeenCalled();
  expect(box.querySelector("[role=status]")!.textContent).toContain(t("live.signedOut"));
  area.remove();
  await settle(6_000);
  expect(reload).toHaveBeenCalledTimes(1);
});

test("events that stop with the login as it was only say that there is no connection", async () => {
  const { reload, settle, box, t } = await open();
  asked = [];
  Stream.last.lose();
  await settle(100);
  expect(asked).toContain("/me");
  expect(box.textContent).toContain(t("live.off"));
  await settle(6_000);
  expect(box.textContent).not.toContain(t("live.off"));
  expect(reload).not.toHaveBeenCalled();
});

// The page of a task that waits for an answer, and what the user does there.
const asking = "/?work=w1&in=waiting";
const field = () => document.querySelector<HTMLTextAreaElement>("[data-panel] textarea, aside textarea")!;
async function write(text: string) {
  const { act } = await import("react");
  field().focus();
  Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(field(), text);
  await act(async () => void field().dispatchEvent(new Event("input", { bubbles: true })));
}
async function answer() {
  const { act } = await import("react");
  await act(async () => document.querySelector<HTMLElement>('[data-deed="answer"]')!.click());
}

test("an answer sent is back in its box when the user goes to the login while it can be undone", async () => {
  const { reload, settle, press } = await open(true, asking);
  await write("Those with children");
  ends();
  await settle(1_000);
  await answer();
  await settle(2_000);
  await press();
  expect(reload).toHaveBeenCalledTimes(1);
  window.dispatchEvent(new Event("pagehide"));
  await shut();

  login = false;
  await open(true, asking);
  expect(field().value).toBe("Those with children");
});

test("a login found out to have ended by what the user sends, with kamar's events still coming, is gone to at once", async () => {
  const { reload, settle } = await open(true, asking);
  await write("Those with children");
  login = true;
  await answer();
  await settle(4_900);
  expect(reload).not.toHaveBeenCalled();
  await settle(400);
  expect(reload).toHaveBeenCalledTimes(1);
  window.dispatchEvent(new Event("pagehide"));
  await shut();

  login = false;
  await open(true, asking);
  expect(field().value).toBe("Those with children");
});

test("with kamar's events still coming, a login that ended is looked at until it is back, or the user is done writing", async () => {
  const { reload, settle, box, t } = await open(true, asking);
  const { api } = await import("./data/api");
  const { act } = await import("react");
  const finds = async () => {
    login = true;
    await act(() => api("/me").catch(() => {}));
    await settle(12_000);
    expect(box.textContent).toContain(t("live.signedOut"));
    expect(reload).not.toHaveBeenCalled();
  };
  await write("Half a thought");
  await finds();
  // As when they sign in from another window.
  login = false;
  await settle(6_000);
  expect(box.textContent).not.toContain(t("live.signedOut"));
  asked = [];
  await settle(60_000);
  expect(asked.filter((path) => path === "/me")).toEqual([]);

  await finds();
  await write("");
  await settle(6_000);
  expect(reload).toHaveBeenCalledTimes(1);
});

test("an answer half written is not lost when the login ends: not with the focus elsewhere, nor sent, nor on the way", async () => {
  const { reload, settle, box, t } = await open(true, asking);
  const { act } = await import("react");
  await write("Those with children");
  ends();
  await act(async () => field().blur());
  await settle(60_000);
  expect(reload).not.toHaveBeenCalled();
  expect(box.textContent).toContain(t("live.signedOut"));

  // Sent, only this page has it until its time to undo is over, and it does not get to kamar.
  await answer();
  await settle(4_500);
  expect(reload).not.toHaveBeenCalled();
  await settle(20_000);
  expect(reload).toHaveBeenCalledTimes(1);
  window.dispatchEvent(new Event("pagehide"));
  await shut();

  login = false;
  await open(true, asking);
  expect(field().value).toBe("Those with children");
});
