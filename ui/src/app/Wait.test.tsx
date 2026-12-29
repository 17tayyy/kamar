import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Board } from "~/data/board";
import type { TaskView } from "~/data/work";

type Root = import("react-dom/client").Root;

const computers = [{ name: "desk", slots: 3, running: 0, online: true }];
const frame = { projects: [{ name: "shop", repos: ["acme/shop"], running: 1 }], waiting: 1, pulls: 0, computers, accounts: [] };
const shop = { repo: "acme/shop", project: "shop", machine: "server" };
const board = (): Board => ({
  ideas: [],
  issues: [
    { ...shop, task: "i1", title: "Coupons", starts: "alone" },
    { ...shop, task: "i2", title: "Reading mode", issue: "SHO-4", starts: "after", after: [{ task: "i1", title: "Coupons" }] },
    { ...shop, title: "A search box", issue: "ABC-3", kind: "kamar", starts: "person" },
  ],
  working: [{ ...shop, task: "r1", title: "Search with typos", state: "running", phase: "work", additions: 0, deletions: 0 }],
  waiting: [{ ...shop, key: "scheduled:s1", kind: "scheduled", task: "s1", title: "Weekly look" }],
  ended: [{ ...shop, task: "e1", title: "Stock", kind: "failed", state: "failed", why: "It broke", ended: new Date().toISOString() }],
  ended_yesterday: 0,
  github: { state: "ok" },
  linear: { state: "none" },
});

let tasks: Record<string, TaskView>;
let sent: { path: string; body: unknown }[];
let refuse: string;
let took: object;
let held: Promise<void> | undefined;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;
let timers: { mock: { results: { value: unknown }[] }; mockRestore(): void };

const task = (id: string, state: string, more = {}) =>
  ({ id, state, task: "Job " + id, asked: "Job " + id, repo: "acme/shop", source: "", created: "", wants_pr: true, can_go_on: true, ...more }) as unknown as TaskView;

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  localStorage.setItem("kamar.board.view", "columns");
  [sent, refuse, took, held] = [[], "", { id: "n1" }, undefined];
  timers = vi.spyOn(window, "setTimeout");
  tasks = {
    i1: task("i1", "backlog", { task: "Coupons", asked: "Coupons\n\nThey expire in a month.", start: "auto" }),
    i2: task("i2", "backlog", { task: "Reading mode", asked: "Reading mode", issue: "SHO-4", start: "auto", after: ["i1"] }),
    s1: task("s1", "backlog", { task: "Weekly look", asked: "Weekly look", start: "ask" }),
    r1: task("r1", "running", { task: "Search with typos" }),
    e1: task("e1", "failed", { task: "Stock", can_go_on: false, why: "It broke" }),
    n1: task("n1", "queued", { task: "Stock" }),
  };
  const now = board();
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
      sent.push({ path, body: JSON.parse(String(init.body)) });
      await held;
      return refuse ? Response.json({ error: refuse }, { status: 409 }) : Response.json(took);
    }
    const id = path.split("/")[2];
    const answer = path.startsWith("/work/")
      ? tasks[id] && { task: tasks[id] }
      : /^\/tasks\/\w+$/.test(path)
        ? tasks[id]
        : { "/me": {}, "/frame": frame, "/board": now, "/machines": [] }[path];
    return answer ? Response.json(answer) : new Promise(() => {});
  });
});

afterEach(async () => {
  if (root) await act(async () => root!.unmount());
  root = undefined;
  // What waits for its time to be undone is not sent in the middle of another test.
  for (const { value } of timers.mock.results) clearTimeout(value as number);
  timers.mockRestore();
  box?.remove();
  vi.unstubAllGlobals();
});

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open(address = "/board") {
  history.replaceState(null, "", address);
  vi.resetModules();
  act = (await import("react")).act;
  const { createRoot } = await import("react-dom/client");
  const { NewShell } = await import("./NewShell");
  const { TooltipProvider } = await import("~/components/ui/tooltip");
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () =>
    root!.render(
      <TooltipProvider>
        <NewShell />
      </TooltipProvider>,
    ),
  );
  await settle(20);
}

