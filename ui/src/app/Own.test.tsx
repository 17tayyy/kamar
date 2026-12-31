import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Board } from "~/data/board";
import type { Definition, IdeaView, IssueView } from "~/data/own";
import { settingsDouble } from "./settingsDouble";
import { endTimers } from "./endTimers";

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
const proposal = { id: "x1", state: "pending", why: "Issues", items: [{ kind: "issue", title: "Trim the logs", team: "OPS" }], created: at };
let refuse = "";
// hang has kamar take what it is sent and never say so.
let hang = false;
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

// disk is the little of IndexedDB the captures are kept with, which is there when the app opens again.
function disk() {
  const kept = new Map<string, unknown>();
  const request = (result?: unknown) => {
    const asked: { result?: unknown; transaction: object; onsuccess?: () => void } = { result, transaction: {} };
    void Promise.resolve().then(() => asked.onsuccess?.());
    return asked;
  };
  const store = {
    put: (all: unknown, key: string) => request(void kept.set(key, structuredClone(all))),
    get: (key: string) => request(structuredClone(kept.get(key))),
    delete: (key: string) => request(void kept.delete(key)),
  };
  return { open: () => request({ transaction: () => ({ objectStore: () => store }), close() {} }) };
}

endTimers();
beforeEach(() => {
  vi.stubGlobal("indexedDB", disk());
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  localStorage.setItem("kamar.board.view", "columns");
  sent = [];
  asked = [];
  refuse = "";
  hang = false;
  phone = false;
  answers = {
    "/me": {},
    "/frame": frame,
    "/board": board,
    "/ideas/d1": idea,
    "/issues/one?ref=SHO-4&kind=kamar": issue,
    "/proposals/x1": proposal,
    "/settings/window": settingsDouble(),
  };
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
  await settle();
}

async function close() {
  await act(async () => root!.unmount());
  root = undefined;
  box.remove();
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
  for (const words of ["Dark mode", "2"]) expect(card("d2").textContent).toContain(words);
  expect([...column("issues").querySelectorAll<HTMLElement>("[data-ref]")].map((r) => r.dataset.ref)).toEqual(["kamar", "kamar", "github", "linear"]);
  expect(card("BLO-2").textContent).toContain("Not defined");
  expect(await menuOf("d1")).toEqual(["open", "issue", "link", "drop"]);
  expect(await menuOf("d2")).toEqual(["open", "issue", "first", "link", "drop"]);
  expect(await menuOf("SHO-4")).toEqual(["open", "start", "move", "link", "drop"]);
  expect(await menuOf("BLO-2")).toEqual(["open", "start", "first", "move", "link", "drop"]);
  expect(await menuOf("BAN-9")).toEqual(["open", "start", "link"]);
  // One that waits for its review and for its decisions is one, in the inbox.
  await click($('[data-page="inbox"]'));
  expect([...document.querySelectorAll<HTMLElement>("[data-inbox] [data-card]")].map((c) => c.dataset.card)).toEqual(["proposal:x1", "p1"]);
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

test("an idea, an issue and a proposal open beside the pull requests as a work does, and what they lead to opens there", async () => {
  answers["/prs"] = { yours: [], others: [], bots: [], working: [], merged: [], recent: 0, repos: [], authors: [] };
  answers["POST /ideas/d1/issue"] = issue;
  await open("/pulls?q=cart&work=issue:kamar:SHO-4");
  await settle(30);
  // What the board knows of it is there too: the column it is in and what its menu does.
  expect($("[data-prs]")).not.toBeNull();
  expect(panel()!.querySelector("header")!.textContent).toContain("Issues");
  await click(button("More actions", panel()!));
  expect([...document.querySelectorAll<HTMLElement>("[data-does]")].map((d) => d.dataset.does)).toEqual(["start", "move", "link", "drop"]);
  await act(async () => void window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  await click(panel()!.querySelector("[data-idea]"));
  await settle(30);
  expect(location.pathname + location.search).toBe("/pulls?q=cart&work=idea:d1");
  expect(panel()!.textContent).toContain("For a birthday.");
  await click(panel()!.querySelector('[data-deed="issue"]'));
  await settle(30);
  expect(location.pathname + location.search).toBe("/pulls?q=cart&work=issue:kamar:SHO-4");
  expect(panel()!.textContent).toContain("Old coupons still work.");
  await click(button("Close", panel()!));
  expect([location.pathname + location.search, panel()]).toEqual(["/pulls?q=cart", null]);
  await close();
  await open("/pulls?work=wait:proposal:x1");
  await settle(30);
  expect(panel()!.textContent).toContain("Trim the logs");
});

const past = { bars: [], counts: { production: 0, to_release: 0, failed: 0, report: 0, cancelled: 0 }, days: [] };

test("an idea and what it leads to open beside the history too, with its filter", async () => {
  answers["/history"] = answers["/history?q=cart"] = past;
  answers["POST /ideas/d1/issue"] = issue;
  await open("/tasks?q=cart&work=idea:d1");
  await settle(30);
  expect($("[data-history]")).not.toBeNull();
  expect(panel()!.querySelector("header")!.textContent).toContain("Ideas");
  await click(panel()!.querySelector('[data-deed="issue"]'));
  await settle(30);
  expect(location.pathname + location.search).toBe("/tasks?q=cart&work=issue:kamar:SHO-4");
  expect(panel()!.textContent).toContain("Old coupons still work.");
  await click(button("Close", panel()!));
  expect([location.pathname + location.search, panel()]).toEqual(["/tasks?q=cart", null]);
});

for (const [what, id] of [
  ["proposal", "wait:proposal:gone"],
  ["setup", "wait:setup:acme/shop"],
])
  for (const page of ["/", "/pulls", "/tasks"])
    test(`a ${what} that waits no more says so at ${page}, and does not load for ever`, async () => {
      answers["/history"] = past;
      answers["/prs"] = { yours: [], others: [], bots: [], working: [], merged: [], recent: 0, repos: [], authors: [] };
      const now = fetch;
      vi.stubGlobal("fetch", async (url: string, init?: RequestInit) =>
        url.endsWith("/proposals/gone") ? Response.json({ error: "no such proposal: gone" }, { status: 404 }) : now(url, init),
      );
      await open(`${page}?work=${id}`);
      await settle(30);
      expect(panel()!.querySelector('[role="alert"]')!.textContent).toBe("It no longer waits for you: it is decided, or kamar took it back.");
      // Beside the inbox something is always open: one that waits is a press away.
      if (page === "/") {
        await click(card("proposal:x1").querySelector("a"));
        return void expect([button("Close", panel()!), panel()!.querySelector('[role="alert"]')]).toEqual([undefined, null]);
      }
      await click(button("Close", panel()!));
      expect([location.pathname + location.search, panel()]).toEqual([page, null]);
    });

test("a proposal says why it does not open while kamar cannot be reached, and opens once it can", async () => {
  answers["/prs"] = { yours: [], others: [], bots: [], working: [], merged: [], recent: 0, repos: [], authors: [] };
  const now = fetch;
  let down = true;
  vi.stubGlobal("fetch", (url: string, init?: RequestInit) => (down && /\/(board|proposals\/x1)$/.test(url) ? Promise.reject(new Error("the network is down")) : now(url, init)));
  await open("/pulls?work=wait:proposal:x1");
  await settle(30);
  expect(panel()!.querySelector('[role="alert"]')!.textContent).toContain("This needs kamar to answer");
  down = false;
  await click(button("Try again", panel()!));
  await settle(30);
  expect(panel()!.textContent).toContain("Trim the logs");
});

test("an issue open beside the pull requests gives way to its work there once it has one", async () => {
  answers["/prs"] = { yours: [], others: [], bots: [], working: [], merged: [], recent: 0, repos: [], authors: [] };
  answers["/issues/one?ref=SHO-4&kind=kamar"] = { ...issue, state: "running", task: { id: "t9", state: "running" } };
  await open("/pulls?work=issue:kamar:SHO-4");
  await settle(30);
  expect(location.pathname + location.search).toBe("/pulls?work=t9");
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
  await close();
  answers[ofLinear] = { ...linear, task: { id: "t8", state: "done" } };
  await open("/?work=issue:linear:BAN-9");
  expect(location.search).toBe("?work=t8");
  await close();
  // One whose task was cancelled can start once more.
  answers[ofLinear] = { ...linear, task: { id: "t8", state: "cancelled" } };
  await open("/?work=issue:linear:BAN-9");
  expect(location.search).toBe("?work=issue:linear:BAN-9");
  expect(panel()!.querySelector('[data-deed="start"]')).not.toBeNull();
});

test("an issue of Linear says the project and the repository its card has, and starts there", async () => {
  answers[ofLinear] = { ...linear, repo: undefined, project: "Payments" };
  answers["/board"] = { ...board, issues: board.issues.map((i) => (i.issue === "BAN-9" ? { ...i, repo: "acme/blog", project: "blog" } : i)) };
  await open("/?work=issue:linear:BAN-9");
  const rail = panel()!.querySelector("[data-rail]")!;
  // The mark of its project is in it, with its first letter.
  expect(rail.textContent).toBe("ProjectBblogRepositoryacme/blog");
  await click(panel()!.querySelector('[data-deed="start"]'));
  await settle();
  expect(sent[0]).toMatchObject({ path: "/issues/take", body: { ref: "BAN-9", repo: "acme/blog" } });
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

test("a proposal opens too, and is decided there", async () => {
  await open("/");
  await click(card("proposal:x1").querySelector("a"));
  await settle();
  expect(panel()!.textContent).toContain("Trim the logs");
  expect(panel()!.querySelector('[data-deed="create"]')!.textContent).toBe("Create the issue");
  expect(panel()!.querySelector('a[href*="inbox"]')).toBeNull();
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
  // Not taken, it is all back in its place, with what was not done and why.
  expect(alerts()).toContain("The issue was not created: no room");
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
  const works = hits.map((o) => o.textContent).filter((says) => says !== "InboxGo to");
  expect(works.slice(0, 3)).toEqual(["A box takenblog · Running", "A search boxIssue acme/blog#57", "Box the feesIssue BAN-9"]);
  await click(hits.find((o) => o.textContent === "Box the feesIssue BAN-9"));
  expect(location.search).toBe("?work=issue:linear:BAN-9");
  answers["/tasks"] = [];
  answers["/search?kind=linear&q=fees"] = { items: [], errors: { linear: "Linear is away" } };
  await look("fees");
  expect(alerts()).toContain("Linear is away");
});

test("the row chosen in the search stays under the Enter when Linear answers late", async () => {
  Object.assign(answers, { "/search": { items: [] }, "/tasks": [], "/pulls": [], "/memory/notes": [], "/schedules": [], "/guards": [] });
  delete answers["/search?kind=linear&q=inbox"];
  let answer = () => {};
  const late = new Promise<Response>((done) => (answer = () => done(Response.json({ items: [{ kind: "linear", ref: "BAN-9", title: "Files for the fees", state: "Todo" }] }))));
  const now = fetch;
  vi.stubGlobal("fetch", (url: string, init?: RequestInit) => (url.includes("kind=linear") ? late : now(url, init)));
  await open();
  await key("/");
  const field = $('[role="combobox"]')!;
  await type(field, "files");
  await settle(200);
  const rows = () => [...document.querySelectorAll('[role="option"]')].map((o) => o.textContent + (o.getAttribute("aria-selected") === "true" ? " <" : ""));
  const before = rows();
  expect(before[0]).toMatch(/^Files that come closed.* <$/);
  await act(async () => answer());
  await settle();
  expect(rows()).toEqual([...before, "Files for the feesIssue BAN-9"]);
  await act(async () => void field.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true })));
  expect(location.pathname + location.search + location.hash).toBe("/board?settings=general#opt-generated");
});

test("a phone has the groups side by side too, and the menu of an idea opens with a long press", async () => {
  phone = true;
  await open();
  expect([...document.querySelectorAll<HTMLElement>("[data-board-column]")].map((x) => x.dataset.boardColumn)).toEqual(["ideas", "issues", "working", "review", "ended"]);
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
  await close();
  await open();
  await act(async () => void window.dispatchEvent(new KeyboardEvent("keydown", { key: "c", bubbles: true, cancelable: true })));
  expect(($("textarea") as HTMLTextAreaElement).value).toBe("Loyalty points");
  refuse = "no room";
  await click($('[data-note="idea"]'));
  await settle(30);
  expect(sent).toEqual([{ path: "/ideas", body: { text: "Loyalty points", project: "", files: [] } }]);
  expect(cards("ideas")).toEqual(["d1", "d2"]);
  expect(alerts()).toContain("The idea was not saved: no room");
  expect(document.body.textContent).not.toContain("Noted in Ideas");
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

const labels = () => [...panel()!.querySelectorAll<HTMLElement>("[data-label]")].map((l) => l.dataset.label);
const labelFields = () => [...panel()!.querySelectorAll<HTMLInputElement>('input[aria-label="New label"]')];
const enter = (field: Element) => act(async () => void field.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true })));
const written = () => labelFields().map((f) => f.value);

test("a label is written and there it is, and leaves when kamar refuses it", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const field = labelFields()[0];
  refuse = "it is not open";
  await type(field, "checkout");
  await enter(field);
  await settle();
  expect(sent).toEqual([{ path: "/issues/SHO-4", body: { labels: ["prices", "checkout"] } }]);
  expect(labels()).toEqual(["prices"]);
  expect(alerts()).toContain("it is not open");
  // What was written is back in its field, to be sent again: leaving the field alone does not.
  expect(written()).toEqual(["checkout"]);
  await act(async () => field.focus());
  await act(async () => field.blur());
  await settle(30);
  expect([written(), panel()!.querySelectorAll("[data-unsaved]").length, sent.length]).toEqual([["checkout"], 1, 1]);
  await act(async () => field.focus());
  await type(field, "checkouts");
  await act(async () => field.blur());
  await settle(30);
  expect([written(), sent[1].body]).toEqual([["checkouts"], { labels: ["prices", "checkouts"] }]);
  refuse = "";
  const now = { ...issue, labels: ["prices", "checkouts"] };
  answers["POST /issues/SHO-4"] = answers["/issues/one?ref=SHO-4&kind=kamar"] = now;
  await click(button("Save", panel()!));
  await settle(30);
  expect(sent).toHaveLength(3);
  expect([labels(), written(), panel()!.querySelector("[data-unsaved]")]).toEqual([["prices", "checkouts"], [""], null]);
});

