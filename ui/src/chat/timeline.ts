// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
// The rows T3 Code draws a turn with, made from kamar's: its work log in groups, the turn folded once it ends, and what
// each step says.
import { t, tn } from "~/i18n";
import { cardOf, repeated } from "./cards";
import { askTool, subjectOf, toolName, type Changed, type Item, type Row } from "./thread";

export type ToolItem = Extract<Item, { type: "tool" }>;
export type ThoughtItem = Extract<Item, { type: "thinking" }>;
export type NoticeItem = Extract<Item, { type: "notice" }>;
export type Entry = ToolItem | ThoughtItem;
export type Turn = Extract<Row, { type: "turn" }>;

export type Action = "read" | "edit" | "command" | "search" | "file-search" | "code-search" | "agent" | "todo" | "other" | "reasoning";

// Meta is what goes under the last message of a turn that ended: what to copy, where to fork from, its cost and when.
export interface Meta {
  text: string;
  seq: number;
  cost?: number;
  tokens?: number;
  at?: string;
}

export type TimelineRow =
  | { kind: "assistant"; id: string; text: string; streaming: boolean; meta?: Meta }
  | { kind: "assistant-meta"; id: string; meta: Meta }
  | { kind: "work"; id: string; entries: Entry[]; expandedGroup: boolean; displayLabel?: string; continues?: boolean }
  | { kind: "work-live"; id: string; groupId: string; entry: Entry; expanded: boolean; continues?: boolean }
  | { kind: "work-toggle"; id: string; groupId: string; summary: string; action: GroupKind; expanded: boolean; failed: boolean; at?: string; continues?: boolean }
  | { kind: "thinking"; id: string; continues?: boolean }
  | { kind: "working"; id: string; since?: string }
  | { kind: "turn-fold"; id: string; label: string; expanded: boolean; at?: string }
  | { kind: "card"; id: string; item: ToolItem; live: boolean }
  | { kind: "answered"; id: string; item: ToolItem }
  | { kind: "notice"; id: string; item: NoticeItem }
  | { kind: "stop"; id: string; stop: string; error?: string }
  | { kind: "changes"; id: string; changed: Changed };

const isWorkLog = (row: TimelineRow | undefined) => row?.kind === "work" || row?.kind === "work-live" || row?.kind === "work-toggle" || row?.kind === "thinking";

// isWork says a piece of a turn goes in its work log: a thought, or a call that is no card of kamar's nor a question.
export function isWork(item: Item): boolean {
  if (item.type === "thinking") return item.text.trim() !== "";
  return item.type === "tool" && item.tool !== askTool && !cardOf(item.tool, item.input, item.result, item.failed);
}

const seqs = (items: Item[]) => items.map((i) => Number(i.key)).filter((n) => Number.isFinite(n) && n > 0);
export const firstSeq = (items: Item[]) => Math.min(...seqs(items), Number.MAX_SAFE_INTEGER);
export const lastSeq = (items: Item[]) => Math.max(0, ...seqs(items));

// formatDuration says how long something took as T3 Code does: 850ms, 4.2s, 24s, 1m 2s, 1h 3m 2s.
export function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return "0ms";
  if (ms < 1_000) return `${Math.max(1, Math.round(ms))}ms`;
  if (ms < 10_000) return `${Math.round(ms / 100) / 10}s`;
  const total = Math.round(ms / 1_000);
  if (total < 60) return `${total}s`;
  const hours = Math.floor(total / 3_600);
  const minutes = Math.floor((total % 3_600) / 60);
  const seconds = total % 60;
  if (hours === 0) return `${minutes}m ${seconds}s`;
  if (minutes > 0) return `${hours}h ${minutes}m ${seconds}s`;
  return seconds > 0 ? `${hours}h ${seconds}s` : `${hours}h`;
}

