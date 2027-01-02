import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Board, BoardEnded } from "~/data/board";
import type { ProposalView, ProposedItem } from "~/data/proposals";

type Root = import("react-dom/client").Root;

const shop = { repo: "acme/shop", project: "shop", machine: "desk" };
const setup = "setup:/src/shop:2026-12-27T10:00:00Z";
const base = { kind: "issue", target: "t1", body: "Its **text**" } as const;
const items: ProposedItem[] = [
  { ...base, title: "Expire the cache", repo: "acme/shop", labels: ["bug"], public: true },
  { ...base, title: "Rotate the logs", team: "OPS" },
  { ...base, title: "Drop the old table", team: "OPS" },
];
const proposal = (more: Partial<ProposalView> = {}): ProposalView => ({
  id: "p1",
  why: "Issues",
  state: "pending",
  report: "t1",
  report_of: "Review production",
  items,
  created: "2026-12-27T10:00:00Z",
  ...more,
});
const stuck: BoardEnded = { ...shop, task: "e1", title: "Coupons", kind: "failed", state: "done", why: "publishing: github: 502", lacks: "pull", ended: "2026-12-20T10:00:00Z" };
const alerts = [
  { key: "notes_reviewer", kind: "notes_reviewer", fix: "retry", why: "no answer", times: 3, since: "2026-12-27T09:00:00Z", at: "2026-12-27T10:00:00Z" },
  { key: "secret_leak:t1", kind: "secret_leak", ref: "t1", fix: "leak", why: "API_KEY to evil.example.net", times: 1, since: "2026-12-27T09:00:00Z", at: "2026-12-27T10:00:00Z" },
];

let answers: Record<string, unknown>;
let sent: { path: string; body: unknown }[];
let takes: Record<string, () => Response | Promise<Response>>;
let phone: boolean;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  [sent, takes, phone] = [[], {}, false];
  const board: Board = {
    ideas: [],
    issues: [],
    working: [],
    waiting: [
      { ...shop, key: "proposal:p1", kind: "proposal", title: "Issues", proposal: "p1" },
      { ...shop, key: setup, kind: "setup", title: "acme/shop", setup: "failed" },
    ],
    ended: [stuck],
    ended_yesterday: 0,
    github: { state: "ok" },
    linear: { state: "none" },
  };
  const computers = [{ name: "desk", slots: 3, running: 0, online: false }];
  answers = {
    "/me": {},
    "/machines": [],
    "/board": board,
    "/proposals/p1": proposal(),
    "/prs": { today: "2026-12-22", counts: { open: 0, merged: 0, closed: 0 }, open: [], days: [], repos: [], authors: [] },
    "/history": { days: [] },
    "/frame": { projects: [{ name: "shop", repos: ["acme/shop"], running: 0 }], waiting: 2, computers, accounts: [] },
  };
  vi.stubGlobal("matchMedia", () => ({ matches: phone, addEventListener() {}, removeEventListener() {} }));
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
      return (await takes[path]?.()) ?? Response.json({});
    }
    return path in answers ? Response.json(answers[path]) : new Promise(() => {});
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

const $ = (selector: string) => document.querySelector<HTMLElement>(selector);
const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)];
const press = async (selector: string) => {
  await act(async () => $(selector)!.click());
  await settle();
};
// beside is a page where a proposal stays open once it is decided: the inbox passes to the next.
const beside = "/tasks?pulls=all&work=wait:proposal:p1";
const made = () => all("[data-issue]").map((i) => i.dataset.issue);