test("a label half written is in its field when the app opens again, and leaves once it is let go", async () => {
  const at = "/?work=issue:kamar:SHO-4";
  await open(at);
  await act(async () => labelFields()[0].focus());
  await type(labelFields()[0], "check");
  await close();
  await open(at);
  expect([written(), sent]).toEqual([["check"], []]);
  await click(button("Leave it as it was", panel()!));
  expect([written(), panel()!.querySelector("[data-unsaved]")]).toEqual([[""], null]);
  await close();
  await open(at);
  expect(written()).toEqual([""]);
});

test("a label that was on its way when the app closed is in its field, unless kamar has it by now", async () => {
  const at = "/?work=issue:kamar:SHO-4";
  await open(at);
  hang = true;
  await type(labelFields()[0], "checkout");
  await enter(labelFields()[0]);
  expect(labels()).toEqual(["prices", "checkout"]);
  await close();
  await open(at);
  await settle(30);
  expect([labels(), written()]).toEqual([["prices"], ["checkout"]]);
  await close();
  answers["/issues/one?ref=SHO-4&kind=kamar"] = { ...issue, labels: ["prices", "Checkout"] };
  await open(at);
  await settle(30);
  expect([labels(), written()]).toEqual([["prices", "Checkout"], [""]]);
  // Taken out later, it is not offered again.
  answers["/issues/one?ref=SHO-4&kind=kamar"] = issue;
  await close();
  await open(at);
  await settle(30);
  expect([labels(), written()]).toEqual([["prices"], [""]]);
});

