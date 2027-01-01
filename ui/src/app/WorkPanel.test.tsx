import { afterEach, beforeEach, expect, onTestFinished, test, vi } from "vitest";
import type { Board, BoardWait } from "~/data/board";
import type { Work } from "~/data/whole";

type Root = import("react-dom/client").Root;

const frame = { projects: [{ name: "shop", repos: ["acme/shop"], running: 1 }], waiting: 4, computers: [], accounts: [] };
const shop = { repo: "acme/shop", project: "shop", machine: "server" };
const wait = (task: string, kind: BoardWait["kind"], more: Partial<BoardWait> = {}): BoardWait => ({ ...shop, key: kind + ":" + task, kind, task, title: "Job " + task, ...more });
const pullOf = (number: number) => ({ pull: "acme/shop#" + number, number, url: "", author: "ana", state: "open", additions: 3, deletions: 1 });
const board: Board = {
  ideas: [],
  issues: [
    { ...shop, task: "i1", title: "Job i1", starts: "alone" },
    { ...shop, task: "i2", title: "Job i2", starts: "alone" },
  ],
  working: [{ ...shop, task: "r1", title: "Job r1", state: "running", phase: "work", additions: 3, deletions: 1 }],
  waiting: [
    wait("w1", "question", { question: "Who first?" }),
    wait("w2", "secret", { secret: "MAIL_KEY" }),
    wait("w3", "pull", { pull: pullOf(7) }),
    { ...shop, key: "pull:9", kind: "pull", title: "Someone's", pull: pullOf(9) },
  ],
  ended: [{ ...shop, task: "e1", title: "Job e1", kind: "failed", state: "failed", can_go_on: true }],
  ended_yesterday: 0,
  github: { state: "ok" },
  linear: { state: "none" },
};

const base = (id: string, state: string, more = {}) => ({
  id,
  state,
  task: "Job " + id,
  asked: "Job " + id,
  repo: "acme/shop",
  source: "",
  created: "",
  wants_pr: true,
  can_go_on: true,
  ...more,
});
const pullView = (number: number, more = {}) => ({
  ...pullOf(number),
  title: "Pull " + number,
  created: "2026-12-20T10:00:00Z",
  head_sha: "abc",
  files: 1,
  brief_status: "fresh",
  body: "",
  head: "branch",
  base: "main",
  files_touched: [{ path: "cart.ts", status: "modified", additions: 3, deletions: 1 }],
  brief: { summary: "It keeps the cart.", why: "", read_commit: "abc", risks: [{ level: "low", what: "It is small" }] },
  ...more,
});
const round = {
  number: 1,
  turns: 3,
  agent_said: "The list is made.",
  evidence: [{ name: "cart.png", kind: "image", size: 1, url: "" }],
  proofs: [{ point: "The cart stays", files: ["cart.png"] }],
  gates: [{ name: "pnpm test", passed: true }],
  review: { approved: true, summary: "Good." },
};
const works = {
  i1: { task: base("i1", "backlog") },
  i2: { task: base("i2", "backlog") },
  r1: { task: base("r1", "running", { started: "2026-12-23T10:00:00Z", phase: "work" }), doing: { kind: "tool", tool: "Edit", detail: "cart.ts" } },
  w1: {
    task: base("w1", "waiting", {
      asked: "Job w1\n\nPeople wait for a free table.",
      rounds: [{ number: 1, turns: 1, agent_said: "The list is made." }],
      decision: {
        question: "Who first?",
        context: "Two ways to tell them.",
        recommended: 2,
        options: [
          { option: 1, label: "All at once", effect: "It fills sooner" },
          { option: 2, label: "The first of the list", effect: "It is fairer" },
        ],
      },
    }),
  },
  w2: { task: base("w2", "waiting", { secret: "MAIL_KEY", question: "To send the mail" }) },
  w3: { task: base("w3", "done", { started: "2026-12-23T10:00:00Z", rounds: [round] }), pull: pullView(7, { task: "w3" }) },
  "acme/shop/9": { pull: pullView(9) },
  r2: { task: base("r2", "running", { started: "2026-12-23T10:00:00Z", phase: "work" }), lines: { additions: 3, deletions: 1 } },
  c1: { task: base("c1", "cancelled", { started: "2026-12-23T10:00:00Z" }) },
  d1: { task: base("d1", "done", { started: "2026-12-23T10:00:00Z", commits: ["abc feat: the list"] }) },
  e1: { task: base("e1", "failed", { why: "It reads 100 an hour" }) },
} as unknown as Record<string, Work>;
const patch = "@@ -1,2 +1,3 @@\n same\n-const old = 1\n+const now = 2\n+const more = 3";

let sent: { path: string; body: unknown }[] = [];
let asked: string[] = [];
let answers: Record<string, unknown> = {};
let refuse = "";
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

let timers: { mock: { results: { value: unknown }[] }; mockRestore(): void };

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  [sent, asked, refuse, phone] = [[], [], "", false];
  timers = vi.spyOn(window, "setTimeout");
  answers = {
    "/me": {},
    "/frame": frame,
    "/board": board,
    "/machines": [],
    "/pulls/acme/shop/7/activity": { checks: [] },
    "/pulls/acme/shop/9/activity": { checks: [] },
    "/tasks/w3/changes": { files: [{ path: "cart.ts", status: "modified", additions: 2, deletions: 1, patch }], commits: [] },
    "/tasks/w3/log": { steps: [] },
    "/tasks/w3/messages": [],
    ...Object.fromEntries(Object.entries(works).map(([id, w]) => ["/work/" + id, w])),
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
      return refuse ? Response.json({ error: refuse }, { status: 400 }) : Response.json({});
    }
    asked.push(path);
    const answer = answers[path] ?? answers[path.split("?")[0]];
    // A number is the status of a failure.
    if (typeof answer === "number") return Response.json({ error: "bad gateway" }, { status: answer });
    return answer ? Response.json(answer) : new Promise(() => {});
  });
});

afterEach(async () => {
  vi.useRealTimers();
  if (root) await act(async () => root!.unmount());
  root = undefined;
  // What waits for its time to be undone is not sent in the middle of another test.
  for (const { value } of timers.mock.results) clearTimeout(value as number);
  timers.mockRestore();
  box?.remove();
  vi.unstubAllGlobals();
});

const settle = (ms = 0) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

async function open(address = "/") {
  if (root) {
    await act(async () => root!.unmount());
    box.remove();
  }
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
const panel = () => $('[data-panel="work"]');
const click = async (el: Element | null | undefined) => {
  await act(async () => (el as HTMLElement).click());
  await settle();
};
const key = async (k: string, on: EventTarget = document.body) => {
  await act(async () => void on.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  await settle();
};
const type = async (el: HTMLElement | null, text: string) => {
  await act(async () => {
    const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, "value")!.set!.call(el, text);
    el!.dispatchEvent(new Event("input", { bubbles: true }));
  });
};
const deeds = () => [...document.querySelectorAll<HTMLElement>("[data-deed]")].map((b) => b.dataset.deed);
const deed = (name: string) => $(`[data-deed="${name}"]`);
const tabs = () => [...document.querySelectorAll<HTMLElement>("[data-work-tab]")].map((b) => b.dataset.workTab);
const whole = () => asked.filter((p) => p.startsWith("/work/"));
const loading = () => !!panel()?.querySelector('[data-slot="loading"]');

test("a row of the inbox opens its work with one request, at its side, and its code and session come behind", async () => {
  await open("/?work=e1&in=waiting");
  asked = [];
  await click($('[data-card="w3"] a'));
  expect(panel()?.dataset.work).toBe("w3");
  expect($("[data-inbox]")).toBeTruthy();
  expect([...document.querySelectorAll<HTMLElement>("[data-card][aria-current=true]")].map((c) => c.dataset.card)).toEqual(["w3"]);
  // All it draws is in that one answer: those beside it come behind, for when the user passes to them.
  expect(asked[0]).toBe("/work/w3");
  // The one after it came with the one before.
  expect(whole()).toEqual(["/work/w3", "/work/w2"]);
  expect(asked.some((p) => /^\/(tasks\/w3$|pulls\/acme\/shop\/7$|pulls.*decisions)/.test(p))).toBe(false);
  await settle(20);
  expect(asked).toContain("/tasks/w3/changes");
  expect(asked).toContain("/tasks/w3/log?events=1");
  // What GitHub says of its pull request comes the last.
  expect(asked.indexOf("/pulls/acme/shop/7/activity")).toBeGreaterThan(asked.indexOf("/tasks/w3/log?events=1"));
  for (const words of ["Job w3", "It keeps the cart.", "1 of 1", "First time", "The cart stays", "It is small"]) expect(panel()?.textContent).toContain(words);
  expect(tabs()).toEqual(["summary", "proofs", "rounds", "changes", "talk", "session"]);
});

test("passing to the next of the inbox shows no wait", async () => {
  await open("/?work=w1&in=waiting");
  await settle(20);
  // From here on kamar does not answer: what is next is there already.
  answers = {};
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "j", bubbles: true })));
  expect(panel()?.dataset.work).toBe("w2");
  expect(loading()).toBe(false);
  expect(panel()?.querySelector('input[type="password"]')).toBeTruthy();
  await key("k");
  expect(panel()?.dataset.work).toBe("w1");
  expect(panel()?.textContent).toContain("Two ways to tell them.");
  expect(panel()?.textContent?.split("Job w1")).toHaveLength(2);
  await key("k");
  expect(panel()?.dataset.work).toBe("w1");
  expect($("[data-at]")?.textContent).toBe("1 of 5");
});

