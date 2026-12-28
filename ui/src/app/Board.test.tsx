import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Board } from "~/data/board";
import { endTimers } from "./endTimers";

type Root = import("react-dom/client").Root;

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const frame = {
  projects: [
    { name: "shop", repos: ["acme/shop"], running: 1 },
    { name: "blog", repos: ["acme/blog"], running: 0 },
  ],
  waiting: 4,
  pulls: 1,
  computers: [
    { name: "", online: true, slots: 2, running: 1 },
    { name: "desk", online: true, slots: 3, running: 0 },
  ],
  accounts: [],
};
const shop = { repo: "acme/shop", project: "shop", machine: "server" };
const blog = { repo: "acme/blog", project: "blog", machine: "desk" };
const board: Board = {
  ideas: [],
  issues: [
    { ...shop, task: "i1", title: "Coupons that expire", issue: "SHO-4", priority: 2, priority_label: "High", labels: ["prices"], starts: "alone" },
    { ...blog, task: "i2", title: "Reading mode", starts: "after", after: [{ task: "r1", title: "Search with typos" }] },
    { ...blog, title: "A search box", issue: "acme/blog#57", kind: "github", url: "https://github.com/acme/blog/issues/57", starts: "person" },
  ],
  working: [
    {
      ...shop,
      task: "r1",
      title: "Search with typos",
      issue: "SHO-2",
      state: "running",
      phase: "work",
      round: 2,
      since: ago(18),
      additions: 140,
      deletions: 9,
      doing: { kind: "tool", tool: "Edit", detail: "search/like.ts" },
    },
    { ...blog, task: "q1", title: "Sizes in gray", state: "queued", waits: "slot", additions: 0, deletions: 0 },
  ],
  waiting: [
    {
      ...shop,
      key: "ask:w1:Who first?",
      kind: "question",
      task: "w1",
      title: "Waiting list",
      question: "Who hears first?",
      recommended: 1,
      since: ago(24),
      options: [
        { option: 1, label: "The first of the list" },
        { option: 2, label: "All at once", effect: "It fills sooner" },
      ],
    },
    { ...blog, key: "ask:w2:Which color?", kind: "question", task: "w2", title: "New colors", question: "Which color?", since: ago(0) },
    { ...blog, key: "scheduled:w3", kind: "scheduled", task: "w3", title: "Weekly look at errors" },
    {
      ...shop,
      key: "pull:acme/shop#214",
      kind: "pull",
      task: "p1",
      title: "The cart stays between devices",
      issue: "SHO-1",
      pull: {
        pull: "acme/shop#214",
        number: 214,
        url: "https://github.com/acme/shop/pull/214",
        author: "ana",
        state: "open",
        additions: 240,
        deletions: 20,
        head_sha: "abc",
        counts: true,
        rounds: 2,
        risk: "medium",
        image: { round: 2, name: "cart.png", url: "/api/tasks/p1/evidence/2/cart.png" },
      },
    },
  ],
  ended: [
    { ...shop, task: "e1", title: "One PDF a quarter", kind: "production", state: "done", ended: new Date().toISOString(), worked: 2280 },
    { ...blog, task: "e2", title: "Stock from the warehouse", kind: "failed", state: "needs_human", ended: ago(4000), why: "It reads 100 an hour", can_go_on: true },
  ],
  ended_yesterday: 30,
  yesterday_by: { shop: 21, blog: 9 },
  github: { state: "ok" },
  linear: { state: "none" },
};

let sent: { path: string; body: unknown }[] = [];
let answers: Record<string, unknown> = {};
let refuse = "";
let held: Promise<void> | undefined;
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;
let copied = "";

endTimers();
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  sent = [];
  refuse = "";
  held = undefined;
  phone = false;
  copied = "";
  answers = { "/me": {}, "/frame": frame, "/board": board, "/machines": [{ name: "desk", slots: 3, online: true }], "/machines/places": [] };
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: phone && query.includes("820"), addEventListener() {}, removeEventListener() {} }));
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
      return refuse ? Response.json({ error: refuse }, { status: 400 }) : Response.json({ id: "t9" });
    }
    const answer = answers[path] ?? answers[path.split("?")[0]] ?? (path.startsWith("/tasks/") && { id: path.slice(7), state: "running", task: "" });
    // The pages of before that a card opens are not what is tried here: they wait for theirs.
    return answer ? Response.json(answer) : new Promise(() => {});
  });
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async (text: string) => void (copied = text) } });
  history.replaceState(null, "", "/");
});

afterEach(async () => {
  vi.useRealTimers();
  if (root) await act(async () => root!.unmount());
  root = undefined;
  box?.remove();
  vi.unstubAllGlobals();
});

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open() {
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
  await settle();
}

