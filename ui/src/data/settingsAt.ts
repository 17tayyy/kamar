// Where the settings of the new app open: a window over the page the user is at, whose address has settings=<section>.
// Nothing here touches the page, so that the router can use it.

export type Section = "general" | "notices" | "devices" | "projects" | "agents" | "auto" | "accounts" | "computers" | "connections";

// here are the sections the window has. The others are still in their page of before.
export const here = ["general", "projects", "agents", "auto"] as const;
export type Here = (typeof here)[number];
export const isHere = (section: string): section is Here => (here as readonly string[]).includes(section);

export const elsewhere: Record<Exclude<Section, Here>, string> = {
  notices: "/settings/notifications",
  devices: "/settings/devices",
  accounts: "/settings/computers",
  computers: "/settings/computers",
  connections: "/settings/github",
};

// whole is the window with no section chosen: the list of them on a phone, and General on a computer.
export const whole = "all";

// The pages of before whose settings are in the window.
const pages: Record<string, Here> = {
  language: "general",
  appearance: "general",
  server: "general",
  app: "general",
  chat: "general",
  inbox: "general",
  factory: "auto",
  agents: "agents",
  secrets: "projects",
  repos: "projects",
  projects: "projects",
  automerge: "projects",
};

// Which section of the window a setting is in, by its row: kamar's catalog says it too, and a test holds them together.
const rows: [Here, RegExp][] = [
  ["general", /^(strange-(language|zone)|update-.+|chat-(?!claude_config$).+|inbox_review-.+|fold_lines|generated|live_changes-.+)$/],
  ["agents", /^(rounds|pull_decisions-.+|learn|learn_notes|review_notes|brain-.+|librarian-.+|prompt_notes-.+|note_use-.+|strange-model|(linear|github)-plan|agents-.+)$/],
  ["auto", /^(autostart-(on|manual|linear|github)|ci_fix|brief_wait|briefs_per_day)$/],
];
export const sectionOfRow = (row: string) => rows.find(([, has]) => has.test(row))?.[0];

const parts = (address: string) => {
  const [, page, search = "", hash = ""] = /^([^?#]*)(?:\?([^#]*))?(#.*)?$/.exec(address) || ["", address];
  return { page, search, hash };
};

// Inside is what is open in the section of the projects: one of them, and one of its repositories when it is asked for. An
// address of before says only the repository.
export interface Inside {
  project?: string;
  repo?: string;
}

const own = /^settings(-project|-repo)?=/;

// insideOf is what an address has open in the section of the projects.
export function insideOf(address: string): Inside {
  const q = new URLSearchParams(parts(address).search);
  return { project: q.get("settings-project") || undefined, repo: q.get("settings-repo") || undefined };
}

// withoutSettings is the address of the page behind the window.
export function withoutSettings(address: string): string {
  const { page, search, hash } = parts(address);
  const all = search.split("&");
  if (!all.some((p) => p.startsWith("settings="))) return address;
  const kept = all.filter((p) => p && !own.test(p)).join("&");
  return page + (kept && "?" + kept) + (hash.startsWith("#opt-") ? "" : hash);
}

// settingsOver is the window over the page of an address, at a section and, when it is given, at the row of a setting, of the
// project and the repository inside.
export function settingsOver(address: string, section: string, row = "", { project, repo }: Inside = {}): string {
  const { page, search } = parts(withoutSettings(address));
  const inside = (project ? "&settings-project=" + encodeURIComponent(project) : "") + (repo ? "&settings-repo=" + encodeURIComponent(repo) : "");
  return `${page}?${search && search + "&"}settings=${section}${inside}${row && "#opt-" + row}`;
}

function plain(part: string): string {
  try {
    return decodeURIComponent(part);
  } catch {
    return part;
  }
}

// tabRow is the row where what a tab of the page of a repository had begins, when it is not at the top.
const tabRow: Record<string, string> = { secrets: "keys", agents: "setup", deploy: "sections" };

// settingsMoved is where an address of the settings of before opens in the new app: the window over the board, when it has
// what the address opens. A setting has its section, whatever page it was on.
export function settingsMoved(address: string): string | undefined {
  const { page, search, hash } = parts(address);
  const [, of, tab = ""] = /^\/settings\/repos\/([^/]+)(?:\/([^/]*))?\/?$/.exec(page) || [];
  if (of && !/(^|&)settings=/.test(search)) return settingsOver("/", "projects", tabRow[tab] ?? "", { repo: plain(of) });
  const [, name = ""] = /^\/settings(?:\/([^/]+))?\/?$/.exec(page) || ["", undefined];
  // The window is already open over one of the pages that are left.
  if (/(^|&)settings=/.test(search)) return undefined;
  if (!name && !/^\/settings\/?$/.test(page)) return undefined;
  if (hash.startsWith("#opt-")) {
    const row = hash.slice("#opt-".length);
    const section = sectionOfRow(row);
    return section && settingsOver("/", section, row);
  }
  if (!name) return settingsOver("/", whole);
  // How each agent does is still in the page of before.
  if (name === "agents" && /(^|&)(view|agent)=/.test(search)) return undefined;
  const asked = new URLSearchParams(search);
  const repo = name === "secrets" ? asked.get("repo") : name === "repos" ? asked.get("open") : "";
  if (repo) return settingsOver("/", "projects", name === "secrets" ? "keys" : "", { repo });
  return pages[name] && settingsOver("/", pages[name]);
}

// agentsWeek is the page of before with how each agent does this week.
export const agentsWeek = "/settings/agents?view=week";