test("the issues of a report are decided in the panel, which stays to say what came of each", async () => {
  await open(beside);
  expect($("[data-report]")!.textContent).toBe("Review production");
  expect(all("[data-where]").map((w) => w.textContent)).toEqual(["GitHub · acme/shop", "Linear · OPS", "Linear · OPS"]);
  expect(all("[data-issue] input").every((c) => (c as HTMLInputElement).checked)).toBe(true);
  expect($("[data-public]")!.textContent).toContain("acme/shop is public");
  expect(document.body.textContent).not.toContain("Its text**");
  await press("[data-unfold]");
  expect($("[data-issue] strong")!.textContent).toBe("text");
  expect($('[data-deed="create"]')!.textContent).toBe("Create the 3");
  await act(async () => all("[data-issue] input")[2].click());

  const done = proposal({
    state: "approved",
    items: [
      { ...items[0], kept: true, url: "https://github.com/acme/shop/issues/12", made: { state: "created", ref: "acme/shop#12" } },
      { ...items[1], kept: true, made: { state: "failed", why: "no_such_team", detail: "linear: there is no team OPS" } },
      items[2],
    ],
  });
  let answer = (_: Response) => {};
  takes["/proposals/p1/decide"] = () => new Promise((r) => (answer = r));
  await press('[data-deed="create"]');
  expect(sent).toEqual([{ path: "/proposals/p1/decide", body: { keep: [1, 2], start: false, soon: true } }]);
  expect([made(), $('[data-deed="create"]')]).toEqual([["waits", "waits", "left"], null]);
  answers["/proposals/p1"] = done;
  await act(async () => answer(Response.json(done)));
  await settle(50);
  expect(made()).toEqual(["created", "failed", "left"]);
  expect(all("h2").map((h) => h.textContent)).toContain("3 proposed issues");
  expect($('[data-issue="created"] a')!.getAttribute("href")).toBe("https://github.com/acme/shop/issues/12");
  expect($('[data-issue="failed"]')!.textContent).toContain("Linear has no team OPS.");
  await press('[data-deed="retry"]');
  expect(sent[1]).toEqual({ path: "/proposals/p1/retry", body: { items: [], soon: true } });
});

test.each([
  ["no_linear", "this kamar has no Linear key", "kamar has no key of Linear."],
  ["unreached", "linear: connection refused", "Linear could not be reached."],
  ["refused", "linear: HTTP 502", "Linear said: HTTP 502"],
])("one kamar could not look for says why: %s", async (why, detail, says) => {
  answers["/proposals/p1"] = proposal({ state: "approved", items: [{ ...items[1], kept: true, made: { state: "unsure", why, detail } }] });
  await open(beside);
  expect($('[data-issue="unsure"]')!.textContent).toContain(`It may be there, and kamar could not look for it. ${says}`);
  expect($('[data-deed="retry-one"]')!.textContent).toBe("Look for it or create it");
});

test("one whose answer was lost is not tried again with the rest, only by hand", async () => {
  answers["/proposals/p1"] = proposal({ state: "approved", items: [{ ...items[1], kept: true, made: { state: "unsure" } }] });
  await open(beside);
  expect([$('[data-deed="retry"]'), $('[data-issue="unsure"]')!.textContent!.includes("It may be there")]).toEqual([null, true]);
  expect($('[data-deed="retry-one"]')!.textContent).toBe("Look for it or create it");
  await press('[data-deed="retry-one"]');
  expect(sent).toEqual([{ path: "/proposals/p1/retry", body: { items: [1], soon: true } }]);
});

test("one decided on another device says so, and one a new round replaced leads to the new one", async () => {
  await open(beside);
  takes["/proposals/p1/decide"] = () => {
    answers["/proposals/p1"] = proposal({ state: "rejected" });
    return Response.json({ error: "proposal p1 is already decided" }, { status: 409 });
  };
  await press('[data-deed="create"]');
  await settle(50);
  expect(document.body.textContent).toContain("It was already decided");
  expect([$("[data-stands]")!.dataset.stands, $('[data-deed="create"]')]).toEqual(["rejected", null]);
  await act(async () => root!.unmount());
  root = undefined;
  answers["/proposals/p1"] = proposal({ state: "superseded", replaced_by: "p2" });
  answers["/proposals/p2"] = proposal({ id: "p2" });
  await open(beside);
  await press('[data-deed="newer"]');
  expect([location.search, !!$('[data-deed="create"]')]).toEqual(["?pulls=all&work=wait:proposal:p2", true]);
});

const undo = async () => {
  await act(async () =>
    all("button")
      .find((b) => b.textContent!.trim().startsWith("Undo"))!
      .click(),
  );
  await settle();
};

test("discarding can be undone before kamar hears of it", async () => {
  await open(beside);
  await press('[data-deed="discard"]');
  expect([sent, $("[data-stands]")!.dataset.stands]).toEqual([[], "rejected"]);
  await undo();
  expect([sent, !!$('[data-deed="create"]')]).toEqual([[], true]);
});

