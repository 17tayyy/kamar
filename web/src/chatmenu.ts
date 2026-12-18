import { toolKind, type ClaudeChat } from "./chat.ts";

// What a right click, or a long press, offers on a conversation of the list, a message and a tool's card.

export type ChatAction = "open-tab" | "rename" | "pin" | "unpin" | "copy-resume" | "copy-link" | "archive" | "unarchive" | "close";

// chatActions are what a conversation of the list can do, in the order the menu shows them, with "-" between groups.
export function chatActions(c: ClaudeChat): (ChatAction | "-")[] {
  const out: (ChatAction | "-")[] = ["open-tab", "rename", c.pinned ? "unpin" : "pin", "-"];
  if (c.session) out.push("copy-resume");
  out.push("copy-link", "-", c.archived ? "unarchive" : "archive");
  if (c.state !== "closed") out.push("close");
  return out;
}

// closeAsks says whether closing the conversation stops Claude in the middle of something, which the user confirms.
export function closeAsks(c: ClaudeChat): boolean {
  return c.state === "answering" || c.state === "waiting";
}

// resumeCommand goes on with the conversation in a terminal of its computer, with the Claude Code configuration its
// session is in.
export function resumeCommand(c: ClaudeChat): string {
  if (!c.session) return "";
  const dir = c.claude_config;
  const named = dir ? `CLAUDE_CONFIG_DIR=${/^[\w@%+:,./-]+$/.test(dir) ? dir : `'${dir.replaceAll("'", `'\\''`)}'`} ` : "";
  return `${named}claude --resume ${c.session}`;
}

// toolsOf is the tool each conversation of the lists given uses now, as the lists bring it: those of the list and of
// the archived ones, which may still run.
export function toolsOf(...lists: (ClaudeChat[] | undefined)[]): Record<string, string> {
  return Object.fromEntries(
    lists
      .flatMap((l) => l || [])
      .filter((c) => c.tool)
      .map((c) => [c.id, c.tool!]),
  );
}

// byPlace splits the list into the pinned conversations and the rest, each in the order it came.
export function byPlace(chats: ClaudeChat[]): { pinned: ClaudeChat[]; rest: ClaudeChat[] } {
  return { pinned: chats.filter((c) => c.pinned), rest: chats.filter((c) => !c.pinned) };
}

export type ToolCopy = "command" | "output" | "path" | "url" | "pattern" | "input";

// toolCopies are what can be copied of a call to a tool, by what it is: a command and what it printed, the file it
// read or changed, the page it fetched, what it searched for, or else what it was given.
export function toolCopies(name: string, args: Record<string, unknown>, output: string): { what: ToolCopy; text: string }[] {
  const out: { what: ToolCopy; text: string }[] = [];
  const add = (what: ToolCopy, v: unknown) => {
    if (typeof v === "string" && v.trim()) out.push({ what, text: v });
  };
  const kind = toolKind(name);
  switch (kind) {
    case "command":
      add("command", args.command);
      break;
    case "read":
    case "edit":
      add("path", args.file_path ?? args.notebook_path ?? args.path);
      break;
    case "search":
      add("pattern", args.pattern);
      add("path", args.path);
      break;
    case "web":
      add("url", args.url);
      add("pattern", args.query);
      break;
    default:
      if (Object.keys(args).length > 0) add("input", JSON.stringify(args, null, 2));
  }
  if (kind !== "edit") add("output", output);
  return out;
}

// plainText is what a message written in Markdown reads as, without its marks: what the user sees on the page.
export function plainText(md: string): string {
  const out: string[] = [];
  let fence = false;
  for (const line of md.split("\n")) {
    if (/^\s*(```|~~~)/.test(line)) {
      fence = !fence;
      continue;
    }
    if (fence) {
      out.push(line);
      continue;
    }
    if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(line)) continue;
    if (/^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$/.test(line)) continue;
    let l = line
      .replace(/^(\s*)#{1,6}\s+/, "$1")
      .replace(/^(\s*)>\s?/, "$1")
      .replace(/^(\s*)[-*+]\s+\[([ xX])\]\s+/, "$1")
      .replace(/^(\s*)[*+]\s+/, "$1- ");
    if (/^\s*\|.*\|\s*$/.test(l))
      l = l
        .trim()
        .slice(1, -1)
        .split("|")
        .map((c) => c.trim())
        .join("\t");
    l = l
      .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
      .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
      .replace(/`([^`]+)`/g, "$1")
      .replace(/(\*\*|__)(?=\S)(.+?)(?<=\S)\1/g, "$2")
      .replace(/(^|[^\w*])\*(?=\S)(.+?)(?<=\S)\*(?!\*)/g, "$1$2")
      .replace(/(^|\W)_(?=\S)(.+?)(?<=\S)_(?!\w)/g, "$1$2")
      .replace(/~~(?=\S)(.+?)(?<=\S)~~/g, "$1");
    out.push(l);
  }
  return out
    .join("\n")
    .replace(/\n{3,}/g, "\n\n")
    .trim();
}