// workingTimer is the time a turn has run so far, in whole seconds until a minute.
export function workingTimer(since: string, now: number): string {
  const ms = Math.max(0, now - Date.parse(since));
  return ms < 60_000 ? `${Math.floor(ms / 1_000)}s` : formatDuration(ms);
}

const str = (v: unknown) => (typeof v === "string" ? v.trim() : "");

// relative shortens a path inside the conversation's worktree, which kamar keeps in <data>/chats/<id>.
export function relative(path: string, chat: string): string {
  const inside = path.indexOf(`/chats/${chat}/`);
  return chat && inside >= 0 ? path.slice(inside + chat.length + 8) : path;
}

// action is what a step does, as T3 Code sums its work log up.
export function action(entry: Entry): Action {
  if (entry.type === "thinking") return "reasoning";
  switch (entry.tool) {
    case "Grep":
    case "ToolSearch":
      return "code-search";
    case "Glob":
    case "LS":
      return "file-search";
    case "Agent":
    case "Task":
      return "agent";
    case "TodoWrite":
      return "todo";
  }
  switch (entry.kind) {
    case "read":
      return "read";
    case "edit":
      return "edit";
    case "execute":
      return "command";
    case "fetch":
      return "search";
  }
  return "other";
}

const pathOf = (entry: ToolItem) => str(entry.input.file_path) || str(entry.input.notebook_path) || str(entry.input.path);

// program is the program a command runs, as its first word past the variables it sets.
function program(command: string): string {
  const words = command.trim().split(/\s+/);
  const first = words.find((w) => !/^\w+=/.test(w)) || "";
  return first.split("/").pop() || "";
}

// failed says a call ended badly, or was not allowed.
export const failed = (entry: Entry) => entry.type === "tool" && (!!entry.failed || entry.answered?.decision === "deny");

// entryLabel is what a step says in the work log. live says it still runs.
export function entryLabel(entry: Entry, chat: string, live = entry.type === "tool" ? !!entry.open : !!entry.live): string {
  if (entry.type === "thinking") return thoughtLine(entry.text) || t(live ? "tl.thinking" : "tl.thought");
  const input = entry.input;
  const path = relative(pathOf(entry), chat);
  switch (action(entry)) {
    case "command": {
      const description = str(input.description);
      const command = str(input.command);
      if (description) return live ? t("tl.running", { label: description }) : failed(entry) ? t("tl.failed", { label: description }) : description;
      if (command) {
        const name = program(command);
        if (live) return name ? t("tl.runningProgram", { program: name }) : t("tl.runningCommand");
        if (failed(entry) && name) return t("tl.failedProgram", { program: name });
        return command.split("\n")[0];
      }
      break;
    }
    case "read":
      if (path) return t("tl.readPath", { path });
      return t("tl.readFile");
    case "edit":
      if (path) return failed(entry) ? t("tl.failedEdit", { path }) : t(live ? "tl.editing" : "tl.edited", { path });
      break;
    case "code-search": {
      if (entry.tool === "ToolSearch") {
        const names = str(input.query)
          .replace(/^select:/, "")
          .split(",")
          .map((n) => toolName(n.trim()))
          .filter(Boolean);
        if (names.length) return t("tl.loadedTools", { names: names.join(", ") });
        break;
      }
      const query = str(input.pattern);
      const where = relative(str(input.path) || str(input.glob), chat);
      const target = where === "." || where === "./" ? "" : where;
      if (query) return target ? t("tl.searchedIn", { query, target }) : t("tl.searched", { query });
      break;
    }
    case "file-search": {
      const query = str(input.pattern) || relative(str(input.path), chat);
      if (query) return t("tl.searchedFiles", { query });
      break;
    }
    case "search": {
      const query = str(input.query) || str(input.url);
      return query || t("tl.webSearch");
    }
    case "agent":
      return str(input.description) || toolName(entry.tool);
    case "todo":
      return t("tl.todos");
  }
  if (entry.tool === "Skill" && str(input.skill)) return t("tl.skill", { name: str(input.skill) });
  const subject = subjectOf(input);
  return subject ? `${toolName(entry.tool)} ${subject}` : toolName(entry.tool);
}