test("a proposal of something else is read and can only be discarded", async () => {
  answers["/proposals/p1"] = proposal({ why: "Start this work", items: [{ kind: "task", repo: "acme/shop", task: "Add a cache" }] });
  await open(beside);
  expect(document.body.textContent).toContain("Start this work");
  expect([$('[data-deed="create"]'), !!$('[data-deed="discard"]')]).toEqual([null, true]);
});

test("what a task learned to fix is accepted item by item, with the note that goes with an issue", async () => {
  const note = "---\nname: sent-is-queued\n---\n\nSent means **queued**.";
  const fixes: ProposedItem[] = [
    { ...base, title: "A message is sent before it is sent", team: "OPS", note },
    { kind: "task", repo: "acme/shop", task: "Add a lint for loose retries\n\nIts text" },
    { kind: "task", repo: "acme/shop", task: "Add a test of the queue" },
  ];
  answers["/proposals/p1"] = proposal({ task: "t1", why: "What task t1 learned", items: fixes });
  await open(beside);
  expect(all("h2").map((h) => h.textContent)).toContain("3 things to fix");
  expect(all("[data-where]").map((w) => w.textContent)).toEqual(["Linear · OPS", "Work that adds a check", "Work that adds a check"]);
  expect(all("[data-note]").map((n) => n.textContent)).toEqual(["Your agents get a note that works around it until the issue is closed."]);
  expect(document.body.textContent).not.toContain("What task t1 learned");
  expect(all("[data-issue]")[2].querySelector("[data-unfold]")).toBeNull();
  await press("[data-unfold-note]");
  expect($("[data-note] strong")!.textContent).toBe("queued");
  expect($("[data-note]")!.textContent).not.toContain("name:");
  await act(async () => all("[data-issue] input")[2].click());
  expect($('[data-deed="create"]')!.textContent).toBe("Accept the 2");

  const done = proposal({
    task: "t1",
    state: "approved",
    items: [{ ...fixes[0], kept: true, made: { state: "created", ref: "OPS-1" } }, { ...fixes[1], kept: true, outcome: "queued", task_id: "t2" }, fixes[2]],
  });
  let answer = (_: Response) => {};
  takes["/proposals/p1/decide"] = () => new Promise((r) => (answer = r));
  await press('[data-deed="create"]');
  expect(sent).toEqual([{ path: "/proposals/p1/decide", body: { keep: [1, 2], start: false, soon: true } }]);
  expect(made()).toEqual(["waits", "left", "left"]);
  answers["/proposals/p1"] = done;
  await act(async () => answer(Response.json(done)));
  await settle(50);
  expect($("[data-stands]")!.textContent).toBe("1 created · 1 in the backlog");
  expect($('[data-queued="t2"]')!.textContent).toBe("In the backlog: see the work");
});

const note = (name: string, says: string): ProposedItem => ({ kind: "note", shelf: "shop", task: `${name}: ${says}`, note: `---\nname: ${name}\n---\n\nThe **${says}**.` });
const learned = proposal({ task: "t1", why: "What task t1 learned", items: [note("queue", "queue is short"), note("cache", "cache is cold")] });
const settled = (...outcomes: string[]) => ({ ...learned, state: "approved" as const, items: learned.items.map((i, at) => ({ ...i, kept: true, outcome: outcomes[at] })) });

test("notes alone say that they are for the brain, what each says and which were saved", async () => {
  answers["/proposals/p1"] = learned;
  await open(beside);
  expect(all("h2").map((h) => h.textContent)).toContain("2 notes for your brain");
  expect(all("[data-where]").map((w) => w.textContent)).toEqual(["A new note", "A new note"]);
  await press("[data-unfold]");
  expect($("[data-issue] strong")!.textContent).toBe("queue is short");
  const done = settled("wrote the note projects/shop/queue.md", "not written: the note changed since this was proposed");
  takes["/proposals/p1/decide"] = () => {
    answers["/proposals/p1"] = done;
    return Response.json(done);
  };
  await press('[data-deed="create"]');
  await settle(50);
  expect($("[data-stands]")!.textContent).toBe("1 note saved · 1 note not saved");
});

test("going through what waits, a notice says that the notes were saved", async () => {
  answers["/proposals/p1"] = learned;
  takes["/proposals/p1/decide"] = () => Response.json(settled("wrote the note projects/shop/queue.md", "rewrote the note projects/shop/cache.md"));
  await open("/?work=wait:proposal:p1&in=waiting");
  await press('[data-deed="create"]');
  await settle(50);
  expect(document.body.textContent).toContain("2 notes saved");
});

