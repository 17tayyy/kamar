import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Board } from "~/data/board";
import type { IdeaView, IssueView } from "~/data/own";

type Root = import("react-dom/client").Root;

const at = "2026-12-20T10:00:00Z";
const frame = {
  projects: [
    { name: "shop", repos: ["acme/shop"], running: 0 },
    { name: "blog", repos: ["acme/blog", "acme/theme"], running: 0 },
    { name: "bank", repos: ["acme/bank"], running: 0, linear: true },
  ],
  waiting: 2,
  pulls: 1,
  computers: [
    { name: "", online: true, slots: 2, running: 0 },
    { name: "desk", online: true, slots: 3, running: 0 },
  ],
  accounts: [],
};
const board: Board = {
  ideas: [
    { id: "d1", title: "Gift cards", text: "Gift cards", project: "shop", from: "app", at },
    { id: "d2", title: "Dark mode", text: "Dark mode", from: "session", at, files: 2 },
  ],
  issues: [
    {
      title: "Coupons that expire",
      issue: "SHO-4",
      issue_kind: "kamar",
      kind: "kamar",
      repo: "acme/shop",
      project: "shop",
      priority: 2,
      labels: ["prices"],
      starts: "person",
      defined: true,
    },
    { title: "Reading mode", issue: "BLO-2", issue_kind: "kamar", kind: "kamar", project: "blog", starts: "person" },
    { title: "A search box", issue: "acme/blog#57", issue_kind: "github", kind: "github", repo: "acme/blog", project: "blog", url: "https://example.com/57", starts: "person" },
    { title: "Late fees", issue: "BAN-9", issue_kind: "linear", kind: "linear", project: "blog", url: "https://example.com/9", starts: "person" },
  ],
  working: [],
  waiting: [
    { key: "proposal:x1", kind: "proposal", title: "Trim the logs", project: "shop", repo: "acme/shop" },
    {
      key: "pull:acme/shop#7",
      kind: "pull",
      task: "p1",
      title: "The cart stays",
      project: "shop",
      pull: { pull: "acme/shop#7", number: 7, url: "", author: "ana", state: "open", additions: 1, deletions: 1 },
      decisions: { pull: "acme/shop#7", number: 7, title: "The cart stays", url: "", questions: [{ id: "q1" }, { id: "q2" }] } as never,
    },
  ],
  ended: [],
  ended_yesterday: 0,
  github: { state: "ok" },
  linear: { state: "ok" },
};
const idea: IdeaView = {
  id: "d1",
  text: "Gift cards\n\nFor a birthday.",
  files: [{ id: "c1", name: "card.png", type: "image/png", size: 3 }],
  project: "shop",
  from: "app",
  state: "open",
  created: at,
};
const issue: IssueView = {
  kind: "kamar",
  ref: "SHO-4",
  title: "Coupons that expire",
  state: "open",
  project: "shop",
  repo: "acme/shop",
  priority: 2,
  labels: ["prices"],
  own: {
    text: "coupons should end some day",
    files: [],
    definition: {
      why: "Old coupons still work.",
      what: ["A coupon has a last day."],
      done_when: [{ point: "An old coupon is refused", proof: "a test" }],
      out: ["Coupons of one use."],
      decided: [
        { what: "It ends at midnight.", by: "person" },
        { what: "The day is kept in UTC.", by: "agent" },
      ],
    },
    idea,
    start_mode: "manual",
    after: [],
    machine: "",
    created: at,
  },
};

let sent: { path: string; body: unknown }[] = [];
let asked: string[] = [];
let answers: Record<string, unknown> = {};
let refuse = "";
// hang has kamar take what it is sent and never say so.
let hang = false;
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  sent = [];
  asked = [];
  refuse = "";
  hang = false;
  phone = false;
  answers = { "/me": {}, "/frame": frame, "/board": board, "/ideas/d1": idea, "/issues/one?ref=SHO-4&kind=kamar": issue };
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
      if (hang) return new Promise(() => {});
      if (refuse) return Response.json({ error: refuse }, { status: 400 });
      return Response.json(answers["POST " + path] ?? {});
    }
    asked.push(path);
    const answer = answers[path] ?? answers[path.split("?")[0]];
    return answer ? Response.json(answer) : new Promise(() => {});
  });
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

async function open(address = "/") {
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
  await settle();
}