test("only the tabs with something come out", async () => {
  await open("/board?work=i1");
  expect(tabs()).toEqual([]);
  await act(async () => (await import("~/router")).navigate("/board?work=acme/shop/9"));
  await settle();
  expect(tabs()).toEqual(["summary", "changes", "talk"]);
  await act(async () => (await import("~/router")).navigate("/board?work=r1"));
  await settle();
  expect(tabs()).toEqual(["summary", "session"]);
  // One that runs has its changes once it changed something.
  await act(async () => (await import("~/router")).navigate("/board?work=r2"));
  await settle();
  expect(tabs()).toEqual(["summary", "changes", "session"]);
  // One that ended with no pull request has its changes too.
  await act(async () => (await import("~/router")).navigate("/board?work=d1"));
  await settle();
  expect(tabs()).toEqual(["summary", "changes", "session"]);
});

test("its tabs change where scrolling gives a promise", async () => {
  Element.prototype.scrollTo = (() => Promise.resolve()) as unknown as Element["scrollTo"];
  try {
    await open("/?work=w3");
    await click($('[data-work-tab="proofs"]'));
    await click($('[data-work-tab="rounds"]'));
    expect(panel()?.textContent).toContain("Good.");
  } finally {
    delete (Element.prototype as Partial<Element>).scrollTo;
  }
});

test("a point has a button only for the files it has, with nothing in the place of the others", async () => {
  const of = (name: string, kind: string) => ({ name, kind, size: 1, url: "" });
  const rounds = [
    {
      ...round,
      evidence: [of("cart.png", "image"), of("one.txt", "log")],
      proofs: [
        { point: "It is seen", files: ["cart.png"] },
        { point: "It is read", files: ["one.txt"] },
      ],
    },
  ];
  answers["/work/w3"] = { ...works.w3, task: { ...works.w3.task, rounds } };
  await open("/?work=w3");
  expect([...panel()!.querySelectorAll("[data-proof-files]")].map((f) => [f.children.length, f.textContent])).toEqual([
    [1, ""],
    [1, ""],
  ]);
});

test("what is left for once it is deployed is in the work, and is marked as done from when it merged", async () => {
  const left = { what: "Pay with a real card", why: "Only production has real cards." };
  const of = (after_deploy?: object[]) => ({ ...works.w3, task: { ...works.w3.task, after_deploy } });
  answers["/work/w3"] = of([left]);
  await open("/?work=w3");
  expect($("[data-after-deploy]")?.textContent).toBe("Pay with a real cardOnly production has real cards.");
  expect($("[data-after-deploy] button")).toBeNull();

  answers["/work/w3"] = of([{ ...left, repo: "acme/shop", item: "deploy:9" }]);
  await open("/?work=w3");
  expect($("[data-after-deploy]")?.textContent).toContain("Pay with a real card");
  answers["/work/w3"] = of();
  await click($('[data-todo="deploy:9"]'));
  expect(sent).toEqual([{ path: "/next/acme/shop/check", body: { item: "deploy:9", done: true } }]);
  expect($("[data-after-deploy]")).toBeNull();
});

test("one kamar's reviewer approved has no risk nor anything to look at before merging, and still says who touches its files", async () => {
  const of = (pull: object) => ({ ...works.w3, pull: { ...works.w3.pull, overlaps_with: [9], ...pull } });
  const facts = () => $("[data-facts]")!.textContent;
  const brief = { summary: "It keeps the cart.", why: "", read_commit: "abc" };
  for (const pull of [
    { no_risks: true, brief: { ...brief, approved: true } },
    // Its brief is still to be written.
    { no_risks: true, brief_status: "none", brief: undefined },
  ]) {
    answers["/work/w3"] = of(pull);
    await open("/?work=w3");
    expect(facts()).toContain("Reviewer");
    expect(facts()).not.toMatch(/Risk|None seen|Not read yet/);
    expect(panel()!.textContent).not.toContain("Before merging");
    expect(panel()!.textContent).toContain("In other pull requestsTouches the same files as PR 9");
  }

  // Any other has them, also while its brief is of a commit from before somebody else's, which had been approved.
  const risks = [{ level: "high", what: "It may lose carts" }];
  for (const [pull, risk] of [
    [{ brief: { ...brief, risks, check: ["The old carts"] } }, "High"],
    [{ brief }, "None seen"],
    [{ brief: { ...brief, approved: true } }, "Not read yet"],
    [{ brief_status: "none", brief: undefined }, "Not read yet"],
  ] as const) {
    answers["/work/w3"] = of(pull);
    await open("/?work=w3");
    expect(facts()).toContain(risk + "Risk");
    expect(panel()!.textContent).toContain("Before merging");
    expect(panel()!.textContent!.includes("The old carts")).toBe(risk === "High");
  }
});

test("a point with many files keeps its text, with one button for its pictures and one for its texts", async () => {
  const pictures = Array.from({ length: 14 }, (_, i) => `cart-${i + 1}.png`);
  const texts = ["one.txt", "two.txt"];
  const left = [...pictures.map((name) => ({ name, kind: "image", size: 1, url: "" })), ...texts.map((name) => ({ name, kind: "log", size: 1, url: "" }))];
  const rounds = [{ ...round, evidence: left, proofs: [{ point: "The cart stays", files: [...pictures, ...texts] }] }];
  answers["/work/w3"] = { ...works.w3, task: { ...works.w3.task, rounds } };
  await open("/?work=w3");
  const files = panel()!.querySelector("[data-proof-files]")!;
  expect([...files.children].map((c) => [c.getAttribute("aria-label"), c.textContent])).toEqual([
    ["See its 14 captures", "14"],
    ["See its 2 texts", "2"],
  ]);
  await click(files.children[1]);
  expect([...document.querySelectorAll('[role="menuitem"]')].map((a) => [a.textContent, a.getAttribute("href")])).toEqual([
    ["one.txt", "/api/tasks/w3/evidence/1/one.txt"],
    ["two.txt", "/api/tasks/w3/evidence/1/two.txt"],
  ]);
  await key("Escape");
  await click(files.children[0]);
  expect($('[role="dialog"]')?.textContent).toContain("1 / 14");
});

test("F gives it the whole page and Escape closes it, and on a phone it takes all of it", async () => {
  await open("/board?work=r1");
  expect(panel()?.dataset.wide).toBeUndefined();
  await key("f");
  expect(panel()?.dataset.wide).toBe("true");
  expect($("[data-board]")?.closest(".hidden")).toBeTruthy();
  await key("f");
  expect(panel()?.dataset.wide).toBeUndefined();
  await key("Escape");
  expect(panel()).toBeNull();
  await act(async () => root!.unmount());
  box.remove();
  phone = true;
  await open("/board?work=r1");
  expect(panel()?.className).toContain("fixed inset-0");
  await key("f");
  expect(panel()?.dataset.wide).toBeUndefined();
});

test("what opens on the board goes over it, and the other pages make room for it", async () => {
  // How a panel is laid out only its place says here.
  const over = (of = "work") => !!$(`[data-panel="${of}"]`)!.closest("[data-over]");
  await open("/board?work=r1");
  expect(over()).toBe(true);
  await key("f");
  expect([panel()?.dataset.wide, over()]).toEqual(["true", false]);
  await open("/board");
  await key("c");
  expect(over("idea")).toBe(true);
  await open("/tasks?work=w3");
  expect(over()).toBe(false);
  await open("/?work=w3");
  expect(over()).toBe(false);
  phone = true;
  await open("/board?work=r1");
  expect(over()).toBe(false);
});

