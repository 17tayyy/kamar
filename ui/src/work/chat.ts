import type { Part, ThreadMessageLike } from "~/work/thread";
import type { Round } from "~/data/work";
import type { OrbitState } from "~/components/work/Orbit";
import { pullIn } from "./pull";

// A conversation of the user's with Claude Code, as /api/chats gives it.
export type ChatState = "answering" | "waiting" | "idle" | "closed";

export interface ClaudeChat {
  id: string;
  title: string;
  machine: string;
  repo: string;
  model: string;
  permission: string;
  session?: string;
  state: ChatState;
  running: boolean;
  lost?: boolean;
  follows?: string;
  // pinned keeps it above the others in the list, and archived out of it.
  pinned?: boolean;
  archived?: boolean;
  cost_usd: number;
  // tool is the tool it uses now, and failed says its last turn went wrong, as the list gives them.
  tool?: string;
  failed?: boolean;
  // asks is, while it waits for the user, the first permission or question it waits on.
  asks?: ChatEvent;
  created: string;
  updated: string;
}

// ChatEvent is something that happened in a conversation: kept, with its seq, or a delta of what Claude writes, with
// the seq of the latest kept event when it came in after.
export interface ChatEvent {
  seq?: number;
  kind: string;
  at: string;
  text?: string;
  files?: ChatFile[];
  block?: "text" | "thinking";
  after?: number;
  tool?: string;
  tool_id?: string;
  input?: unknown;
  is_error?: boolean;
  permission?: { id: string; tool: string; input?: unknown; description?: string; tool_use_id?: string; blocked_path?: string };
  request?: string;
  decision?: string;
  answers?: Record<string, string>;
  cost_usd?: number;
  subtype?: string;
  code?: string;
}

// ChatFile is a file the user attached to a message, as kamar keeps it; preview is a data: address to show an image
// by before kamar has it.
export interface ChatFile {
  id?: string;
  name: string;
  type?: string;
  size: number;
  preview?: string;
}

// Said is what kamar adds to a message of the user's: the files attached to it.
export interface Said {
  files: ChatFile[];
}

// Pending is a message the user sent that kamar has not shown back yet.
export interface Pending {
  text: string;
  files?: ChatFile[];
}

// saidOf is what kamar added to a message of the user's.
export function saidOf(m: { metadata?: { custom?: Record<string, unknown> } }): Said | undefined {
  return m.metadata?.custom?.said as Said | undefined;
}

// userMessage is a message of the user's, with the files attached to it.
function userMessage(id: string, text: string, files: ChatFile[] | undefined, extra: Partial<ThreadMessageLike> = {}): ThreadMessageLike {
  const custom = files?.length ? { custom: { said: { files } satisfies Said } } : {};
  return { id, role: "user", content: [{ type: "text", text }], ...extra, ...(files?.length ? { metadata: { ...extra.metadata, ...custom } } : {}) };
}

// Draft is what Claude wrote after the kept event after, as the stream gives it to an app that joins in the middle.
export interface Draft {
  after: number;
  parts: ChatEvent[];
}

export interface Notice {
  code?: string;
  text?: string;
}

// Ask is a permission or a question Claude waits on the user for, by its request.
export interface Ask {
  request: string;
  tool: string;
  input?: unknown;
  description?: string;
  blocked?: string;
  at: string;
}

// Decided is how the user answered a permission or a question.
export interface Decided {
  decision: string;
  text?: string;
  answers?: Record<string, string>;
}

// Turn is what kamar adds to an assistant message: how long it thought before each reasoning part and each tool took,
// by part index and tool call, the permission or question it waits for, how each was answered, by tool call, the
// notices said in it, and how it ended.
export interface Turn {
  sig: string;
  started?: string;
  seconds?: number;
  thought: Record<number, number>;
  took: Record<string, number>;
  waiting?: Ask;
  decided: Record<string, Decided>;
  notices: Notice[];
  error?: string;
  cost?: number;
}