test("a note that goes with its approved issue is not said to be left unsaved", async () => {
  const both = proposal({ task: "t1", why: "What task t1 learned", items: [items[1], note("queue", "queue is short")] });
  answers["/proposals/p1"] = both;
  const done = {
    ...both,
    state: "approved" as const,
    items: [
      { ...both.items[0], kept: true, made: { state: "created" as const, ref: "OPS-1" } },
      { ...both.items[1], kept: true, outcome: "goes with item 1, which fixes what it works around" },
    ],
  };
  takes["/proposals/p1/decide"] = () => Response.json(done);
  await open("/?work=wait:proposal:p1&in=waiting");
  await press('[data-deed="create"]');
  await settle(50);
  expect(document.body.textContent).toContain("1 created");
  expect(document.body.textContent).not.toContain("not saved");
  expect($('[role="alert"]')).toBeNull();
});

test("a note says the whole fix of what it works around, besides its text", async () => {
  const queue = note("queue", "queue is short");
  answers["/proposals/p1"] = { ...learned, items: [{ ...queue, task: `${queue.task} The fix: Make it longer. Raise its limit.\n\nThen drop the wait in the sender.` }] };
  await open(beside);
  await press("[data-unfold]");
  const said = $("[data-issue]")!.textContent!;
  expect([said.includes("Then drop the wait in the sender."), said.includes("The queue is short.")]).toEqual([true, true]);
});

test("an issue turned down no longer says that agents get its note", async () => {
  answers["/proposals/p1"] = proposal({ task: "t1", items: [{ ...items[1], note: "Look at the provider." }] });
  await open(beside);
  expect($("[data-note]")).not.toBeNull();
  await press('[data-deed="discard"]');
  expect($("[data-stands]")!.dataset.stands).toBe("rejected");
  expect([$("[data-note]"), $("[data-unfold-note]")]).toEqual([null, null]);
  // Left on its way, it would reach kamar in the middle of another test.
  await undo();
});

test("an issue left uncreated no longer says that agents get its note, and says when it may be there", async () => {
  const missing = (state: "failed" | "unsure"): ProposedItem => ({ ...items[1], note: "Look at the provider.", kept: true, made: { state } });
  answers["/proposals/p1"] = proposal({ task: "t1", state: "approved", missed: "2026-12-27T10:00:00Z", items: [missing("failed"), missing("unsure")] });
  await open(beside);
  expect(all("[data-note]")).toHaveLength(2);
  await press('[data-deed="leave"]');
  expect(made()).toEqual(["left", "left"]);
  expect([$("[data-note]"), $("[data-unfold-note]")]).toEqual([null, null]);
  expect(all("[data-issue]").map((i) => i.querySelector("p")!.textContent)).toEqual([
    "Not created: you took it off the inbox",
    "It may be there: you took it off the inbox without knowing whether it was created",
  ]);
  // Left on its way, it would reach kamar in the middle of another test.
  await undo();
});

test("going through what waits, deciding passes to the next and a notice says what came of the issues", async () => {
  takes["/proposals/p1/decide"] = () => Response.json(proposal({ state: "approved", items: items.map((i) => ({ ...i, kept: true, made: { state: "created" } })) }));
  await open("/?work=wait:proposal:p1&in=waiting");
  await press('[data-deed="create"]');
  await settle(50);
  expect(new URLSearchParams(location.search).get("work")).toBe("wait:" + setup);
  expect(document.body.textContent).toContain("3 created");
  expect($('[data-deed="setup"]')).not.toBeNull();
});

