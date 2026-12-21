import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, onTestFinished, test, vi } from "vitest";
import type { Loaded } from "~/data/live";
import { withMentions, type Mention } from "~/chat/mention";
import type { Chat } from "~/data/types";
import { t } from "~/i18n";
import { openPanel } from "~/components/chat/DiffPanel";
import { Toaster } from "~/components/Toast";
import { ChatPage } from "./ChatPage";

const chat = (id: string, title: string): Chat => ({ id, title, repo: "", state: "idle", updated: "2026-12-17T12:00:00Z" });

// The pages the agent of each conversation published, and the one page kamar has whole.
const published: Record<string, unknown[]> = {};
const plan = { id: "p1", title: "Plan", version: 1, updated: "2026-12-17T12:00:00Z" };

// Where the worktree of each conversation is, as kamar says.
const gits: Record<string, unknown> = {};

// What kamar refuses, by the path it is asked at, and why.
const refused: Record<string, { status: number; code: string; error: string }> = {};

// kamar has one conversation the list leaves out, as an archived one, and fails with another.
const asked: string[] = [];
const told: { url: string; body: unknown }[] = [];
async function kamar(url: string, init?: RequestInit): Promise<Response> {
  if (init?.method === "POST") {
    told.push({ url, body: JSON.parse(String(init.body)) });
    const no = refused[url];
    if (no) return Response.json({ error: no.error, code: no.code }, { status: no.status });
    return Response.json({});
  }
  if (url.startsWith("/api/chats/commands")) return Response.json([{ name: "compact", description: "Free up context" }]);
  if (url.startsWith("/api/pages?")) return Response.json({ pages: published[new URLSearchParams(url.split("?")[1]).get("chat") || ""] || [] });
  const worktree = /^\/api\/chats\/(\w+)\/git$/.exec(url);
  if (worktree && gits[worktree[1]]) return Response.json(gits[worktree[1]]);
  if (url.startsWith("/api/pages/p1")) return Response.json({ page: plan, versions: [{ version: 1, frame: "/p/p1/1/x-y/", files: ["index.html"] }], comments: [] });
  asked.push(url);
  if (url.startsWith("/api/chats/archived?")) return Response.json({ chat: chat("archived", "Name the release"), events: [] });
  if (url.startsWith("/api/chats/drawn?")) return Response.json({ chat: chat("drawn", "Draw the plan"), events: [] });
  if (url.startsWith("/api/chats/broken?")) return Response.json({ error: "the disk is full" }, { status: 500 });
  return Response.json({ error: "there is no such conversation" }, { status: 404 });
}

// Stream is the conversation's events, for a test to say what kamar sends.
class Stream {
  static open: Stream[] = [];
  onmessage?: (m: { data: string }) => void;
  onopen?: () => void;
  onerror?: () => void;
  closed = false;
  constructor(public url: string) {
    Stream.open.push(this);
  }
  close() {
    this.closed = true;
  }
}

// say has kamar send these, and waits for the page to show them.
async function say(...sent: { type: string; data: unknown }[]) {
  await act(async () => {
    for (const e of sent) Stream.open.at(-1)!.onmessage!({ data: JSON.stringify(e) });
    await new Promise((shown) => setTimeout(shown, 50));
  });
}

let root: Root;
let box: HTMLElement;

// jsdom lays nothing out, and the box asks where its caret is to scroll to it.
Range.prototype.getClientRects = () => [] as unknown as DOMRectList;
Range.prototype.getBoundingClientRect = () => new DOMRect();

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  asked.length = 0;
  told.length = 0;
  for (const chat in published) delete published[chat];
  for (const chat in gits) delete gits[chat];
  for (const path in refused) delete refused[path];
  localStorage.clear();
  Stream.open = [];
  vi.stubGlobal("fetch", kamar);
  vi.stubGlobal("EventSource", Stream);
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
});

afterEach(async () => {
  act(() => root.unmount());
  // The editor still looks at its page a moment after it closes, which has to be there.
  await new Promise((done) => setTimeout(done, 50));
  box.remove();
  vi.unstubAllGlobals();
});