interface Building {
  id: string;
  at: string;
  parts: Part[];
  turn: Turn;
  last: number;
  ended?: { complete: boolean; error?: string };
  cancelled: boolean;
  calls: Map<string, number>;
  asked: Map<string, string>;
  asks: (Ask & { call: string })[];
  prevAt: string;
}

const secs = (from: string, to: string) => Math.max(0, (Date.parse(to) - Date.parse(from)) / 1000) || 0;

// toMessages turns a conversation's events into the messages of its thread: one per thing the user said, and one per
// turn of Claude's with its text, reasoning and tools, each tool with its result. draft is what Claude is writing
// now, added to the turn it is in; running says the conversation is in a turn, which leaves the last one running;
// pending are messages the user sent that kamar has not shown back yet.
export function toMessages(events: ChatEvent[], opts: { draft?: Draft | null; running?: boolean; pending?: Pending[] } = {}): ThreadMessageLike[] {
  const out: ThreadMessageLike[] = [];
  let cur: Building | null = null;
  let lastUser = "";
  let userAt = "";
  const close = () => {
    if (!cur) return;
    out.push(finish(cur, false));
    cur = null;
  };
  const open = (e: ChatEvent): Building => {
    if (cur) return cur;
    cur = {
      id: lastUser ? "t" + lastUser : "a" + (e.seq ?? 0),
      at: e.at,
      parts: [],
      turn: { sig: "", thought: {}, took: {}, decided: {}, notices: [] },
      last: e.seq ?? 0,
      cancelled: false,
      calls: new Map(),
      asked: new Map(),
      asks: [],
      prevAt: lastUser && userAt ? userAt : e.at,
    };
    lastUser = "";
    return cur;
  };
  for (const e of events) {
    if (e.kind === "user") {
      close();
      lastUser = String(e.seq ?? out.length);
      userAt = e.at;
      out.push(userMessage("u" + lastUser, e.text || "", e.files, { createdAt: when(e.at) }));
      continue;
    }
    if (e.kind === "delta" || e.kind === "state") continue;
    const b = open(e);
    if (!b.turn.started && userAt) b.turn.started = userAt;
    b.last = e.seq ?? b.last;
    switch (e.kind) {
      case "text":
        b.parts.push({ type: "text", text: e.text || "" });
        break;
      case "thinking":
        b.turn.thought[b.parts.length] = Math.round(secs(b.prevAt, e.at));
        b.parts.push({ type: "reasoning", text: e.text || "" });
        break;
      case "tool_use": {
        const id = e.tool_id || "tool-" + (e.seq ?? b.parts.length);
        b.calls.set(id, b.parts.length);
        b.asked.set(id, e.at);
        const args = (e.input && typeof e.input === "object" ? e.input : {}) as Record<string, unknown>;
        b.parts.push({ type: "tool-call", toolCallId: id, toolName: e.tool || "", args, argsText: JSON.stringify(e.input ?? {}) });
        break;
      }
      case "tool_result": {
        const i = b.calls.get(e.tool_id || "");
        if (i === undefined) break;
        const p = b.parts[i] as Extract<Part, { type: "tool-call" }>;
        b.parts[i] = { ...p, result: e.text ?? "", isError: !!e.is_error };
        const at = b.asked.get(e.tool_id || "");
        if (at) b.turn.took[e.tool_id || ""] = secs(at, e.at);
        break;
      }
      case "tool_detail": {
        const i = b.calls.get(e.tool_id || "");
        if (i === undefined || !e.text) break;
        const p = b.parts[i] as Extract<Part, { type: "tool-call" }>;
        b.parts[i] = { ...p, result: (typeof p.result === "string" && p.result ? p.result + "\n\n" : "") + e.text };
        break;
      }
      case "permission":
        b.asks.push({ ...askOf(e), call: e.tool_id || e.permission?.tool_use_id || "" });
        b.turn.waiting = b.asks[0];
        break;
      case "permission_answer": {
        const i = b.asks.findIndex((a) => a.request === e.request);
        if (i >= 0) {
          const call = b.asks[i].call;
          if (call) b.turn.decided[call] = { decision: e.decision || "", text: e.text, answers: e.answers };
          b.asks.splice(i, 1);
        }
        b.turn.waiting = b.asks[0];
        break;
      }
      case "cost":
        b.turn.cost = e.cost_usd;
        break;
      case "notice":
        if (e.code === "interrupted") b.cancelled = true;
        else b.turn.notices.push({ code: e.code, text: e.text });
        break;
      case "turn_end":
        b.asks = [];
        b.turn.waiting = undefined;
        if (b.turn.started) b.turn.seconds = Math.round(secs(b.turn.started, e.at));
        b.ended = { complete: !e.is_error && (e.subtype === "success" || !e.subtype), error: e.is_error ? e.text || e.subtype : undefined };
        if (b.ended.error) b.turn.error = b.ended.error;
        close();
        continue;
    }
    b.prevAt = e.at;
  }
  const parts = opts.draft?.parts || [];
  if (parts.length > 0 || opts.running) {
    const at = parts[0]?.at || new Date().toISOString();
    const b = cur ?? open({ kind: "draft", at, seq: (opts.draft?.after ?? 0) + 0.5 });
    if (!b.turn.started && userAt) b.turn.started = userAt;
    for (const d of parts) if (d.text) b.parts.push({ type: d.block === "thinking" ? "reasoning" : "text", text: d.text });
    out.push(
      finish(
        b,
        !!opts.running,
        parts.reduce((n, d) => n + (d.text?.length || 0), 0),
      ),
    );
    cur = null;
  }
  close();
  for (const [i, p] of (opts.pending || []).entries()) out.push(userMessage("p" + i, p.text, p.files, { metadata: { isOptimistic: true } }));
  return out;
}

