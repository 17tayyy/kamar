// What a call to one of kamar's own tools shows as a card in the thread, instead of a line that opens to its JSON.

export interface Waiting {
  id: string;
  state: string;
  repo: string;
  task: string;
}

export type Card =
  | { type: "task"; id: string }
  | { type: "pull"; pull: string }
  | { type: "waiting"; tasks: Waiting[] }
  | { type: "view"; view: string; id: string; place: "panel" | "main"; title?: string }
  | { type: "visual"; html: string; title?: string }
  | { type: "chapter"; title: string }
  // opens says the browser shows the file beside the thread, as the server says; otherwise it only downloads.
  | { type: "file"; file: string; name: string; mime: string; size: number; opens: boolean; title?: string };

const taskTools = new Set(["get_task", "add_task", "start_task", "answer_task", "set_machine", "follow"]);
const pullTools = new Set(["get_pull", "answer_pull_decision"]);

// kamarTool is the name of one of kamar's tools a call is to, or "" when it is another's.
export function kamarTool(tool: string): string {
  const m = /^mcp__(?:plugin_[^_]+_)?kamar__(.+)$/.exec(tool);
  return m ? m[1] : "";
}

function parsed(result: string | undefined): Record<string, unknown> {
  if (!result) return {};
  try {
    const v = JSON.parse(result);
    return v && typeof v === "object" && !Array.isArray(v) ? v : {};
  } catch {
    return {};
  }
}

const text = (v: unknown) => (typeof v === "string" ? v.trim() : "");

// cardOf is the card of a call, or null when it shows none: not one of kamar's, failed, or without what the card needs.
export function cardOf(tool: string, input: Record<string, unknown>, result?: string, failed?: boolean): Card | null {
  const name = kamarTool(tool);
  if (!name || failed) return null;
  if (name === "show") {
    const title = text(input.title) || undefined;
    if (text(input.html)) return { type: "visual", html: input.html as string, title };
    const view = text(input.view);
    const id = text(input.id);
    if (!view || !id) return null;
    return { type: "view", view, id, place: input.place === "main" ? "main" : "panel", title };
  }
  if (name === "chapter") {
    const title = text(input.title);
    return title ? { type: "chapter", title } : null;
  }
  if (name === "show_file") {
    const out = parsed(result);
    if (!text(out.file)) return null;
    return {
      type: "file",
      file: text(out.file),
      name: text(out.name),
      mime: text(out.type),
      size: Number(out.size) || 0,
      opens: out.opens === true,
      title: text(out.title) || undefined,
    };
  }
  if (result === undefined) return null;
  const out = parsed(result);
  if (taskTools.has(name)) {
    const id = text(out.id) || text(input.id) || text(input.task_id);
    return id && !id.includes(" ") ? { type: "task", id } : null;
  }
  if (pullTools.has(name)) {
    const pull = text(out.pull) || (text(input.repo) && input.number ? `${text(input.repo)}#${input.number}` : "");
    return pull.includes("#") ? { type: "pull", pull } : null;
  }
  if (name === "status" && Array.isArray(out.waiting_for_user)) {
    const tasks = (out.waiting_for_user as Waiting[]).filter((w) => w && typeof w.id === "string");
    return { type: "waiting", tasks };
  }
  return null;
}

const sectionPaths: Record<string, string> = {
  now: "/",
  tasks: "/tasks",
  pulls: "/pulls",
  schedules: "/schedules",
  guards: "/guards",
  settings: "/settings",
};

// viewPath is where in the app a view of show is.
export function viewPath(view: string, id: string): string {
  switch (view) {
    case "task":
      return "/tasks/" + encodeURIComponent(id);
    case "diff":
      return "/tasks/" + encodeURIComponent(id) + "?tab=changes";
    case "pull":
      return "/pulls/" + id.replace("#", "/");
    default:
      return sectionPaths[id] ?? "/";
  }
}

// visualDoc is the document a visual is drawn in: no script of it runs, and nothing it links loads.
export function visualDoc(html: string): string {
  const policy = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:">`;
  const base = `<style>:root{color-scheme:light dark;font:14px/1.5 system-ui,sans-serif}body{margin:12px}</style>`;
  if (/<head[\s>]/i.test(html)) return html.replace(/<head[^>]*>/i, (h) => h + policy);
  if (/<html[\s>]/i.test(html)) return policy + html;
  return `<!doctype html><html><head>${policy}${base}</head><body>${html}</body></html>`;
}

// KamarNotice is what kamar told the conversation of a task it follows, in the message that wakes its agent.
export interface KamarNotice {
  task: string;
  kind: string;
  text: string;
}

// noticeOf is the notice of kamar's a message of the user's row is, or null when the user wrote it.
export function noticeOf(text: string): KamarNotice | null {
  const m = /^<kamar-notice task="([^"]*)" kind="([^"]*)">\n([\s\S]*?)\n<\/kamar-notice>/.exec(text);
  return m ? { task: m[1], kind: m[2], text: m[3] } : null;
}

// PageCommentSaid is a comment of the user's on a page the conversation's agent published, as kamar passes it on.
export interface PageCommentSaid {
  page: string;
  version: number;
  spot: string;
  title: string;
  text: string;
}

const quoted = '"((?:[^"\\\\]|\\\\.)*)"';
const pageComment = new RegExp(
  `^<kamar-page-comment page=${quoted} version="(\\d+)"(?: spot=${quoted})?>\\nThe user commented on version \\d+ of the page ${quoted}, [^\\n]*:\\n([\\s\\S]*?)\\n<\\/kamar-page-comment>`,
);

const unquote = (s: string) => s.replace(/\\(.)/g, "$1");

// pageCommentOf is the comment on a page a message of the user's row carries, or null when it is not one.
export function pageCommentOf(text: string): PageCommentSaid | null {
  const m = pageComment.exec(text);
  return m ? { page: unquote(m[1]), version: Number(m[2]), spot: unquote(m[3] || ""), title: unquote(m[4]), text: m[5] } : null;
}

// cardSubject is what a card shows the live state of, a task or a pull request, or "" for one of something else.
function cardSubject(card: Card | null): string {
  if (!card) return "";
  if (card.type === "task") return "task:" + card.id;
  if (card.type === "pull") return "pull:" + card.pull;
  if (card.type === "view" && card.place === "panel" && (card.view === "task" || card.view === "pull")) return card.view + ":" + card.id;
  return "";
}

interface Called {
  type: string;
  key: string;
  tool?: string;
  input?: Record<string, unknown>;
  result?: string;
  failed?: boolean;
}

// repeated are the keys of the calls whose card shows the same task or pull request as a later one of the same turn:
// the latest is enough, as each shows its live state.
export function repeated(items: Called[]): Set<string> {
  const seen = new Set<string>();
  const out = new Set<string>();
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i];
    if (it.type !== "tool" || !it.tool) continue;
    const subject = cardSubject(cardOf(it.tool, it.input || {}, it.result, it.failed));
    if (!subject) continue;
    if (seen.has(subject)) out.add(it.key);
    seen.add(subject);
  }
  return out;
}