const show = (id: string, chats: Loaded<Chat[]>) => act(async () => root.render(<ChatPage chats={chats} id={id} />));
const list = { data: [chat("listed", "Fix the cart"), chat("bare", "")] };

test("while the list loads, the page says that it loads and nothing of the conversation", async () => {
  await show("listed", {});
  expect(box.querySelector('[role="status"]')?.getAttribute("aria-label")).toBe(t("chat.loading"));
  expect(box.textContent).toBe("");
  await show("listed", list);
  expect(box.textContent).toContain("Fix the cart");
  await show("bare", list);
  expect(box.textContent).toContain(t("chats.untitled"));
  expect(asked).toEqual([]);
});

test("a conversation that is not in the list is asked for", async () => {
  await show("archived", list);
  expect(box.textContent).toContain("Name the release");
  expect(asked).toHaveLength(1);
});

test("a new conversation keeps its page, and what is in it, once the list has it", async () => {
  await show("archived", list);
  await say(event({ kind: "user", text: "Hello" }), state({ id: "archived", state: "idle" }));
  const page = box.querySelector('[data-slot="thread"]');
  expect(page?.textContent).toContain("Hello");
  await show("archived", { data: [...list.data, chat("archived", "Name the release")] });
  expect(box.querySelector('[data-slot="thread"]')).toBe(page);
  await show("archived", list);
  expect(box.querySelector('[data-slot="thread"]')).toBe(page);
  expect(Stream.open).toHaveLength(1);
});

test("one that does not exist has no page, and one that fails says why", async () => {
  await show("gone", list);
  expect(box.textContent).toContain(t("page.notFound"));
  expect(box.textContent).not.toContain(t("chats.untitled"));
  await show("broken", list);
  expect(box.textContent).toContain(t("chat.failed"));
  expect(box.textContent).toContain("the disk is full");
});

const at = "2026-12-17T12:00:00Z";
let seq = 0;
const event = (e: object) => ({ type: "event", data: { seq: ++seq, at, ...e } });
const state = (more: object) => ({ type: "chat", data: { ...chat("listed", "Fix the cart"), state: "answering", ...more } });
const button = (name: string) => [...box.querySelectorAll("button")].find((b) => (b.getAttribute("aria-label") || b.textContent) === name)!;
const click = (name: string) => act(async () => button(name).click());

test("the thread shows what the user said and what Claude thought, did and wrote, live", async () => {
  await show("listed", list);
  expect(Stream.open.map((s) => s.url)).toEqual(["/api/chats/listed/events?after=0"]);
  await say(
    state({}),
    event({ kind: "user", text: "List them", files: [{ id: "f1", name: "a.txt", size: 12 }] }),
    event({ kind: "thinking", text: "Which ones?" }),
    event({ kind: "tool_use", tool: "Bash", tool_kind: "execute", tool_id: "t1", input: { command: "ls -l" } }),
    event({ kind: "tool_result", tool_id: "t1", text: "greet.sh" }),
    { type: "event", data: { kind: "delta", block: "text", after: seq, at, text: "There is **one**" } },
  );
  expect(box.querySelector('[data-file="a.txt"]')?.getAttribute("href")).toBe("/api/chats/listed/files/f1");
  expect(box.querySelector("strong")?.textContent).toBe("one");
  expect(box.querySelector('[data-timeline-row-kind="working"]')?.textContent).toContain(t("tl.workingFor", { time: "" }).trim());
  expect(box.textContent).not.toContain("Which ones?");
  expect(box.textContent).not.toContain("greet.sh");
  await act(async () => box.querySelector<HTMLElement>('[data-slot="work"]')!.click());
  expect(box.textContent).toContain("Which ones?");
  await act(async () => box.querySelector<HTMLElement>('[data-tool="Bash"] [role="button"]')!.click());
  expect(box.querySelector('[data-slot="tool-result"]')?.textContent).toBe("greet.sh");
  await say(
    event({ kind: "text", text: "There is one." }),
    event({ kind: "cost", cost_usd: 0.25, tokens: { input: 1000, output: 500 } }),
    event({ kind: "turn_end", stop: "end_turn" }),
    state({ state: "idle" }),
  );
  expect(box.querySelector('[data-slot="cost"]')?.textContent).toBe("$0.25 · " + t("chat.tokens", { n: "2k" }));
});