function finish(b: Building, running: boolean, live = 0): ThreadMessageLike {
  let status: ThreadMessageLike["status"];
  if (running) status = { type: "running" };
  else if (b.cancelled) status = { type: "incomplete", reason: "cancelled" };
  else if (b.ended?.complete) status = { type: "complete", reason: "stop" };
  else if (b.ended) status = { type: "incomplete", reason: "error", error: b.ended.error };
  else status = { type: "incomplete", reason: b.turn.notices.length ? "error" : "other" };
  b.turn.sig = [b.last, b.parts.length, live, status.type, b.turn.waiting?.request || "", Object.keys(b.turn.decided).length, b.turn.notices.length].join(":");
  return { id: b.id, role: "assistant", content: b.parts, createdAt: when(b.at), status, metadata: { custom: { kamar: b.turn } } };
}

// when is the time of an event; none for those of the logs of before kamar kept it, which say the year 1.
function when(at: string): Date | undefined {
  const d = new Date(at);
  return d.getTime() > 0 ? d : undefined;
}

// addDelta adds a fragment of what Claude writes to the draft, joined to the part before when it is of the same block.
export function addDelta(draft: Draft | null, after: number, e: ChatEvent): Draft {
  const parts = draft && draft.after === after ? draft.parts.slice() : [];
  const prev = parts[parts.length - 1];
  if (prev && prev.block === e.block) parts[parts.length - 1] = { ...prev, text: (prev.text || "") + (e.text || "") };
  else parts.push({ kind: "delta", block: e.block, at: e.at, text: e.text || "" });
  return { after, parts };
}

// turnOf is what kamar added to an assistant message.
export function turnOf(m: { metadata?: { custom?: Record<string, unknown> } }): Turn | undefined {
  return m.metadata?.custom?.kamar as Turn | undefined;
}

// Tools are grouped, in a turn's summary, by what they did.
export type ToolKind = "command" | "read" | "edit" | "search" | "web" | "agent" | "kamar" | "mcp" | "other";