const $ = (selector: string) => document.querySelector<HTMLElement>(selector);
const column = (name: string) => $(`[data-board-column="${name}"]`)!;
const cards = (name: string) => [...column(name).querySelectorAll<HTMLElement>("[data-card]")].map((c) => c.dataset.card);
const card = (id: string) => $(`[data-card="${id}"]`)!;
const panel = () => $('[data-panel="work"]');
const click = (el: Element | null | undefined) => act(async () => (el as HTMLElement).click());
const button = (words: string, within: ParentNode = document) =>
  [...within.querySelectorAll<HTMLElement>("button")].findLast((b) => (b.getAttribute("aria-label") || b.textContent || "").includes(words));
const alerts = () => [...document.querySelectorAll('[role="alert"]')].map((a) => a.textContent).join(" ");
const menuOf = async (id: string) => {
  await act(async () => void card(id).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  return [...document.querySelectorAll<HTMLElement>("[data-does]")].map((b) => b.dataset.does);
};
const choose = async (id: string, does: string) => {
  await menuOf(id);
  await click($(`[data-does="${does}"]`));
};
async function drag(id: string, to: string) {
  const over = (type: string) => Object.assign(new Event(type, { bubbles: true, cancelable: true }), { dataTransfer: { setData() {}, effectAllowed: "" } });
  await act(async () => void card(id).dispatchEvent(over("dragstart")));
  let took = false;
  await act(async () => void (took = !column(to).dispatchEvent(over("dragover"))));
  if (took) await act(async () => void column(to).dispatchEvent(over("drop")));
  await settle();
  return took;
}
const type = (field: Element | null, words: string) =>
  act(async () => {
    const proto = field instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, "value")!.set!.call(field, words);
    field!.dispatchEvent(new Event("input", { bubbles: true }));
  });

test("the ideas and the issues say what they are, where they live, and what can be done with each", async () => {
  await open();
  expect(cards("ideas")).toEqual(["d1", "d2"]);
  for (const words of ["Dark mode", "From a session", "2"]) expect(card("d2").textContent).toContain(words);
  expect([...column("issues").querySelectorAll<HTMLElement>("[data-ref]")].map((r) => r.dataset.ref)).toEqual(["kamar", "kamar", "github", "linear"]);
  expect(card("SHO-4").textContent).toContain("Ready");
  expect(card("BLO-2").textContent).toContain("Not defined");
  expect(await menuOf("d1")).toEqual(["open", "issue", "link", "drop"]);
  expect(await menuOf("d2")).toEqual(["open", "issue", "first", "link", "drop"]);
  expect(await menuOf("SHO-4")).toEqual(["open", "start", "move", "link", "drop"]);
  expect(await menuOf("BLO-2")).toEqual(["open", "start", "first", "move", "link", "drop"]);
  expect(await menuOf("BAN-9")).toEqual(["open", "start", "link"]);
  // One that waits for its review and for its decisions is one card.
  expect(cards("waiting")).toEqual(["proposal:x1", "p1"]);
  expect(card("p1").textContent).toContain("2 decisions of PR 7");
});

test("an idea dragged to Issues becomes one, and goes back with the reason when kamar refuses it", async () => {
  await open();
  refuse = "the project is gone";
  expect(await drag("d1", "issues")).toBe(true);
  expect(sent).toEqual([{ path: "/ideas/d1/issue", body: { project: "shop", repo: "acme/shop" } }]);
  expect(cards("ideas")).toEqual(["d1", "d2"]);
  expect(alerts()).toContain("the project is gone");
  expect(await drag("d1", "working")).toBe(false);
  refuse = "";
  answers["/board"] = { ...board, ideas: board.ideas.slice(1) };
  await drag("d1", "issues");
  expect(cards("ideas")).toEqual(["d2"]);
});

test("an idea of no project asks for it, without those of Linear, and for the repository when there are several", async () => {
  await open();
  await choose("d2", "issue");
  const choices = () => [...document.querySelectorAll<HTMLElement>("[data-choice]")].map((c) => c.dataset.choice);
  expect(choices()).toEqual(["shop", "blog"]);
  await click($('[data-choice="blog"]'));
  await settle();
  expect(choices()).toEqual(["acme/blog", "acme/theme"]);
  expect(sent).toEqual([]);
  await click($('[data-choice="acme/theme"]'));
  await settle();
  expect(sent).toEqual([{ path: "/ideas/d2/issue", body: { project: "blog", repo: "acme/theme" } }]);
});