test("nothing of the board moves for the card that is pressed, and its column goes to the one passed to from the panel", async () => {
  localStorage.setItem("kamar.board.view", "columns");
  const tops: Record<string, number> = { i1: 280, i2: 900 };
  const rects = vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    const top = tops[this.dataset.card ?? ""] ?? 0;
    return { top, bottom: top + (this.dataset.card ? 100 : 300) } as DOMRect;
  });
  const came: (string | undefined)[] = [];
  onTestFinished(() => {
    rects.mockRestore();
    delete (Element.prototype as Partial<Element>).scrollIntoView;
  });
  Element.prototype.scrollIntoView = function (this: HTMLElement) {
    came.push(this.dataset.card);
    // As the browser does, it brings its column into sight too.
    this.closest("[data-board]")!.scrollLeft = 500;
  };
  await open("/board");
  $("[data-board]")!.scrollLeft = 40;
  await click($('[data-card="i1"] a'));
  expect([panel()?.dataset.work, came]).toEqual(["i1", []]);
  await key("j");
  expect([panel()?.dataset.work, came, $("[data-board]")!.scrollLeft]).toEqual(["i2", ["i2"], 40]);
  // Closed, the focus goes back to the first one with no jump to it.
  const focused = vi.spyOn(HTMLElement.prototype, "focus");
  onTestFinished(() => focused.mockRestore());
  const from = $('[data-card="i1"] a')!;
  await key("Escape");
  expect([panel(), came]).toEqual([null, ["i2"]]);
  for (const [i, el] of focused.mock.contexts.entries()) if (el === from) expect(focused.mock.calls[i]).toEqual([{ preventScroll: true }]);
});

test("with the whole page, its data and its rounds stay beside it in every tab, its session too", async () => {
  answers["/work/r1"] = { ...works.r1, task: { ...works.r1.task, rounds: [round] } };
  await open("/board?work=r1&from=/tasks");
  expect(panel()?.dataset.wide).toBe("true");
  const beside = $("[data-beside]")!;
  expect(beside.textContent).toContain("shop");
  for (const tab of [...tabs(), "summary"]) {
    await click($(`[data-work-tab="${tab}"]`));
    expect($(`[data-work-tab="${tab}"]`)?.getAttribute("aria-selected")).toBe("true");
    // The same column, which is not drawn again, with the line that says it in short out of the way: it leaves by how wide
    // the panel is, which only its classes say here.
    expect($("[data-beside]")).toBe(beside);
    expect(beside.querySelector("[data-rail]")).toBeTruthy();
    expect(beside.querySelector("[data-rounds]")?.textContent).toContain("Round 1");
    expect($("[data-about]")!.className).toContain(":hidden");
    expect($("[data-session]") !== null).toBe(tab === "session");
  }
});

test("beside a page, its session has no data at its side, and the line under its title says them in short", async () => {
  await open("/board?work=r1");
  await click($('[data-work-tab="session"]'));
  expect($("[data-session]")).toBeTruthy();
  expect([$("[data-beside]"), $("[data-rail]")]).toEqual([null, null]);
  expect($("[data-about]")!.textContent).toContain("shop");
  expect($("[data-about]")!.className).not.toContain(":hidden");
});

test("a round beside a work is pressed only once there is something of the rounds to open", async () => {
  const bare = { number: 1, turns: 0 };
  answers["/work/r1"] = { ...works.r1, task: { ...works.r1.task, rounds: [bare] } };
  await open("/board?work=r1&from=/tasks");
  expect([tabs().includes("rounds"), $("[data-rounds]")?.textContent]).toEqual([false, expect.stringContaining("Round 1")]);
  expect($("[data-rounds] button")).toBeNull();
  answers["/work/r1"] = {
    ...works.r1,
    task: {
      ...works.r1.task,
      rounds: [
        { ...round, number: 1 },
        { ...bare, number: 2 },
      ],
    },
  };
  await open("/board?work=r1&from=/tasks");
  await click($("[data-rounds] button"));
  expect($('[data-work-tab="rounds"]')?.getAttribute("aria-selected")).toBe("true");
});

test("the first tab starts where the title does", async () => {
  await open("/board?work=w3");
  // What the row goes out of the text by each side it has inside, so that only what goes by reaches the edges of the panel.
  const row = $('[role="tablist"]')!.className;
  const out = [...row.matchAll(/(?:^| )((?:phone:)?)-m([xs])-([\d.]+)/g)].map(([, on, side, by]) => `${on}p${side}-${by}`);
  expect(out).not.toEqual([]);
  expect(row.split(" ")).toEqual(expect.arrayContaining(out));
});

test("the open tab comes into sight where they do not all fit", async () => {
  const at = { left: 0, width: 0 };
  const rects = vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
    const tab = this.getAttribute("data-work-tab");
    return { ...at, ...(tab ? { left: tabs().indexOf(tab) * 100, width: 100 } : { width: 300 }) } as DOMRect;
  });
  await open("/?work=w3&tab=session");
  rects.mockRestore();
  const strip = panel()!.querySelector('[role="tablist"]')!;
  expect(strip.scrollLeft).toBe(tabs().indexOf("session") * 100 + 50 - 150);
});

test("a round says how much each finding matters in words, or as it comes when it is not known", async () => {
  const findings = ["blocker", "major", "minor", "nit"].map((severity) => ({ file: "cart.ts", line: 3, severity, problem: "It is " + severity }));
  answers["/work/w3"] = { task: { ...works.w3.task, rounds: [round, { ...round, number: 2, review: { approved: false, summary: "Not yet.", findings } }] } };
  await open("/?work=w3");
  await click($('[data-work-tab="rounds"]'));
  const says = findings.map((f) => [...panel()!.querySelectorAll("span")].find((s) => s.nextElementSibling?.textContent?.startsWith(f.problem))?.textContent);
  expect(says).toEqual(["Blocker", "Major", "Minor", "nit"]);
});

test("a round says when its review read only what changed since an approval, and whether the trial of then stands", async () => {
  const review = { approved: true, summary: "Only a test changed.", since: "1234567890" };
  const kept = { ...round, number: 2, trial_stands: true, review };
  answers["/work/w3"] = { task: { ...works.w3.task, rounds: [round, kept, { ...round, number: 3, tried: true, review }] } };
  await open("/?work=w3");
  await click($('[data-work-tab="rounds"]'));
  const [third, second, first] = [...panel()!.querySelectorAll("section")].map((s) => s.textContent!);
  expect(second).toContain("It read only what changed since 1234567, approved before");
  expect(second).toContain("Not tried again: nothing that runs changed since 1234567, and its trial stands");
  expect(third).toContain("It read only what changed since 1234567");
  expect(third).not.toContain("Not tried again");
  expect(first).not.toMatch(/It read only|Not tried again/);
});

test("a round says its reviewer gave no verdict, and why, and not that it approved the change nor sent it back", async () => {
  const review = { approved: false, summary: "", problem: "the reviewer did not finish" };
  answers["/work/w3"] = { task: { ...works.w3.task, state: "failed", rounds: [{ ...round, review }] }, pull: works.w3.pull };
  await open("/?work=w3");
  expect(panel()!.querySelector("[data-facts]")!.textContent).toContain("No verdict");
  expect($("[data-rounds]")!.textContent).toBe("Rounds1Round 1the reviewer gave no verdict");
  await click($('[data-work-tab="rounds"]'));
  const said = panel()!.querySelector("section")!.textContent!;
  expect(said).toContain("the reviewer gave no verdict");
  expect(said).toContain("the reviewer did not finish");
  expect(said).not.toMatch(/approved|sent back|goes back|Approved/);
});

test("why a reviewer gave no verdict is said in the app's language", async () => {
  vi.stubGlobal("navigator", { ...navigator, language: "es-ES" });
  const review = { approved: false, summary: "", problem: "the reviewer did not finish" };
  answers["/work/w3"] = { task: { ...works.w3.task, state: "failed", rounds: [{ ...round, review }] }, pull: works.w3.pull };
  await open("/?work=w3");
  await click($('[data-work-tab="rounds"]'));
  expect(panel()!.querySelector("section")!.textContent).toContain("el revisor no terminó");
});

test("a round says whose Claude Code settings its agents loaded, and warns when they are not those of the user's sessions", async () => {
  const harness = [
    { agent: "task", model: "opus", user_settings: "~/.claude-agents", other_settings: true },
    { agent: "reviewer", model: "opus", user_settings: "~/.claude" },
  ];
  answers["/work/w3"] = { task: { ...works.w3.task, rounds: [{ ...round, harness }] } };
  await open("/?work=w3");
  await click($('[data-work-tab="rounds"]'));
  const warned = " · settings, skills and plugins of the account the work runs with, not of your sessions";
  expect(panel()!.querySelector("[data-harness] summary")!.textContent).toBe("What its agents worked with · agent opus, reviewer opus" + warned);
  const [agent, reviewer] = [...panel()!.querySelectorAll("[data-harness] li")].map((li) => li.textContent);
  expect(agent).toContain(" · your Claude Code settings: ~/.claude-agents" + warned);
  expect(reviewer).toMatch(/ · your Claude Code settings: ~\/\.claude$/);
  // It is to be looked at: nothing went wrong.
  expect([...panel()!.querySelectorAll("[data-harness] .text-app-amber")].map((e) => e.textContent)).toEqual([warned, warned]);
});