test("a conversation with another agent names it in the box, and has no picker of Claude's models", async () => {
  await show("listed", list);
  await say(state({ state: "idle", provider: "codex", model: "gpt-5-codex" }));
  expect(box.querySelector("[data-placeholder]")?.getAttribute("data-placeholder") || box.innerHTML).toContain(t("chat.placeholderAgent", { agent: "Codex" }));
  expect([...box.querySelectorAll("button")].some((b) => b.getAttribute("aria-label") === t("model.choose"))).toBe(false);
  expect(box.textContent).toContain("gpt-5-codex");
  await say(
    state({ state: "waiting", provider: "codex", model: "gpt-5-codex" }),
    event({ kind: "user", text: "Make it" }),
    event({ kind: "permission", request: "acp-1", tool: "touch made.txt", tool_kind: "execute", permission: { id: "acp-1", input: { command: ["touch", "made.txt"] } } }),
  );
  expect(box.querySelector('[data-ask="permission"]')?.textContent).toContain(t("perm.asks", { agent: "Codex", tool: "touch made.txt" }));
  expect(box.querySelector('[data-ask="permission"]')?.getAttribute("aria-label")).toBe(t("perm.title", { agent: "Codex" }));
  expect(box.querySelector('[role="textbox"]')?.getAttribute("aria-label")).toBe(t("chat.box", { agent: "Codex" }));
  expect(box.querySelector("article[data-turn]")?.getAttribute("aria-label")).toBe("Codex");
  await say(state({ state: "idle", provider: "claude", model: "opus" }));
  expect(button(t("model.choose"))).toBeDefined();
  expect(box.querySelector('[role="textbox"]')?.getAttribute("aria-label")).toBe(t("chat.box", { agent: "Claude" }));
});

test("what a subagent in the background did shows its result after its turn", async () => {
  await show("listed", list);
  await say(
    state({}),
    event({ kind: "user", text: "Go" }),
    event({ kind: "tool_use", tool: "Bash", tool_kind: "execute", tool_id: "b1", parent: "a1", input: { command: "make" } }),
    event({ kind: "turn_end", stop: "end_turn" }),
    state({ state: "idle" }),
  );
  await act(async () => box.querySelector<HTMLElement>('[data-slot="turn-fold"] button')!.click());
  await act(async () => box.querySelector<HTMLElement>('[data-tool="Bash"] [role="button"]')!.click());
  expect(box.querySelector('[data-slot="tool-result"]')).toBeNull();
  await say(event({ kind: "tool_result", tool_id: "b1", parent: "a1", text: "made" }));
  expect(box.querySelector('[data-slot="tool-result"]')?.textContent).toBe("made");
});

test("a mention opens its page in this app", async () => {
  const page = location.pathname;
  await show("listed", list);
  const mentions: Mention[] = [
    { kind: "task", id: "ab12cd34", title: "Fix the cart" },
    { kind: "note", id: "me/a.md", title: "A" },
  ];
  await say(state({}), event({ kind: "user", text: withMentions("Look", mentions) }));
  const chip = (kind: string) => box.querySelector<HTMLAnchorElement>(`[data-mention="${kind}"]`)!;
  expect(chip("note").getAttribute("href")).toBe("/settings/brain?view=notes&note=me%2Fa.md");
  await act(async () => chip("task").click());
  expect(location.pathname).toBe(chip("task").getAttribute("href"));
  expect(location.pathname).toMatch(/\/tasks\/ab12cd34$/);
  history.replaceState(null, "", page);
});