export function toolKind(name: string): ToolKind {
  if (name === "Bash" || name === "BashOutput" || name === "KillShell") return "command";
  if (name === "Read" || name === "NotebookRead" || name === "LS") return "read";
  if (["Edit", "MultiEdit", "Write", "NotebookEdit"].includes(name)) return "edit";
  if (name === "Grep" || name === "Glob") return "search";
  if (name === "WebFetch" || name === "WebSearch") return "web";
  if (name === "Task" || name === "Agent") return "agent";
  const mcp = mcpName(name);
  if (mcp) return mcp.kamar ? "kamar" : "mcp";
  return "other";
}

// mcpName splits the name Claude Code gives a tool of an MCP server, mcp__<server>__<tool>, and says whether the
// server is kamar's own.
export function mcpName(name: string): { server: string; tool: string; kamar: boolean } | null {
  const m = /^mcp__(.+?)__(.+)$/.exec(name);
  if (!m) return null;
  const server = m[1].replace(/^plugin_[^_]+_/, "");
  return { server, tool: m[2], kamar: server === "kamar" };
}

// toolCounts counts the tools of a turn by kind, for its summary.
export function toolCounts(names: string[]): Partial<Record<ToolKind, number>> {
  const out: Partial<Record<ToolKind, number>> = {};
  for (const n of names) {
    const k = toolKind(n);
    out[k] = (out[k] || 0) + 1;
  }
  return out;
}

// toolSubject is the one thing a tool call is about, to show beside its name: the command, the file, the pattern.
export function toolSubject(name: string, args: Record<string, unknown> | undefined): string {
  const a = args || {};
  const s = (k: string) => (typeof a[k] === "string" ? (a[k] as string) : "");
  switch (toolKind(name)) {
    case "command":
      return s("command") || s("bash_id") || s("shell_id");
    case "read":
    case "edit":
      return s("file_path") || s("notebook_path") || s("path");
    case "search":
      return s("pattern") + (s("path") ? "  " + s("path") : "");
    case "web":
      return s("url") || s("query");
    case "agent":
      return s("description");
  }
  return s("description") || s("command") || s("query") || s("id") || "";
}

export interface DiffLine {
  sign: "+" | "-";
  text: string;
}

// diffOf is what an edit tool changes, as lines taken out and put in, or null for a tool that edits nothing.
export function diffOf(name: string, args: Record<string, unknown> | undefined): DiffLine[] | null {
  const a = args || {};
  const lines = (sign: "+" | "-", v: unknown) =>
    typeof v === "string" && v !== ""
      ? v
          .replace(/\n$/, "")
          .split("\n")
          .map((text) => ({ sign, text }))
      : [];
  switch (name) {
    case "Edit":
      return [...lines("-", a.old_string), ...lines("+", a.new_string)];
    case "MultiEdit":
      return ((a.edits as { old_string?: string; new_string?: string }[]) || []).flatMap((e) => [...lines("-", e.old_string), ...lines("+", e.new_string)]);
    case "Write":
      return lines("+", a.content);
    case "NotebookEdit":
      return lines("+", a.new_source);
  }
  return null;
}

// kamarRef is the task or the pull request a call to one of kamar's own tools is about, from its arguments or its
// result.
export function kamarRef(tool: string, args: Record<string, unknown> | undefined, result: unknown): { task?: string; pull?: string } {
  const a = args || {};
  const text = typeof result === "string" ? result : "";
  if (/pull/.test(tool)) {
    const repo = typeof a.repo === "string" ? a.repo : "";
    const n = typeof a.number === "number" || typeof a.number === "string" ? String(a.number) : "";
    if (repo.includes("/") && n) return { pull: `/pulls/${repo}/${n}` };
    const pull = pullIn(text);
    if (pull) return { pull: `/pulls/${pull.repo}/${pull.number}` };
    return {};
  }
  if (/task/.test(tool)) {
    if (typeof a.id === "string" && a.id) return { task: a.id };
    const m = /"id"\s*:\s*"([0-9a-z-]{6,})"/i.exec(text);
    if (m) return { task: m[1] };
  }
  return {};
}