test("two labels kamar does not take wait each in a field of its own, beside one half written", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const { next } = held();
  const field = labelFields()[0];
  await act(async () => field.focus());
  for (const label of ["checkout", "mail"]) {
    await type(field, label);
    await enter(field);
  }
  await type(field, "half");
  await next("fail");
  await next("fail");
  expect([labels(), written()]).toEqual([["prices"], ["half", "checkout", "mail"]]);
  expect(document.activeElement).toBe(field);
});

test("the field of a label not taken stays while it is written in, though it is emptied for another", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const { next, waiting } = held();
  const first = labelFields()[0];
  for (const label of ["checkout", "mail"]) {
    await type(first, label);
    await enter(first);
  }
  await next("fail");
  await next("fail");
  expect(written()).toEqual(["checkout", "mail"]);
  const field = labelFields()[1];
  await act(async () => field.focus());
  await type(field, "");
  expect([document.activeElement === field, written()]).toEqual([true, ["checkout", ""]]);
  await type(field, "c");
  await type(field, "cards");
  expect($('[data-panel="idea"]')).toBeNull();
  await enter(field);
  expect(labels()).toEqual(["prices", "cards"]);
  // Another can follow it, and leaving the field with nothing in it takes it away.
  expect([document.activeElement === field, written()]).toEqual([true, ["checkout", ""]]);
  await act(async () => field.blur());
  expect(written()).toEqual(["checkout"]);
  expect(waiting).toHaveLength(1);
  await next("fail");
  expect(written()).toEqual(["checkout", "cards"]);
  // Let go of with its button, no empty field is left of it.
  const leave = [...panel()!.querySelectorAll<HTMLElement>("[data-rail] [data-unsaved] button")].at(-1)!;
  await act(async () => leave.focus());
  await click(leave);
  expect(written()).toEqual(["checkout"]);
});

for (const [name, box, says] of [
  ["What changes", "what:new", "Something else."],
  ["What changes", "what:new2", "Something else."],
  ["What you said", "decided:new", "Something else."],
  ["What you said", "decided:new2", "Something else."],
])
  test(`what waits for "${name}" (${box}) stays in its field while it is written over, also where it says what is there`, async () => {
    localStorage.setItem("kamar.draft:issue:SHO-4:" + box, says);
    await open("/?work=issue:kamar:SHO-4");
    await settle();
    const field = [...panel()!.querySelectorAll("textarea")].find((f) => f.value === says)!;
    await act(async () => field.focus());
    for (const now of ["", name === "What changes" ? "A coupon has a last day." : "It ends at midnight.", "Another."]) {
      await type(field, now);
      await settle();
      expect([document.activeElement === field, field.value]).toEqual([true, now]);
    }
    await type(field, "");
    await act(async () => field.blur());
    expect(panel()!.querySelector("textarea")).toBeNull();
    expect(sent).toEqual([]);
  });

const inCart = "It says so in the cart.";
for (const [name, list, one, said] of [
  ["What changes", "what", inCart, inCart],
  ["Stays out", "out", inCart, inCart],
  ["What you said", "decided", { what: inCart, by: "person" }, inCart],
  ["Done when", "done", { point: inCart, proof: "a test" }, JSON.stringify({ point: inCart, proof: "a test" })],
] as [string, "what" | "out" | "decided" | "done", object | string, string][])
  for (const next of ["new", "new2"])
    test(`what waits for "${name}" (${next}) is not added again when kamar turns out to have it while its field is written in`, async () => {
      const at = "/issues/one?ref=SHO-4&kind=kamar";
      localStorage.setItem(`kamar.draft:issue:SHO-4:${list}:${next}`, said);
      await open("/?work=issue:kamar:SHO-4");
      const field = panel()!.querySelector("textarea")!;
      expect(field.value).toBe(inCart);
      await act(async () => field.focus());
      const def = issue.own!.definition;
      const key = list === "done" ? "done_when" : list;
      answers[at] = { ...issue, own: { ...issue.own!, definition: { ...def, [key]: [...def[key]!, one] } } };
      await act(async () => (await import("~/data/api")).again(at));
      await settle(30);
      const shown = () => [...panel()!.querySelectorAll("[data-shown]")].filter((e) => e.textContent!.includes(inCart)).length;
      expect([document.activeElement === field, shown()]).toEqual([true, 1]);
      await act(async () => field.blur());
      await settle(30);
      expect([sent, kept(), panel()!.querySelector("textarea"), shown()]).toEqual([[], [], null, 1]);
    });

test("a label taken out while it was on its way is not offered again", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const { next } = held();
  await type(labelFields()[0], "checkout");
  await enter(labelFields()[0]);
  await click(button("Take out: checkout", panel()!));
  await next("take", 1);
  await next("fail");
  expect([labels(), written()]).toEqual([["prices"], [""]]);
});

