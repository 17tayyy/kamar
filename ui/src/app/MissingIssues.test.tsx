import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Board, BoardWait } from "~/data/board";
import type { IssueMade, ProposalView } from "~/data/proposals";
import { endTimers } from "./endTimers";

type Root = import("react-dom/client").Root;

// An accepted proposal whose issues were not all created, in the inbox of an app that kamar answers as kamar() has it.
const shop = { repo: "acme/shop", project: "shop", machine: "server" };
const question: BoardWait = {
  ...shop,
  key: "ask:w1",
  kind: "question",
  task: "w1",
  title: "Waiting list",
  question: "Who hears first?",
  since: "2026-12-27T09:00:00Z",
  options: [],
};
const titles = ["Expire the cache", "Rotate the logs", "Drop the old table"];

type State = IssueMade["state"];
let made: State[] | undefined;
let missed: string | undefined;
let settledAs: Board["resolved"];
let sent: string[];
let refuse: (() => Response | Promise<Response>) | undefined;
let phone: boolean;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

const proposal = (): ProposalView => ({
  id: "p1",
  why: "Issues",
  state: made ? "approved" : "pending",
  report: "t1",
  report_of: "Review production",
  created: "2026-12-27T08:00:00Z",
  missed,
  items: titles.map((title, i) => ({ kind: "issue", target: "t1", title, team: "OPS", body: "x", ...(made && { kept: true, made: { state: made[i] } }) })),
});
const count = (state: State) => made?.filter((m) => m === state).length ?? 0;

function waiting(): BoardWait[] {
  const card = { ...shop, key: "proposal:p1", kind: "proposal" as const, proposal: "p1" };
  if (!made) return [{ ...card, title: titles[0], more: 2, since: "2026-12-27T08:00:00Z" }, question];
  const first = made.findIndex((m) => m === "failed" || m === "unsure");
  if (!missed || first < 0 || count("waits") || count("creating")) return [question];
  return [{ ...card, title: titles[first], missing: { failed: count("failed") || undefined, unsure: count("unsure") || undefined }, since: missed }, question];
}

const answers: Record<string, () => unknown> = {
  "/me": () => ({}),
  "/machines": () => [],
  "/frame": () => ({
    projects: [{ name: "shop", repos: ["acme/shop"], running: 0 }],
    waiting: waiting().length,
    computers: [{ name: "", online: true, slots: 2, running: 0 }],
    accounts: [],
  }),
  "/board": (): Board => ({
    ideas: [],
    issues: [],
    working: [],
    waiting: waiting(),
    ended: [],
    resolved: settledAs,
    ended_yesterday: 0,
    github: { state: "ok" },
    linear: { state: "none" },
  }),
  "/proposals/p1": proposal,
};

endTimers();
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  [made, missed, settledAs, sent, refuse, phone] = [["created", "failed", "unsure"], "2026-12-27T10:00:00.100Z", [], [], undefined, false];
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
      sent.push(path);
      if (refuse) return refuse();
      if (path.endsWith("/decide")) made = ["waits", "waits", "waits"];
      if (path.endsWith("/retry")) made = made!.map((m) => (m === "failed" ? "waits" : m));
      if (path.endsWith("/leave")) [made, missed] = [made!.map((m) => (m === "created" ? m : "left")), undefined];
      return Response.json(proposal());
    }
    return path in answers ? Response.json(answers[path]()) : new Promise(() => {});
  });
});

afterEach(async () => {
  if (root) await act(async () => root!.unmount());
  root = undefined;
  box?.remove();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const settle = (ms = 20) => act(() => new Promise<void>((done) => setTimeout(done, ms)));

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

// kamarSays has the app read again what it shows, as it does when kamar says that something changed.
async function kamarSays(done = () => {}) {
  done();
  const { again } = await import("~/data/api");
  await act(async () => ["/frame", "/board", "/proposals/p1"].forEach(again));
  await settle();
}

const $ = (selector: string) => document.querySelector<HTMLElement>(selector);
const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)];
const press = async (selector: string) => {
  await act(async () => $(selector)!.click());
  await settle();
};
const row = () => all('[data-inbox] [data-card="proposal:p1"]').find((c) => !c.closest("[data-out]"));
const number = () => $('[title$="for you"]')?.title.split(" ")[0];
const opened = () => $('[data-panel="work"]')?.dataset.work;
const notices = () =>
  all('[role="status"], [role="alert"]')
    .map((n) => n.textContent)
    .join(" ");
const undo = async () => {
  await act(async () =>
    all("button")
      .findLast((b) => b.textContent!.includes("Undo"))!
      .click(),
  );
  await settle();
};
const work = "wait:proposal:p1";

test("the row of an accepted proposal says which issue is missing first, how many were not created and how many may be there", async () => {
  await open();
  expect(row()!.textContent).toContain("Rotate the logs");
  expect(row()!.textContent).toContain("1 not created · 1 may be there");
  expect(row()!.querySelector("[data-state]")!.getAttribute("data-state")).toBe("failed");
  expect(number()).toBe("2");
  await kamarSays(() => (made = ["created", "created", "unsure"]));
  expect(row()!.textContent).toContain("Drop the old table");
  expect(row()!.textContent).toMatch(/1 may be there/);
  expect(row()!.textContent).not.toContain("not created");
  // With none that kamar knows was not created there is nothing to try again but that one, by its own button.
  expect([$('[data-deed="retry"]'), !!$('[data-deed="retry-one"]'), !!$('[data-deed="leave"]')]).toEqual([null, true, true]);
});