test("a round says what each of its agents worked with, and which MCP server its computer lacks", async () => {
  const harness = [
    { agent: "task", model: "opus", effort: "high", tools: ["default"], denied: ["Bash(git push *)"], mcp: ["tracker"], missing_mcp: ["wiki"] },
    { agent: "reviewer", model: "sonnet", effort: "max", tools: ["Read", "Bash"] },
  ];
  answers["/work/w3"] = { task: { ...works.w3.task, rounds: [round, { ...round, number: 2, harness }] } };
  await open("/?work=w3");
  await click($('[data-work-tab="rounds"]'));
  const [second, first] = panel()!.querySelectorAll("section");
  expect(first.querySelector("[data-harness]")).toBeNull();
  const [agent, reviewer] = [...second.querySelectorAll("[data-harness] li")].map((li) => li.textContent);
  expect(second.querySelector("[data-harness] summary")!.textContent).toBe("What its agents worked with · agent opus high, reviewer sonnet max · not on that computer: wiki");
  expect(agent).toBe("agent · opus · hightools: Claude Code's defaults · denied: Bash(git push *) · MCP servers: tracker · not on that computer: wiki");
  expect(reviewer).toBe("reviewer · sonnet · maxtools: Read, Bash · denied: none · MCP servers: none");
});

test("a task stopped in its first round, before its checks, says what its agent worked with", async () => {
  const harness = [{ agent: "task", model: "opus", effort: "high", tools: ["default"], mcp: ["tracker"] }];
  const cut = { ...round, gates: undefined, review: undefined, harness };
  answers["/work/w3"] = { task: { ...works.w3.task, state: "cancelled", rounds: [cut] }, pull: works.w3.pull };
  await open("/?work=w3");
  expect($('[data-work-tab="rounds"]')!.textContent).toBe("Rounds1");
  await click($('[data-work-tab="rounds"]'));
  expect(panel()!.querySelector("section h3")!.textContent).toBe("Round 1without a review");
  expect(panel()!.querySelector("[data-harness] summary")!.textContent).toBe("What its agents worked with · agent opus high");
});

test("a session says what kamar told the agent as kamar's, and what the user said as theirs", async () => {
  const told = "Kamar: the CI of your pull request #7 failed.";
  answers["/work/w3"] = { task: { ...works.w3.task, rounds: [round, { ...round, number: 2, kamar_said: told, user_said: "Mind the tests." }] } };
  answers["/tasks/w3/log"] = { steps: [1, 2].map((n) => ({ name: "implement-" + n, events: [] })) };
  await open("/?work=w3");
  await click($('[data-work-tab="session"]'));
  await vi.waitFor(() => expect(panel()!.textContent).toContain("Mind the tests."), 5_000);
  const text = panel()!.textContent!;
  expect(text).toContain("kamar had the agent go on with this:" + told);
  expect(text.indexOf(told)).toBeLessThan(text.indexOf("Mind the tests."));
});

test("a panel shows its title without marks", async () => {
  answers["/work/w3"] = { task: { ...works.w3.task, task: "Fix the CI of `main` in task_replies" } };
  await open("/?work=w3");
  expect(panel()!.querySelector("h2")!.textContent).toBe("Fix the CI of main in task_replies");
  expect(panel()!.getAttribute("aria-label")).toBe("Fix the CI of main in task_replies");
});

test("a question says what the work is, what has happened and what each option does, and a number picks one", async () => {
  await open("/?work=w1&in=waiting");
  for (const words of ["Who first?", "Two ways to tell them.", "Job w1", "People wait for a free table.", "The list is made.", "It is fairer"])
    expect(panel()?.textContent).toContain(words);
  expect([...panel()!.querySelectorAll<HTMLElement>("[data-option]")].map((o) => o.dataset.option)).toEqual(["2", "1"]);
  vi.useFakeTimers();
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "1", bubbles: true })));
  // The next one of the inbox is open at once.
  expect(panel()?.dataset.work).toBe("w2");
  await act(async () => void vi.advanceTimersByTime(5_100));
  expect(sent).toEqual([{ path: "/tasks/w1/answer", body: { option: 2 } }]);
});

test("a number picks nothing where the options are not seen", async () => {
  answers["/work/w1"] = { task: { ...works.w1.task, started: "2026-12-23T10:00:00Z" } };
  await open("/?work=w1&in=waiting");
  await click($('[data-work-tab="session"]'));
  await key("1");
  expect(panel()?.dataset.work).toBe("w1");
  expect(document.body.textContent).not.toContain("Answered");
  await click($('[data-work-tab="summary"]'));
  await key("1");
  expect(panel()?.dataset.work).toBe("w2");
  expect(document.body.textContent).toContain("Answered: The first of the list");
});

test("a question is answered in words too, and the first Escape only leaves the field", async () => {
  await open("/?work=w1&in=waiting");
  const field = panel()!.querySelector("textarea")!;
  field.focus();
  await key("Escape", field);
  expect(panel()).toBeTruthy();
  expect((deed("answer") as HTMLButtonElement).disabled).toBe(true);
  await type(field, "Those with children");
  vi.useFakeTimers();
  await act(async () => deed("answer")!.click());
  await act(async () => void vi.advanceTimersByTime(5_100));
  expect(sent).toEqual([{ path: "/tasks/w1/answer", body: { answer: "Those with children" } }]);
});

test("what was written to answer in words is back when kamar does not take it", async () => {
  await open("/?work=w1&in=waiting");
  await type(panel()!.querySelector("textarea"), "Those with children");
  vi.useFakeTimers();
  const wait = () => act(async () => void (await vi.advanceTimersByTimeAsync(5_100)));
  refuse = "the task is gone";
  await act(async () => deed("answer")!.click());
  expect(panel()?.dataset.work).toBe("w2");
  await wait();
  expect(document.body.textContent).toContain("the task is gone");
  const { navigate } = await import("~/router");
  await act(async () => navigate("/?work=w1&in=waiting"));
  await wait();
  expect(panel()!.querySelector("textarea")!.value).toBe("Those with children");
});

test("what was written to answer in words goes once an option answers, and stays while kamar does not take it", async () => {
  await open("/?work=w1&in=waiting");
  const { navigate } = await import("~/router");
  const box = () => panel()!.querySelector("textarea")!;
  await type(box(), "For the first one");
  vi.useFakeTimers();
  const pick = async () => {
    await act(async () => $('[data-option="1"]')!.click());
    await act(async () => void (await vi.advanceTimersByTimeAsync(5_100)));
    await act(async () => navigate("/?work=w1&in=waiting"));
    await act(async () => void (await vi.advanceTimersByTimeAsync(50)));
  };
  refuse = "the task is gone";
  await pick();
  expect(box().value).toBe("For the first one");
  refuse = "";
  await pick();
  expect(sent).toHaveLength(2);
  expect(box().value).toBe("");
});

test("noting an idea over a question, its options take no keys", async () => {
  await open("/?work=w1&in=waiting");
  await key("c");
  expect($('[data-panel="idea"]')).toBeTruthy();
  await key("1", document.activeElement!);
  (document.activeElement as HTMLElement).blur();
  await key("1");
  expect(document.body.textContent).not.toContain("Answered");
  expect(sent).toEqual([]);
});

test("only kamar saying there is no such work takes it away: another failure is tried again, or leaves what there was", async () => {
  const again = () => [...panel()!.querySelectorAll("button")].filter((b) => b.textContent === "Try again");
  answers["/work/x9"] = 404;
  await open("/board?work=x9");
  expect(panel()!.textContent).toContain("kamar no longer has this work");
  expect(again()).toHaveLength(0);
  await act(async () => root!.unmount());
  answers["/work/x9"] = 502;
  await open("/board?work=x9");
  expect(panel()!.textContent).not.toContain("no longer has this work");
  expect(again()).toHaveLength(1);
  answers["/work/x9"] = works.w1;
  await click(again()[0]);
  expect(panel()!.textContent).toContain("Who first?");
  answers["/work/x9"] = 502;
  const live = await import("~/data/api");
  await act(async () => live.again("/work/x9"));
  await settle(20);
  expect(panel()!.textContent).toContain("Who first?");
});