test("a permission and a question are answered from the thread", async () => {
  await show("listed", list);
  const input = { command: "touch made" };
  await say(
    state({ state: "waiting" }),
    event({ kind: "user", text: "Make it" }),
    event({ kind: "permission", request: "p 1", tool: "Bash", tool_kind: "execute", permission: { id: "p 1", input, suggestions: [{}] } }),
  );
  expect(box.querySelector('[data-ask="permission"]')?.textContent).toContain("touch made");
  expect(box.querySelector('[data-ask="permission"]')?.textContent).toContain(t("perm.asks", { agent: "Claude", tool: "Bash" }));
  await click(t("perm.always"));
  expect(told).toEqual([{ url: "/api/chats/listed/permissions/p%201", body: { decision: "allow_always" } }]);
  const questions = [{ question: "Which way?", options: [{ label: "Left (Recommended)" }, { label: "Right" }] }];
  await say(
    event({ kind: "permission_answer", request: "p 1", decision: "allow_always" }),
    event({ kind: "permission", request: "q1", tool: "AskUserQuestion", permission: { id: "q1", input: { questions } } }),
  );
  expect(box.querySelector('[data-ask="permission"]')).toBeNull();
  await act(async () => [...box.querySelectorAll<HTMLElement>('[data-ask="question"] button')].find((b) => b.textContent?.startsWith("Left"))!.click());
  expect(told[1]).toEqual({ url: "/api/chats/listed/permissions/q1", body: { decision: "answer", answers: { "Which way?": "Left (Recommended)" } } });
});

test("the agent's steps show under its last message as they advance, and a button of its next step sends its text", async () => {
  await show("listed", list);
  const todos = (first: string, second: string) => ({
    todos: [
      { content: "Read the cart", activeForm: "Reading the cart", status: first },
      { content: "Fix the total", activeForm: "Fixing the total", status: second },
    ],
  });
  await say(event({ kind: "user", text: "Fix it" }), event({ kind: "tool_use", tool: "TodoWrite", tool_id: "w1", input: todos("in_progress", "pending") }));
  const steps = () => box.querySelector('[data-slot="steps"]')?.textContent;
  expect(steps()).toContain("Reading the cart");
  await say(event({ kind: "tool_use", tool: "TodoWrite", tool_id: "w2", input: todos("completed", "in_progress") }));
  expect(steps()).toContain("Fixing the total");
  expect(steps()).toContain(t("turn.stepsDone", { done: 1, all: 2 }));
  const next = { summary: "The total is right now.", question: "Open a pull request?", buttons: ["Open it", "Not yet"] };
  await say(
    event({ kind: "tool_use", tool: "mcp__kamar__next_step", tool_id: "n1", input: next }),
    event({ kind: "tool_result", tool_id: "n1", text: "{}" }),
    event({ kind: "turn_end", stop: "end_turn" }),
    state({ state: "idle" }),
  );
  expect(box.querySelector('[data-slot="next-step"]')?.textContent).toContain("Open a pull request?");
  // A message that did not go says so in the box, and the button can be pressed again.
  vi.stubGlobal("fetch", (url: string, init?: RequestInit) => (init?.method === "POST" ? Promise.resolve(Response.json({ error: "no room" }, { status: 409 })) : kamar(url, init)));
  await click("Open it");
  expect(box.querySelector('[data-slot="next-step"] [role="alert"]')?.textContent).toContain(t("chat.notSent", { why: "no room" }));
  vi.stubGlobal("fetch", kamar);
  await click("Open it");
  expect(box.querySelector('[data-slot="next-step"] [role="alert"]')).toBeNull();
  expect(told).toEqual([{ url: "/api/chats/listed/messages", body: { text: "Open it", files: [] } }]);
  await say(event({ kind: "user", text: "Open it" }));
  expect(box.querySelector('[data-slot="next-step"]')).toBeNull();
});

