import { cardOf } from "./cards";
import type { ChatEvent, ChatFile, Draft } from "./types";

// Ask is a permission or the questions Claude waits on the user for.
export interface Ask {
  request: string;
  tool: string;
  kind: string;
  input: Record<string, unknown>;
  description: string;
  // always says Claude Code proposed what to let through from now on.
  always: boolean;
}

export interface Answered {
  decision: string;
  text?: string;
  answers?: Record<string, string>;
}

export type Item =
  | { type: "text"; key: string; text: string; live?: boolean }
  | { type: "thinking"; key: string; text: string; seconds: number; live?: boolean }
  | {
      type: "tool";
      key: string;
      id: string;
      tool: string;
      kind: string;
      input: Record<string, unknown>;
      result?: string;
      detail?: string;
      failed?: boolean;
      seconds?: number;
      // open says it has not ended, in a turn that goes on.
      open?: boolean;
      // at is when it was called.
      at?: string;
      answered?: Answered;
    }
  | { type: "notice"; key: string; code: string; text: string; branch?: string };

export type Row =
  | { type: "user"; key: string; text: string; files: ChatFile[]; at: string }
  | {
      type: "turn";
      key: string;
      items: Item[];
      running: boolean;
      stop?: string;
      error?: string;
      // cost is what this turn cost, in dollars, and tokens what it read and wrote.
      cost?: number;
      tokens?: number;
      seconds?: number;
      // changed are the files the turn changed in the conversation's worktree, by the seq of its files_changed event.
      changed?: Changed;
    };

export interface Changed {
  seq: number;
  files: { path: string; additions: number; deletions: number }[];
  more: number;
  unread: boolean;
}

export interface Thread {
  rows: Row[];
  // asks are what Claude waits on the user for, the first one first.
  asks: Ask[];
}

const record = (v: unknown): Record<string, unknown> => (v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : {});
const seconds = (from: string, to: string) => Math.max(0, Math.round((Date.parse(to) - Date.parse(from)) / 1000)) || 0;

type Turn = Extract<Row, { type: "turn" }>;
type ToolItem = Extract<Item, { type: "tool" }>;

// threadOf puts a conversation's events in the rows of its thread: what the user said, and each turn of Claude's with
// what it wrote, thought and did. draft is what it writes now, and running says it is in a turn.
export function threadOf(events: ChatEvent[], draft: Draft | null = null, running = false): Thread {
  const rows: Row[] = [];
  let turn: Turn | null = null;
  let began = "";
  let before = "";
  let spent = 0;
  // The calls of every turn: one of a subagent in the background may end after the turn it was made in.
  const tools = new Map<string, { item: ToolItem; at: string }>();
  let asks: (Ask & { call: string })[] = [];

  const open = (e: ChatEvent): Turn => {
    if (!turn) {
      turn = { type: "turn", key: "t" + rows.length, items: [], running: false };
      if (!began) began = e.at;
      rows.push(turn);
    }
    return turn;
  };
  const end = () => {
    for (const { item } of tools.values()) delete item.open;
    turn = null;
    began = "";
    asks = [];
  };

  for (const e of events) {
    const key = String(e.seq);
    switch (e.kind) {
      case "user":
        if (turn) end();
        began = before = e.at;
        rows.push({ type: "user", key: "u" + key, text: e.text || "", files: e.files || [], at: e.at });
        continue;
      case "text":
        open(e).items.push({ type: "text", key, text: e.text || "" });
        break;
      case "thinking":
        open(e).items.push({ type: "thinking", key, text: e.text || "", seconds: seconds(before || e.at, e.at) });
        break;
      case "tool_use": {
        const item: ToolItem = { type: "tool", key, id: e.tool_id || key, tool: e.tool || "", kind: e.tool_kind || "other", input: record(e.input), open: true, at: e.at };
        tools.set(item.id, { item, at: e.at });
        open(e).items.push(item);
        break;
      }
      case "tool_result": {
        const call = tools.get(e.tool_id || "");
        if (!call) break;
        call.item.result = e.text || "";
        call.item.failed = !!e.is_error;
        call.item.seconds = seconds(call.at, e.at);
        delete call.item.open;
        break;
      }
      case "tool_detail": {
        const call = tools.get(e.tool_id || "");
        if (call) call.item.detail = e.text;
        break;
      }
      case "permission": {
        open(e);
        const p = e.permission;
        asks = asks.filter((a) => a.request !== (e.request || p?.id));
        asks.push({
          request: e.request || p?.id || "",
          tool: e.tool || "",
          kind: e.tool_kind || "other",
          input: record(p?.input),
          description: p?.description || p?.blocked_path || "",
          always: Array.isArray(p?.suggestions) && p.suggestions.length > 0,
          call: e.tool_id || "",
        });
        break;
      }
      case "permission_answer": {
        const ask = asks.find((a) => a.request === e.request);
        const call = ask && tools.get(ask.call);
        if (call) {
          call.item.answered = { decision: e.decision || "", text: e.text, answers: e.answers };
          // The wait for the user is no time of the tool's.
          call.at = e.at;
        }
        asks = asks.filter((a) => a.request !== e.request);
        break;
      }
      case "cost": {
        // The event has what the conversation cost so far, which starts again from zero with each Claude Code.
        const total = e.cost_usd || 0;
        const t = open(e);
        t.cost = total >= spent ? total - spent : total;
        spent = total;
        t.tokens = (e.tokens?.input || 0) + (e.tokens?.output || 0) + (e.tokens?.cache_write || 0) + (e.tokens?.cache_read || 0);
        break;
      }
      case "files_changed":
        open(e).changed = {
          seq: e.seq || 0,
          files: (e.changes?.files || []).map((f) => ({ path: f.path, additions: f.additions || 0, deletions: f.deletions || 0 })),
          more: e.changes?.more || 0,
          unread: !!e.changes?.unread,
        };
        break;
      case "notice":
        open(e).items.push({ type: "notice", key, code: e.code || "", text: e.text || "", branch: e.worktree?.branch });
        break;
      case "turn_end": {
        const t = open(e);
        t.stop = e.stop || "end_turn";
        if (t.stop === "failed") t.error = e.text || "";
        t.seconds = seconds(began || e.at, e.at);
        end();
        continue;
      }
      default:
        continue;
    }
    before = e.at;
  }

  const parts = draft?.parts.filter((p) => p.text) || [];
  if (running) {
    const t = open({ kind: "draft", at: parts[0]?.at || new Date().toISOString() });
    t.running = true;
    parts.forEach((p, i) => {
      const key = "d" + i;
      if (p.block === "thinking") t.items.push({ type: "thinking", key, text: p.text!, seconds: 0, live: true });
      else t.items.push({ type: "text", key, text: p.text!, live: true });
    });
  } else {
    for (const { item } of tools.values()) delete item.open;
  }
  return { rows, asks: running ? asks.map(({ call: _, ...ask }) => ask) : [] };
}