test("a key goes to the secrets and is nowhere else, and one kamar refuses stays in its field", async () => {
  await open("/?work=w2&in=waiting");
  const field = () => panel()?.querySelector<HTMLInputElement>('input[type="password"]');
  refuse = "the vault is closed";
  await type(field()!, "s3cret-value");
  await click(deed("secret"));
  expect(field()?.value).toBe("s3cret-value");
  refuse = "";
  await click(deed("secret"));
  expect(sent.at(-1)).toEqual({ path: "/tasks/w2/secret", body: { name: "MAIL_KEY", value: "s3cret-value" } });
  expect(panel()?.dataset.work).toBe("w3");
  expect(document.body.innerHTML).not.toContain("s3cret-value");
  expect(JSON.stringify({ ...localStorage }) + JSON.stringify({ ...sessionStorage })).not.toContain("s3cret-value");
});

test("one that lacks a key goes on without it when the user says so", async () => {
  await open("/?work=w2&in=waiting");
  expect(deeds()).toEqual(["secret", "without"]);
  vi.useFakeTimers();
  await act(async () => deed("without")!.click());
  expect(panel()?.dataset.work).toBe("w3");
  await act(async () => void vi.advanceTimersByTime(5_100));
  expect(sent).toEqual([{ path: "/tasks/w2/answer", body: { answer: expect.stringContaining("You will not have MAIL_KEY: go on without it") } }]);
});

const decision = (id: string, recommended: number) => ({
  id,
  decision: { what: "Decision " + id, instead: "a week", kind: "product" },
  ask: { question: "", options: ["keep", "change", "talk"].map((o) => ({ label: o, do: o })), recommended },
});
const questions = {
  pull: "acme/shop#9",
  repo: "acme/shop",
  number: 9,
  title: "Someone's",
  author: "ana",
  public: false,
  updated: "",
  questions: [decision("d1", 2), decision("d2", 1)],
};

// asksOf9 is the board and the work of pull request 9 with these decisions, on the card of the pull request while it
// waits too.
const asksOf9 = (pq: object, alone = false) => {
  const decided = alone ? { ...shop, key: "decisions:9", kind: "decisions", title: "Someone's", decisions: pq } : { ...board.waiting[3], decisions: pq };
  answers["/board"] = { ...board, waiting: [decided as unknown as BoardWait, board.waiting[0]] };
  answers["/work/acme/shop/9"] = { ...works["acme/shop/9"], decisions: pq };
};
const press = (k: string) => act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true })));
const button = (text: string) => [...panel()!.querySelectorAll("button")].find((b) => b.textContent === text);

test("going through the decisions of a task's pull request, a number picks and the last one gives way to the next", async () => {
  asksOf9({ ...questions, task: "t9" });
  await open("/?work=acme/shop/9&in=waiting");
  const options = (id: string) => [...document.querySelectorAll<HTMLElement>(`[data-decision="${id}"] [data-option]`)];
  // The recommended one is the first, whichever it is, and the numbers are of the first one to decide.
  expect(options("d1").map((o) => o.dataset.option)).toEqual(["2", "1", "3"]);
  expect(options("d1").map((o) => o.querySelector("kbd")?.textContent)).toEqual(["1", "2", "3"]);
  expect(options("d2").map((o) => o.querySelector("kbd"))).toEqual([null, null, null]);
  await type($('[data-decision="d1"] textarea'), "It fills up");
  vi.useFakeTimers();
  await press("1");
  expect(panel()?.dataset.work).toBe("acme/shop/9");
  expect(options("d1")).toHaveLength(0);
  expect(panel()?.textContent).toContain("Changed to a week");
  expect(options("d2").map((o) => o.querySelector("kbd")?.textContent)).toEqual(["1", "2", "3"]);
  await press("1");
  expect(panel()?.dataset.work).toBe("w1");
  await act(async () => void vi.advanceTimersByTime(5_100));
  expect(sent).toEqual([
    { path: "/pulls/acme/shop/9/decisions/d1", body: { option: 2, note: "It fills up" } },
    { path: "/pulls/acme/shop/9/decisions/d2", body: { option: 1 } },
  ]);
});

test("two decisions of a task's pull request to change both go to kamar", async () => {
  asksOf9({ ...questions, task: "t9", questions: [decision("d1", 2), decision("d2", 2)] });
  await open("/?work=acme/shop/9&in=waiting");
  vi.useFakeTimers();
  await press("1");
  await press("1");
  expect(panel()?.dataset.work).toBe("w1");
  await act(async () => void vi.advanceTimersByTime(5_100));
  expect(sent).toEqual(["d1", "d2"].map((id) => ({ path: "/pulls/acme/shop/9/decisions/" + id, body: { option: 2 } })));
});

test("a pull request the user opened is to review, from the inbox too", async () => {
  await open("/?work=acme/shop/9&in=waiting");
  expect(panel()?.textContent).toContain("Someone else's PR");
  await act(async () => root!.unmount());
  answers["/work/acme/shop/9"] = { ...works["acme/shop/9"], own: true };
  await open("/?work=acme/shop/9&in=waiting");
  expect(panel()?.textContent).toContain("PR to review");
  expect(panel()?.textContent).not.toContain("Someone else");
});

test("a change to someone else's pull request stays until its comment is published or dropped", async () => {
  const one = { ...questions, questions: [decision("d1", 2)] };
  asksOf9(one, true);
  answers["/board"] = { ...board, waiting: (answers["/board"] as Board).waiting.slice(0, 1), ended: [] };
  await open("/?work=acme/shop/9&in=waiting");
  vi.useFakeTimers();
  await press("1");
  // kamar has not drafted it yet.
  expect(panel()?.dataset.work).toBe("acme/shop/9");
  expect(panel()?.textContent).toContain("kamar is drafting the comment");
  const drafted = { ...one, questions: [{ ...decision("d1", 2), answer: { choice: "change", draft: "Rather a week" } }] };
  answers["/work/acme/shop/9"] = { ...works["acme/shop/9"], decisions: drafted };
  await act(async () => void (await vi.advanceTimersByTimeAsync(9_000)));
  expect(sent).toEqual([{ path: "/pulls/acme/shop/9/decisions/d1", body: { option: 2 } }]);
  expect(panel()?.dataset.work).toBe("acme/shop/9");
  expect(panel()?.textContent).not.toContain("kamar is drafting the comment");
  expect($('[data-slot="inbox-empty"]')).toBeNull();
  await act(async () => button("Publish on GitHub")!.click());
  await act(async () => void (await vi.advanceTimersByTimeAsync(100)));
  expect(sent.at(-1)).toEqual({ path: "/pulls/acme/shop/9/decisions/d1/draft", body: { action: "publish", body: "Rather a week" } });
  expect(panel()).toBeNull();
  await act(async () => void (await vi.advanceTimersByTimeAsync(300)));
  expect($('[data-slot="inbox-empty"]')?.textContent).toContain("All caught up");
});

test("a comment kamar drafted waits beside the last decision, and gives way to the next once it is dropped", async () => {
  const drafted = { ...decision("d1", 2), answer: { choice: "change", draft: "Rather a week", by_kamar: true } };
  asksOf9({ ...questions, questions: [drafted, decision("d2", 1)] });
  await open("/?work=acme/shop/9&in=waiting");
  await key("1");
  expect(panel()?.dataset.work).toBe("acme/shop/9");
  await click(button("Drop it"));
  await settle(20);
  expect(sent).toEqual([{ path: "/pulls/acme/shop/9/decisions/d1/draft", body: { action: "drop" } }]);
  expect(panel()?.dataset.work).toBe("w1");
});

test("the other choice of what kamar decided stays when it leaves a comment to check, and passes when it leaves none", async () => {
  const kept = { ...decision("d1", 1), answer: { choice: "keep", by_kamar: true } };
  const changed = { ...decision("d2", 2), answer: { choice: "change", draft: "Rather a week", by_kamar: true } };
  asksOf9({ ...questions, questions: [kept] });
  await open("/?work=acme/shop/9&in=waiting");
  await click(button("Change it to a week"));
  expect(panel()?.dataset.work).toBe("acme/shop/9");
  await act(async () => root!.unmount());
  box.remove();
  asksOf9({ ...questions, questions: [changed] });
  await open("/?work=acme/shop/9&in=waiting");
  await click(button("Leave it as it is"));
  expect(panel()?.dataset.work).toBe("w1");
});