// day is which group of the list a conversation changed in: today, yesterday, this week or earlier.
export function day(at: string, now = new Date()): "today" | "yesterday" | "week" | "earlier" {
  const d = new Date(at);
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const t = d.getTime();
  if (t >= start) return "today";
  if (t >= start - 86400000) return "yesterday";
  if (t >= start - 6 * 86400000) return "week";
  return "earlier";
}

// orbitOf is how a conversation of the list stands, as the Orbit shows it: waiting for the user, using a tool,
// thinking, or with its last turn failed; none once it ended well.
export function orbitOf(c: ClaudeChat, tool?: string): OrbitState | null {
  if (c.state === "waiting") return "waiting";
  if (c.state === "answering") return tool ? "tool" : "thinking";
  if (c.failed) return "error";
  return null;
}

// BoxState is what the box says of the conversation: Claude asks the user, waits on a permission, waits on the user
// for something not known yet, answers, or nothing.
export type BoxState = "asks" | "permission" | "waiting" | "answering" | "";

// boxState is what the box says, from the conversation's state: while it waits, what it waits on, even though its
// process still runs the turn.
export function boxState(c: Pick<ClaudeChat, "state"> | undefined, ask: Pick<Ask, "tool"> | undefined): BoxState {
  if (c?.state === "waiting") return !ask ? "waiting" : ask.tool === askTool ? "asks" : "permission";
  if (c?.state === "answering") return "answering";
  return "";
}

// askOf is what a permission event asks the user.
export function askOf(e: ChatEvent): Ask {
  const p = e.permission;
  return { request: e.request || p?.id || "", tool: e.tool || p?.tool || "", input: p?.input, description: p?.description, blocked: p?.blocked_path, at: e.at };
}

// pendingAsk is the first permission or question a conversation's events leave unanswered in the turn it is in.
export function pendingAsk(events: ChatEvent[]): Ask | undefined {
  let asks: Ask[] = [];
  for (const e of events) {
    if (e.kind === "permission") asks.push(askOf(e));
    else if (e.kind === "permission_answer") asks = asks.filter((a) => a.request !== e.request);
    else if (e.kind === "turn_end") asks = [];
  }
  return asks[0];
}

// askTool is the tool Claude Code asks the user questions with.
export const askTool = "AskUserQuestion";

export interface QuestionOption {
  // label is what goes back to Claude, and name the label without the mark that says Claude recommends it.
  label: string;
  name: string;
  description?: string;
  recommended: boolean;
}

export interface Question {
  question: string;
  header?: string;
  multi: boolean;
  options: QuestionOption[];
}

const recommendedMark = /\s*[([]\s*(recommended|recomendad[ao])\s*[)\]]\s*$/i;

// questionsOf reads the questions of a call to AskUserQuestion, with the option Claude recommends in each.
export function questionsOf(input: unknown): Question[] {
  const qs = (input as { questions?: unknown } | undefined)?.questions;
  if (!Array.isArray(qs)) return [];
  return qs
    .filter((q) => q && typeof q.question === "string" && q.question.trim())
    .map((q) => ({
      question: q.question,
      header: typeof q.header === "string" ? q.header : undefined,
      multi: !!q.multiSelect,
      options: (Array.isArray(q.options) ? q.options : [])
        .filter((o: { label?: unknown }) => typeof o?.label === "string")
        .map((o: { label: string; description?: string }) => ({
          label: o.label,
          name: o.label.replace(recommendedMark, "").trim(),
          description: typeof o.description === "string" ? o.description : undefined,
          recommended: recommendedMark.test(o.label),
        })),
    }));
}

// askSubject is what a permission is about, in a line: the command, the file, the address or the search.
export function askSubject(a: Pick<Ask, "tool" | "input" | "blocked">): string {
  return toolSubject(a.tool, (a.input || {}) as Record<string, unknown>) || a.blocked || "";
}

// askWhy is why Claude says it asks for a permission, when it said: the description it gave the tool.
export function askWhy(a: Pick<Ask, "input" | "description">): string {
  const d = (a.input as { description?: unknown } | undefined)?.description;
  return typeof d === "string" && d.trim() ? d.trim() : a.description?.trim() || "";
}