test("an issue starts by dragging it, asks for the repository nobody knows, and goes back when kamar refuses it", async () => {
  await open();
  await drag("SHO-4", "working");
  expect(sent).toEqual([{ path: "/issues/take", body: { ref: "SHO-4", kind: "kamar", repo: "acme/shop", start: true } }]);
  refuse = "the plan is over";
  await drag("BAN-9", "working");
  await click($('[data-choice="acme/theme"]'));
  await settle();
  expect(sent[1]).toEqual({ path: "/issues/take", body: { ref: "BAN-9", kind: "linear", repo: "acme/theme", start: true } });
  expect(cards("issues")).toContain("BAN-9");
  expect(alerts()).toContain("the plan is over");
});

test("an idea and an issue are put first, and stay where they were when kamar refuses it", async () => {
  await open();
  answers["/board"] = { ...board, ideas: board.ideas.toReversed() };
  await choose("d2", "first");
  await settle();
  expect(sent).toEqual([{ path: "/ideas/d2/order", body: { position: 0 } }]);
  expect(cards("ideas")).toEqual(["d2", "d1"]);
  refuse = "it is not open";
  await choose("BLO-2", "first");
  await settle();
  expect(sent[1]).toEqual({ path: "/issues/order", body: { item: "BLO-2", position: 0 } });
  expect(cards("issues")[0]).toBe("SHO-4");
  expect(alerts()).toContain("it is not open");
});

test("an issue moves to another computer, or says why not", async () => {
  await open();
  refuse = "desk does not take this repository";
  await choose("SHO-4", "move");
  await click($('[data-choice="desk"]'));
  await settle();
  expect(sent).toEqual([{ path: "/issues/SHO-4", body: { machine: "desk" } }]);
  expect(alerts()).toContain("desk does not take this repository");
});

test("discarding asks nothing, can be undone, and comes back when kamar refuses it", async () => {
  await open();
  vi.useFakeTimers();
  const wait = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
  await choose("d1", "drop");
  expect(cards("ideas")).toEqual(["d2"]);
  await click(button("Undo"));
  await wait(6_000);
  expect([cards("ideas"), sent]).toEqual([["d1", "d2"], []]);
  refuse = "it is an issue by now";
  await choose("d1", "drop");
  await wait(5_100);
  expect(sent).toEqual([{ path: "/ideas/d1/drop", body: {} }]);
  expect(cards("ideas")).toEqual(["d1", "d2"]);
  expect(alerts()).toContain("it is an issue by now");
  refuse = "";
  answers["/board"] = { ...board, issues: board.issues.slice(1) };
  await choose("SHO-4", "drop");
  expect(cards("issues")).not.toContain("SHO-4");
  await wait(5_100);
  expect(sent[1]).toEqual({ path: "/issues/SHO-4/drop", body: {} });
});

test("an idea opens beside the board, whole, and becomes an issue there", async () => {
  await open();
  await click(card("d1").querySelector("a"));
  await settle();
  expect(location.search).toBe("?work=idea:d1&in=ideas");
  for (const words of ["Gift cards", "For a birthday.", "Written by you", "shop"]) expect(panel()!.textContent).toContain(words);
  expect(panel()!.querySelector("[data-capture] img")?.getAttribute("src")).toBe("/api/captures/c1");
  answers["POST /ideas/d1/issue"] = issue;
  await click(panel()!.querySelector('[data-deed="issue"]'));
  await settle();
  expect(location.search).toContain("work=issue:kamar:SHO-4");
  expect(panel()!.textContent).toContain("Coupons that expire");
});

test("an issue of kamar's own reads in one go, with who decided what", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const text = panel()!.textContent!;
  const order = [
    "Coupons that expire",
    "Why",
    "Old coupons still work.",
    "What changes",
    "A coupon has a last day.",
    "Done when",
    "An old coupon is refused",
    "a test",
    "Left out",
    "Coupons of one use.",
  ];
  expect(order.map((words) => text.indexOf(words))).toEqual(order.map((words) => text.indexOf(words)).toSorted((a, b) => a - b));
  for (const words of [
    ...order,
    "What you said",
    "It ends at midnight.",
    "What the agent decided",
    "The day is kept in UTC.",
    "coupons should end some day",
    "High",
    "prices",
    "Gift cards",
  ])
    expect(text).toContain(words);
});