test("a pull request sent back to its task waits no more until that ends, and one to change is not to merge", async () => {
  const pq = { ...questions, pull: "acme/shop#7", number: 7, task: "w3", questions: [decision("d1", 2)] };
  answers["/board"] = { ...board, waiting: [{ ...board.waiting[2], decisions: pq } as unknown as BoardWait, board.waiting[0]], ended: [] };
  answers["/work/w3"] = { ...works.w3, decisions: pq };
  await open("/?work=w3&in=waiting");
  await key("1");
  expect(panel()?.dataset.work).toBe("w1");
  expect($('[data-page="inbox"]')?.textContent).toContain("1 thing waits for you");
  await act(async () => root!.unmount());
  box.remove();
  answers["/board"] = { ...board, waiting: [board.waiting[2], board.waiting[0]], ended: [] };
  answers["/work/w3"] = works.w3;
  await open("/?work=w3&in=waiting");
  await click(deed("changes"));
  await type($("[data-foot] textarea"), "Fewer colors");
  await click(deed("send"));
  await settle(20);
  expect(sent.at(-1)).toEqual({ path: "/tasks/w3/answer", body: { answer: "Fewer colors" } });
  expect(panel()?.dataset.work).toBe("w1");
  expect($('[data-page="inbox"]')?.textContent).toContain("1 thing waits for you");
});

test("a pull request whose decisions are settled still waits to be merged", async () => {
  asksOf9({ ...questions, questions: [decision("d1", 1)] });
  answers["/board"] = { ...board, waiting: (answers["/board"] as Board).waiting.slice(0, 1), ended: [] };
  await open("/?work=acme/shop/9&in=waiting");
  await key("1");
  expect(panel()?.dataset.work).toBe("acme/shop/9");
  expect(panel()?.textContent).toContain("Left as it is");
  expect(deeds()).toEqual(["merge", "changes"]);
  // Its work waits all the same, and counts so.
  expect($('[data-page="inbox"]')?.textContent).toContain("1 thing waits for you");
});

test("the inbox opens its first one by itself, passes to the next as each is settled, and says when none is left", async () => {
  await open();
  expect([panel()?.dataset.work, location.search]).toEqual(["w1", ""]);
  expect($('[data-card="w1"]')?.getAttribute("aria-current")).toBe("true");
  await key("1");
  expect(panel()?.dataset.work).toBe("w2");
  // It goes out of the list little by little, out of reach meanwhile.
  expect($('[data-card="w1"]')?.closest("[data-out]")?.hasAttribute("inert")).toBe(true);
  await settle(300);
  expect($('[data-card="w1"]')).toBeNull();
  await type(panel()!.querySelector('input[type="password"]'), "s3cret-value");
  await click(deed("secret"));
  expect(panel()?.dataset.work).toBe("w3");
  // The board says that it still waits, as it does until kamar reads it anew: it is not offered twice.
  await settle(300);
  expect($("[data-at]")?.textContent).toBe("1 of 3");
  await click(deed("merge"));
  await settle(20);
  expect(sent.at(-1)).toEqual({ path: "/pulls/acme/shop/7/act", body: { action: "land", method: "squash", sha: "abc" } });
  expect(panel()?.dataset.work).toBe("acme/shop/9");
  await click(deed("changes"));
  await type($("[data-foot] textarea"), "Fewer colors");
  await click(deed("send"));
  await settle(20);
  expect(sent.at(-1)).toEqual({ path: "/pulls/acme/shop/9/act", body: { action: "request_changes", body: "Fewer colors" } });
  // One that did not work out is settled too by leaving it as it is.
  expect(panel()?.dataset.work).toBe("e1");
  expect(deeds()).toEqual(["resume", "leave"]);
  await click(deed("leave"));
  expect([panel(), location.pathname + location.search]).toEqual([null, "/"]);
  await settle(300);
  expect($('[data-slot="inbox-empty"]')?.textContent).toContain("All caught up");
  expect($('[data-page="inbox"]')?.textContent).toBe("Inbox");
});

test("one kamar refuses waits again, in its place", async () => {
  answers["/board"] = { ...board, waiting: [board.waiting[2], board.waiting[3]], ended: [] };
  refuse = "it is not mergeable";
  await open("/?work=w3&in=waiting");
  await click(deed("merge"));
  await settle(20);
  expect(panel()?.dataset.work).toBe("acme/shop/9");
  expect(document.body.textContent).toContain("it is not mergeable");
  expect($("[data-at]")?.textContent).toBe("2 of 2");
  expect($('[data-page="inbox"]')?.textContent).toContain("2 things wait for you");
  refuse = "";
  await click(deed("merge"));
  await settle(20);
  expect(panel()?.dataset.work).toBe("w3");
  await click(deed("merge"));
  await settle(20);
  expect(panel()).toBeNull();
});

test("a merge asks first when a check is red, and only then", async () => {
  answers["/pulls/acme/shop/7/activity"] = { checks: [{ name: "ci", status: "completed", conclusion: "failure" }] };
  await open("/?work=w3&in=waiting");
  await click(deed("merge"));
  await settle(20);
  expect(sent).toEqual([]);
  expect($("[data-confirm]")?.textContent).toContain("Checks in red: ci.");
  await click(deed("sure"));
  expect(sent).toHaveLength(1);
  expect(panel()?.dataset.work).toBe("acme/shop/9");
});

test("a merge whose checks GitHub does not give stops there, and it waits still", async () => {
  await open("/?work=w3&in=waiting");
  // kamar reads them itself before it merges, and answers why it does not.
  refuse = "GitHub is down";
  await click(deed("merge"));
  await settle(20);
  expect(sent).toHaveLength(1);
  expect(document.body.textContent).toContain("GitHub is down");
  await click($('[data-card="w3"] a'));
  expect(panel()?.dataset.work).toBe("w3");
  expect(deed("merge")).toBeTruthy();
});

test("each state has its deeds at the foot, and they go to kamar", async () => {
  const { navigate } = await (async () => {
    await open("/board?work=i1");
    return import("~/router");
  })();
  const to = async (id: string) => {
    await act(async () => navigate("/board?work=" + id));
    await settle();
  };
  expect(deeds()).toEqual(["start", "drop"]);
  await click(deed("start"));
  expect(sent.at(-1)?.path).toBe("/tasks/i1/start");
  await to("r1");
  expect(deeds()).toEqual(["stop", "tell"]);
  await type($("[data-foot] textarea"), "Mind the sizes");
  await click(deed("tell"));
  expect(sent.at(-1)).toEqual({ path: "/tasks/r1/say", body: { text: "Mind the sizes" } });
  await click(deed("stop"));
  expect($('[role="dialog"]')).toBeTruthy();
  await key("Escape");
  await to("w3");
  expect(deeds()).toEqual(["merge", "changes"]);
  await click(deed("changes"));
  await type($("[data-foot] textarea"), "Another color");
  await click(deed("send"));
  expect(sent.at(-1)).toEqual({ path: "/tasks/w3/answer", body: { answer: "Another color" } });
  await to("e1");
  expect(deeds()).toEqual(["resume", "leave"]);
  expect(panel()?.textContent).toContain("It reads 100 an hour");
  await click(deed("resume"));
  expect(sent.at(-1)?.path).toBe("/tasks/e1/answer");
  // One the user stopped goes on with what they write in its Summary.
  await to("c1");
  expect(deeds()).toEqual(["resume"]);
  await type(panel()!.querySelector("textarea"), "Only the names");
  await click(deed("resume"));
  expect(sent.at(-1)).toEqual({ path: "/tasks/c1/answer", body: { answer: "Only the names" } });
  await to("d1");
  expect(deeds()).toEqual(["changes"]);
  await click(deed("changes"));
  await type($("[data-foot] textarea"), "In red");
  await click(deed("send"));
  expect(sent.at(-1)).toEqual({ path: "/tasks/d1/answer", body: { answer: "In red" } });
});

test("the box to ask for changes closes once they are sent, and stays with what was written when kamar does not take them", async () => {
  await open("/board?work=d1");
  const box = () => $("[data-foot] textarea") as HTMLTextAreaElement | null;
  await click(deed("changes"));
  await type(box(), "Shorter");
  refuse = "the task is gone";
  await click(deed("send"));
  expect(box()!.value).toBe("Shorter");
  refuse = "";
  await click(deed("send"));
  expect(sent.map((s) => s.body)).toEqual([{ answer: "Shorter" }, { answer: "Shorter" }]);
  expect(box()).toBeNull();
});