test("a plan is approved from its card, or sent back with what to change, and the mode is picked in the box", async () => {
  await show("listed", list);
  const plan = { plan: "1. Read the cart\n2. Fix the total" };
  await say(
    state({ state: "waiting", permission: "plan" }),
    event({ kind: "user", text: "Plan it" }),
    event({ kind: "permission", request: "x1", tool: "ExitPlanMode", permission: { id: "x1", input: plan } }),
  );
  expect(box.querySelector('[data-ask="plan"]')?.textContent).toContain("Fix the total");
  // Its words are its own, not those of another page under the same key.
  expect(box.querySelector('[data-ask="plan"]')?.textContent).toContain("Claude has a plan");
  await click(t("planCard.change"));
  const field = box.querySelector<HTMLInputElement>(`input[aria-label="${t("planCard.changes")}"]`)!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field), "value")!.set!.call(field, "Test it first");
    field.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await act(async () => [...box.querySelectorAll<HTMLButtonElement>('[data-ask="plan"] button')].at(-1)!.click());
  expect(told).toEqual([{ url: "/api/chats/listed/permissions/x1", body: { decision: "deny", message: "Test it first" } }]);
  await say(
    event({ kind: "permission_answer", request: "x1", decision: "deny" }),
    event({ kind: "permission", request: "x2", tool: "ExitPlanMode", permission: { id: "x2", input: plan } }),
  );
  expect(button(t("mode.choose")).textContent).toContain(t("mode.plan"));
  await click(t("planCard.approve"));
  expect(told[1]).toEqual({ url: "/api/chats/listed/permissions/x2", body: { decision: "allow" } });
  // kamar takes the approved plan out of plan mode, and the picker says the mode it goes on in.
  await say(state({ state: "answering", permission: "manual" }), event({ kind: "permission_answer", request: "x2", decision: "allow" }));
  expect(button(t("mode.choose")).textContent).toContain(t("mode.manual"));
  await say(event({ kind: "notice", code: "mode_kept", text: "Cannot set permission mode to plan" }));
  expect(box.querySelector('[data-slot="thread"]')?.textContent).toContain(t("notice.mode_kept"));
});

test("the fast mode shows beside the model only when Claude Code has one, and turns on with a click", async () => {
  await show("listed", list);
  await say(state({ state: "idle" }), event({ kind: "user", text: "Hi" }));
  expect(box.querySelector(`[aria-label="${t("fast.toggle")}"]`)).toBeNull();
  await say(state({ state: "idle", fast: "off" }));
  expect(button(t("fast.toggle")).getAttribute("aria-pressed")).toBe("false");
  await click(t("fast.toggle"));
  expect(told).toEqual([{ url: "/api/chats/listed/fast", body: { on: true } }]);
  await say(state({ state: "idle", fast: "on" }));
  expect(button(t("fast.toggle")).getAttribute("aria-pressed")).toBe("true");
});