test("a press counts though what it is on moves as the field being written closes", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const picker = panel()!.querySelector('[data-picks="Project"]')!;
  // The browser gives the click to what holds where the press began and where it ended.
  const mouse = (on: Element, type: string, at: number) =>
    act(async () => void on.dispatchEvent(new MouseEvent(type, { bubbles: true, cancelable: true, detail: 1, clientX: 40, clientY: at })));
  const picks = () => document.querySelectorAll("[data-pick]").length;
  await mouse(picker, "mousedown", 90);
  await mouse(panel()!.querySelector("[data-rail]")!, "click", 140);
  expect(picks()).toBe(0);
  await mouse(picker, "mousedown", 90);
  await mouse(panel()!.querySelector("[data-rail]")!, "click", 90);
  expect(picks()).toBeGreaterThan(0);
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

test("the board comes whole in one request, and so does each idea, each issue and each proposal", async () => {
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
  await click($('[data-page="inbox"]'));
  await click(card("proposal:x1").querySelector("a"));
  await settle();
  expect(of(/x1/)).toEqual(["/proposals/x1"]);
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

const key = (k: string) => act(async () => void window.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
const paste = async (on: Element, name: string) => {
  const files = [new File(["abc"], name, { type: "image/png" })];
  await act(async () => void on.dispatchEvent(Object.assign(new Event("paste", { bubbles: true, cancelable: true }), { clipboardData: { files } })));
  await settle(30);
};
const captures = (within: Element) => [...within.querySelectorAll<HTMLElement>("[data-capture]")].map((c) => c.dataset.capture);

test("what was on its way when the app closed is there when it opens again, with its captures", async () => {
  await open();
  await key("c");
  await type($("textarea"), "Loyalty points\nOne for each euro.");
  await click(button("blog", $('[data-panel="idea"]')!));
  await paste($('[data-panel="idea"]')!, "points.png");
  hang = true;
  await click($('[data-note="idea"]'));
  await settle(30);
  expect(sent).toHaveLength(1);
  // Another can be written meanwhile, in a panel with nothing of the first.
  await key("c");
  expect([($("textarea") as HTMLTextAreaElement).value, captures($('[data-panel="idea"]')!)]).toEqual(["", []]);
  await type($("textarea"), "A shorter menu");
  await close();
  hang = false;
  await open();
  await settle(30);
  expect(document.body.textContent).toContain("kamar may not have what you were noting");
  await key("c");
  await settle(30);
  const note = $('[data-panel="idea"]')!;
  expect(($("textarea") as HTMLTextAreaElement).value).toBe("Loyalty points\nOne for each euro.\n\nA shorter menu");
  expect(captures(note)).toEqual(["points.png"]);
  expect(button("blog", note)?.getAttribute("aria-pressed")).toBe("true");
  await click($('[data-note="idea"]'));
  await settle(30);
  expect(sent[1]).toMatchObject({ path: "/ideas", body: { project: "blog", files: [{ name: "points.png", type: "image/png", data: "YWJj" }] } });
  // Once kamar has it, nothing of it is left here.
  await close();
  await open();
  await key("c");
  await settle(30);
  expect([($("textarea") as HTMLTextAreaElement).value, captures($('[data-panel="idea"]')!)]).toEqual(["", []]);
});

// slowly has kamar answer what is noted only when told whether it takes it.
function slowly() {
  const ends: ((took: boolean) => void)[] = [];
  const now = fetch;
  vi.stubGlobal("fetch", (url: string, init?: RequestInit) =>
    /\/(ideas|issues)$/.test(url) && init?.method === "POST"
      ? new Promise((done) => ends.push((took) => done(took ? now(url, init) : Response.json({ error: "no room" }, { status: 400 }))))
      : now(url, init),
  );
  return ends;
}

test("an idea kamar does not take comes back with its project when it takes the next one", async () => {
  await open();
  const ends = slowly();
  await key("c");
  await type($("textarea"), "Loyalty points");
  await click(button("blog", $('[data-panel="idea"]')!));
  await click($('[data-note="idea"]'));
  await key("c");
  await type($("textarea"), "A shorter menu");
  await click($('[data-note="idea"]'));
  await act(async () => ends[0](false));
  await act(async () => ends[1](true));
  await settle(30);
  const note = $('[data-panel="idea"]')!;
  expect(($("textarea") as HTMLTextAreaElement).value).toBe("Loyalty points");
  expect(button("blog", note)?.getAttribute("aria-pressed")).toBe("true");
});

const elsewhere: [string, () => Promise<unknown>][] = [
  ["on another page", () => click($('[data-page="history"]'))],
  ["reading something else", () => click(card("SHO-4").querySelector("a"))],
];
const here = () => location.pathname + location.search;
const openIn = (role: string) => button("Open", [...document.querySelectorAll(`[role="${role}"]`)].findLast((n) => button("Open", n)) ?? document.createElement("p"));

for (const [where, leave] of elsewhere)
  for (const [what, says] of [
    ["idea", "The idea was not saved: no room"],
    ["issue", "The issue was not created: no room"],
  ])
    test(`an ${what} kamar does not take leaves who is ${where} there, with what they wrote a press away`, async () => {
      await open();
      const ends = slowly();
      await key("c");
      const note = () => $('[data-panel="idea"]');
      await type($("textarea"), "Loyalty points");
      await click(button("shop", note()!));
      await paste(note()!, "points.png");
      await click($(`[data-note="${what}"]`));
      await leave();
      const at = here();
      expect(at).not.toBe("/board");
      await act(async () => ends[0](false));
      await settle(30);
      expect([here(), note()]).toEqual([at, null]);
      expect(alerts()).toContain(says);
      await click(openIn("alert"));
      await settle(30);
      expect([here(), note()!.getAttribute("aria-label")]).toEqual(["/board", what === "issue" ? "New issue" : "Note an idea"]);
      expect([($("textarea") as HTMLTextAreaElement).value, captures(note()!)]).toEqual(["Loyalty points", ["points.png"]]);
    });

for (const [where, start] of [
  ["searching", async () => (await key("/"), $('[role="combobox"]')!)],
  [
    "answering a question",
    async () => {
      await click($('[data-page="inbox"]'));
      await settle(20);
      return panel()!.querySelector("textarea")!;
    },
  ],
] as [string, () => Promise<HTMLElement>][])
  test(`an idea kamar does not take opens nothing over who is ${where}`, async () => {
    answers["/work/w1"] = {
      task: {
        id: "w1",
        state: "waiting",
        task: "Say goodbye",
        asked: "",
        repo: "acme/shop",
        source: "",
        created: at,
        question: "Which word?",
        can_go_on: true,
        decision: { options: [], question: "Which word?" },
      },
    };
    answers["/board"] = { ...board, waiting: [{ key: "w1", kind: "question", task: "w1", title: "Say goodbye", project: "shop", question: "Which word?" }] };
    await open();
    const ends = slowly();
    await key("c");
    await type($("textarea"), "Loyalty points");
    await click($('[data-note="idea"]'));
    const field = await start();
    await act(async () => field.focus());
    await type(field, "good");
    await act(async () => ends[0](false));
    await settle(30);
    expect([document.activeElement === field, (field as HTMLInputElement).value, $('[data-panel="idea"]')]).toEqual([true, "good", null]);
    expect(alerts()).toContain("The idea was not saved: no room");
    await click(openIn("alert"));
    await settle(30);
    expect(($('[data-panel="idea"] textarea') as HTMLTextAreaElement).value).toBe("Loyalty points");
  });

test("an issue created leaves who writes another idea or is elsewhere there, and is a press away", async () => {
  await open();
  const ends = slowly();
  answers["POST /issues"] = issue;
  const create = async () => {
    await key("c");
    await type($("textarea"), "Coupons that expire");
    await click(button("shop", $('[data-panel="idea"]')!));
    await click($('[data-note="issue"]'));
  };
  await create();
  await key("c");
  await type($("textarea"), "Another one");
  await act(async () => ends[0](true));
  await settle(30);
  expect([here(), ($("textarea") as HTMLTextAreaElement).value]).toEqual(["/board", "Another one"]);
  expect(document.body.textContent).toContain("Issue created");
  await type($("textarea"), "");
  await create();
  await click($('[data-page="history"]'));
  const at = here();
  await act(async () => ends[1](true));
  await settle(30);
  expect(here()).toBe(at);
  await click(openIn("status"));
  expect(here()).toBe("/board?work=issue:kamar:SHO-4");
});

test("an idea can be opened from what says it was noted, wherever one is, once kamar has it", async () => {
  await open();
  const ends = slowly();
  answers["POST /ideas"] = idea;
  await key("c");
  await type($("textarea"), "Gift cards");
  await click($('[data-note="idea"]'));
  expect(document.body.textContent).toContain("Noted in Ideas");
  expect(openIn("status")).toBeUndefined();
  await click($('[data-page="history"]'));
  await act(async () => ends[0](true));
  await settle(30);
  expect(here()).toMatch(/^\/tasks/);
  await click(openIn("status"));
  await settle();
  expect(here()).toBe("/board?work=idea:d1");
  expect(panel()!.textContent).toContain("For a birthday.");
});

test("captures given to an issue stay when kamar refuses them or the app closes, and are sent again", async () => {
  const at = "/?work=issue:kamar:SHO-4";
  const left = () => panel()!.querySelector("[data-unsent]");
  await open(at);
  refuse = "no room";
  await paste(panel()!.querySelector("[data-work-body]")!, "old.png");
  expect(alerts()).toContain("no room");
  expect(captures(left()!)).toEqual(["old.png"]);
  refuse = "";
  hang = true;
  await click(button("Save", left()!));
  await settle(30);
  expect(left()).toBeNull();
  await close();
  hang = false;
  await open(at);
  await settle(30);
  expect(captures(left()!)).toEqual(["old.png"]);
  expect(left()!.textContent).toContain("Not saved yet");
  await click(button("Save", left()!));
  await settle(30);
  expect(left()).toBeNull();
  const body = { files: [{ name: "old.png", type: "image/png", data: "YWJj" }] };
  expect(sent).toEqual([1, 2, 3].map(() => ({ path: "/issues/SHO-4", body })));
  await close();
  await open(at);
  await settle(30);
  expect(left()).toBeNull();
});

test("a text and a point on their way when the app closed come back to their fields, unless kamar took them", async () => {
  const at = "/?work=issue:kamar:SHO-4";
  await open(at);
  hang = true;
  await click(button("Edit: Why", panel()!));
  await type(panel()!.querySelector("textarea"), "Old coupons cost money.");
  await act(async () => panel()!.querySelector("textarea")!.blur());
  await click(button("Edit: Done when", panel()!));
  await type(panel()!.querySelector('textarea[aria-label="How it is checked"]'), "two tests");
  await act(async () => (document.activeElement as HTMLElement).blur());
  await settle();
  expect(panel()!.querySelector("[data-unsaved]")).toBeNull();
  await close();
  hang = false;
  // It had taken why, and not the point.
  const now = { ...issue.own!.definition, why: "Old coupons cost money." };
  answers["/issues/one?ref=SHO-4&kind=kamar"] = { ...issue, own: { ...issue.own!, definition: now } };
  await open(at);
  expect(panel()!.querySelectorAll("[data-unsaved]")).toHaveLength(1);
  expect(panel()!.querySelector<HTMLTextAreaElement>('textarea[aria-label="How it is checked"]')!.value).toBe("two tests");
  await click(button("Save", panel()!));
  await settle();
  expect(sent.at(-1)!.body).toEqual({ definition: { ...now, done_when: [{ point: "An old coupon is refused", proof: "two tests" }] } });
});

test("what was added and kamar did take is not offered again when the app closed before knowing", async () => {
  const at = "/?work=issue:kamar:SHO-4";
  await open(at);
  hang = true;
  const add = async (what: string, words: string) => {
    await click(button("Add: " + what, panel()!));
    await type(document.activeElement, words);
    await act(async () => (document.activeElement as HTMLElement).blur());
  };
  await add("What", "It says so in the cart.");
  await add("What", "It says so by mail.");
  await add("Decided", "Nobody is told before.");
  await paste(panel()!.querySelector("[data-work-body]")!, "old.png");
  await paste(panel()!.querySelector("[data-work-body]")!, "new.png");
  expect(sent).toHaveLength(5);
  await close();
  hang = false;
  // It took the first point, what was decided and the first capture, and nothing else.
  const def = issue.own!.definition;
  const definition = { ...def, what: [...def.what!, "It says so in the cart."], decided: [...def.decided!, { what: "Nobody is told before.", by: "person" as const }] };
  answers["/issues/one?ref=SHO-4&kind=kamar"] = { ...issue, own: { ...issue.own!, definition, files: [{ id: "x1-old.png", name: "old.png", type: "image/png", size: 3 }] } };
  await open(at);
  await settle(30);
  const waits = [...panel()!.querySelectorAll("[data-unsaved]")].map((u) => u.parentElement!.querySelector("textarea")?.value ?? captures(u.closest("[data-unsent]")!));
  expect(waits).toEqual(["It says so by mail.", ["new.png"]]);
  await close();
  await open(at);
  await settle(30);
  expect(panel()!.querySelectorAll("[data-unsaved]")).toHaveLength(2);
});

test("a capture kamar did take is not offered again in an idea either", async () => {
  await open("/?work=idea:d1");
  hang = true;
  await paste(panel()!.querySelector("[data-work-body]")!, "ribbon.png");
  expect(sent).toHaveLength(1);
  await close();
  hang = false;
  answers["/ideas/d1"] = { ...idea, files: [...idea.files, { id: "x2-ribbon.png", name: "ribbon.png", type: "image/png", size: 3 }] };
  await open("/?work=idea:d1");
  await settle(30);
  expect(captures(panel()!)).toHaveLength(2);
  expect(panel()!.querySelector("[data-unsent]")).toBeNull();
});

// locks are those a browser gives the pages of the app; closed frees the ones of the pages there were.
function locks() {
  const held = new Set<string>();
  const waiting: { name: string; go: () => void }[] = [];
  const free = (name: string) => {
    held.delete(name);
    const next = waiting.findIndex((w) => w.name === name);
    if (next >= 0) waiting.splice(next, 1)[0].go();
  };
  return {
    request: (name: string, run: () => unknown) =>
      new Promise((done) => {
        const go = () => {
          held.add(name);
          void Promise.resolve(run()).then((x) => {
            free(name);
            done(x);
          });
        };
        if (held.has(name)) waiting.push({ name, go });
        else go();
      }),
    names: () => [...held],
    closed: () => [...held].forEach(free),
  };
}

test("what another tab is still sending is not given back until that tab closes", async () => {
  const pages = locks();
  Object.defineProperty(navigator, "locks", { value: pages, configurable: true });
  try {
    const at = "/?work=issue:kamar:SHO-4";
    await open(at);
    hang = true;
    await click(button("Add: What", panel()!));
    await type(document.activeElement, "Coupons on paper.");
    await act(async () => (document.activeElement as HTMLElement).blur());
    await paste(panel()!.querySelector("[data-work-body]")!, "old.png");
    await key("c");
    await type($("textarea"), "Loyalty points");
    await click($('[data-note="idea"]'));
    await settle(30);
    expect(sent).toHaveLength(3);
    // The first tab stays, out of the page the second one is looked at in.
    const first = root!;
    box.remove();
    await open(at);
    await settle(30);
    expect(panel()!.querySelector("[data-unsaved], [data-unsent]")).toBeNull();
    expect(document.body.textContent).not.toContain("kamar may not have what you were noting");
    await act(async () => first.unmount());
    await act(async () => pages.closed());
    await settle(30);
    expect(document.body.textContent).toContain("kamar may not have what you were noting");
    expect(panel()!.querySelectorAll("[data-unsaved]")).toHaveLength(2);
    expect(captures(panel()!.querySelector("[data-unsent]")!)).toEqual(["old.png"]);
  } finally {
    delete (navigator as { locks?: unknown }).locks;
  }
});

// tell has the tabs hear of what another one wrote, which a browser does by itself.
const tell = async (start: string, newValue = "1") => {
  const key = Object.keys(localStorage).find((k) => k.startsWith(start)) ?? start;
  await act(async () => void window.dispatchEvent(new StorageEvent("storage", { key, newValue })));
  await settle(30);
};

test("a tab hears of the captures another one keeps, and does not take them away with its own", async () => {
  const at = "/?work=issue:kamar:SHO-4";
  const left = (within: Element) => captures(within.querySelector("[data-unsent]")!);
  refuse = "no room";
  await open(at);
  await paste(panel()!.querySelector("[data-work-body]")!, "one.png");
  const [first, there] = [root!, box];
  box.remove();
  try {
    await open(at);
    await settle(30);
    expect(left(panel()!)).toEqual(["one.png"]);
    await paste(panel()!.querySelector("[data-work-body]")!, "two.png");
    // The first has not heard of it.
    expect(left(there)).toEqual(["one.png"]);
    await paste(there.querySelector("[data-work-body]")!, "three.png");
    expect(left(there).sort()).toEqual(["one.png", "three.png", "two.png"]);
    await tell("kamar.files:issue:kamar:SHO-4");
    expect(left(panel()!).sort()).toEqual(["one.png", "three.png", "two.png"]);
  } finally {
    await act(async () => first.unmount());
  }
});

test("what a tab was sending is given back in another that was open before", async () => {
  const pages = locks();
  Object.defineProperty(navigator, "locks", { value: pages, configurable: true });
  try {
    const at = "/?work=issue:kamar:SHO-4";
    await open(at);
    const [first, there] = [root!, box];
    box.remove();
    await open(at);
    hang = true;
    await paste(there.querySelector("[data-work-body]")!, "old.png");
    expect(pages.names()).toHaveLength(1);
    await tell(pages.names()[0]);
    expect(panel()!.querySelector("[data-unsent]")).toBeNull();
    await act(async () => first.unmount());
    await act(async () => pages.closed());
    await settle(30);
    // Any of the tabs may be the one that gives it back, and the others hear of it.
    await tell("kamar.files:issue:kamar:SHO-4");
    expect(captures(panel()!.querySelector("[data-unsent]")!)).toEqual(["old.png"]);
  } finally {
    delete (navigator as { locks?: unknown }).locks;
  }
});

// remembers has kamar keep what an issue is told, as it does.
function remembers(has: Partial<Definition> = { what: ["One.", "Two.", "Three."] }) {
  let now = { ...issue, own: { ...issue.own!, definition: { ...issue.own!.definition, ...has } } };
  Object.defineProperty(answers, "/issues/one?ref=SHO-4&kind=kamar", { get: () => now, configurable: true });
  Object.defineProperty(answers, "POST /issues/SHO-4", {
    get: () => {
      const { definition, labels } = sent.at(-1)!.body as { definition?: typeof now.own.definition; labels?: string[] };
      if (definition) now = { ...now, own: { ...now.own, definition } };
      if (labels) now = { ...now, labels };
      return now;
    },
  });
  return () => now.own.definition;
}

test("what kamar did take of several added at once is not offered again when it is taken out or changed later", async () => {
  const at = "/?work=issue:kamar:SHO-4";
  const def = issue.own!.definition;
  const unsaved = () => panel()!.querySelectorAll("[data-unsaved]").length;
  await open(at);
  hang = true;
  for (const [part, words] of [
    ["What", "In the cart."],
    ["What", "By mail."],
    ["Decided", "Nobody is told."],
    ["Decided", "It is free."],
  ]) {
    await click(button("Add: " + part, panel()!));
    await type(document.activeElement, words);
    await act(async () => (document.activeElement as HTMLElement).blur());
  }
  expect(sent).toHaveLength(4);
  await close();
  hang = false;
  const by = "person" as const;
  const now = remembers({
    what: ["In the cart.", "By mail."],
    decided: [
      { what: "Nobody is told.", by },
      { what: "It is free.", by },
    ],
  });
  await open(at);
  await settle(30);
  expect(unsaved()).toBe(0);
  const first = (does: string, part: string) => panel()!.querySelector(`[aria-label="${does}: ${part}"]`);
  await click(first("Take out", "What changes"));
  await settle();
  await click(first("Edit", "What you said"));
  const field = panel()!.querySelector("[data-decided] textarea")!;
  await type(field, "Everybody is told.");
  await act(async () => (field as HTMLElement).blur());
  await settle(30);
  expect(now()).toEqual({
    ...def,
    what: ["By mail."],
    decided: [
      { what: "Everybody is told.", by },
      { what: "It is free.", by },
    ],
  });
  expect(unsaved()).toBe(0);
  await close();
  await open(at);
  await settle(30);
  expect(unsaved()).toBe(0);
  expect(Object.keys(localStorage).filter((k) => k.startsWith("kamar.draft:issue:"))).toEqual([]);
});

// held has each thing sent wait for kamar to take it or to fail, one by one.
function held() {
  const waiting: { take: () => void; fail: () => void }[] = [];
  const now = fetch;
  vi.stubGlobal("fetch", (url: string, init?: RequestInit) =>
    init?.method === "POST" && url.includes("/issues/")
      ? new Promise<Response>((done, failed) => waiting.push({ take: () => done(now(url, init)), fail: () => failed(new Error("the network is down")) }))
      : now(url, init),
  );
  // which is the one that ends, the first by default: they may end in any order.
  const next = async (how: "take" | "fail", which = 0) => {
    await act(async () => waiting.splice(which, 1)[0][how]());
    await settle(30);
  };
  return { waiting, next };
}

const part = (name: string) => panel()!.querySelector<HTMLElement>(`[data-part="${name}"]`)!;
const write = async (field: Element | null, words: string) => {
  await type(field, words);
  await act(async () => (document.activeElement as HTMLElement).blur());
};
// severalAtOnce changes four things of the issue before kamar says anything: each is sent with those before it.
async function severalAtOnce() {
  await click(button("Edit: Why", panel()!));
  await write(document.activeElement, "Old coupons cost money.");
  await click(button("Edit: What changes", panel()!));
  await write(document.activeElement, "A coupon has a last hour.");
  await click(button("Add: What changes", panel()!));
  await write(document.activeElement, "It says so in the cart.");
  await click(button("Edit: Done when", panel()!));
  await write(panel()!.querySelector('textarea[aria-label="How it is checked"]'), "two tests");
}
const waits = () => [...panel()!.querySelectorAll("[data-unsaved]")].map((u) => [...u.parentElement!.querySelectorAll("textarea")].map((x) => x.value).join(" / "));
const kept = () => Object.keys(localStorage).filter((k) => /^kamar\.(draft|sending):/.test(k) && /issue:SHO-4/.test(k + localStorage.getItem(k)));

test("nothing written is lost when kamar takes none of several changes, one failing after the other", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const { waiting, next } = held();
  await severalAtOnce();
  expect(waiting).toHaveLength(4);
  for (const left of [3, 2, 1]) {
    await next("fail");
    // What failed is still in sight, for those on their way say it too, and it is not forgotten.
    expect(waits()).toEqual([]);
    expect(kept()).toHaveLength(4);
    expect(waiting).toHaveLength(left);
  }
  expect(part("What changes").textContent).toContain("It says so in the cart.");
  await next("fail");
  expect(waits()).toEqual(["Old coupons cost money.", "A coupon has a last hour.", "It says so in the cart.", "An old coupon is refused / two tests"]);
  // They are there too when the app opens again.
  await close();
  await open("/?work=issue:kamar:SHO-4");
  await settle(30);
  expect(waits()).toHaveLength(4);
});

test("what failed is forgotten once kamar takes it with a later change", async () => {
  const now = remembers({});
  await open("/?work=issue:kamar:SHO-4");
  const { next } = held();
  await severalAtOnce();
  await next("fail");
  await next("fail");
  await next("fail");
  await next("take");
  await settle(300);
  expect(now()).toMatchObject({ why: "Old coupons cost money.", what: ["A coupon has a last hour.", "It says so in the cart."], done_when: [{ proof: "two tests" }] });
  expect([waits(), kept()]).toEqual([[], []]);
});

test("another point is added beside one that failed and is still in sight", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const { next } = held();
  await click(button("Add: What changes", panel()!));
  await write(document.activeElement, "It says so in the cart.");
  await click(button("Edit: Why", panel()!));
  await write(document.activeElement, "Old coupons cost money.");
  await next("fail");
  await click(button("Add: What changes", panel()!));
  expect((document.activeElement as HTMLTextAreaElement).value).toBe("");
  await write(document.activeElement, "It says so by mail.");
  await next("fail");
  await next("fail");
  expect(waits().sort()).toEqual(["It says so by mail.", "It says so in the cart.", "Old coupons cost money."]);
});

test("a point added again while it is on its way is sent once, and comes back when kamar does not take it", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const { waiting, next } = held();
  for (let i = 0; i < 2; i++) {
    await click(button("Add: What changes", panel()!));
    await write(document.activeElement, "It says so in the cart.");
  }
  expect([waiting.length, waits()]).toEqual([1, []]);
  await next("fail");
  expect(waits()).toEqual(["It says so in the cart."]);
});

for (const [name, add] of [
  ["What changes", "What changes"],
  ["Left out", "Left out"],
  ["What you said", "Decided"],
])
  for (const then of ["leaves it", "writes on"])
    test(`a point of "${name}" that fails is not lost when who emptied the field of another that did ${then}`, async () => {
      await open("/?work=issue:kamar:SHO-4");
      const { waiting, next } = held();
      for (const words of ["In the cart.", "By mail."]) {
        await click(button("Add: " + add, panel()!));
        await write(document.activeElement, words);
      }
      // The one sent last says the first too, which is only offered once that one failed.
      await next("fail", 1);
      expect(waits()).toEqual(["By mail."]);
      const field = panel()!.querySelector("textarea")!;
      await act(async () => field.focus());
      await type(field, "");
      await next("fail");
      expect([document.activeElement === field, field.value]).toEqual([true, "In the cart."]);
      if (then === "writes on") await type(field, field.value + " And by mail.");
      await act(async () => field.blur());
      expect(waiting).toHaveLength(1);
      await next("fail");
      expect(waits()).toEqual([then === "writes on" ? "In the cart. And by mail." : "In the cart."]);
    });

test("a third point that fails is not lost either when the field emptied is one of those beside", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const { next } = held();
  for (const words of ["In the cart.", "By mail.", "On paper."]) {
    await click(button("Add: What changes", panel()!));
    await write(document.activeElement, words);
  }
  await next("fail", 2);
  await next("fail", 1);
  expect(waits().sort()).toEqual(["By mail.", "On paper."]);
  const field = [...panel()!.querySelectorAll("textarea")].find((f) => f.value === "By mail.")!;
  await act(async () => field.focus());
  await type(field, "");
  await next("fail");
  expect([...panel()!.querySelectorAll("textarea")].map((f) => f.value).sort()).toEqual(["In the cart.", "On paper."]);
  await act(async () => field.blur());
  await next("fail");
  expect(waits().sort()).toEqual(["In the cart.", "On paper."]);
});