test("what an issue says is edited where it is read, and comes back unsaved when kamar refuses it", async () => {
  await open("/?work=issue:kamar:SHO-4");
  await click(button("Edit: Why", panel()!));
  const box = () => panel()!.querySelector("textarea");
  await type(box(), "Old coupons cost money.");
  refuse = "it is not open";
  // Leaving the field saves it.
  await act(async () => box()!.blur());
  await settle();
  expect(sent).toEqual([{ path: "/issues/SHO-4", body: { definition: { ...issue.own!.definition, why: "Old coupons cost money." } } }]);
  expect(alerts()).toContain("it is not open");
  expect(panel()!.textContent).toContain("Not saved yet");
  expect(Object.entries(localStorage).some(([key, kept]) => key.startsWith("kamar.draft:") && String(kept).includes("Old coupons cost money."))).toBe(true);
});

test("the priority and a point of done when change at a press, and go back when kamar refuses it", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const rail = () => panel()!.querySelector("[data-rail]")!;
  await click(rail().querySelector('[data-picks="Priority"]'));
  await click($('[data-pick="1"]'));
  await settle();
  expect(sent).toEqual([{ path: "/issues/SHO-4", body: { priority: 1 } }]);
  refuse = "it is not open";
  await click(button("Take out: Done when", panel()!));
  await settle();
  expect(sent[1]).toEqual({ path: "/issues/SHO-4", body: { definition: { ...issue.own!.definition, done_when: [] } } });
  expect(panel()!.textContent).toContain("An old coupon is refused");
  expect(alerts()).toContain("it is not open");
});

test("an issue starts from its foot and its work opens in its place", async () => {
  await open("/?work=issue:kamar:SHO-4");
  answers["POST /issues/take"] = { id: "t5" };
  await click(panel()!.querySelector('[data-deed="start"]'));
  await settle();
  expect(sent).toEqual([{ path: "/issues/take", body: { ref: "SHO-4", kind: "kamar", repo: "acme/shop", start: true } }]);
  expect(location.search).toContain("work=t5");
});

test("an issue of GitHub opens here, with its text and the way to its place", async () => {
  answers["/issues/one?ref=acme%2Fblog%2357&kind=github"] = {
    kind: "github",
    ref: "acme/blog#57",
    title: "A search box",
    body: "People ask for it.",
    state: "open",
    url: "https://example.com/57",
    repo: "acme/blog",
  };
  await open();
  await click(card("acme/blog#57").querySelector("a"));
  await settle();
  expect(panel()!.textContent).toContain("People ask for it.");
  expect(panel()!.querySelector('a[href="https://example.com/57"]')).not.toBeNull();
  expect(panel()!.querySelector('[data-deed="start"]')).not.toBeNull();
});

const github: IssueView = { kind: "github", ref: "acme/blog#57", title: "A search box", body: "People ask for it.", state: "open", repo: "acme/blog", project: "blog" };
const linear: IssueView = { kind: "linear", ref: "BAN-9", title: "Late fees", body: "They add up.", state: "Todo", repo: "acme/blog", project: "blog" };
const ofGitHub = "/issues/one?ref=acme%2Fblog%2357&kind=github";
const ofLinear = "/issues/one?ref=BAN-9&kind=linear";

test("a link to an issue of GitHub or Linear that has its task opens its work, and is not started again", async () => {
  answers[ofGitHub] = { ...github, task: { id: "t7", state: "waiting" } };
  await open("/?work=issue:github:acme/blog%2357");
  expect(location.search).toBe("?work=t7");
  await act(async () => root!.unmount());
  box.remove();
  answers[ofLinear] = { ...linear, task: { id: "t8", state: "done" } };
  await open("/?work=issue:linear:BAN-9");
  expect(location.search).toBe("?work=t8");
  await act(async () => root!.unmount());
  box.remove();
  // One whose task was cancelled can start once more.
  answers[ofLinear] = { ...linear, task: { id: "t8", state: "cancelled" } };
  await open("/?work=issue:linear:BAN-9");
  expect(location.search).toBe("?work=issue:linear:BAN-9");
  expect(panel()!.querySelector('[data-deed="start"]')).not.toBeNull();
});