test("a file the agent showed is a card that opens beside the thread or downloads", async () => {
  await show("listed", list);
  const kept = { file: "ab12-report.html", name: "report.html", type: "text/html", size: 2048, opens: true };
  await say(
    event({ kind: "user", text: "Show me" }),
    event({ kind: "tool_use", tool: "mcp__kamar__show_file", tool_id: "f1", input: { path: "/w/report.html" } }),
    event({ kind: "tool_result", tool_id: "f1", text: JSON.stringify(kept) }),
  );
  const card = box.querySelector('[data-card="file"]')!;
  expect(card.textContent).toContain("report.html");
  expect(card.querySelector("a[download]")?.getAttribute("href")).toBe("/api/chats/listed/files/ab12-report.html");
  await act(async () => [...card.querySelectorAll("button")].find((b) => b.textContent === t("file.open"))!.click());
  expect(box.querySelector('[data-slot="chat-file"] iframe')?.getAttribute("src")).toBe("/api/chats/listed/files/ab12-report.html?inline=1");
  expect(box.querySelector('[data-slot="chat-file"] iframe')?.getAttribute("sandbox")).toBe("");
  await click(t("file.close"));
  expect(box.querySelector('[data-slot="chat-file"]')).toBeNull();

  // The browser shows a PDF in no sandbox.
  const pdf = { file: "cd34-plan.pdf", name: "plan.pdf", type: "application/pdf", size: 4096, opens: true };
  await say(
    event({ kind: "tool_use", tool: "mcp__kamar__show_file", tool_id: "f2", input: { path: "/w/plan.pdf" } }),
    event({ kind: "tool_result", tool_id: "f2", text: JSON.stringify(pdf) }),
  );
  const pdfCard = [...box.querySelectorAll('[data-card="file"]')].find((c) => c.textContent?.includes("plan.pdf"))!;
  await act(async () => [...pdfCard.querySelectorAll("button")].find((b) => b.textContent === t("file.open"))!.click());
  const frame = box.querySelector('[data-slot="chat-file"] iframe');
  expect(frame?.getAttribute("src")).toBe("/api/chats/listed/files/cd34-plan.pdf?inline=1");
  expect(frame?.hasAttribute("sandbox")).toBe(false);

  // One the browser cannot show only downloads.
  const zip = { file: "ef56-build.zip", name: "build.zip", type: "application/zip", size: 9000, opens: false };
  await say(
    event({ kind: "tool_use", tool: "mcp__kamar__show_file", tool_id: "f3", input: { path: "/w/build.zip" } }),
    event({ kind: "tool_result", tool_id: "f3", text: JSON.stringify(zip) }),
  );
  const zipCard = [...box.querySelectorAll('[data-card="file"]')].find((c) => c.textContent?.includes("build.zip"))!;
  expect([...zipCard.querySelectorAll("button")].some((b) => b.textContent === t("file.open"))).toBe(false);
  expect(zipCard.querySelector("a[download]")?.getAttribute("href")).toBe("/api/chats/listed/files/ef56-build.zip");
});

test("while Claude answers it can be stopped, and what waits in the queue taken out or sent at once", async () => {
  await show("listed", list);
  await say(state({ queue: [{ id: 7, text: "And then the docs", at }] }), event({ kind: "user", text: "Go" }));
  expect(box.querySelector('[data-queued="7"]')?.textContent).toContain("And then the docs");
  await click(t("queue.now", { agent: "Claude" }));
  await click(t("queue.remove"));
  await click(t("chat.stop"));
  expect(told.map((x) => x.url)).toEqual(["/api/chats/listed/queue/7/send", "/api/chats/listed/queue/7/remove", "/api/chats/listed/interrupt"]);
});

test("what was not sent stays in the box", async () => {
  localStorage.setItem("kamar.draft.listed", JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "Fix it" }] }] }));
  await show("listed", list);
  await say(state({ state: "idle" }));
  const written = () => box.querySelector(".tiptap")?.textContent;
  expect(written()).toBe("Fix it");
  vi.stubGlobal("fetch", async () => Response.json({ error: "no room" }, { status: 409 }));
  await click(t("chat.send"));
  expect(box.querySelector('[role="alert"]')?.textContent).toBe(t("chat.notSent", { why: "no room" }));
  expect(written()).toBe("Fix it");
  vi.stubGlobal("fetch", kamar);
  await click(t("chat.send"));
  expect(told).toEqual([{ url: "/api/chats/listed/messages", body: { text: "Fix it", files: [] } }]);
  expect(written()).toBe("");
  // An empty box says what it is for, also one that opens so.
  const says = () => box.querySelector(".tiptap [data-placeholder]")?.getAttribute("data-placeholder");
  expect(says()).toBe(t("chat.placeholder"));
  await show("bare", list);
  expect(says()).toBe(t("chat.placeholder"));
});