// adds writes one more of a list of the issue, or a label, and leaves its field.
const lists = ["What changes", "Left out", "Decided", "Done when", "Labels"];
async function opens(list: string) {
  if (list === "Labels") return void (await act(async () => labelFields()[0].focus()));
  await click(button("Add: " + list, panel()!));
}
const leaves = () => act(async () => (document.activeElement as HTMLElement).blur());
async function adds(list: string, words: string) {
  await opens(list);
  await type(document.activeElement, words);
  if (list === "Done when") await type(panel()!.querySelector('textarea[aria-label="How it is checked"]'), "a test");
  if (list === "Labels") await enter(document.activeElement!);
  await leaves();
}
// offered is what waits to be sent again, without how a point is checked.
const offered = () => [...waits().map((w) => w.split(" / ")[0]), ...written()].filter(Boolean).sort();

for (const list of lists) {
  for (const which of [0, 1])
    test(`${list}: two on their way are offered again when the ${which ? "last" : "first"} fails, its field is left and then the other fails`, async () => {
      await open("/?work=issue:kamar:SHO-4");
      const { waiting, next } = held();
      for (const words of ["cart", "mail"]) await adds(list, words);
      expect([waiting.length, offered()]).toEqual([2, []]);
      await opens(list);
      await next("fail", which);
      // It is back in the field that is open, and a press of Enter or leaving it says it again.
      const field = document.activeElement as HTMLInputElement;
      expect(field.value).toBe(which ? "mail" : "cart");
      if (list === "Labels") await enter(field);
      await leaves();
      // The first is said by the last, still on its way, and is not sent again; the last is said by no other.
      expect([waiting.length, offered()]).toEqual([which ? 2 : 1, []]);
      while (waiting.length) await next("fail");
      expect(offered()).toEqual(["cart", "mail"]);
    });

  test(`${list}: one that failed and was left while another says it is forgotten once kamar takes that one`, async () => {
    const now = remembers({});
    await open("/?work=issue:kamar:SHO-4");
    const { next } = held();
    for (const words of ["cart", "mail"]) await adds(list, words);
    await opens(list);
    await next("fail");
    if (list === "Labels") await enter(document.activeElement!);
    await leaves();
    await next("take");
    await settle(300);
    expect([offered(), kept()]).toEqual([[], []]);
    if (list === "Labels") expect(labels()).toEqual(["prices", "cart", "mail"]);
    else expect(JSON.stringify(now())).toMatch(/cart.*mail/);
  });
}