test("an issue dragged to Running while it is open leaves no way to start it twice, and has it back when kamar refuses it", async () => {
  answers[ofGitHub] = github;
  await open("/?work=issue:github:acme/blog%2357");
  const starts = () => panel()!.querySelector('[data-deed="start"]');
  expect(starts()).not.toBeNull();
  refuse = "the plan is over";
  await drag("acme/blog#57", "working");
  expect(alerts()).toContain("the plan is over");
  expect(starts()).not.toBeNull();
  refuse = "";
  hang = true;
  await drag("acme/blog#57", "working");
  expect(starts()).toBeNull();
  expect(sent).toHaveLength(2);
});

test("a proposal opens too, and says what it is and where it is decided", async () => {
  await open();
  await click(card("proposal:x1").querySelector("a"));
  await settle();
  expect(panel()!.textContent).toContain("Trim the logs");
  expect(panel()!.textContent).toContain("kamar proposes this work");
  expect(panel()!.querySelector('a[data-deed="inbox"]')).not.toBeNull();
});

test("the plus of each column opens its own, and an issue written there is created with its capture", async () => {
  await open();
  await click(button("New issue", column("issues")));
  const note = () => $('[data-panel="idea"]');
  expect(note()!.getAttribute("aria-label")).toBe("New issue");
  await type($("textarea"), "Send receipts\nBy mail.");
  const file = new File(["abc"], "receipt.png", { type: "image/png" });
  await act(async () => void note()!.dispatchEvent(Object.assign(new Event("paste", { bubbles: true, cancelable: true }), { clipboardData: { files: [file] } })));
  await settle(30);
  expect(note()!.querySelector('[data-capture="receipt.png"]')).not.toBeNull();
  // Those of Linear are not among the projects.
  expect(note()!.textContent).not.toContain("bank");
  await click($('[data-note="issue"]'));
  expect(note()!.textContent).toContain("choose which");
  await click(button("shop", note()!));
  refuse = "no room";
  await click($('[data-note="issue"]'));
  await settle(30);
  expect(sent).toEqual([
    {
      path: "/issues",
      body: { title: "Send receipts", text: "Send receipts\nBy mail.", project: "shop", repo: "acme/shop", files: [{ name: "receipt.png", type: "image/png", data: "YWJj" }] },
    },
  ]);
  // Not taken, it is all back in its place.
  expect(alerts()).toContain("no room");
  expect(($("textarea") as HTMLTextAreaElement).value).toBe("Send receipts\nBy mail.");
  expect(note()!.querySelector('[data-capture="receipt.png"]')).not.toBeNull();
  refuse = "";
  answers["POST /issues"] = issue;
  await click($('[data-note="issue"]'));
  await settle(30);
  expect(location.search).toContain("work=issue:kamar:SHO-4");
});

test("the search finds ideas and issues, also those dropped, and brings them back", async () => {
  answers["/search?kind=idea&q=gift"] = {
    items: [
      { kind: "idea", ref: "d9", title: "Gift wrap", state: "dropped" },
      { kind: "idea", ref: "d8", title: "Gift sent", state: "issue" },
    ],
  };
  answers["/search?kind=kamar&q=gift"] = { items: [{ kind: "kamar", ref: "SHO-4", title: "Gift coupons", state: "open" }] };
  Object.assign(answers, { "/tasks": [], "/pulls": [], "/memory/notes": [], "/schedules": [], "/guards": [] });
  await open();
  await act(async () => void window.dispatchEvent(new KeyboardEvent("keydown", { key: "/", bubbles: true, cancelable: true })));
  await type($('[role="combobox"]'), "gift");
  await settle(200);
  const hits = () => [...document.querySelectorAll('[role="option"]')].map((o) => o.textContent);
  expect(hits()).toEqual(["Gift wrapIdea · discarded", "Gift couponsIssue SHO-4"]);
  refuse = "it is gone";
  await click($("[data-restore]"));
  await settle();
  expect(alerts()).toContain("it is gone");
  refuse = "";
  await click($("[data-restore]"));
  await settle();
  expect(sent.at(-1)).toEqual({ path: "/ideas/d9/restore", body: {} });
  expect([hits()[0], $("[data-restore]")]).toEqual(["Gift wrapIdea", null]);
  await click(document.querySelectorAll('[role="option"]')[1]);
  expect(location.search).toContain("work=issue:kamar:SHO-4");
});

