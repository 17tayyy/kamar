import type { Part, ThreadMessageLike } from "~/work/thread";
import type { Round } from "~/data/work";
import { pullIn } from "./pull";

// LogEvent is something that happened in a session of an agent, with its seq.
export interface LogEvent {
  seq?: number;
  kind: string;
  at: string;
  text?: string;
  tool?: string;
  tool_id?: string;
  block?: string;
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

// toMessages turns the events of a session into the messages of its thread: one per thing the user said, and one per
// turn of Claude's with its text, reasoning and tools, each tool with its result. running says the session is in a turn,
// which leaves the last one running, and draft what Claude is writing in it.
function toMessages(events: LogEvent[], running: boolean, draft: LogEvent[] = []): ThreadMessageLike[] {
  const out: ThreadMessageLike[] = [];
  let cur: Building | null = null;
  let lastUser = "";
  let userAt = "";
  const close = () => {
    if (!cur) return;
    out.push(finish(cur, false));
    cur = null;
  };
  const open = (e: LogEvent): Building => {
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
      out.push({ id: "u" + lastUser, role: "user", content: [{ type: "text", text: e.text || "" }], createdAt: when(e.at) });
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
  if (running) {
    const b = cur ?? open({ kind: "running", at: draft[0]?.at || new Date().toISOString(), seq: (events.at(-1)?.seq ?? 0) + 0.5 });
    if (!b.turn.started && userAt) b.turn.started = userAt;
    for (const d of draft) if (d.text) b.parts.push({ type: d.block === "thinking" ? "reasoning" : "text", text: d.text });
    out.push(
      finish(
        b,
        true,
        draft.reduce((n, d) => n + (d.text?.length || 0), 0),
      ),
    );
    cur = null;
  }
  close();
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

// when is the time of an event; none for those that do not say it, and those of the logs of before kamar kept it, which
// say the year 1.
function when(at: string): Date | undefined {
  const d = new Date(at);
  return d.getTime() > 0 ? d : undefined;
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

// askOf is what a permission event asks the user.
export function askOf(e: LogEvent): Ask {
  const p = e.permission;
  return { request: e.request || p?.id || "", tool: e.tool || p?.tool || "", input: p?.input, description: p?.description, blocked: p?.blocked_path, at: e.at };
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

// LogStep is a run of an agent of a task, as the events of its session, read up to size of its log. draft is what the
// agent is writing after them, whole each time, with what the user said since it started before it.
export interface LogStep {
  name: string;
  size: number;
  events: LogEvent[];
  draft?: LogEvent[];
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
    const numbered = (e: LogEvent) => ({ ...e, seq: (e.kind === "user" && said.shift()) || ++seq });
    const added = g.events.map(numbered);
    const draft = g.draft?.map((e) => (e.kind === "user" ? numbered(e) : e));
    return { name: g.name, size: g.size, events: grows ? [...was.events, ...added] : added, draft };
  });
  return out.length === prev.length && out.every((s, i) => s === prev[i]) ? prev : out;
}

const written = (draft?: LogEvent[]) => (draft || []).map((d) => d.block + ":" + d.text).join("\n");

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
  // start says it is what kamar had the round start with, and not what it told an agent at work.
  | { kind: "kamar"; round: number; text: string; start?: boolean };

export function roundEnd(r: Round | undefined, running: boolean): RoundEnd {
  if (running) return "running";
  if (!r) return "ended";
  if (r.cut) return "cut";
  if (r.agent_stopped) return "stopped";
  if (r.agent_asked) return "asked";
  if (r.review && !r.review.problem) return r.review.approved ? "approved" : "changes";
  if (r.gates?.some((g) => !g.passed && !g.flaky)) return "failed";
  return "ended";
}

// noteOf is the note a system message of a task's thread is.
export function noteOf(m: { metadata?: { custom?: Record<string, unknown> } }): TaskNote | undefined {
  return m.metadata?.custom?.note as TaskNote | undefined;
}

// Tools an agent hands its answer in with, which the thread shows as the verdict or not at all.
const handIn = new Set(["StructuredOutput"]);

// taskMessages turns what the agents of a task did into the messages of a thread, as Session shows them: what the
// task asks, then, round by round, the line that starts it with how it ended, what kamar and the user said to go on, the
// agent's turns, what it asked and the checks, and the reviewer's turns with its verdict. running leaves the last run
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
      if (round?.kamar_said && n > 1) note({ kind: "kamar", round: n, text: round.kamar_said, start: true });
      if (round?.user_said && n > 1) out.push({ id: "said" + n, role: "user", content: [{ type: "text", text: round.user_said }] });
    } else note({ kind: "step", round: n, step: s.name.endsWith("-confirm") ? "confirm" : what });
    const handed = new Set(s.events.filter((e) => e.kind === "tool_use" && handIn.has(e.tool || "")).map((e) => e.tool_id));
    const said = (s.draft || []).filter((e) => e.kind === "user");
    const written = (s.draft || []).filter((e) => e.kind !== "user");
    const events = [...s.events, ...said].filter((e) => !(e.kind === "tool_use" && handIn.has(e.tool || "")) && !(e.kind === "tool_result" && handed.has(e.tool_id)));
    out.push(...toMessages(events, live, live ? written : []));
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