test("a title with marks shows without them, and is written with them", async () => {
  const title = "Fix `main` and task_replies";
  answers["/issues/one?ref=SHO-4&kind=kamar"] = { ...issue, title };
  await open("/?work=issue:kamar:SHO-4");
  expect(panel()!.querySelector("h2")!.textContent).toBe("Fix main and task_replies");
  await click(button("Edit: Title", panel()!));
  expect((document.activeElement as HTMLTextAreaElement).value).toBe(title);
  await write(document.activeElement, title + " now");
  await settle(30);
  expect(sent).toEqual([{ path: "/issues/SHO-4", body: { title: title + " now" } }]);
});

test("an idea whose first line has marks shows it without them, and is written with them", async () => {
  const text = "Sell `gift` cards from task_replies\n\nFor a birthday.";
  answers["/ideas/d1"] = { ...idea, text };
  await open("/?work=idea:d1");
  expect(panel()!.querySelector("h2")!.textContent).toBe("Sell gift cards from task_replies");
  await click(panel()!.querySelector("h2"));
  expect((document.activeElement as HTMLTextAreaElement).value).toBe(text);
});

test("a title that fails is not lost when its field was emptied meanwhile and is left so", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const { waiting, next } = held();
  await click(button("Edit: Title", panel()!));
  await write(document.activeElement, "Coupons end");
  await click(button("Edit: Title", panel()!));
  await type(document.activeElement, "");
  await next("fail");
  await act(async () => (document.activeElement as HTMLElement).blur());
  expect([waiting.length, waits()]).toEqual([0, ["Coupons end"]]);
});