test("the search finds the issues of GitHub and Linear too, each as its task when it has one, and says who did not answer", async () => {
  const found = (kind: string, ref: string, title: string) => ({ items: [{ kind, ref, title, state: "open" }] });
  answers["/search?kind=issue&q=box"] = { items: [...found("issue", "acme/blog#57", "A search box").items, ...found("issue", "acme/blog#58", "A box taken").items] };
  answers["/search?kind=linear&q=box"] = found("linear", "BAN-9", "Box the fees");
  Object.assign(answers, { "/search": { items: [] }, "/pulls": [], "/memory/notes": [], "/schedules": [], "/guards": [] });
  answers["/tasks"] = [{ id: "t9", state: "running", repo: "acme/blog", task: "A box taken", issue: "acme/blog#58", issue_kind: "github" }];
  await open();
  const look = async (words: string) => {
    await act(async () => void window.dispatchEvent(new KeyboardEvent("keydown", { key: "/", bubbles: true, cancelable: true })));
    await type($('[role="combobox"]'), words);
    await settle(200);
  };
  await look("box");
  const hits = [...document.querySelectorAll('[role="option"]')];
  expect(hits.slice(0, 3).map((o) => o.textContent)).toEqual(["A box takenblog · Running", "A search boxIssue acme/blog#57", "Box the feesIssue BAN-9"]);
  await click(hits[2]);
  expect(location.search).toBe("?work=issue:linear:BAN-9");
  answers["/tasks"] = [];
  answers["/search?kind=linear&q=fees"] = { items: [], errors: { linear: "Linear is away" } };
  await look("fees");
  expect(alerts()).toContain("Linear is away");
});

test("a phone has the ideas in a tab of their own, whose menu opens with a long press", async () => {
  phone = true;
  await open();
  expect([...document.querySelectorAll<HTMLElement>("[data-tab]")].map((x) => x.dataset.tab)).toEqual(["ideas", "issues", "working", "waiting", "ended"]);
  vi.useFakeTimers();
  const touch = Object.assign(new Event("touchstart", { bubbles: true }), { touches: [{ clientX: 5, clientY: 5 }] });
  await act(async () => void card("d1").dispatchEvent(touch));
  await act(async () => void (await vi.advanceTimersByTimeAsync(500)));
  vi.useRealTimers();
  await click($('[data-does="issue"]'));
  await settle();
  expect(sent).toEqual([{ path: "/ideas/d1/issue", body: { project: "shop", repo: "acme/shop" } }]);
});

test("a link to an issue that runs opens the work of its task", async () => {
  answers["/issues/one?ref=SHO-4&kind=kamar"] = { ...issue, state: "running", task: { id: "t5", state: "running" } };
  await open("/?work=issue:kamar:SHO-4");
  expect(location.search).toBe("?work=t5");
});

test("an idea kamar does not take comes back with what was written, and stays when the app closes", async () => {
  await open();
  await act(async () => void window.dispatchEvent(new KeyboardEvent("keydown", { key: "c", bubbles: true, cancelable: true })));
  await type($("textarea"), "Loyalty points");
  await act(async () => root!.unmount());
  box.remove();
  await open();
  await act(async () => void window.dispatchEvent(new KeyboardEvent("keydown", { key: "c", bubbles: true, cancelable: true })));
  expect(($("textarea") as HTMLTextAreaElement).value).toBe("Loyalty points");
  refuse = "no room";
  await click($('[data-note="idea"]'));
  await settle(30);
  expect(sent).toEqual([{ path: "/ideas", body: { text: "Loyalty points", project: "", files: [] } }]);
  expect(cards("ideas")).toEqual(["d1", "d2"]);
  expect(alerts()).toContain("no room");
  expect(($("textarea") as HTMLTextAreaElement).value).toBe("Loyalty points");
});

test("an idea is edited where it is read, and its project goes back when kamar refuses it", async () => {
  await open("/?work=idea:d1");
  await click(button("Edit: The idea", panel()!));
  const field = panel()!.querySelector("textarea")!;
  await type(field, "Gift cards with a date");
  answers["/ideas/d1"] = { ...idea, text: "Gift cards with a date" };
  await act(async () => field.blur());
  await settle();
  expect(sent).toEqual([{ path: "/ideas/d1", body: { text: "Gift cards with a date" } }]);
  expect(card("d1").textContent).toContain("Gift cards");
  refuse = "it is an issue by now";
  await click(panel()!.querySelector('[data-picks="Project"]'));
  await click($('[data-pick="blog"]'));
  await settle();
  expect(sent[1]).toEqual({ path: "/ideas/d1", body: { project: "blog" } });
  expect(panel()!.querySelector('[data-picks="Project"]')!.textContent).toContain("shop");
  expect(alerts()).toContain("it is an issue by now");
});