test("a pull request says its repository and opens on GitHub with a press, on any page, whoever opened it and once merged too", async () => {
  const url = (n: number) => `https://github.com/acme/shop/pull/${n}`;
  const of = (work: object, more: object) => ({ ...work, pull: { ...(work as { pull: object }).pull, ...more } });
  answers["/work/w3"] = of(works.w3, { url: url(7) });
  answers["/work/acme/shop/9"] = of(works["acme/shop/9"], { url: url(9), state: "merged" });
  answers["/prs"] = { today: "2026-12-22", counts: { open: 0, merged: 0, closed: 0 }, open: [], days: [], repos: [], authors: [] };
  const said = () => {
    const [head, link] = [panel()!.querySelector("[data-pull-of]")!, panel()!.querySelector<HTMLAnchorElement>("a[data-on-github]")!];
    const repo = [...panel()!.querySelectorAll<HTMLElement>("[data-repo]")].map((r) => r.title);
    return [head.textContent, repo, link.textContent, link.href, link.target];
  };
  const whole = (n: number) => [`shop · PR ${n}`, ["acme/shop", "acme/shop"], "Open on GitHub", url(n), "_blank"];
  await open("/?work=w3&in=waiting");
  expect(said()).toEqual(whole(7));
  expect($("[data-rail]")!.textContent).toContain("Repositoryshop");
  for (const address of ["/board?work=acme/shop/9", "/tasks?pulls=all&work=acme/shop/9", "/?work=acme/shop/9&in=waiting"]) {
    await act(async () => (await import("~/router")).navigate(address));
    await settle(20);
    expect(said()).toEqual(whole(9));
    await click(panel()!.querySelector('header [aria-haspopup="menu"]'));
    expect([...document.querySelectorAll<HTMLElement>("[data-does]")].filter((b) => b.dataset.does === "github")).toHaveLength(1);
    await key("Escape");
  }
});

test("on a phone a pull request says its repository and has its button to GitHub in sight too", async () => {
  phone = true;
  await open("/?work=acme/shop/9&in=waiting");
  expect(panel()!.querySelector("[data-pull-of]")!.textContent).toBe("shop · PR 9");
  // Its pull request here has no address, and then there is nowhere to go.
  expect($("[data-on-github]")).toBeNull();
  await act(async () => root!.unmount());
  box.remove();
  localStorage.clear();
  answers["/work/acme/shop/9"] = { pull: pullView(9, { url: "https://github.com/acme/shop/pull/9" }) };
  await open("/?work=acme/shop/9&in=waiting");
  const link = $("a[data-on-github]") as HTMLAnchorElement;
  expect([link.getAttribute("aria-label"), link.href]).toEqual(["Open on GitHub", "https://github.com/acme/shop/pull/9"]);
});

test("one whose pull request kamar has not read yet says it from its task, and one with none has no way to GitHub", async () => {
  answers["/work/w3"] = { task: { ...works.w3.task, pr: "https://github.com/acme/shop/pull/7" } };
  await open("/?work=w3");
  expect(panel()!.querySelector("[data-pull-of]")!.textContent).toBe("shop · PR 7");
  expect(panel()!.querySelector<HTMLAnchorElement>("[data-on-github]")!.href).toBe("https://github.com/acme/shop/pull/7");
  await act(async () => (await import("~/router")).navigate("/board?work=r1"));
  await settle();
  expect([$("[data-pull-of]"), $("[data-on-github]")]).toEqual([null, null]);
  expect($("[data-rail]")!.textContent).toContain("Repositoryshop");
});

test("one that is no longer on the board has its project's name all the same", async () => {
  answers["/frame"] = { ...frame, projects: [{ name: "The shop", repos: ["acme/shop"], running: 0 }] };
  await open("/board?work=c1");
  const rail = $("[data-rail]")?.textContent;
  expect(rail).toContain("The shop");
  expect(rail).not.toContain("acme/shop");
});

test("one that waits for room on a disk says why, and any other in the queue what it always did", async () => {
  answers["/work/q1"] = { task: base("q1", "queued", { why: "the disk of desk has no room for new work: it starts there by itself once it has", why_code: "computerNoRoom" }) };
  await open("/board?work=q1");
  expect($("[data-queued-why=room]")!.textContent).toBe("The disk of desk has no room for new work: it starts there by itself once it has.");
  await act(async () => root!.unmount());
  root = undefined;
  answers["/work/q1"] = { task: base("q1", "queued") };
  await open("/board?work=q1");
  expect($("[data-queued-why]")).toBeNull();
});

test("one that ends with a report says so from the queue on, and shows it once done", async () => {
  answers["/work/q1"] = { task: base("q1", "queued", { report_only: true, wants_pr: false }) };
  answers["/work/q2"] = { task: base("q2", "done", { report_only: true, wants_pr: false, report: "Both pagers skip the last row.", rounds: [round] }) };
  await open("/board?work=q1");
  const { navigate } = await import("~/router");
  const to = async (id: string) => {
    await act(async () => navigate("/board?work=" + id));
    await settle();
  };
  expect($("[data-rail]")?.textContent).toContain("Ends withA report");
  await to("q2");
  expect($("[data-rail]")?.textContent).toContain("Ends withA report");
  expect(panel()?.textContent).toContain("Both pagers skip the last row.");
  await to("d1");
  expect($("[data-rail]")?.textContent).not.toContain("Ends with");
});

test("the changes come by file, each folded or open", async () => {
  await open("/?work=w3");
  await click($('[data-work-tab="changes"]'));
  await settle(20);
  const file = () => $('[data-file="cart.ts"]')!;
  expect([...file().querySelectorAll<HTMLElement>("[data-op]")].map((l) => l.dataset.op)).toEqual(["same", "removed", "added", "added"]);
  await click(file().querySelector("button"));
  expect(file().querySelectorAll("[data-op]")).toHaveLength(0);
});

test("a long change draws only what is near, and the rest as it comes into sight", async () => {
  const seen: { el: Element; show: (es: { isIntersecting: boolean; target: Element }[]) => void }[] = [];
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(private show: (es: { isIntersecting: boolean; target: Element }[]) => void) {}
      observe(el: Element) {
        seen.push({ el, show: this.show });
      }
      unobserve() {}
    },
  );
  vi.stubGlobal("requestIdleCallback", () => 0);
  const lines = Array.from({ length: 125 }, (_, i) => `+const line${i} = ${i};`).join("\n");
  const files = Array.from({ length: 40 }, (_, i) => ({ path: `src/file${i}.ts`, status: "added", additions: 125, deletions: 0, patch: `@@ -0,0 +1,125 @@\n${lines}` }));
  answers["/tasks/w3/changes"] = { files, commits: [] };
  await open("/?work=w3");
  await click($('[data-work-tab="changes"]'));
  await settle(20);
  expect(document.querySelectorAll("[data-file]")).toHaveLength(40);
  expect(document.querySelectorAll("[data-op]")).toHaveLength(0);
  expect(seen).toHaveLength(160);
  await act(async () => seen[0].show([{ isIntersecting: true, target: seen[0].el }]));
  await settle(20);
  expect(document.querySelectorAll("[data-op]")).toHaveLength(39);
});

const goneWhy = "the worktree is gone: stat /srv/kamar/worktrees/e1: no such file or directory";
const said = () => panel()!.textContent!;

test("a work that did not work out says what happened, what kamar recommends and what each button does, with the error folded", async () => {
  answers["/work/e1"] = { task: base("e1", "failed", { why: "the agent did not finish: exit status 137", machine: "desk", rounds: [round] }) };
  await open("/board?work=e1");
  expect($("[data-why]")?.textContent).toContain("The agent did not finish.");
  const error = $("[data-whole]") as HTMLDetailsElement;
  expect([error.open, error.querySelector("summary")?.textContent, error.querySelector("p")?.textContent]).toEqual([false, "See the error", "exit status 137"]);
  expect($("[data-advice]")?.textContent).toBe("There is nothing to fix first: press “Try again”.");
  // Each button of the foot says what it does, the main one first.
  expect(deeds()).toEqual(["resume", "leave"]);
  expect([...$("[data-does]")!.querySelectorAll("dt")].map((d) => d.textContent)).toEqual(["Try again. ", "Take it off the inbox. "]);
  expect(deed("leave")?.textContent).toBe("Take it off the inbox");
  expect($("[data-does]")?.textContent).toContain("It leaves the inbox and the board, and stays in the history. Nothing is deleted.");
  // What its agent said last is said to be so.
  expect(said()).toContain("The last its agent said");
});

test("a work whose pull request merged says so and no more, when only what kamar tried after came to nothing", async () => {
  answers["/work/g1"] = { task: base("g1", "failed", { why: goneWhy, can_go_on: false, pr_state: "merged" }), pull: pullView(7, { task: "g1", state: "merged" }), went_in: true };
  await open("/board?work=g1");
  expect($("[data-why]")).toBeNull();
  expect($("[data-went-in]")?.textContent).toContain("There is nothing for you to do");
  expect(deeds()).toEqual([]);
  expect(said()).not.toContain("did not work out");
  expect(said()).not.toContain("worktrees/e1");
});