test("what the agent decided is said by the user too when they write the same", async () => {
  const same = "The day is kept in UTC.";
  await open("/?work=issue:kamar:SHO-4");
  await click(button("Add: Decided", panel()!));
  await write(document.activeElement, same);
  await settle(30);
  const decided = [...issue.own!.definition.decided!, { what: same, by: "person" }];
  expect(sent).toEqual([{ path: "/issues/SHO-4", body: { definition: { ...issue.own!.definition, decided } } }]);
  const says = (by: string) => panel()!.querySelector(`[data-decided="${by}"]`)!.textContent!.includes(same);
  expect([says("person"), says("agent")]).toEqual([true, true]);
  // Not taken, it is offered again, and saying it a third time adds nothing.
  await close();
  sent = [];
  localStorage.setItem("kamar.draft:issue:SHO-4:decided:new2", same);
  await open("/?work=issue:kamar:SHO-4");
  await settle(30);
  expect(waits()).toEqual([same]);
  await close();
  answers["/issues/one?ref=SHO-4&kind=kamar"] = { ...issue, own: { ...issue.own!, definition: { ...issue.own!.definition, decided } } };
  await open("/?work=issue:kamar:SHO-4");
  await settle(30);
  await click(button("Add: Decided", panel()!));
  await write(document.activeElement, same);
  expect([waits(), sent]).toEqual([[], []]);
});

const both = [
  ["the older first", [0, 0]],
  ["the newer first", [1, 0]],
] as const;
const edit = async (name: string, words: string) => {
  await click(button("Edit: " + name, panel()!));
  await write(document.activeElement, words);
};

for (const [name, order] of both) {
  test(`the last of two changes of the same field comes back when both fail, ${name}`, async () => {
    await open("/?work=issue:kamar:SHO-4");
    const { waiting, next } = held();
    await edit("Why", "Old coupons cost money.");
    await edit("Why", "Old coupons cost a lot of money.");
    expect(waiting).toHaveLength(2);
    for (const i of order) await next("fail", i);
    expect(waits()).toEqual(["Old coupons cost a lot of money."]);
    await close();
    await open("/?work=issue:kamar:SHO-4");
    await settle(30);
    expect(waits()).toEqual(["Old coupons cost a lot of money."]);
  });

  test(`a point changed twice comes back once, in its place and as it was last, when both fail, ${name}`, async () => {
    const now = remembers();
    await open("/?work=issue:kamar:SHO-4");
    const { waiting, next } = held();
    await edit("What changes", "Two and a half.");
    await edit("What changes", "Almost three.");
    await click(button("Edit: Done when", panel()!));
    await write(panel()!.querySelector('textarea[aria-label="How it is checked"]'), "two tests");
    await click(button("Edit: Done when", panel()!));
    await write(panel()!.querySelector('textarea[aria-label="How it is checked"]'), "three tests");
    expect(waiting).toHaveLength(4);
    for (const i of [...order.map((i) => i + 2), ...order]) await next("fail", i);
    expect(waits()).toEqual(["Almost three.", "An old coupon is refused / three tests"]);
    await click(button("Save", part("What changes")));
    await next("take");
    await settle(300);
    expect(now().what).toEqual(["One.", "Two.", "Almost three."]);
    expect(waits()).toEqual(["An old coupon is refused / three tests"]);
  });
}