// LogStep is a run of an agent of a task, as the events of a conversation, read up to size of its log. draft is what the
// agent is writing after them, whole each time, with what the user said since it started before it.
export interface LogStep {
  name: string;
  size: number;
  events: ChatEvent[];
  draft?: ChatEvent[];
}

// mergeLog adds what /tasks/{id}/log?events gave to the runs read before: a run read from where it was read up to
// grows, one read from the start again is replaced. Each event gets a seq of its own across the task, which stays.
export function mergeLog(prev: LogStep[], got: (LogStep & { from: number })[]): LogStep[] {
  let seq = 0;
  for (const s of prev) for (const e of [...s.events, ...(s.draft || [])]) seq = Math.max(seq, e.seq || 0);
  const before = new Map(prev.map((s) => [s.name, s]));
  const out = got.map((g) => {
    const was = before.get(g.name);
    const grows = !!was && g.from === was.size;
    if (grows && g.events.length === 0 && g.size === was.size && written(g.draft) === written(was.draft)) return was;
    // What the user said comes again with the draft until this is whole, and once more then: it keeps its seq.
    const said = grows ? (was.draft || []).filter((e) => e.kind === "user").map((e) => e.seq) : [];
    const numbered = (e: ChatEvent) => ({ ...e, seq: (e.kind === "user" && said.shift()) || ++seq });
    const added = g.events.map(numbered);
    const draft = g.draft?.map((e) => (e.kind === "user" ? numbered(e) : e));
    return { name: g.name, size: g.size, events: grows ? [...was.events, ...added] : added, draft };
  });
  return out.length === prev.length && out.every((s, i) => s === prev[i]) ? prev : out;
}

const written = (draft?: ChatEvent[]) => (draft || []).map((d) => d.block + ":" + d.text).join("\n");

// unlogged is what was said to a task's agent that its log does not have yet: what has not reached it, and what did
// since started, its last start, until the log brings it, a little later. The log has what was said in the same order.
export function unlogged<M extends { text: string; delivered?: string }>(said: M[], steps: LogStep[], started?: string): M[] {
  const logged = steps.flatMap((s) => [...s.events, ...(s.draft || [])]).filter((e) => e.kind === "user");
  let next = 0;
  let last = -1;
  for (const [i, m] of said.entries()) {
    const found = logged.findIndex((e, at) => at >= next && saysSame(e.text || "", m.text));
    if (found >= 0) [next, last] = [found + 1, i];
  }
  return said.slice(last + 1).filter((m) => !m.delivered || !started || Date.parse(m.delivered) >= Date.parse(started));
}

// saysSame says whether a log's text is what was said, which has its secrets by their names there.
function saysSame(logged: string, said: string): boolean {
  const parts = logged.split(/\[secret [^\]]+\]/);
  let at = 0;
  return logged === said || (parts.length > 1 && parts.every((p) => (at = said.indexOf(p, at) + p.length) >= p.length));
}

// RoundEnd is how a round of a task ended, or that it runs.
export type RoundEnd = "running" | "cut" | "stopped" | "asked" | "approved" | "changes" | "failed" | "ended";

// TaskNote is what kamar puts between the agents' messages in a task's thread: the line that starts a round, with how
// it ended; the one that starts the reviewer's or another run of it; what the agent asked, the checks and the verdict.
export type TaskNote =
  | { kind: "round"; round: number; end: RoundEnd }
  | { kind: "step"; round: number; step: string }
  | { kind: "asked" | "checks" | "verdict"; round: number }
  | { kind: "kamar"; round: number; text: string };

export function roundEnd(r: Round | undefined, running: boolean): RoundEnd {
  if (running) return "running";
  if (!r) return "ended";
  if (r.cut) return "cut";
  if (r.agent_stopped) return "stopped";
  if (r.agent_asked) return "asked";
  if (r.review) return r.review.approved ? "approved" : "changes";
  if (r.gates?.some((g) => !g.passed && !g.flaky)) return "failed";
  return "ended";
}