test("a capture taken out comes back when undone or refused, and kamar is told of those that stay", async () => {
  await open("/?work=idea:d1");
  vi.useFakeTimers();
  const wait = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
  await click(button("Take out: card.png", panel()!));
  expect(panel()!.querySelector("[data-capture]")).toBeNull();
  await click(button("Undo"));
  expect(panel()!.querySelector("[data-capture]")).not.toBeNull();
  refuse = "it is not open";
  await click(button("Take out: card.png", panel()!));
  await wait(5_100);
  expect(sent).toEqual([{ path: "/ideas/d1", body: { keep: [] } }]);
  expect(panel()!.querySelector("[data-capture]")).not.toBeNull();
  expect(alerts()).toContain("it is not open");
});

test("a label is written and there it is, and leaves when kamar refuses it", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const labels = () => [...panel()!.querySelectorAll<HTMLElement>("[data-label]")].map((l) => l.dataset.label);
  const field = panel()!.querySelector('input[aria-label="New label"]')!;
  refuse = "it is not open";
  await type(field, "checkout");
  await act(async () => void field.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true })));
  await settle();
  expect(sent).toEqual([{ path: "/issues/SHO-4", body: { labels: ["prices", "checkout"] } }]);
  expect(labels()).toEqual(["prices"]);
  expect(alerts()).toContain("it is not open");
});

test("an issue that was discarded is brought back from where it is read", async () => {
  answers["/issues/one?ref=SHO-4&kind=kamar"] = { ...issue, state: "dropped" };
  await open("/?work=issue:kamar:SHO-4");
  expect(panel()!.querySelector('[data-deed="start"]')).toBeNull();
  refuse = "its project is gone";
  await click(panel()!.querySelector('[data-deed="restore"]'));
  await settle();
  expect(sent).toEqual([{ path: "/issues/SHO-4/restore", body: {} }]);
  expect(panel()!.querySelector('[data-deed="restore"]')).not.toBeNull();
  expect(alerts()).toContain("its project is gone");
});

test("the board comes whole in one request, and so does each idea and each issue", async () => {
  await open();
  const of = (words: RegExp) => asked.filter((p) => words.test(p));
  expect(of(/^\/(board|ideas|issues|captures)/)).toEqual(["/board"]);
  asked = [];
  await click(card("SHO-4").querySelector("a"));
  await settle();
  expect(panel()!.textContent).toContain("Old coupons still work.");
  // The one beside it is asked for behind it, to pass to it with no wait.
  expect(of(/SHO-4/)).toEqual(["/issues/one?ref=SHO-4&kind=kamar"]);
  expect(asked.every((p) => p.startsWith("/issues/one?ref="))).toBe(true);
  await click(card("proposal:x1").querySelector("a"));
  await settle();
  expect(of(/x1/)).toEqual([]);
});

test("creating an issue from the panel of ideas asks for the repository, which stays in sight once chosen", async () => {
  await open();
  await click(button("Note an idea", column("ideas")));
  await type($("textarea"), "Reading time");
  const note = $('[data-panel="idea"]')!;
  await click(button("blog", note));
  expect(note.textContent).not.toContain("acme/theme");
  await click($('[data-note="issue"]'));
  expect(note.textContent).toContain("more than one repository");
  await click(button("acme/theme", note));
  expect(button("acme/theme", note)?.getAttribute("aria-pressed")).toBe("true");
  await click($('[data-note="issue"]'));
  await settle(30);
  expect(sent).toEqual([{ path: "/issues", body: { title: "Reading time", text: "Reading time", project: "blog", repo: "acme/theme", files: [] } }]);
});

test("an issue nobody has defined shows what was written with its lines, and asks for nothing that is not there", async () => {
  const bare = { why: "", what: null, done_when: null, out: null, decided: null };
  answers["/issues/one?ref=BLO-2&kind=kamar"] = { ...issue, ref: "BLO-2", title: "Reading mode", own: { ...issue.own!, text: "Reading mode\nWith big letters", definition: bare } };
  await open("/?work=issue:kamar:BLO-2");
  expect(panel()!.textContent).toContain("Reading mode\nWith big letters");
  expect(panel()!.textContent).not.toContain("What you said");
  expect(button("Add: Decided", panel()!)).toBeDefined();
});