test("a point changed twice comes back once when the app closed with both on their way", async () => {
  const at = "/?work=issue:kamar:SHO-4";
  remembers();
  await open(at);
  hang = true;
  await edit("What changes", "Two and a half.");
  await edit("What changes", "Almost three.");
  await click(button("Add: What changes", panel()!));
  await write(document.activeElement, "Four.");
  await close();
  hang = false;
  await open(at);
  await settle(30);
  expect(waits()).toEqual(["Almost three.", "Four."]);
  expect(kept()).toHaveLength(2);
});

for (const [name, ends] of [
  [
    "it failed before",
    [
      ["fail", 0],
      ["take", 0],
    ],
  ],
  [
    "it fails after",
    [
      ["take", 1],
      ["fail", 0],
    ],
  ],
] as const)
  test(`what a point said is not offered once kamar takes what was done to it since, when ${name}`, async () => {
    const now = remembers();
    await open("/?work=issue:kamar:SHO-4");
    const { next } = held();
    const both = async () => {
      for (const [how, which] of ends) await next(how, which);
      await settle(300);
      expect([waits(), kept()]).toEqual([[], []]);
    };
    await edit("What changes", "Two and a half.");
    await edit("What changes", "Almost three.");
    await both();
    expect(now().what).toEqual(["One.", "Two.", "Almost three."]);
    await edit("What changes", "Three.");
    await click(button("Take out: What changes", panel()!));
    await both();
    expect(now().what).toEqual(["One.", "Two."]);
    await click(button("Add: What changes", panel()!));
    await write(document.activeElement, "Four.");
    await edit("What changes", "Five.");
    await both();
    expect(now().what).toEqual(["One.", "Two.", "Five."]);
    // What is written again is another thing, and it is there when it fails.
    await click(button("Add: What changes", panel()!));
    await write(document.activeElement, "Four.");
    await next("fail");
    expect(waits()).toEqual(["Four."]);
  });

test("a field that was empty has what was written once, also when it is written the same while it is on its way", async () => {
  remembers({ why: "" });
  await open("/?work=issue:kamar:SHO-4");
  const { next } = held();
  await click(button("Add: Why", panel()!));
  await write(document.activeElement, "Old coupons cost money.");
  await click(button("Edit: Why", panel()!));
  await type(document.activeElement, "Old coupons cost money. And");
  await type(document.activeElement, "Old coupons cost money.");
  await next("fail");
  expect(waits()).toEqual(["Old coupons cost money."]);
  expect(kept()).toHaveLength(1);
});

test("undoing brings back only the point taken out, beside what was written since, and leaves", async () => {
  const now = remembers();
  await open("/?work=issue:kamar:SHO-4");
  await click(button("Take out: Done when", panel()!));
  await settle();
  expect(now().done_when).toEqual([]);
  await click(button("Edit: Why", panel()!));
  await type(panel()!.querySelector("textarea"), "Old coupons cost money.");
  await act(async () => panel()!.querySelector("textarea")!.blur());
  await settle();
  await click(button("Undo"));
  await settle(200);
  expect(now()).toEqual({ ...issue.own!.definition, what: ["One.", "Two.", "Three."], why: "Old coupons cost money." });
  expect(button("Undo")).toBeUndefined();
});

test("what is not saved stays with its own point when one before it is taken out", async () => {
  const now = remembers();
  await open("/?work=issue:kamar:SHO-4");
  const what = () => panel()!.querySelector('[data-part="What changes"]')!;
  const edit = (i: number) => click([...what().querySelectorAll('[aria-label="Edit: What changes"]')][i]);
  await edit(2);
  await type(what().querySelector("textarea"), "Three, and more.");
  refuse = "no room";
  await act(async () => what().querySelector("textarea")!.blur());
  await settle();
  refuse = "";
  await click(button("Take out: What changes", what()));
  await settle();
  expect(now().what).toEqual(["One.", "Three."]);
  expect(what().querySelector("textarea")!.value).toBe("Three, and more.");
  await click(button("Take out: What changes", what()));
  await settle();
  await click(button("Save", what()));
  await settle();
  expect(now().what).toEqual(["Three, and more."]);
});

test("whether an issue starts by itself and what it goes behind change at a press, and go back when kamar refuses it", async () => {
  await open("/?work=issue:kamar:SHO-4");
  const picks = (name: string) => panel()!.querySelector(`[data-picks="${name}"]`)!;
  const pick = async (name: string, value: string) => {
    await click(picks(name));
    await click($(`[data-pick="${value}"]`));
    await settle();
  };
  hang = true;
  await pick("Starts", "auto");
  await pick("Goes behind", "BLO-2");
  expect(sent).toEqual([
    { path: "/issues/SHO-4", body: { start_mode: "auto" } },
    { path: "/issues/SHO-4", body: { after: ["BLO-2"] } },
  ]);
  expect(picks("Starts").textContent).toContain("By itself");
  expect(panel()!.querySelector('[data-after="BLO-2"]')!.textContent).toContain("Reading mode");
  // It does not start while it waits for another.
  expect(panel()!.querySelector('[data-deed="start"]')).toBeNull();
  hang = false;
  refuse = "it is not open";
  await click(button("Take out: Reading mode", panel()!));
  await settle();
  expect(sent[2]).toEqual({ path: "/issues/SHO-4", body: { after: [] } });
  expect(panel()!.querySelector('[data-after="BLO-2"]')).not.toBeNull();
  await pick("Starts", "manual");
  expect(picks("Starts").textContent).toContain("By itself");
  expect(alerts()).toContain("it is not open");
});

test("what is not saved of a point that was written anew elsewhere is still there, to be added", async () => {
  const at = "/?work=issue:kamar:SHO-4";
  await open(at);
  // Passing to another field saves the first, which kamar does not take.
  refuse = "no room";
  await click(button("Edit: What changes", panel()!));
  await type(panel()!.querySelector("textarea"), "A coupon has a last day and an hour.");
  await click(button("Edit: Done when", panel()!));
  await type(panel()!.querySelector('textarea[aria-label="How it is checked"]'), "two tests");
  await close();
  refuse = "";
  sent = [];
  const now = { ...issue.own!.definition, what: ["A coupon ends."], done_when: [{ point: "It is refused", proof: "a test" }] };
  answers["/issues/one?ref=SHO-4&kind=kamar"] = { ...issue, own: { ...issue.own!, definition: now } };
  await open(at);
  const part = (name: string) => panel()!.querySelector(`[data-part="${name}"]`)!;
  expect(part("What changes").textContent).toContain("A coupon ends.");
  expect(part("What changes").querySelector("textarea")!.value).toBe("A coupon has a last day and an hour.");
  expect(part("Done when").querySelectorAll("textarea")[1].value).toBe("two tests");
  await click(button("Save", part("What changes")));
  await settle();
  expect(sent).toEqual([{ path: "/issues/SHO-4", body: { definition: { ...now, what: ["A coupon ends.", "A coupon has a last day and an hour."] } } }]);
  await click(button("Leave it as it was", part("Done when")));
  expect(part("Done when").querySelector("textarea")).toBeNull();
});