// noteOf is the note a system message of a task's thread is.
export function noteOf(m: { metadata?: { custom?: Record<string, unknown> } }): TaskNote | undefined {
  return m.metadata?.custom?.note as TaskNote | undefined;
}

// Tools an agent hands its answer in with, which the thread shows as the verdict or not at all.
const handIn = new Set(["StructuredOutput"]);

// taskMessages turns what the agents of a task did into the messages of a thread, as the chat shows them: what the
// task asks, then, round by round, the line that starts it with how it ended, what the user said to go on, the agent's
// turns, what it asked and the checks, and the reviewer's turns with its verdict. running leaves the last run
// running; pending are what the user said that the log does not have yet, queued while it has not reached the agent, on
// its way or too late for it, and told what kamar itself told it that the log does not have yet.
export function taskMessages(
  task: { asked: string; rounds?: Round[] },
  steps: LogStep[],
  opts: { running?: boolean; pending?: { text: string; queued?: "way" | "late" }[]; told?: string[] } = {},
): ThreadMessageLike[] {
  const out: ThreadMessageLike[] = [{ id: "asked", role: "user", content: [{ type: "text", text: task.asked }], metadata: { custom: { asked: true } } }];
  // The text of a note says all of it, so that one that changes renders again.
  const note = (n: TaskNote) =>
    out.push({
      id: ["n", n.kind, n.round, n.kind === "step" ? n.step : n.kind === "kamar" ? n.text : ""].join(":"),
      role: "system",
      content: [{ type: "text", text: Object.values(n).join(":") }],
      metadata: { custom: { note: n } },
    });
  const rounds = new Map((task.rounds || []).map((r) => [r.number, r]));
  const latest = Math.max(0, ...steps.map((s) => (s.name.startsWith("implement-") ? Number(s.name.split("-")[1]) || 1 : 0)));
  steps.forEach((s, i) => {
    const [what, num] = s.name.split("-");
    const n = Number(num) || 1;
    const round = rounds.get(n);
    const live = !!opts.running && i === steps.length - 1;
    if (what === "implement") {
      note({ kind: "round", round: n, end: roundEnd(round, !!opts.running && n === latest) });
      if (round?.user_said && n > 1) out.push({ id: "said" + n, role: "user", content: [{ type: "text", text: round.user_said }] });
    } else note({ kind: "step", round: n, step: s.name.endsWith("-confirm") ? "confirm" : what });
    const handed = new Set(s.events.filter((e) => e.kind === "tool_use" && handIn.has(e.tool || "")).map((e) => e.tool_id));
    const said = (s.draft || []).filter((e) => e.kind === "user");
    const written = (s.draft || []).filter((e) => e.kind !== "user");
    const events = [...s.events, ...said].filter((e) => !(e.kind === "tool_use" && handIn.has(e.tool || "")) && !(e.kind === "tool_result" && handed.has(e.tool_id)));
    out.push(...toMessages(events, { running: live, draft: live && written.length ? { after: events.at(-1)?.seq ?? 0, parts: written } : null }));
    if (what === "implement" && round?.agent_asked) note({ kind: "asked", round: n });
    if (what === "implement" && round?.gates?.length && !live) note({ kind: "checks", round: n });
    // The verdict comes once, after the run that confirms what blocks when the review had one, wherever that run is: the
    // logs of another computer may come out of order.
    if (what === "review" && round?.review && !steps.some((x) => x.name === s.name + "-confirm")) note({ kind: "verdict", round: n });
  });
  for (const text of opts.told || []) note({ kind: "kamar", round: latest, text });
  for (const [i, p] of (opts.pending || []).entries())
    out.push({ id: "p" + i, role: "user", content: [{ type: "text", text: p.text }], metadata: { isOptimistic: true, custom: p.queued ? { queued: p.queued } : {} } });
  return out;
}
