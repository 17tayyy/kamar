// A mention is something of kamar's the user points Claude at from the box with @: a task, a pull request, a release
// or a note of the brain. It reaches Claude as a reference, with the tool of kamar's that reads it and its path, in a
// block after the message, which the thread shows as a chip.

export type MentionKind = "task" | "pull" | "release" | "note";

// id is the task's id, owner/name#number for a pull request, owner/name@tag for a release, and the note's path.
export interface Mention {
  kind: MentionKind;
  id: string;
  title: string;
}

const open = "<kamar-mentions>";
const close = "</kamar-mentions>";
const intro = "The user points at these in kamar; read each with kamar's tool named, or at its path:";

const kinds: MentionKind[] = ["task", "pull", "release", "note"];

// mentionRef is how Claude reads a mention: kamar's tool with its arguments, its path in kamar's API or the brain,
// and where the app shows it.
export function mentionRef(m: Mention): {
  tool: string;
  args: Record<string, string | number>;
  path: string;
  link: string;
} {
  switch (m.kind) {
    case "task":
      return {
        tool: "get_task",
        args: { id: m.id },
        path: "/api/tasks/" + m.id,
        link: "/tasks/" + m.id,
      };
    case "pull": {
      const [repo, n] = m.id.split("#");
      return {
        tool: "get_pull",
        args: { repo, number: Number(n) },
        path: `/api/pulls/${repo}/${n}`,
        link: `/pulls/${repo}/${n}`,
      };
    }
    case "release": {
      const at = m.id.indexOf("@");
      const repo = m.id.slice(0, at);
      const tag = m.id.slice(at + 1);
      return {
        tool: "list_releases",
        args: { repo },
        path: `/api/releases/${repo}/${encodeURIComponent(tag)}`,
        link: `/releases/${repo}/${encodeURIComponent(tag)}`,
      };
    }
    case "note":
      return {
        tool: "read_note",
        args: { note: m.id },
        path: m.id,
        link: "/memory?note=" + encodeURIComponent(m.id),
      };
  }
}

// mentionLine is a mention as Claude reads it, one line of the block.
export function mentionLine(m: Mention): string {
  const r = mentionRef(m);
  const where = m.kind === "note" ? "the note " + r.path : "GET " + r.path;
  return `- ${m.kind} ${JSON.stringify(m.id)} ${JSON.stringify(m.title)}: ${r.tool} ${JSON.stringify(r.args)} · ${where}`;
}

// withMentions is the text sent to Claude: the user's text, and after it the block of what they mention, each once.
export function withMentions(text: string, mentions: Mention[]): string {
  const seen = new Set<string>();
  const lines = mentions.filter((m) => !seen.has(m.kind + m.id) && seen.add(m.kind + m.id)).map(mentionLine);
  if (lines.length === 0) return text;
  return (text.trim() ? text.replace(/\s+$/, "") + "\n\n" : "") + [open, intro, ...lines, close].join("\n");
}

const line = /^- (task|pull|release|note) ("(?:[^"\\]|\\.)*") ("(?:[^"\\]|\\.)*")/;

// splitMentions takes the block of mentions off the end of a message, as the thread shows it: the text the user
// wrote, and what they mentioned.
export function splitMentions(text: string): {
  text: string;
  mentions: Mention[];
} {
  const end = text.trimEnd();
  if (!end.endsWith(close)) return { text, mentions: [] };
  const start = end.lastIndexOf(open);
  if (start < 0) return { text, mentions: [] };
  const mentions: Mention[] = [];
  for (const l of end.slice(start + open.length, end.length - close.length).split("\n")) {
    const m = line.exec(l.trim());
    if (!m || !kinds.includes(m[1] as MentionKind)) continue;
    try {
      mentions.push({
        kind: m[1] as MentionKind,
        id: JSON.parse(m[2]),
        title: JSON.parse(m[3]),
      });
    } catch {
      continue;
    }
  }
  if (mentions.length === 0) return { text, mentions: [] };
  return { text: end.slice(0, start).trimEnd(), mentions };
}

// mentionQuery is the mention being written where the caret is: from an @ at the start of the text or after a space,
// up to the caret, on one line; null when there is none.
export function mentionQuery(text: string, caret: number): { start: number; query: string } | null {
  const before = text.slice(0, caret);
  const at = before.lastIndexOf("@");
  if (at < 0) return null;
  if (at > 0 && !/\s/.test(before[at - 1])) return null;
  const query = before.slice(at + 1);
  if (query.length > 48 || /[\n@]/.test(query) || /\s\s/.test(query) || /^\s/.test(query)) return null;
  return { start: at, query };
}

// pickMention puts the mention chosen in place of what was written for it, as a short @name, and says where the caret
// goes after it.
export function pickMention(text: string, q: { start: number; query: string }, m: Mention): { text: string; caret: number } {
  const name = "@" + mentionName(m) + " ";
  const after = text.slice(q.start + 1 + q.query.length).replace(/^ /, "");
  return {
    text: text.slice(0, q.start) + name + after,
    caret: q.start + name.length,
  };
}

// mentionName is the short name a mention takes in the text: the pull request's number, the release's tag, the
// note's name, and a task's first words.
export function mentionName(m: Mention): string {
  switch (m.kind) {
    case "pull":
      return "#" + m.id.split("#")[1];
    case "release":
      return m.id.slice(m.id.indexOf("@") + 1);
    case "note":
      return m.id.replace(/^.*\//, "").replace(/\.md$/, "");
    case "task": {
      const words = m.title.trim().split(/\s+/).slice(0, 4).join(" ");
      return words.length > 32 ? words.slice(0, 31) + "…" : words || m.id;
    }
  }
}