test("a closed conversation, and one whose computer went off, can be read and has no box to write in", async () => {
  await show("listed", list);
  await say(state({ state: "idle" }));
  expect(box.querySelector(".tiptap")).not.toBeNull();
  await say(event({ kind: "user", text: "Hello" }), state({ state: "closed" }));
  expect(box.textContent).toContain("Hello");
  expect(box.querySelector('[data-slot="chat-state"]')?.textContent).toBe(t("chat.closedShort"));
  expect(box.querySelector('[data-slot="closed"]')?.textContent).toBe(t("chat.closed"));
  expect(box.querySelector(".tiptap")).toBeNull();
  await say(state({ state: "closed", lost: true }));
  expect(box.querySelector('[data-slot="closed"]')).toBeNull();
  expect(box.querySelector(".tiptap")).toBeNull();
  await click(t("chat.goOnHere"));
  expect(told).toEqual([{ url: "/api/chats/listed/continue", body: {} }]);
});

test("what was being written when the computer went off is in the box of the conversation that goes on", async () => {
  localStorage.setItem("kamar.draft.listed", JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "And then" }] }] }));
  vi.stubGlobal("fetch", async () => Response.json(chat("next", "Fix the cart")));
  await show("listed", list);
  await say(state({ state: "closed", lost: true }));
  await click(t("chat.goOnHere"));
  expect(location.pathname).toMatch(/\/chat\/next$/);
  await show("next", { data: [...list.data, chat("next", "Fix the cart")] });
  expect(box.querySelector(".tiptap")?.textContent).toBe("And then");
  expect(localStorage.getItem("kamar.draft.listed")).toBeNull();
});

test("going on on the server is asked for once while it starts, and takes the user there only if they wait for it", async () => {
  const answers: ((r: Response) => void)[] = [];
  vi.stubGlobal("fetch", (url: string, init?: RequestInit) => (init?.method === "POST" ? new Promise<Response>((done) => answers.push(done)) : kamar(url, init)));
  const page = location.pathname;
  await show("listed", list);
  await say(state({ state: "closed", lost: true }));
  await click(t("chat.goOnHere"));
  const starting = () => [...box.querySelectorAll("button")].find((b) => b.textContent === t("new.starting"));
  expect(starting()?.disabled).toBe(true);
  await act(async () => starting()!.click());
  expect(answers).toHaveLength(1);
  await act(async () => answers[0](Response.json({ error: "no room" }, { status: 409 })));
  expect(box.querySelector('[role="alert"]')?.textContent).toBe(t("chat.notDone", { why: "no room" }));
  await click(t("chat.goOnHere"));
  await show("archived", list);
  await act(async () => answers[1](Response.json(chat("later", "Fix the cart"))));
  expect(location.pathname).toBe(page);
});

test("the stream closes with the page, and opens again from the latest event after it fails", async () => {
  vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
  try {
    await show("listed", list);
    const first = Stream.open[0];
    await act(async () => {
      first.onmessage!({ data: JSON.stringify({ type: "event", data: { seq: 41, kind: "text", at, text: "So" } }) });
      first.onerror!();
      vi.advanceTimersByTime(2_000);
    });
    expect(first.closed).toBe(true);
    expect(Stream.open.at(-1)!.url).toBe("/api/chats/listed/events?after=41");
    await show("archived", list);
    expect(Stream.open[1].closed).toBe(true);
  } finally {
    vi.useRealTimers();
  }
});