test("what the user asked after the merge that did not work out says that the first part went in, and can be asked for apart", async () => {
  answers["/work/e1"] = {
    task: base("e1", "failed", { why: goneWhy, can_go_on: false, pr_state: "merged", unheard: "And show it in blue" }),
    pull: pullView(7, { task: "e1", state: "merged" }),
  };
  await open("/board?work=e1");
  expect($("[data-why]")?.textContent).toContain("The first part went in; what you asked for after it did not");
  expect($("[data-why]")?.textContent).toContain("PR 7 is merged, with all it had.");
  expect($("[data-asked]")?.textContent).toContain("And show it in blue");
  expect(deeds()).toEqual(["apart", "leave"]);
  await click(deed("apart"));
  await settle(20);
  const idea = $('[data-panel="idea"]')!;
  expect(idea.querySelector("textarea")?.value).toBe("And show it in blue");
  expect(idea.querySelector("[data-note]")?.getAttribute("data-note")).toBe("idea");
  expect(sent).toEqual([]);
});

test("what is asked for apart goes after what the user was writing, and once", async () => {
  await open("/board");
  const { ideaText, noteWith } = await import("./noting");
  const { draftOf, setDraft } = await import("~/data/drafts");
  setDraft(ideaText, "Coupons");
  await act(async () => noteWith("And show it in blue", "shop", false));
  await act(async () => noteWith("And show it in blue", "shop", false));
  expect(draftOf(ideaText)).toBe("Coupons\n\nAnd show it in blue");
  expect($('[data-panel="idea"] [data-note="issue"]')).toBeTruthy();
  await act(async () => setDraft(ideaText, ""));
});

// told is what the summary of a pull request says of it, each text by its name, and says the texts alone.
const told = () => Object.fromEntries([...panel()!.querySelectorAll("[data-tells] dt")].map((name) => [name.textContent, name.nextElementSibling!.textContent!.trim()]));
const says = () => Object.values(told()).join("\n");
const from = () => panel()!.querySelector<HTMLElement>("[data-from]");
const briefed = (why: string) => pullView(7, { task: "w3", brief: { summary: "It keeps the cart.", why, read_commit: "abc" } });
const asks = (asked: string) => base("w3", "done", { asked, rounds: [round] });

test("a pull request says why it was needed, then what it does, and the issue it comes from", async () => {
  const issue = { kind: "linear", ref: "ENG-1", title: "The cart empties", url: "https://linear.example.com/ENG-1" };
  answers["/work/w3"] = { task: asks("Job w3"), pull: briefed("Who reloaded the page lost it."), from: issue };
  await open("/?work=w3");
  expect(told()).toEqual({ "What happened": "Who reloaded the page lost it.", "What was done": "It keeps the cart." });
  expect(says()).toMatch(/^Who reloaded the page lost it\.\s*It keeps the cart\.$/);
  expect(from()!.textContent).toBe("FromENG-1 · The cart empties");
  expect(from()!.getAttribute("href")).toBe(issue.url);
  // The title of its issue is not said twice when the work goes by it, though it comes cut.
  for (const [task, shown] of [
    ["# The cart empties (ENG-1)", "FromENG-1"],
    ["The cart em…", "FromENG-1"],
    ["The cart", "FromENG-1 · The cart empties"],
  ]) {
    answers["/work/w3"] = { task: { ...asks("Job w3"), task }, pull: briefed(""), from: issue };
    await open("/?work=w3");
    expect(from()!.textContent).toBe(shown);
  }
});

test("the issue of a pull request leads nowhere until kamar knows where it is", async () => {
  answers["/work/w3"] = { task: asks("Job w3"), pull: briefed(""), from: { kind: "linear", ref: "ENG-1" } };
  await open("/?work=w3");
  expect(from()!.textContent).toBe("FromENG-1");
  expect(from()!.closest("a, button")).toBeNull();
  // One of kamar's own that somebody else's names opens here.
  answers["/work/acme/shop/9"] = { pull: pullView(9), from: { kind: "kamar", ref: "SHO-3", title: "The cart forgets" } };
  await open("/board?work=acme/shop/9");
  expect(from()!.textContent).toBe("FromSHO-3 · The cart forgets");
  expect(from()!.getAttribute("href")).toContain("issue:kamar:SHO-3");
});

test("what was asked for a pull request unfolds when that is where it comes from", async () => {
  const asked = "Job w3\n\nPeople lose the cart as they reload.";
  answers["/work/w3"] = { task: asks(asked), pull: briefed("") };
  await open("/?work=w3");
  expect(from()!.textContent).toBe("What was asked for");
  expect(panel()!.textContent).not.toContain("People lose the cart");
  await click(from());
  expect(panel()!.textContent).toContain("People lose the cart as they reload.");
  expect(from()!.getAttribute("aria-expanded")).toBe("true");
  await click(from());
  expect(panel()!.textContent).not.toContain("People lose the cart");
  // An issue of kamar's own has no page outside.
  answers["/work/w3"] = { task: asks(asked), pull: briefed(""), from: { kind: "kamar", ref: "SHO-3", title: "The cart forgets" } };
  await open("/?work=w3");
  expect(from()!.textContent).toBe("FromSHO-3 · The cart forgets");
  await click(from());
  expect(panel()!.textContent).toContain("People lose the cart as they reload.");
  // With no more than its title there is nothing to add.
  answers["/work/w3"] = { task: asks("Job w3"), pull: briefed("") };
  await open("/?work=w3");
  expect(from()).toBeNull();
});

test("a brief that only says that nobody gives the reason shows none", async () => {
  const kept = "It is an update of the packages.";
  for (const [why, shown] of [
    ["La descripción no lo dice. Solo cuenta que cambia el carrito.", ""],
    ["La descripción no da ningún motivo: es una subida de versión.", ""],
    ["Nada dice por qué se hace.", ""],
    ["The description does not say why.", ""],
    ["Nothing says why it is needed.", ""],
    [kept + " The description gives no other reason.", kept],
    [kept + " La descripción no da otro motivo.", kept],
    // These are reasons.
    ["La descripción no se guardaba al editar.", "La descripción no se guardaba al editar."],
    ["Nobody sees why a payment fails.", "Nobody sees why a payment fails."],
    ["Nadie avisaba. Se perdía el carrito.", "Nadie avisaba. Se perdía el carrito."],
  ]) {
    answers["/work/w3"] = { task: asks("Job w3"), pull: briefed(why) };
    await open("/?work=w3");
    expect(says().replace(/\s*It keeps the cart\.$/, "")).toBe(shown);
  }
});

test("a pull request with no brief says why it was asked and what it does, and folds what its agent said", async () => {
  const work = { task: asks("Job w3"), pull: pullView(7, { task: "w3", brief: undefined }), why: "Who reloaded the page lost the cart." };
  answers["/work/w3"] = { ...work, does: "The cart is kept with the user." };
  await open("/?work=w3");
  expect(says()).toMatch(/^Who reloaded the page lost the cart\.\s*The cart is kept with the user\.$/);
  expect(panel()!.textContent).not.toContain("The list is made.");
  const said = panel()!.querySelector<HTMLElement>("[data-said] button");
  expect(said!.textContent).toBe("The last its agent said");
  await click(said);
  expect(panel()!.querySelector("[data-said]")!.textContent).toContain("The list is made.");
  // With nothing better, that is what says it.
  answers["/work/w3"] = work;
  await open("/?work=w3");
  expect(says()).toBe("Who reloaded the page lost the cart.");
  expect(panel()!.querySelector("[data-said]")).toBeNull();
  expect(panel()!.textContent).toContain("The list is made.");
  // One that did not work out has it in sight too: it says what is missing.
  answers["/work/w3"] = { ...work, task: { ...asks("Job w3"), state: "needs_human" }, does: "The cart is kept with the user." };
  await open("/?work=w3");
  expect(panel()!.querySelector("[data-said]")).toBeNull();
  expect(panel()!.textContent).toContain("The list is made.");
});

test("somebody else's pull request with no brief says it in its description, after where it comes from", async () => {
  answers["/work/acme/shop/9"] = {
    pull: pullView(9, { brief: undefined, body: "It was slow, and now it is not." }),
    from: { kind: "github", ref: "acme/shop#4", title: "Slow", url: "https://example.com/4" },
  };
  await open("/board?work=acme/shop/9");
  expect(panel()!.textContent).toMatch(/Fromacme\/shop#4 · Slow.*It was slow, and now it is not\./s);
});