const $ = (selector: string) => document.querySelector<HTMLElement>(selector);
const column = (name: string) => $(`[data-board-column="${name}"]`)!;
const cards = (name: string) => [...column(name).querySelectorAll<HTMLElement>("[data-card]")].map((c) => c.dataset.card);
const card = (id: string) => $(`[data-card="${id}"]`)!;
const click = (el: Element | null | undefined) => act(async () => (el as HTMLElement).click());
const button = (words: string) => [...document.querySelectorAll<HTMLElement>("button")].findLast((b) => (b.getAttribute("aria-label") || b.textContent || "").includes(words));
const alerts = () => [...document.querySelectorAll('[role="alert"]')].map((a) => a.textContent).join(" ");
const menuOf = async (id: string) => {
  await act(async () => void card(id).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  return [...document.querySelectorAll<HTMLElement>("[data-does]")].map((b) => b.dataset.does);
};
const choose = async (id: string, does: string) => {
  await menuOf(id);
  await click($(`[data-does="${does}"]`));
};
// drag takes a card to a column, as the browser tells of it, and says whether the column took it.
async function drag(id: string, to: string) {
  const over = (type: string) => Object.assign(new Event(type, { bubbles: true, cancelable: true }), { dataTransfer: { setData() {}, effectAllowed: "" } });
  await act(async () => void card(id).dispatchEvent(over("dragstart")));
  let took = false;
  await act(async () => void (took = !column(to).dispatchEvent(over("dragover"))));
  if (took) await act(async () => void column(to).dispatchEvent(over("drop")));
  await act(async () => void document.querySelector(`[data-card="${id}"]`)?.dispatchEvent(over("dragend")));
  return took;
}
// hold keeps kamar from answering what is sent until the function it gives is called.
function hold() {
  let answer = () => {};
  held = new Promise((done) => (answer = done));
  return () => act(async () => answer());
}

test("the board shows its columns with all a card says", async () => {
  await open();
  expect([...document.querySelectorAll("[data-board-column]")].map((c) => (c as HTMLElement).dataset.boardColumn)).toEqual(["ideas", "issues", "working", "waiting", "ended"]);
  expect(cards("issues")).toEqual(["i1", "i2", "acme/blog#57"]);
  expect(cards("working")).toEqual(["r1", "q1"]);
  expect(cards("waiting")).toEqual(["w1", "w2", "w3", "p1"]);
  expect(cards("ended")).toEqual(["e1", "e2"]);
  expect($('[data-slot="board-summary"]')?.textContent).toBe("1 running · 4 wait for you");
  for (const words of ["SHO-4", "Coupons that expire", "prices", "Ready"]) expect(card("i1").textContent).toContain(words);
  expect(card("i2").textContent).toContain("Behind another");
  expect(card("acme/blog#57").textContent).toContain("#57");
  for (const words of ["shop", "SHO-2", "18:0", "Edits", "search/like.ts", "Build", "round 2", "+140", "−9", "Server"]) expect(card("r1").textContent).toContain(words);
  expect(card("r1").querySelector("[data-steps]")?.getAttribute("aria-label")).toBe("Phase 2 of 5: Build");
  expect(card("q1").textContent).toContain("Waits for a slot on desk");
  expect(card("w1").textContent).toContain("Who hears first?");
  expect(card("w1").textContent).toContain("recommended");
  for (const words of ["2 rounds", "+240", "−20"]) expect(card("p1").textContent).toContain(words);
  expect(card("p1").querySelector("img")?.getAttribute("src")).toBe("/api/tasks/p1/evidence/2/cart.png");
  expect(card("p1").querySelector('[data-risk="medium"]')?.getAttribute("aria-label")).toBe("Medium risk");
  for (const words of ["In production", "38 min"]) expect(card("e1").textContent).toContain(words);
  expect(card("e2").textContent).toContain("Did not work out");
  expect(card("e2").title).toBe("It reads 100 an hour");
  expect(card("i2").title).toBe("Starts once this ends: Search with typos");
  expect(card("e2").querySelector("time")?.textContent).toBe("3 days");
  expect(card("w1").querySelector("time")?.textContent).toBe("24 min");
  expect(card("w2").querySelector("time")?.textContent).toBe("now");
});

test("a title and a question show without marks, and with the names they have whole", async () => {
  const [ci, reads] = ["Fix the CI of `main` in **shop**", "Read KAMAR_RELEASE_TEST_TOKEN from task_replies"];
  answers["/board"] = {
    ...board,
    working: [
      { ...board.working[0], title: ci },
      { ...board.working[1], title: reads },
    ],
    waiting: [{ ...board.waiting[0], question: "Keep `task_replies` as it is?" }],
  };
  await open();
  const title = (id: string) => card(id).querySelector("[data-title]")?.textContent;
  expect([title("r1"), title("q1"), title("w1")]).toEqual(["Fix the CI of main in shop", reads, "Keep task_replies as it is?"]);
});

test("what the menu of a card opens and says has its title without marks", async () => {
  const [marks, clean] = ["Fix the CI of `main` and task_replies", "Fix the CI of main and task_replies"];
  answers["/board"] = {
    ...board,
    issues: board.issues.map((i) => ({ ...i, title: marks })),
    working: board.working.map((w) => ({ ...w, title: marks })),
    waiting: board.waiting.map((w) => (w.task === "w1" ? { ...w, title: marks, options: [{ option: 1, label: "Keep `main`" }] } : w)),
    ended: board.ended.map((e) => ({ ...e, title: marks })),
  };
  answers["/tasks/r1"] = { id: "r1", state: "running", task: marks, repo: "acme/shop" };
  await open();
  const said = () => [...document.querySelectorAll('[role="dialog"], [aria-live="polite"]')].map((e) => e.textContent).join(" ");
  const says = () => [said().includes(clean), said().includes("`")];
  for (const [id, does] of [
    ["r1", "stop"],
    ["r1", "move"],
  ]) {
    await choose(id, does);
    expect(document.querySelector('[role="dialog"]')?.textContent).toContain(clean);
    expect(says()).toEqual([true, false]);
    await act(async () => void document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  }
  await choose("i2", "first");
  expect(says()).toEqual([true, false]);
  await choose("e2", "again");
  expect(says()).toEqual([true, false]);
  await click(card("w1").querySelector('[data-option="1"]'));
  expect([said().includes("Keep main"), said().includes("`")]).toEqual([true, false]);
});

test("a card says what its agent does as the events come, and its phase while no agent works", async () => {
  await open();
  const { takeAgentEvent } = await import("~/work/agents");
  await act(async () => takeAgentEvent({ type: "agent", data: { task: "r1", kind: "tool", tool: "Bash", detail: "pnpm test" } }));
  expect(card("r1").querySelector("[data-doing]")?.textContent).toBe("Runspnpm test");
  const { apply } = await import("~/data/api");
  await act(async () => void apply((path, data) => (path === "/board" ? { ...(data as Board), working: [{ ...board.working[0], phase: "gates" }] } : data)));
  expect(card("r1").querySelector("[data-doing]")?.textContent).toBe("Running the checks");
});

test("the list says the same, and the project of the bar filters both", async () => {
  await open();
  await click(button("List"));
  expect($("[data-board]")?.dataset.board).toBe("list");
  expect([...document.querySelectorAll("[data-card]")]).toHaveLength(11);
  for (const words of ["Search with typos", "Edits", "SHO-2", "Build", "round 2", "+140", "Server"]) expect(card("r1").textContent).toContain(words);
  expect(await menuOf("r1")).toEqual(["open", "move", "link", "stop"]);
  await click($('[data-project="shop"]'));
  expect([...document.querySelectorAll<HTMLElement>("[data-card]")].map((c) => c.dataset.card)).toEqual(["e1", "w1", "p1", "r1", "i1"]);
  await click(button("Columns"));
  expect(cards("issues")).toEqual(["i1"]);
  expect($('[data-slot="yesterday"]')?.textContent).toBe("21 finished yesterday");
});

test("an issue dragged to Running starts at once, and goes back with the reason when kamar refuses it", async () => {
  await open();
  const answer = hold();
  expect(await drag("i1", "working")).toBe(true);
  expect(cards("issues")).toEqual(["i2", "acme/blog#57"]);
  expect(cards("working")).toEqual(["r1", "q1", "i1"]);
  expect(sent).toEqual([{ path: "/tasks/i1/start", body: {} }]);
  refuse = "the plan is over";
  await answer();
  await settle();
  expect(cards("issues")).toEqual(["i1", "i2", "acme/blog#57"]);
  expect(cards("working")).toEqual(["r1", "q1"]);
  expect(alerts()).toContain("the plan is over");
});

test("an issue behind another does not move, and says what it goes after", async () => {
  await open();
  expect(await drag("i2", "working")).toBe(true);
  expect(sent).toEqual([]);
  expect(cards("issues")).toContain("i2");
  expect(document.body.textContent).toContain("It starts once this is in: Search with typos");
  expect(await menuOf("i2")).not.toContain("start");
  expect(await drag("i1", "ended")).toBe(false);
});

test("an issue with no task yet starts from its menu, or stays when kamar refuses it", async () => {
  await open();
  const answer = hold();
  await choose("acme/blog#57", "start");
  expect(cards("working")).toEqual(["r1", "q1", "acme/blog#57"]);
  expect(sent).toEqual([{ path: "/issues/take", body: { ref: "acme/blog#57", kind: "github", repo: "acme/blog", start: true } }]);
  refuse = "the issue is closed";
  await answer();
  await settle();
  expect(cards("issues")).toContain("acme/blog#57");
  expect(alerts()).toContain("the issue is closed");
});

test("a question answered leaves its column at once, comes back when undone, and is sent once there is no undoing it", async () => {
  await open();
  vi.useFakeTimers();
  const wait = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
  await click(card("w1").querySelector('[data-option="2"]'));
  expect(cards("waiting")).toEqual(["w2", "w3", "p1"]);
  expect(cards("working")).toEqual(["r1", "q1", "w1"]);
  expect($('[data-page="board"]')?.textContent).toContain("3");
  await click(button("Undo"));
  await wait(6_000);
  expect(cards("waiting")).toEqual(["w1", "w2", "w3", "p1"]);
  expect($('[data-page="board"]')?.textContent).toContain("4");
  expect(sent).toEqual([]);

  await click(card("w1").querySelector('[data-option="1"]'));
  await wait(4_000);
  expect(sent).toEqual([]);
  answers["/board"] = { ...board, waiting: board.waiting.slice(1) };
  await wait(2_000);
  expect(sent).toEqual([{ path: "/tasks/w1/answer", body: { option: 1 } }]);
  expect(cards("waiting")).toEqual(["w2", "w3", "p1"]);
});

test("a question kamar does not take the answer of comes back, with what was written", async () => {
  await open();
  vi.useFakeTimers();
  const wait = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
  refuse = "the task is gone";
  await click(card("w1").querySelector('[data-option="1"]'));
  await wait(5_100);
  expect(sent).toHaveLength(1);
  expect(cards("waiting")).toContain("w1");
  expect(alerts()).toContain("the task is gone");

  const { setDraft } = await import("~/data/drafts");
  await act(async () => setDraft("w2", "Blue"));
  await act(async () => card("w2").querySelector("form")!.requestSubmit());
  expect(cards("waiting")).not.toContain("w2");
  await wait(5_100);
  expect(sent[1]).toEqual({ path: "/tasks/w2/answer", body: { answer: "Blue" } });
  expect(card("w2").querySelector("input")?.value).toBe("Blue");
});

test("a task that asks whether to start starts from its card, or comes back", async () => {
  await open();
  const answer = hold();
  await click(card("w3").querySelector("button"));
  expect(cards("working")).toContain("w3");
  expect(sent).toEqual([{ path: "/tasks/w3/start", body: {} }]);
  refuse = "no room";
  await answer();
  await settle();
  expect(cards("waiting")).toContain("w3");
  expect(alerts()).toContain("no room");
});

test("one that did not work out goes on at once, or stays with the reason", async () => {
  await open();
  const answer = hold();
  await choose("e2", "again");
  expect(cards("ended")).toEqual(["e1"]);
  expect(cards("working")).toEqual(["r1", "q1", "e2"]);
  expect(sent[0].path).toBe("/tasks/e2/answer");
  expect((sent[0].body as { answer: string }).answer).toContain("Try it again");
  refuse = "its worktree is gone";
  await answer();
  await settle();
  expect(cards("ended")).toEqual(["e1", "e2"]);
  expect(alerts()).toContain("its worktree is gone");
});

test("an issue put first goes to the top, or back to its place", async () => {
  await open();
  const answer = hold();
  await choose("i2", "first");
  expect(cards("issues")).toEqual(["i2", "i1", "acme/blog#57"]);
  expect(sent).toEqual([{ path: "/tasks/i2/start-mode", body: { move: "top" } }]);
  refuse = "it already started";
  await answer();
  await settle();
  expect(cards("issues")).toEqual(["i1", "i2", "acme/blog#57"]);
  expect(alerts()).toContain("it already started");
});

test("stopping a task and taking one out of the queue show at once, or go back", async () => {
  await open();
  let answer = hold();
  await choose("r1", "stop");
  await click($("[data-deed=stop-sure]"));
  expect(sent).toEqual([{ path: "/tasks/r1/cancel", body: { reason: "" } }]);
  expect(card("r1").textContent).toContain("Stopping");
  refuse = "it just ended";
  await answer();
  await settle();
  expect(card("r1").textContent).toContain("search/like.ts");
  expect(alerts()).toContain("it just ended");

  refuse = "";
  answer = hold();
  await choose("q1", "stop");
  await click($("[data-deed=stop-sure]"));
  expect(sent[1].path).toBe("/tasks/q1/cancel");
  expect(cards("working")).toEqual(["r1"]);
  refuse = "it just started";
  await answer();
  await settle();
  expect(cards("working")).toEqual(["r1", "q1"]);
});

test("one of the queue has no dashes while it is open, under the edge of the one chosen", async () => {
  answers["/tasks/q1"] = { id: "q1", state: "queued", task: "Sizes in gray", repo: "acme/blog", machine: "desk" };
  await open();
  expect(card("q1").className).toContain("border-dashed");
  await click(card("q1").querySelector<HTMLElement>("[data-title]"));
  expect(card("q1").getAttribute("aria-current")).toBe("true");
  expect(card("q1").className).not.toContain("border-dashed");
});

test("a task moved to another computer says it at once, or goes back", async () => {
  answers["/tasks/q1"] = { id: "q1", state: "queued", task: "Sizes in gray", repo: "acme/blog", machine: "desk" };
  await open();
  const answer = hold();
  await choose("q1", "move");
  await settle();
  await click([...document.querySelectorAll<HTMLElement>('[role="dialog"] [role="option"]')].find((o) => o.textContent?.includes("Server")));
  await click($("[data-deed=move-sure]"));
  expect(sent).toEqual([{ path: "/tasks/q1/machine", body: { machine: "server", stop: false } }]);
  expect(card("q1").textContent).toContain("Waits for a slot on Server");
  refuse = "it takes no such repository";
  await answer();
  await settle();
  expect(card("q1").textContent).toContain("Waits for a slot on desk");
  expect(alerts()).toContain("it takes no such repository");
});

test("the menu has only what can be done with each card", async () => {
  await open();
  expect(await menuOf("i1")).toEqual(["open", "start", "move", "link", "drop"]);
  expect(await menuOf("i2")).toEqual(["open", "first", "move", "link", "drop"]);
  expect(await menuOf("acme/blog#57")).toEqual(["open", "start", "link"]);
  expect(await menuOf("r1")).toEqual(["open", "move", "link", "stop"]);
  expect(await menuOf("p1")).toEqual(["open", "merge", "link"]);
  expect(await menuOf("e1")).toEqual(["open", "link"]);
  expect(await menuOf("e2")).toEqual(["open", "again", "move", "link"]);
  await choose("e1", "link");
  await settle();
  expect(copied).toBe(location.origin + "/?work=e1&in=ended");
  await click(card("p1").querySelector("a"));
  expect(location.pathname + location.search).toBe("/?work=p1&in=waiting");
});

const inBar = () => $('[data-page="pulls"] [title]')?.textContent;

test("a pull request is merged from its card's menu, and comes back with the reason when it cannot be", async () => {
  await open();
  const answer = hold();
  refuse = "GitHub is down";
  await choose("p1", "merge");
  expect(sent).toEqual([{ path: "/pulls/acme/shop/214/act", body: { action: "land", method: "squash", sha: "abc" } }]);
  expect(cards("waiting")).not.toContain("p1");
  expect(inBar()).toBeFalsy();
  await answer();
  await settle();
  expect(cards("waiting")).toContain("p1");
  expect(inBar()).toBe("1");
  expect(alerts()).toContain("GitHub is down");

  refuse = "";
  delete answers["/board"];
  await choose("p1", "merge");
  await settle();
  expect(cards("waiting")).not.toContain("p1");
});

test("one that waits for a paused computer says so", async () => {
  answers["/board"] = { ...board, working: board.working.map((w) => (w.task === "q1" ? { ...w, waits: "machine_paused" } : w)) };
  await open();
  expect(card("q1").textContent).toContain("desk is paused");
});

test.each([
  ["machine_off", "All the computers are off", "Todos los ordenadores están apagados"],
  ["machine_paused", "All the computers are paused or off", "Todos los ordenadores están en pausa o apagados"],
  ["machine_updating", "The computers are updating", "Los ordenadores se están actualizando"],
  ["machine_repo", "No available computer takes this repository", "Ningún ordenador disponible lleva este repositorio"],
] as const)("one that waits for any computer says how they all are: %s", async (waits, words, inSpanish) => {
  answers["/board"] = { ...board, working: board.working.map((w) => (w.task === "q1" ? { ...w, machine: "any", waits } : w)) };
  await open();
  const said = [...card("q1").querySelectorAll("span")].find((e) => e.textContent === words)!;
  // It ends in what tells one from another, so the card does not cut it.
  expect(said.className).not.toContain("truncate");
  const { es } = await import("~/strings/board");
  expect(es[`board.queued.any.${waits}`]).toBe(inSpanish);
  // In a row the words name the computers already, and the room is for its title.
  await click(button("List"));
  expect(card("q1").textContent).toContain(words);
  expect(card("q1").querySelector(".sr-only")!.textContent).toBe("Any computer");
});

test("one left to go in on its own waits for nobody on the board, and can be taken off from its menu", async () => {
  await open();
  const waits = () => column("waiting").querySelector("header")!.textContent;
  const bar = () => document.querySelector('[data-page="board"]')!.textContent;
  expect(waits()).toContain("4");
  const one = board.waiting.find((w) => w.pull)!;
  const left = { ...board, waiting: board.waiting.map((w) => (w === one ? { ...w, pull: { ...w.pull!, auto: "user" as const } } : w)) };
  answers["/board"] = left;
  answers["/frame"] = { ...frame, waiting: 3, pulls: 1 };
  vi.stubGlobal(
    "fetch",
    ((ask) => async (url: string, init?: RequestInit) => (url.endsWith("/act") && !String(init?.body).includes("hold") ? Response.json({ done: "waits" }) : ask(url, init)))(fetch),
  );
  await choose("p1", "merge");
  await settle(20);
  expect(card("p1").textContent).toContain("Goes in on its own once its checks end");
  expect(column("waiting").textContent).toContain("kamar goes on with them");
  expect(waits()).toContain("3");
  expect(bar()).toContain("3");
  expect(await menuOf("p1")).toEqual(["open", "hold", "link"]);
  // In the list it is said beside the title, out of the facts, which have no room for it.
  await act(async () => $('[title="List"]')!.click());
  expect(card("p1").querySelector("h3")!.nextElementSibling!.textContent).toBe("Goes in on its own once its checks end");
  expect(card("p1").querySelector("[data-facts]")!.textContent).not.toContain("Goes in on its own");
  await act(async () => $('[title="Columns"]')!.click());
  // What the user does shows before kamar answers.
  delete answers["/board"];
  delete answers["/frame"];
  await choose("p1", "hold");
  expect(sent.at(-1)).toEqual({ path: "/pulls/acme/shop/214/act", body: { action: "hold" } });
  expect(card("p1").textContent).not.toContain("Goes in on its own");
  expect(waits()).toContain("4");
  expect(bar()).toContain("4");
});

test("one that waits for its turn is under those that wait for the user, and says behind which one", async () => {
  const waits_turn = { base: "main", behind: 7 };
  answers["/board"] = { ...board, waiting: board.waiting.map((w) => (w.pull ? { ...w, pull: { ...w.pull, counts: undefined, waits_turn } } : w)) };
  answers["/frame"] = { ...frame, waiting: 3, pulls: 1 };
  await open();
  const says = "It conflicts with main: kamar has its agent bring it up to date in its turn, behind PR 7";
  expect(column("waiting").querySelector("header")!.textContent).toContain("3");
  expect(column("waiting").textContent).toContain("kamar goes on with them");
  expect(card("p1").textContent).toContain(says);
  expect(await menuOf("p1")).toEqual(["open", "merge", "link"]);
  await act(async () => $('[title="List"]')!.click());
  expect(card("p1").querySelector("h3")!.nextElementSibling!.textContent).toBe(says);
});

test("the number of the pull requests stays when one it does not have is merged", async () => {
  const card = board.waiting.at(-1)!;
  answers["/board"] = { ...board, waiting: [{ ...card, task: undefined, issue: undefined, pull: { ...card.pull!, author: "dependabot[bot]", counts: undefined } }] };
  await open();
  delete answers["/board"];
  delete answers["/frame"];
  await choose("pull:acme/shop#214", "merge");
  await settle();
  expect(cards("waiting")).toEqual([]);
  expect(inBar()).toBe("1");
});

test("one with a high risk is asked about before it is merged from its card's menu", async () => {
  const card = board.waiting.at(-1)!;
  answers["/board"] = { ...board, waiting: [{ ...card, pull: { ...card.pull!, risk: "high" } }] };
  await open();
  await choose("p1", "merge");
  expect(sent).toEqual([]);
  expect($("[data-confirm]")).toBeTruthy();
  await click($('[data-deed="sure"]'));
  await settle();
  expect(sent).toEqual([{ path: "/pulls/acme/shop/214/act", body: { action: "land", method: "squash", sha: "abc", sure: true } }]);
});

test("one whose agent cannot go on is not tried again, and its question takes only what does not reach the agent", async () => {
  const [asks, inWords] = board.waiting;
  const options = [
    { option: 1, label: "Go on", does: "go_on" },
    { option: 2, label: "The first of the list" },
    { option: 3, label: "Cancel the task", does: "cancel" },
  ];
  answers["/board"] = {
    ...board,
    waiting: [
      { ...asks, options, no_agent: true },
      { ...inWords, no_agent: true },
    ],
    ended: [{ ...board.ended[1], can_go_on: undefined }],
  };
  await open();
  expect(await menuOf("e2")).toEqual(["open", "anew", "move", "link"]);
  const picks = [...card("w1").querySelectorAll<HTMLButtonElement>("[data-option]")];
  expect(picks.map((b) => b.disabled)).toEqual([true, true, false]);
  for (const id of ["w1", "w2"]) expect(card(id).textContent).toContain("Its agent cannot go on from where it was");
  expect(card("w2").querySelector("input")).toBeNull();
  await click(picks[0]);
  expect(cards("waiting")).toEqual(["w1", "w2"]);
  await click(picks[2]);
  expect(cards("waiting")).toEqual(["w2"]);
});

test("the decisions of a pull request and the pull request itself are two cards, whatever comes in over them", async () => {
  const said = vi.spyOn(console, "error").mockImplementation(() => {});
  const pull = board.waiting[3];
  const decisions = { ...shop, key: "decisions:acme/shop#214", kind: "decisions" as const, task: "p1", title: "Two decisions of the cart" };
  answers["/board"] = { ...board, waiting: [decisions, pull] };
  await open();
  expect(cards("waiting")).toEqual(["p1", "p1"]);
  const { apply } = await import("~/data/api");
  await act(async () => void apply((path, data) => (path === "/board" ? { ...(data as Board), waiting: [board.waiting[0], decisions, pull] } : data)));
  expect(cards("waiting")).toEqual(["w1", "p1", "p1"]);
  expect([...column("waiting").querySelectorAll("[data-title]")].map((x) => x.textContent)).toEqual(["Who hears first?", decisions.title, pull.title]);
  expect(said.mock.calls.filter(([what]) => String(what).includes("same key"))).toEqual([]);
  said.mockRestore();
});

test("the link of a card covers all of it but what can be pressed by itself", async () => {
  await open();
  for (const el of document.querySelectorAll<HTMLElement>("[data-card]")) {
    expect(el.querySelector("[data-title]")!.parentElement!.className).toContain("after:z-1");
    const over = [...el.querySelectorAll<HTMLElement>("*")].filter((x) => /(^| )(relative|absolute|z-\d+)( |$)/.test(x.getAttribute("class") || ""));
    for (const x of over) expect(x.matches("button, form") || !!x.querySelector(":scope > button")).toBe(true);
    for (const x of el.querySelectorAll("button, input")) expect(over.some((o) => o.contains(x))).toBe(true);
  }
});

test("the first issue of a project can go first while others are before it", async () => {
  await open();
  await click($('[data-project="blog"]'));
  expect(cards("issues")).toEqual(["i2", "acme/blog#57"]);
  expect(await menuOf("i2")).toContain("first");
  await click(button("List"));
  expect(await menuOf("i2")).toContain("first");
  await click($('[data-project="shop"]'));
  expect(await menuOf("i1")).not.toContain("first");
});

const dialog = () => $('[role="dialog"]');
const inDialog = (words: string) => [...dialog()!.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === words);
const option = (words: string) => [...dialog()!.querySelectorAll<HTMLButtonElement>('[role="option"]')].find((b) => b.textContent!.startsWith(words))!;

test("stopping asks over the board, Escape closes what it asks, and it can be asked again when kamar did not stop it", async () => {
  await open();
  await choose("r1", "stop");
  expect([location.pathname + location.search, !!dialog()]).toEqual(["/", true]);
  (document.activeElement as HTMLElement).blur();
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  expect([dialog(), sent]).toEqual([null, []]);

  refuse = "it just ended";
  await choose("r1", "stop");
  await click($("[data-deed=stop-sure]"));
  await settle();
  expect(alerts()).toContain("it just ended");
  expect(await menuOf("r1")).toContain("stop");
});

test("where a work runs is changed over the board, which says what that does", async () => {
  let line = { id: "r1", state: "waiting", task: "Search with typos", repo: "acme/shop", machine: "desk", placed: true, worked_on: "desk", rounds: [] as object[] };
  const computer = (name: string) => ({ name, slots: 1, online: true, running: 0, waiting: 0 });
  Object.assign(answers, {
    "/tasks/r1": line,
    "/machines": ["desk", "laptop", "shelf"].map(computer),
    "/machines/places": ["desk", "laptop", "shelf", "server"].map((name) => ({ name, repos: null, names: name === "shelf" ? ["acme/web"] : null, any: name !== "server" })),
  });
  const { again } = await open().then(() => import("~/data/api"));
  const now = async (more: object) => {
    line = { ...line, ...more };
    answers["/tasks/r1"] = line;
    await act(async () => again("/tasks/r1"));
    await settle(20);
  };
  await choose("r1", "move");
  await settle(20);
  // One that does not take its repository cannot be picked.
  expect(option("shelf").disabled).toBe(true);
  await click(option("laptop"));
  expect(dialog()!.textContent).toContain("Nothing of it is published, so on another computer it starts from the beginning; what it did so far stays on: desk.");
  await now({ rounds: [{ number: 1, machine: "laptop" }] });
  expect(dialog()!.textContent).toContain("on laptop it goes on from what it did there before; what it did since stays on: desk.");
  // One that runs meanwhile stops first, and the dialog asks for that.
  expect(inDialog("Change")).toBeTruthy();
  await now({ state: "running", started: ago(5) });
  expect(inDialog("Change")).toBeUndefined();
  await click(inDialog("Stop and change"));
  expect(sent).toEqual([{ path: "/tasks/r1/machine", body: { machine: "laptop", stop: true } }]);
  expect(dialog()).toBeNull();
});

test("what kamar says as it happens reaches the board that is open, with nothing to press", async () => {
  type Stream = { onmessage?: (m: { data: string }) => void; onopen?: () => void };
  const streams: Stream[] = [];
  vi.stubGlobal(
    "EventSource",
    class {
      constructor() {
        streams.push(this as Stream);
      }
      close() {}
    },
  );
  await open();
  await act(async () => (await import("~/data/api")).startLive());
  const say = (e: object) => act(async () => streams[0].onmessage!({ data: JSON.stringify(e) }));
  await say({ type: "agent", data: { task: "r1", kind: "tool", tool: "Bash", detail: "pnpm test" } });
  expect(card("r1").querySelector("[data-doing]")?.textContent).toBe("Runspnpm test");
  answers["/board"] = { ...board, working: [], ended: [{ ...board.working[0], kind: "production", state: "done", ended: new Date().toISOString() }] };
  await say({ type: "changed" });
  for (let i = 0; i < 100 && cards("working").length; i++) await settle(20);
  expect([cards("working"), cards("ended")]).toEqual([[], ["r1"]]);
  expect(streams).toHaveLength(1);
});

test("with one computer there is nowhere to move a task to", async () => {
  answers["/frame"] = { ...frame, computers: frame.computers.slice(0, 1) };
  await open();
  expect(await menuOf("r1")).toEqual(["open", "link", "stop"]);
});

test("what finished yesterday leads to that day of the history", async () => {
  await open();
  expect($('[data-slot="yesterday"]')?.textContent).toBe("30 finished yesterday");
  await click($('[data-slot="yesterday"]'));
  expect(location.pathname + location.search).toBe("/tasks?day=yesterday");
});

test("a phone has a column per screen and opens on what ended, under what waits", async () => {
  phone = true;
  const width = vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(390);
  await open();
  expect($("[data-board]")?.dataset.board).toBe("phone");
  expect($('[aria-selected="true"]')?.dataset.tab).toBe("ended");
  const scroller = column("ended").parentElement!;
  expect(scroller.scrollLeft).toBe(4 * 390);
  expect(cards("ended")).toEqual(["w1", "w2", "w3", "p1", "e1", "e2"]);
  expect(column("ended").textContent).toContain("4 wait for you");
  scroller.scrollLeft = 2 * 390;
  await act(async () => void scroller.dispatchEvent(new Event("scroll", { bubbles: true })));
  await settle(80);
  expect($('[aria-selected="true"]')?.dataset.tab).toBe("working");
  await click($('[data-tab="issues"]'));
  expect($('[aria-selected="true"]')?.dataset.tab).toBe("issues");
  width.mockRestore();
});

test("a long press opens the menu on a phone", async () => {
  phone = true;
  await open();
  vi.useFakeTimers();
  const touch = Object.assign(new Event("touchstart", { bubbles: true }), { touches: [{ clientX: 5, clientY: 5 }] });
  await act(async () => void card("e2").dispatchEvent(touch));
  await act(async () => void (await vi.advanceTimersByTimeAsync(500)));
  expect([...document.querySelectorAll<HTMLElement>("[data-does]")].map((b) => b.dataset.does)).toEqual(["open", "again", "move", "link"]);
});

test("the menu of a long press stays when the list moves under the finger, and closes with a touch elsewhere", async () => {
  phone = true;
  await open();
  vi.useFakeTimers();
  const touch = () => Object.assign(new Event("touchstart", { bubbles: true }), { touches: [{ clientX: 5, clientY: 5 }] });
  const mouse = (type: string) => new MouseEvent(type, { bubbles: true, cancelable: true, clientX: 5, clientY: 5 });
  await act(async () => void card("e2").dispatchEvent(touch()));
  await act(async () => void (await vi.advanceTimersByTimeAsync(500)));
  const before = location.href;
  // What the browser sends when the finger lifts lands on the card that is there now.
  await act(async () => void card("e1").dispatchEvent(mouse("mousedown")));
  await act(async () => void card("e1").querySelector("[data-title]")!.dispatchEvent(mouse("click")));
  expect($("[data-does]")).not.toBeNull();
  expect(location.href).toBe(before);
  await act(async () => void card("e1").dispatchEvent(touch()));
  expect($("[data-does]")).toBeNull();
});

test("a long column draws more as the user goes down it, with no button", async () => {
  answers["/board"] = { ...board, ended: Array.from({ length: 130 }, (_, i) => ({ ...board.ended[0], task: "n" + i })) };
  const height = vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockReturnValue(4_000);
  await open();
  expect(cards("ended")).toHaveLength(40);
  expect($('[data-slot="yesterday"]')).toBeNull();
  const scroller = $('[data-scrolls="ended"]')!;
  for (const n of [80, 120, 130]) {
    scroller.scrollTop = 3_500;
    // What it adds makes it longer, so its end is out of sight again.
    await act(async () => {
      scroller.dispatchEvent(new Event("scroll", { bubbles: true }));
      scroller.scrollTop = 0;
    });
    expect(cards("ended")).toHaveLength(n);
  }
  expect($('[data-slot="yesterday"]')).not.toBeNull();
  height.mockRestore();
});

test("an empty board says so in each column, and why the issues could not be read", async () => {
  answers["/board"] = {
    ideas: [],
    issues: [],
    working: [],
    waiting: [],
    ended: [],
    ended_yesterday: 0,
    github: { state: "error", problem: "bad token" },
    linear: { state: "none" },
  };
  await open();
  for (const [name, words] of Object.entries({
    ideas: "No ideas",
    issues: "No issues",
    working: "Nothing running",
    waiting: "Nothing waits for you",
    ended: "Nothing has finished today",
  }))
    expect(column(name).textContent).toContain(words);
  expect(column("issues").textContent).toContain("The issues of GitHub could not be read: bad token");
  // With nothing running, the header does not count it.
  expect($('[data-slot="board-summary"]')?.textContent).toBe("Nothing waits for you");
});

test("the board opens whole with what the device kept, before kamar answers", async () => {
  const many = <T,>(n: number, of: T, id: string) => Array.from({ length: n }, (_, i) => ({ ...of, task: id + i, key: id + i }));
  answers["/board"] = { ...board, working: many(6, board.working[0], "r"), waiting: many(6, board.waiting[0], "w"), ended: many(30, board.ended[0], "e") };
  await open();
  await settle(700);
  await act(async () => root!.unmount());
  box.remove();
  const kept = Object.keys(localStorage).filter((key) => key.startsWith("kamar.kept:"));
  expect(kept.some((key) => key.includes("/board"))).toBe(true);

  vi.stubGlobal("fetch", () => new Promise(() => {}));
  await open();
  expect([cards("working"), cards("waiting"), cards("ended")].map((c) => c.length)).toEqual([6, 6, 30]);
});