test("one that fails as it is accepted is back at once, and is counted once", async () => {
  [made, missed] = [undefined, undefined];
  await open("/?work=" + work + "&in=waiting");
  expect(number()).toBe("2");
  await press('[data-deed="create"]');
  expect([row(), number(), opened()]).toEqual([undefined, "1", "w1"]);
  await kamarSays(() => ([made, missed] = [["created", "failed", "created"], "2026-12-27T10:00:00.100Z"]));
  expect(row()!.textContent).toContain("1 not created");
  expect(number()).toBe("2");
});

test("trying again takes it off the inbox and passes to the next, a notice says how it went, and it is back if it fails", async () => {
  await open("/?work=" + work + "&in=waiting");
  await press('[data-deed="retry"]');
  expect(sent).toEqual(["/proposals/p1/retry"]);
  expect([row(), number(), opened()]).toEqual([undefined, "1", "w1"]);
  await kamarSays(() => ([made, missed] = [["created", "failed", "unsure"], "2026-12-27T10:00:00.900Z"]));
  expect(row()!.textContent).toContain("1 not created · 1 may be there");
  expect(number()).toBe("2");
  expect(notices()).toContain("1 created · 1 not created · 1 may be there");

  // The one that may be there goes on missing when the other is created.
  await press('[data-inbox] [data-card="proposal:p1"] a');
  await press('[data-deed="retry"]');
  expect(row()).toBeUndefined();
  await kamarSays(() => (made = ["created", "created", "unsure"]));
  expect([row()!.textContent!.includes("1 may be there"), number()]).toEqual([true, "2"]);
});

// How kamar does not take what the user does: it cannot now, or does not hear of it.
const away = { "answers 503": () => Response.json({ error: "kamar is starting" }, { status: 503 }), "cannot be reached": () => Promise.reject(new TypeError("Failed to fetch")) };
test.each(Object.entries(away).flatMap(([how, no]) => ["create", "retry", "retry-one"].map((deed) => ({ how, no, deed }))))(
  "when kamar $how, what $deed took off the inbox is back at once, in its number too, and a notice says so",
  async ({ no, deed }) => {
    if (deed === "create") [made, missed] = [undefined, undefined];
    await open("/?work=" + work + "&in=waiting");
    refuse = no;
    await press(`[data-deed="${deed}"]`);
    expect(sent).toEqual([deed === "create" ? "/proposals/p1/decide" : "/proposals/p1/retry"]);
    expect([!!row(), number(), !!$('[role="alert"]')]).toEqual([true, "2", true]);
    await kamarSays();
    expect([!!row(), number()]).toEqual([true, "2"]);
  },
);

test("the panel of one whose issues may all be there does not say that they were not created", async () => {
  const head = () => $('[data-panel="work"] header')!.textContent;
  await open("/?work=" + work + "&in=waiting");
  expect(head()).toContain("Not created");
  await kamarSays(() => (made = ["created", "created", "unsure"]));
  expect(head()).toContain("May be there");
  expect(head()).not.toContain("Not created");
});

test("taking it off the inbox can be undone, from its panel and from its row, and kamar hears of it after", async () => {
  await open("/?work=" + work + "&in=waiting");
  await press('[data-deed="leave"]');
  expect([row(), number(), opened()]).toEqual([undefined, "1", "w1"]);
  await undo();
  expect([!!row(), number(), sent]).toEqual([true, "2", []]);

  const leave = async () => {
    await act(async () => void row()!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
    await press('[data-does="leave"]');
  };
  await leave();
  expect([row(), number()]).toEqual([undefined, "1"]);
  await undo();
  expect([!!row(), number(), sent]).toEqual([true, "2", []]);

  await leave();
  // The page going away sends it at once.
  await act(async () => void window.dispatchEvent(new Event("pagehide")));
  await settle();
  expect(sent).toEqual(["/proposals/p1/leave"]);
  await kamarSays();
  expect([row(), number()]).toEqual([undefined, "1"]);
});

test("one that another device tries again is not taken off, and a notice says so", async () => {
  await open("/?work=" + work + "&in=waiting");
  refuse = () => Response.json({ error: "proposal p1: its issues are being created", code: "trying" }, { status: 409 });
  await press('[data-deed="leave"]');
  await act(async () => void window.dispatchEvent(new Event("pagehide")));
  await settle();
  expect(notices()).toContain("being tried again on another device");
  expect([!!row(), number()]).toEqual([true, "2"]);
});

test("what was settled today says how many issues were left uncreated, and trying one of before again counts nothing less", async () => {
  // One of before kamar had them back: it is missing an issue and does not wait.
  [made, missed] = [["created", "failed", "created"], undefined];
  settledAs = [{ title: "Expire the cache", project: "shop", proposal: "p1", how: "left", missing: 2, at: "2026-12-27T10:00:00Z" }];
  await open("/?work=" + work + "&in=waiting");
  expect($('[data-resolved] [data-how="left"]')!.textContent).toContain("2 left uncreated");
  expect([row(), number(), $('[data-deed="leave"]')]).toEqual([undefined, "1", null]);
  await press('[data-deed="retry"]');
  // It did not wait, so it stays open to say how it goes.
  expect([number(), opened()]).toEqual(["1", work]);
  const { peek } = await import("~/data/api");
  expect((peek("/frame").data as { waiting: number }).waiting).toBe(1);
});

test("what was left uncreated says so in its panel, and cannot be tried again", async () => {
  [made, missed] = [["created", "left", "left"], undefined];
  await open("/?work=" + work + "&in=waiting");
  expect($("[data-stands]")!.textContent).toBe("1 created · 2 left uncreated");
  expect(all('[data-issue="left"]').every((i) => i.textContent!.includes("you took it off the inbox"))).toBe(true);
  expect([$('[data-deed="retry"]'), $('[data-deed="retry-one"]'), $('[data-deed="leave"]')]).toEqual([null, null, null]);
});
