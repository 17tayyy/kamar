// What the right panel of a conversation shows: what a turn or the whole conversation changed, or a task or a pull
// request of kamar.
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
export function commentText(path: string, line: number, side: "additions" | "deletions", comment: string): string {
  const where = side === "deletions" ? `${path}:${line} (removed line)` : `${path}:${line}`;
  return `\`${where}\`\n\n${comment.trim()}`;
}

// lastTurn is the seq of the latest event that says what a turn changed, or 0 when no turn changed anything.
export function lastTurn(events: { kind: string; seq?: number }[]): number {
  for (let i = events.length - 1; i >= 0; i--) if (events[i].kind === "files_changed" && events[i].seq) return events[i].seq!;
  return 0;
}