const $ = (selector: string) => document.querySelector<HTMLElement>(selector);
const panel = () => $('[data-panel="work"]')!;
const card = (id: string) => $(`[data-card="${id}"]`);
// waits says whether one is in the inbox, which what has just left goes out of little by little.
const waits = (id: string) => !!card(id) && !card(id)!.closest("[data-out]");
const alerts = () => [...document.querySelectorAll('[role="alert"], [role="status"]')].map((a) => a.textContent).join(" ");
const click = async (el: Element | null | undefined) => {
  await act(async () => (el as HTMLElement).click());
  await settle();
};
const pick = async (name: string, value: string) => {
  await click($(`[data-picks="${name}"]`));
  await click($(`[data-pick="${value}"]`));
};
const write = async (text: string) => {
  await click($('[data-shown="What it has to do"]'));
  const field = panel().querySelector("textarea")!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(field, text);
    field.dispatchEvent(new Event("input", { bubbles: true }));
  });
  return field;
};
const save = async (field: HTMLElement) => {
  await act(async () => field.blur());
  await settle();
};
const hold = () => {
  let answer = () => {};
  held = new Promise((done) => (answer = done));
  return async () => {
    held = undefined;
    answer();
    await settle(10);
  };
};
const choose = async (id: string, does: string) => {
  await act(async () => void card(id)!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  await click($(`[data-does="${does}"]`));
};
// over has the time to undo go by, without waiting for it.
const over = async () => {
  const calls = (setTimeout as unknown as { mock: { calls: [() => void, number][] } }).mock.calls;
  const late = calls.filter(([, ms]) => ms === 5_000 || ms === 8_000).map(([run]) => run);
  await act(async () => void (await late[0]()));
  await settle(10);
};

test("the text of a work that waits is changed in its panel, and its card has it before kamar answers", async () => {
  await open("/board?work=i1");
  const answer = hold();
  await save(await write("Coupons that expire\n\nIn two months."));
  expect(sent).toEqual([{ path: "/tasks/i1/edit", body: { text: "Coupons that expire\n\nIn two months." } }]);
  expect(card("i1")?.textContent).toContain("Coupons that expire");
  expect(panel().textContent).toContain("In two months.");
  await answer();
});

test("how it starts, what it goes behind and its computer are changed in its panel, with an issue or not", async () => {
  await open("/board?work=i2");
  await pick("Computer", "desk");
  expect(sent.pop()).toEqual({ path: "/tasks/i2/machine", body: { machine: "desk", stop: false } });
  let answer = hold();
  await pick("Goes behind", "ABC-3");
  expect(sent.pop()).toEqual({ path: "/tasks/i2/start-mode", body: { after: ["i1", "ABC-3"] } });
  expect([...panel().querySelectorAll<HTMLElement>("[data-after]")].map((a) => a.dataset.after)).toEqual(["i1", "ABC-3"]);
  await answer();
  await act(async () => (await import("~/router")).navigate("/board?work=i1"));
  await settle(10);
  answer = hold();
  await pick("Starts", "manual");
  expect(sent.pop()).toEqual({ path: "/tasks/i1/start-mode", body: { start_mode: "manual" } });
  expect($('[data-picks="Starts"]')?.textContent).toContain("When you say");
  await answer();
});

test("one the user starts waits for them all the same behind another", async () => {
  const { startsOnce } = await import("~/data/board");
  const alone = { ...shop, title: "A job", starts: "alone" as const };
  const after = [{ task: "r1" }];
  expect(startsOnce(alone, { after })).toBe("after");
  expect(startsOnce({ ...alone, starts: "person" }, { after })).toBe("person");
  expect(startsOnce({ ...alone, starts: "after", after }, { start_mode: "manual" })).toBe("person");
  expect(startsOnce({ ...alone, starts: "after", after }, { after: [] })).toBe("alone");
  expect(startsOnce({ ...alone, starts: "person", after }, { start_mode: "auto" })).toBe("after");
});

test("what was written of one that started meanwhile is not lost, and it says that it is running", async () => {
  await open("/board?work=i1");
  const field = await write("Coupons of a year");
  tasks.i1 = { ...tasks.i1, state: "running" };
  refuse = "the task already started";
  await save(field);
  await settle(20);
  expect(alerts()).toContain("It is running already");
  expect(alerts()).not.toContain(refuse);
  expect($("[data-unsent-text]")?.textContent).toContain("Coupons of a year");
  expect($('[data-shown="What it has to do"]')).toBeNull();
});

test("its field stays under the user while they write, also once it started", async () => {
  await open("/board?work=i1");
  const field = await write("Coupons of a year");
  tasks.i1 = { ...tasks.i1, state: "running" };
  refuse = "the task already started";
  const { again } = await import("~/data/api");
  await act(async () => again("/work/i1"));
  await settle(20);
  expect($('[data-deed="stop"]')).toBeTruthy();
  expect(document.activeElement).toBe(field);
  expect($("[data-unsent-text]")).toBeNull();
  await save(field);
  await settle(20);
  expect(alerts()).toContain("It is running already");
  expect($("[data-unsent-text]")?.textContent).toContain("Coupons of a year");
});

test("one that went to the queue meanwhile says so, and not that it runs", async () => {
  await open("/board?work=i1");
  // Its computer is changed all the same: it has not started there.
  await pick("Computer", "desk");
  const field = await write("Coupons of a year");
  tasks.i1 = { ...tasks.i1, state: "queued" };
  took = { state: "queued" };
  await pick("Computer", "server");
  expect(sent.at(-1)).toEqual({ path: "/tasks/i1/machine", body: { machine: "server", stop: false } });
  expect(alerts()).not.toContain("running already");
  refuse = "only a task of the backlog changes";
  await save(field);
  await settle(20);
  expect(alerts()).toContain("It is in the queue already: this was not saved");
  expect($("[data-unsent-text]")?.textContent).toContain("It went to the queue before this was saved");
});

test("changing the computer of one that runs meanwhile says that it goes on where it is", async () => {
  await open("/board?work=i1");
  took = { state: "running" };
  await pick("Computer", "desk");
  expect(alerts()).toContain("It goes on where it is");
});

test("one that went back to waiting says what did not get in", async () => {
  tasks.i2 = { ...tasks.i2, start: "manual", demoted: { after: "i1", state: "failed", at: "" } } as TaskView;
  await open("/board?work=i2");
  expect($("[data-demoted]")?.textContent).toContain("Coupons");
});

test("one that waits for the user's OK is not put behind others, which would take that OK away", async () => {
  await open("/?work=s1");
  expect($('[data-picks="Starts"]')?.textContent).toContain("With your OK");
  expect($('[data-picks="Goes behind"]')).toBeNull();
});

test("a work discarded from its card can be undone, and says which one waited for it", async () => {
  await open();
  await choose("i1", "drop");
  expect(card("i1")).toBeNull();
  expect(alerts()).toContain("Reading mode");
  await click([...document.querySelectorAll("button")].find((b) => b.textContent?.includes("Undo")));
  expect(card("i1")).toBeTruthy();
  expect(sent).toEqual([]);
});

test("once its time to undo is over, one discarded from its panel is cancelled", async () => {
  await open("/board?work=i2");
  await click($('[data-deed="drop"]'));
  expect(card("i2")).toBeNull();
  expect(sent).toEqual([]);
  await over();
  expect(sent).toEqual([{ path: "/tasks/i2/cancel", body: { reason: "" } }]);
});

test("a scheduled one is discarded too, and one that started meanwhile is not stopped for it", async () => {
  await open("/");
  await choose("s1", "drop");
  expect(waits("s1")).toBe(false);
  tasks.s1 = { ...tasks.s1, state: "running" };
  await over();
  expect(sent).toEqual([]);
  expect(waits("s1")).toBe(true);
  expect(alerts()).toContain("It is running already: it was not discarded");
});

test("one that went to the queue meanwhile is not taken out of it by discarding it", async () => {
  await open("/");
  await choose("s1", "drop");
  tasks.s1 = { ...tasks.s1, state: "queued" };
  await over();
  expect(sent).toEqual([]);
  expect(alerts()).toContain("It is in the queue already: it was not discarded");
});

test("one that did not work out and cannot go on starts over, from its card and from its panel", async () => {
  await open();
  const answer = hold();
  await choose("e1", "anew");
  expect(sent).toEqual([{ path: "/tasks/e1/duplicate", body: { start: true } }]);
  expect($('[data-board-column="working"]')?.textContent).toContain("Stock");
  await answer();
  await act(async () => (await import("~/router")).navigate("/board?work=e1"));
  await settle(10);
  await click($('[data-deed="anew"]'));
  await settle(10);
  expect(sent[1]).toEqual({ path: "/tasks/e1/duplicate", body: { start: true } });
  expect(location.search).toContain("work=n1");
});