test("while the issues are created what waits is counted once less, and the notice comes with the last one", async () => {
  // kamar settles the proposal, which no longer waits, and takes its time to create the issues.
  let going = (_: Response) => {};
  const at = (...made: string[]) => proposal({ state: "approved", items: items.map((i, n) => ({ ...i, kept: true, made: { state: made[n] } })) } as never);
  const reread = async () => {
    const { again } = await import("~/data/api");
    await act(async () => ["/frame", "/board", "/proposals/p1"].forEach(again));
    await settle();
  };
  takes["/proposals/p1/decide"] = () => {
    const board = answers["/board"] as Board;
    answers["/frame"] = { ...(answers["/frame"] as object), waiting: 1 };
    answers["/board"] = { ...board, waiting: board.waiting.filter((w) => w.kind !== "proposal") };
    answers["/proposals/p1"] = at("waits", "waits", "waits");
    const soon = (sent.at(-1)!.body as { soon?: boolean }).soon;
    return soon ? Response.json(answers["/proposals/p1"]) : new Promise((r) => (going = r));
  };
  const count = () => $('[title$="for you"]')?.textContent ?? "";
  await open("/?work=wait:proposal:p1&in=waiting");
  expect(count()).toMatch(/^3/);
  await press('[data-deed="create"]');
  answers["/proposals/p1"] = at("created", "creating", "waits");
  await reread();
  expect(count()).toMatch(/^2/);
  expect(document.body.textContent).not.toContain("created");
  answers["/proposals/p1"] = at("created", "created", "created");
  await act(async () => going(Response.json(answers["/proposals/p1"])));
  await reread();
  expect(count()).toMatch(/^2/);
  expect(document.body.textContent).toContain("3 created");
});

test("the setup of a repository opens in the inbox with the others, and from its link in the settings of its project", async () => {
  await open("/");
  const to = "/?settings=projects&settings-repo=" + encodeURIComponent("/src/shop");
  expect($(`[data-card="${setup}"]`)!.textContent).toContain("could not be prepared");
  await press(`[data-card="${setup}"] a`);
  expect($('[data-deed="setup"]')).not.toBeNull();
  await press('[data-deed="setup"]');
  expect(location.search).toContain("settings=projects&settings-repo=" + encodeURIComponent("/src/shop"));
  await act(async () => root!.unmount());
  root = undefined;
  await open("/?work=wait:" + setup);
  expect(location.pathname + location.search).toBe(to);
});

