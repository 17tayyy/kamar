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

// commentText is the message a comment on a line of a diff sends to the conversation.
// When the panel shows a task or a pull request, it says which, as its files are not those of the conversation.
export function commentText(path: string, line: number, side: "additions" | "deletions", comment: string, source?: PanelSource): string {
  let where = side === "deletions" ? `${path}:${line} (removed line)` : `${path}:${line}`;
  if (source?.kind === "task") where += `, in kamar's task ${source.id}`;
  if (source?.kind === "pull") where += `, in the pull request ${source.repo}#${source.number}`;
  return `${where}\n\n${comment.trim()}`;
}

// ChangedTurn is a turn of the conversation that changed files: the seq of its files_changed event, its number among
// the conversation's turns, and how many files it changed.
export interface ChangedTurn {
  seq: number;
  n: number;
  files: number;
  at: string;
}

type Said = { kind: string; seq?: number; at?: string; changes?: { files?: unknown[]; more?: number } };

// changedTurns are the turns that changed files, the latest first.
export function changedTurns(events: Said[]): ChangedTurn[] {
  const out: ChangedTurn[] = [];
  let ended = 0;
  for (const e of events) {
    if (e.kind === "turn_end") ended++;
    if (e.kind === "files_changed" && e.seq) out.push({ seq: e.seq, n: ended + 1, files: (e.changes?.files?.length || 0) + (e.changes?.more || 0), at: e.at || "" });
  }
  return out.reverse();
}

// foldedAtFirst says whether a file's diff comes folded: a generated file, or one longer than fold lines.
export function foldedAtFirst(f: FileChange, generated: (path: string) => boolean, fold: number): "generated" | "long" | "" {
  if (generated(f.path)) return "generated";
  if (fold > 0 && (f.patch || "").split("\n").length > fold) return "long";
  return "";
}
