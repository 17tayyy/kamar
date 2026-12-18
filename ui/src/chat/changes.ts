import { splitMentions } from "./mention";

// What the right panel of a conversation shows: what a turn or the whole conversation changed, or a task or a pull
// request of kamar. A turn's seq is that of its files_changed event, or 0 for the latest turn that changed files, which
// goes on to each new one.
export type PanelSource =
  { kind: "turn"; chat: string; seq: number } | { kind: "chat"; chat: string } | { kind: "task"; id: string } | { kind: "pull"; repo: string; number: number };

export interface FileChange {
  path: string;
  previous?: string;
  status: string;
  additions: number;
  deletions: number;
  patch?: string;
}

export interface ChangesReply {
  files?: FileChange[];
  additions?: number;
  deletions?: number;
  more?: number;
  unread?: boolean;
  // fold_lines is how many lines a file's diff may have before it comes folded, 0 for no limit.
  fold_lines?: number;
  // generated are the globs of the files that come folded, such as lockfiles.
  generated?: string[];
}

// changesPath is where the API gives the changes of what the panel shows.
export function changesPath(s: PanelSource): string {
  switch (s.kind) {
    case "turn":
      return `/chats/${s.chat}/changes/${s.seq}`;
    case "chat":
      return `/chats/${s.chat}/changes`;
    case "task":
      return `/tasks/${encodeURIComponent(s.id)}/changes`;
    case "pull":
      return `/pulls/${s.repo}/${s.number}/changes`;
  }
}

// fullPatch is a file's diff with the header the diff view reads its name from, which a pull request's patch lacks.
export function fullPatch(f: FileChange): string {
  const patch = f.patch || "";
  if (patch.startsWith("diff ") || patch.startsWith("--- ")) return patch;
  const from = f.status === "added" ? "/dev/null" : "a/" + (f.previous || f.path);
  const to = f.status === "deleted" || f.status === "removed" ? "/dev/null" : "b/" + f.path;
  return `--- ${from}\n+++ ${to}\n${patch.endsWith("\n") ? patch : patch + "\n"}`;
}

// commentText is the message a comment on a line of a diff sends to the conversation, with the line as it reads in the
// diff. It says which turn when the panel shows one before the latest, whose lines may have moved since, and which task
// or pull request, as their files are not those of the conversation.
export function commentText(
  path: string,
  line: number,
  side: "additions" | "deletions",
  comment: string,
  about: { source?: PanelSource; turn?: number; code?: string } = {},
): string {
  let where = side === "deletions" ? `${path}:${line} (removed line)` : `${path}:${line}`;
  if (about.turn) where += `, as turn ${about.turn} of this conversation left it`;
  if (about.source?.kind === "task") where += `, in kamar's task ${about.source.id}`;
  if (about.source?.kind === "pull") where += `, in the pull request ${about.source.repo}#${about.source.number}`;
  const code = about.code?.trim() ? `\n> ${about.code}` : "";
  return `${where}${code}\n\n${comment.trim()}`;
}

// lineText is the text of a line of a diff, by its number in the new file, or in the old one for a removed line.
export function lineText(patch: string, line: number, side: "additions" | "deletions"): string | undefined {
  let old = 0;
  let now = 0;
  for (const l of patch.split("\n")) {
    const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)/.exec(l);
    if (hunk) {
      old = Number(hunk[1]);
      now = Number(hunk[2]);
      continue;
    }
    if (!old && !now) continue;
    const mark = l[0];
    if (mark === "+") {
      if (side === "additions" && now === line) return l.slice(1);
      now++;
    } else if (mark === "-") {
      if (side === "deletions" && old === line) return l.slice(1);
      old++;
    } else if (mark === " ") {
      if ((side === "additions" ? now : old) === line) return l.slice(1);
      old++;
      now++;
    }
  }
  return undefined;
}

// ChangedTurn is a turn of the conversation that changed files: the seq of its files_changed event, its number among
// the conversation's turns, how many files it changed, when, and what the user said to start it, which a turn the
// agent started by itself has not.
export interface ChangedTurn {
  seq: number;
  n: number;
  files: number;
  at: string;
  said?: string;
}

type Said = { kind: string; seq?: number; at?: string; text?: string; changes?: { files?: unknown[]; more?: number } };

// changedTurns are the turns that changed files, the latest first.
export function changedTurns(events: Said[]): ChangedTurn[] {
  const out: ChangedTurn[] = [];
  let ended = 0;
  let said = "";
  for (const e of events) {
    if (e.kind === "turn_end") {
      ended++;
      said = "";
    }
    if (e.kind === "user")
      said = splitMentions(e.text || "")
        .text.trim()
        .split("\n")[0];
    if (e.kind === "files_changed" && e.seq) {
      const turn: ChangedTurn = { seq: e.seq, n: ended + 1, files: (e.changes?.files?.length || 0) + (e.changes?.more || 0), at: e.at || "" };
      if (said) turn.said = said;
      out.push(turn);
    }
  }
  return out.reverse();
}

// foldedAtFirst says whether a file's diff comes folded: a generated file, or one longer than fold lines.
export function foldedAtFirst(f: FileChange, generated: (path: string) => boolean, fold: number): "generated" | "long" | "" {
  if (generated(f.path)) return "generated";
  if (fold > 0 && (f.patch || "").split("\n").length > fold) return "long";
  return "";
}