// addDelta joins a fragment of what Claude writes to the draft, which starts again after each kept event.
export function addDelta(draft: Draft | null, e: ChatEvent): Draft {
  const after = e.after || 0;
  const parts = draft && draft.after === after ? draft.parts.slice() : [];
  const last = parts.at(-1);
  if (last && last.block === e.block) parts[parts.length - 1] = { ...last, text: (last.text || "") + (e.text || "") };
  else parts.push(e);
  return { after, parts };
}

export const askTool = "AskUserQuestion";

export interface Question {
  question: string;
  header: string;
  multi: boolean;
  // label is what goes back to Claude, and name is it without the mark that Claude recommends it.
  options: { label: string; name: string; description: string; recommended: boolean }[];
}

const recommended = /\s*[([]\s*(recommended|recomendad[ao])\s*[)\]]\s*$/i;

// answerText is an answer without the mark that Claude recommended it.
export const answerText = (answer: string) => answer.replace(recommended, "");

export function questionsOf(input: Record<string, unknown>): Question[] {
  const said = Array.isArray(input.questions) ? input.questions.map(record) : [];
  const text = (v: unknown) => (typeof v === "string" ? v : "");
  return said
    .filter((q) => text(q.question).trim())
    .map((q) => ({
      question: text(q.question),
      header: text(q.header),
      multi: q.multiSelect === true,
      options: (Array.isArray(q.options) ? q.options.map(record) : [])
        .filter((o) => text(o.label))
        .map((o) => ({ label: text(o.label), name: text(o.label).replace(recommended, ""), description: text(o.description), recommended: recommended.test(text(o.label)) })),
    }));
}

// subjectOf is the one thing a call to a tool is about, to show beside its name.
export function subjectOf(input: Record<string, unknown>): string {
  for (const key of ["command", "file_path", "notebook_path", "pattern", "url", "query", "skill", "description", "path", "id", "prompt"]) {
    const v = input[key];
    if (typeof v === "string" && v.trim()) return v.trim().split("\n")[0];
  }
  return "";
}

// toolName is a tool's name as the thread says it: one of an MCP server comes as mcp__<server>__<tool>.
export function toolName(tool: string): string {
  const mcp = /^mcp__(?:plugin_[^_]+_)?(.+?)__(.+)$/.exec(tool);
  return mcp ? `${mcp[1]} · ${mcp[2].replaceAll("_", " ")}` : tool;
}

export interface Change {
  sign: "+" | "-";
  text: string;
}

// changesOf are the lines an edit takes out and puts in, or none for a tool that edits nothing.
export function changesOf(input: Record<string, unknown>): Change[] {
  const lines = (sign: "+" | "-", v: unknown): Change[] =>
    typeof v === "string" && v
      ? v
          .replace(/\n$/, "")
          .split("\n")
          .map((text) => ({ sign, text }))
      : [];
  const edits = Array.isArray(input.edits) ? input.edits.map(record) : [input];
  return edits.flatMap((e) => [...lines("-", e.old_string), ...lines("+", e.new_string ?? e.content ?? e.new_source)]);
}

// Work is what Claude did in a row between two things it wrote.
export interface Work {
  type: "work";
  key: string;
  items: Item[];
}

// folded puts each long run of thoughts and tools of a turn that ended in one piece, to open when it is wanted. Those
// of a turn that goes on stay in sight.
export function folded(items: Item[], running: boolean, most = 3): (Item | Work)[] {
  if (running) return items;
  const out: (Item | Work)[] = [];
  let run: Item[] = [];
  const flush = () => {
    if (run.length > most) out.push({ type: "work", key: "w" + run[0].key, items: run });
    else out.push(...run);
    run = [];
  };
  for (const item of items) {
    // What the user answered stays in sight too, and so do the cards of kamar's tools.
    if (item.type === "thinking" || (item.type === "tool" && item.tool !== askTool && !cardOf(item.tool, item.input, item.result, item.failed))) run.push(item);
    else {
      flush();
      out.push(item);
    }
  }
  flush();
  return out;
}