// thoughtLine is a thought on one line, without the marks of its markdown.
export function thoughtLine(text: string): string {
  return text
    .replace(/[*_`#>]+/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

const priority = (a: Action) => (a === "command" || a === "edit" || a === "agent" ? 0 : a === "other" || a === "todo" ? 2 : 1);

function actionLabel(a: Action, entries: ToolItem[], chat: string): string {
  const files = (list: ToolItem[]) => new Set(list.map((e) => relative(pathOf(e), chat) || e.key)).size;
  switch (a) {
    case "read":
      return tn("tl.read", files(entries));
    case "edit":
      return tn("tl.changed", files(entries));
    case "command":
      return tn("tl.ran", entries.length);
    case "search":
      return tn("tl.web", entries.length);
    case "file-search":
      return tn("tl.files", entries.length);
    case "code-search":
      return tn("tl.code", entries.length);
    case "agent":
      return tn("tl.agents", entries.length);
    default:
      return tn("tl.tools", entries.length);
  }
}

function join(labels: string[]): string {
  const said = labels.map((l, i) => (i === 0 ? l : l.charAt(0).toLowerCase() + l.slice(1)));
  if (said.length <= 1) return said[0] || "";
  if (said.length === 2) return t("tl.and", { first: said[0], second: said[1] });
  return t("tl.list", { rest: said.slice(0, -1).join(", "), last: said.at(-1)! });
}

// summary sums up a group of steps as T3 Code does: the two that matter most, and how many other things it did.
// GroupKind is what a group of steps did, for its icon: one kind of action, or a mix of them.
export type GroupKind = Action | "mixed";

export function summary(entries: Entry[], chat: string): { summary: string; action: GroupKind } {
  const tools = entries.filter((e): e is ToolItem => e.type === "tool");
  if (!tools.length) return { summary: entries.length === 1 ? t("tl.thought") : t("tl.thoughtMany", { n: entries.length }), action: "reasoning" };
  const groups = new Map<Action, ToolItem[]>();
  for (const e of tools) {
    const a = action(e) === "todo" ? "other" : action(e);
    groups.set(a, [...(groups.get(a) || []), e]);
  }
  const all = [...groups].map(([a, list], index) => ({ a, list, index, priority: priority(a) }));
  const chosen = [...all]
    .sort((x, y) => x.priority - y.priority || x.index - y.index)
    .slice(0, 2)
    .sort((x, y) => x.index - y.index);
  const labels = chosen.map((g) => actionLabel(g.a, g.list, chat));
  const rest = tools.length - chosen.reduce((n, g) => n + g.list.length, 0);
  if (rest > 0) labels.push(tn("tl.other", rest));
  return { summary: join(labels), action: groups.size === 1 ? chosen[0].a : "mixed" };
}

export interface TurnView {
  chat: string;
  // live says the turn goes on now, and waits that it waits for the user.
  live: boolean;
  waits: boolean;
  groups: ReadonlySet<string>;
  // open says the user unfolded the turn that ended.
  open: boolean;
}

// turnRows are the rows of a turn of the agent's, as T3 Code draws one.
export function turnRows(turn: Turn, view: TurnView): TimelineRow[] {
  const hidden = repeated(turn.items);
  const items = turn.items.filter((i) => !(i.type === "tool" && hidden.has(i.key)));
  const rows: TimelineRow[] = [];
  const live = view.live;
  if (live) rows.push({ kind: "working", id: "working:" + turn.key, since: turn.at });

  // A turn that ended folds what it did behind a line that says how long it took, and keeps in sight its last
  // message and what the user has to see: kamar's cards, the answers to its questions and its notices.
  const terminal = live ? undefined : items.findLast((i) => i.type === "text");
  const folds = !live && items.some((i) => i !== terminal && (isWork(i) || i.type === "text"));
  if (folds) {
    const time = turn.seconds ? formatDuration(turn.seconds * 1000) : "";
    const stopped = turn.stop === "cancelled" || items.some((i) => i.type === "notice" && i.code === "interrupted");
    const label = stopped ? (time ? t("tl.stoppedAfter", { time }) : t("tl.stopped")) : time ? t("tl.workedFor", { time }) : t("tl.worked");
    rows.push({ kind: "turn-fold", id: "fold:" + turn.key, label, expanded: view.open, at: turn.at });
  }
  const shown = folds && !view.open ? items.filter((i) => i === terminal || !(isWork(i) || i.type === "text")) : items;

  let group: Entry[] = [];
  const flush = () => {
    if (!group.length) return;
    const entries = group;
    group = [];
    const groupId = "g" + entries[0].key;
    const expanded = view.groups.has(groupId);
    const active = live ? entries.filter((e) => (e.type === "tool" ? e.open : e.live)) : [];
    if (active.length) {
      rows.push({ kind: "work-live", id: "live:" + groupId, groupId, entry: active.at(-1)!, expanded });
      if (expanded) rows.push({ kind: "work", id: "work:" + groupId, entries, expandedGroup: true });
    } else if (entries.length === 1 && entries[0].type === "tool") {
      rows.push({ kind: "work", id: "work:" + groupId, entries, expandedGroup: false });
    } else {
      const sum = summary(entries, view.chat);
      const lastTool = entries.findLast((e) => e.type === "tool");
      rows.push({
        kind: "work-toggle",
        id: "toggle:" + groupId,
        groupId,
        summary: sum.summary,
        action: sum.action,
        expanded,
        failed: !!lastTool && failed(lastTool),
        at: entries[0].type === "tool" ? entries[0].at : undefined,
      });
      if (expanded) rows.push({ kind: "work", id: "work:" + groupId, entries, expandedGroup: true });
    }
  };

  for (const item of shown) {
    if (isWork(item)) {
      group.push(item as Entry);
      continue;
    }
    flush();
    switch (item.type) {
      case "text":
        rows.push({ kind: "assistant", id: "text:" + item.key, text: item.text, streaming: !!item.live });
        break;
      case "notice":
        rows.push({ kind: "notice", id: "notice:" + item.key, item });
        break;
      case "tool":
        if (item.tool === askTool) {
          if (item.answered) rows.push({ kind: "answered", id: "answered:" + item.key, item });
        } else rows.push({ kind: "card", id: "card:" + item.key, item, live });
        break;
    }
  }
  flush();

  if (live) {
    const last = items.at(-1);
    const moving = rows.some((r) => r.kind === "work-live") || (last?.type === "text" && last.live);
    if (!view.waits && !moving) rows.push({ kind: "thinking", id: "thinking:" + turn.key });
  } else {
    if (turn.stop === "failed" || (turn.stop && !["end_turn", "cancelled"].includes(turn.stop)))
      rows.push({ kind: "stop", id: "stop:" + turn.key, stop: turn.stop, error: turn.error });
    if (turn.changed) rows.push({ kind: "changes", id: "changes:" + turn.key, changed: turn.changed });
    const said = terminal?.type === "text" ? terminal.text : "";
    const meta: Meta = { text: said, seq: lastSeq(turn.items), cost: turn.cost, tokens: turn.tokens, at: turn.ended };
    const last = rows.at(-1);
    if (last?.kind === "assistant" && last.id === "text:" + terminal?.key) last.meta = meta;
    else if (said || turn.cost || turn.tokens) rows.push({ kind: "assistant-meta", id: "meta:" + turn.key, meta });
  }

  return rows.map((row, i) => (isWorkLog(row) && isWorkLog(rows[i + 1]) ? ({ ...row, continues: true } as TimelineRow) : row));
}