const choose = async (id: string, does: string) => {
  await act(async () => void $(`[data-card="${id}"]`)!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  await press(`[data-does="${does}"]`);
};

test("a work whose pull request could not be opened waits in the inbox with why, opens it again, and can be left like that", async () => {
  await open("/");
  expect($('[data-card="e1"]')!.textContent).toContain("could not be opened");
  takes["/tasks/e1/publish"] = () => {
    answers["/board"] = { ...(answers["/board"] as Board), ended: [{ ...stuck, publishing: true }] };
    return Response.json({ publishing: true, machine: "desk" });
  };
  await choose("e1", "publish");
  await settle(300);
  expect(sent).toEqual([{ path: "/tasks/e1/publish", body: {} }]);
  expect($('[data-inbox] [data-card="e1"]')).toBeNull();
  await press('[data-page="board"]');
  expect($('[data-card="e1"]')!.textContent).toContain("desk is off: it does it once it is on");
  const { actionsOf } = await import("./boardActions");
  const does = (more: Partial<BoardEnded>) =>
    actionsOf({ column: "ended", card: { ...stuck, ...more } }, { frame: { projects: [], computers: [] }, first: false }).map((a) => `${a.does} ${a.label}`);
  expect(does({ can_go_on: true })).toEqual(["open board.menu.open", "publish board.menu.publish", "link board.menu.link", "leave board.menu.leave"]);
  expect(does({ can_go_on: true, lacks: "branch", state: "needs_human" })).toEqual([
    "open board.menu.open",
    "publish board.menu.push",
    "again board.menu.goOn",
    "link board.menu.link",
    "leave board.menu.leave",
  ]);
  // One that needs a person for something else too, as its reviewer, still goes on or starts again from its card.
  const reviewed = { state: "needs_human", why: "the reviewer stopped it" } as const;
  for (const can_go_on of [true, false])
    expect(does({ ...reviewed, can_go_on })).toEqual([
      "open board.menu.open",
      "publish board.menu.publish",
      can_go_on ? "again board.menu.again" : "anew board.menu.anew",
      "link board.menu.link",
      "leave board.menu.leave",
    ]);
});

test("a pull request its computer still opens says kamar is on it only with that computer on", async () => {
  const [on, off, away] = ["kamar is on it…", "desk is off: it does it once it is on", "desk is not connected to kamar: it does it once it is"];
  const publishing = { ...(answers["/board"] as Board), ended: [{ ...stuck, machine: "desk", publishing: true }] };
  const server = { name: "", slots: 1, running: 0, online: true };
  const cases = [
    { computers: [server, { ...server, name: "desk" }], says: on },
    { computers: [server, { ...server, name: "desk", online: false }], says: off },
    // It was disconnected or renamed, or takes no work now.
    { computers: [server, { ...server, name: "laptop" }], says: away },
  ];
  const [frame, board] = [answers["/frame"] as object, answers["/board"]];
  for (const { computers, says } of cases) {
    answers["/frame"] = { ...frame, computers };
    answers["/board"] = board;
    takes["/tasks/e1/publish"] = () => {
      answers["/board"] = publishing;
      return Response.json({ publishing: true, machine: "desk" });
    };
    await open("/");
    await choose("e1", "publish");
    await press('[data-page="board"]');
    await settle(50);
    expect($('[data-card="e1"]')!.textContent).toContain(says);
    const text = document.body.textContent!;
    // The card says it and so does the notice.
    expect([on, off, away].map((words) => text.split(words).length - 1)).toEqual([on, off, away].map((words) => (words === says ? 2 : 0)));
    await act(async () => root!.unmount());
    root = undefined;
    box.remove();
  }
  // Nothing is said of a computer before the frame has loaded, and kamar's server needs none.
  const { publishingSays } = await import("./boardActions");
  expect([publishingSays("desk"), publishingSays("desk", []), publishingSays("server")]).toEqual([undefined, undefined, on]);
});

test("the panel of a work with no pull request offers to publish it, and to go on when its branch did not go up", async () => {
  const { deedsOf } = await import("./workActions");
  const task = { id: "e1", task: "Coupons", can_go_on: true };
  expect(deedsOf({ task: { ...task, state: "done", unopened: true } } as never)).toEqual(["publish", "changes"]);
  expect(deedsOf({ task: { ...task, state: "needs_human", unpushed: true } } as never)).toEqual(["publish", "resume"]);
  expect(deedsOf({ task: { ...task, state: "needs_human" } } as never)).toEqual(["resume"]);
});

test("a disk with no room is told with where it is seen, and with nothing to try again", async () => {
  const gb = 1024 ** 3;
  const disk = { total: 147 * gb, free: 5 * gb, enough: 12 * gb };
  answers["/frame"] = {
    ...(answers["/frame"] as object),
    alerts: [{ key: "no_room:desk@1", kind: "no_room", machine: "desk", fix: "room", why: "", since: "2030-03-04T09:00:00Z", times: 0, disk }],
  };
  await open("/");
  await press("button[data-alerts]");
  const notice = $('[data-notice="no_room:desk@1"]')!;
  expect(notice.textContent).toContain("No room on the disk of desk");
  expect(notice.querySelector("[data-does=settle]")).toBeNull();
  expect(notice.querySelector("[data-goes]")!.getAttribute("href")).toContain("settings=computers");
});

test.each([false, true])("what kamar stopped and the paused queue are told, and settled there; on a phone: %s", async (onPhone) => {
  phone = onPhone;
  await open("/");
  expect($("[data-alerts]")).toBeNull();
  await act(async () => root!.unmount());
  root = undefined;
  answers["/frame"] = { ...(answers["/frame"] as object), paused: true, alerts };
  await open("/");
  expect($("[data-alerts]")!.dataset.alerts).toBe("3");
  if (onPhone) await press('[data-pop-opens="more"]');
  await press("button[data-alerts]");
  expect(all("[data-notice]").map((n) => [n.dataset.notice, n.querySelector("button")!.textContent])).toEqual([
    ["queue", "Resume"],
    ["notes_reviewer", "Try it again"],
    ["secret_leak:t1", "I have seen it"],
  ]);
  expect($('[data-notice="secret_leak:t1"] [data-goes]')!.getAttribute("href")).toBe("/tasks/t1");
  answers["/frame"] = { ...(answers["/frame"] as object), paused: undefined };
  await press('[data-notice="queue"] button');
  expect(sent).toEqual([{ path: "/queue", body: { paused: false } }]);
  expect(all("[data-notice]").map((n) => n.dataset.notice)).toEqual(["notes_reviewer", "secret_leak:t1"]);
  await press('[data-notice="secret_leak:t1"] button');
  expect(sent[1]).toEqual({ path: "/alerts/retry", body: { key: "secret_leak:t1" } });
  await press('[data-notice="notes_reviewer"] button');
  expect([$("[data-notice]"), $("[data-alerts]")]).toEqual([null, null]);
});