test("a page its agent published opens in the conversation's one right panel, which a diff takes in its turn", async () => {
  published.drawn = [{ ...plan, chat: "drawn" }];
  await show("drawn", list);
  await act(() => new Promise((shown) => setTimeout(shown, 50)));
  // Where the panel would cover the thread, as jsdom lays nothing out, the header opens it.
  expect(box.querySelector("[data-slot=chat-pages]")).toBeNull();
  const button = [...box.querySelectorAll("header button")].find((b) => b.textContent === t("pages.title")) as HTMLButtonElement;
  await act(async () => button.click());
  await act(() => new Promise((shown) => setTimeout(shown, 50)));
  expect(box.querySelector("[data-slot=chat-pages] iframe")?.getAttribute("src")).toBe("/p/p1/1/x-y/");
  expect(button.getAttribute("aria-pressed")).toBe("true");

  await act(async () => openPanel({ kind: "task", id: "t1" }));
  expect(box.querySelector("[data-slot=chat-pages]")).toBeNull();
  expect(box.querySelectorAll("aside")).toHaveLength(1);
  expect(box.querySelector("[data-slot=diff-panel]")).not.toBeNull();

  // Where it fits beside the thread, the latest page opens with the conversation.
  Object.defineProperty(HTMLElement.prototype, "clientWidth", { configurable: true, get: () => 1000 });
  onTestFinished(() => void Reflect.deleteProperty(HTMLElement.prototype, "clientWidth"));
  published.listed = [{ ...plan, chat: "listed" }];
  await show("listed", list);
  await act(() => new Promise((shown) => setTimeout(shown, 50)));
  expect(box.querySelector("[data-slot=chat-pages] iframe")).not.toBeNull();
  expect(box.querySelectorAll("aside")).toHaveLength(1);
  expect(box.querySelector("[data-slot=chat-pages] header")?.classList.contains("pe-12")).toBe(false);

  // Beside another conversation, the panel leaves the top right to the button that closes the split.
  await act(async () => root.render(<ChatPage beside chats={list} id="listed" />));
  await act(() => new Promise((shown) => setTimeout(shown, 50)));
  expect(box.querySelector("[data-slot=chat-pages] header")?.classList.contains("pe-12")).toBe(true);
});

test("a file a turn changed opens in the editor of the computer the conversation runs on, through WSL, and not on the server", async () => {
  gits.listed = {
    branch: "kamar/chat-listed",
    base: "main",
    commits: [],
    uncommitted: { files: [], additions: 0, deletions: 0 },
    folder: "/home/ada/chats/listed",
    wsl: "Ubuntu-24.04",
  };
  await show("listed", list);
  await say(
    state({ state: "answering", worktree: true, machine: "desk" }),
    event({ kind: "user", text: "Greet them" }),
    event({ kind: "text", text: "Done." }),
    event({ kind: "files_changed", changes: { files: [{ path: "greet.sh", additions: 2, deletions: 1 }] } }),
    event({ kind: "turn_end", stop: "end_turn" }),
    state({ state: "idle", worktree: true, machine: "desk" }),
  );
  await act(() => new Promise((shown) => setTimeout(shown, 50)));
  const card = () => box.querySelector('[data-slot="turn-changes"]')!;
  expect(card().querySelector('[data-file="greet.sh"] [data-editor-link]')?.getAttribute("href")).toBe("vscode://vscode-remote/wsl+Ubuntu-24.04/home/ada/chats/listed/greet.sh");
  await say(state({ state: "idle", worktree: true, machine: "" }));
  expect(card().querySelector('[data-file="greet.sh"]')).not.toBeNull();
  expect(card().querySelector("[data-editor-link]")).toBeNull();
});

test("a push kamar refuses because the agent moved the worktree to another branch says so in the user's words", async () => {
  gits.listed = {
    branch: "release",
    base: "main",
    commits: [{ sha: "abc1234", subject: "Release it" }],
    uncommitted: { files: [], additions: 0, deletions: 0 },
    pushed: false,
    up_to_date: false,
    in_turn: false,
    pr: null,
    message: "",
  };
  refused["/api/chats/listed/pr"] = { status: 409, code: "other_branch", error: "the worktree is on release, not on the conversation's branch kamar/chat-listed" };
  const shelf = document.body.appendChild(document.createElement("div"));
  const toasts = createRoot(shelf);
  onTestFinished(() => {
    act(() => toasts.unmount());
    shelf.remove();
  });
  await act(async () => toasts.render(<Toaster />));
  await show("listed", list);
  await say(state({ state: "idle", worktree: true, machine: "desk" }));
  await act(() => new Promise((shown) => setTimeout(shown, 50)));
  await act(async () => (box.querySelector('[data-quick="pr"]') as HTMLElement).click());
  await act(() => new Promise((shown) => setTimeout(shown, 50)));
  expect(told.map((x) => x.url)).toContain("/api/chats/listed/pr");
  expect(shelf.textContent).toContain(t("git.refused.otherBranch", { branch: "kamar/chat-listed" }));
});
