// Where the settings of the new app open: a window over the page the user is at, whose address has settings=<section>.
// Nothing here touches the page, so that the router can use it.

export type Section = "general" | "notices" | "devices" | "projects" | "agents" | "auto" | "accounts" | "computers" | "connections";

// here are the sections the window has. The others are still in their page of before.
export const here = ["general", "notices", "devices", "agents", "auto", "connections"] as const;
export type Here = (typeof here)[number];
export const isHere = (section: string): section is Here => (here as readonly string[]).includes(section);

export const elsewhere: Record<Exclude<Section, Here>, string> = {
  projects: "/settings/repos",
  accounts: "/settings/computers",
  computers: "/settings/computers",
};

// connections are what opens inside Connections, each at settings=connections/<name>.
export const connections = ["github", "linear", "errors"] as const;
export type Connection = (typeof connections)[number];

export interface Place {
  section: Here;
  inside?: Connection;
}

// placeAt is what a value of settings= opens in the window, or none when it is not in it.
export function placeAt(at: string): Place | undefined {
  const [section, inside, more] = at.split("/");
  if (!isHere(section) || more !== undefined) return undefined;
  if (inside === undefined) return { section };
  const found = section === "connections" ? connections.find((c) => c === inside) : undefined;
  return found && { section, inside: found };
}

// whole is the window with no section chosen: the list of them on a phone, and General on a computer.
export const whole = "all";

// The pages of before whose settings are in the window.
const pages: Record<string, string> = {
  language: "general",
  appearance: "general",
  server: "general",
  app: "general",
  chat: "general",
  inbox: "general",
  factory: "auto",
  agents: "agents",
  notifications: "notices",
  devices: "devices",
  github: "connections/github",
  linear: "connections/linear",
  errors: "connections/errors",
};

// Which section of the window a setting is in, by its row: kamar's catalog says it too, and a test holds them together.
const rows: [Here, RegExp][] = [
  ["general", /^(strange-(language|zone)|update-.+|chat-(?!claude_config$).+|inbox_review-.+|fold_lines|generated|live_changes-.+)$/],
  ["agents", /^(rounds|pull_decisions-.+|learn|learn_notes|review_notes|brain-.+|librarian-.+|prompt_notes-.+|note_use-.+|strange-model|(linear|github)-plan|agents-.+)$/],
  ["auto", /^(autostart-(on|manual|linear|github)|ci_fix|brief_wait|briefs_per_day)$/],
  ["notices", /^notify-.+$/],
  ["connections", /^(github_token_notice|github-.+|linear-.+|error_trackers)$/],
];
export const sectionOfRow = (row: string) => rows.find(([, has]) => has.test(row))?.[0];

// connectionOfRow is the connection a setting of Connections is inside.
export const connectionOfRow = (row: string): Connection => (row.startsWith("linear") ? "linear" : row.startsWith("error") ? "errors" : "github");

// placeOfRow is the value of settings= that has a setting.
export function placeOfRow(row: string): string | undefined {
  const section = sectionOfRow(row);
  return section === "connections" ? `connections/${connectionOfRow(row)}` : section;
}

// The switches of before went by kinds: each leads to the first of the types it is now.
const switches: Record<string, string> = {
  "notify-off": "notify-on-serious",
  "notify-off-tasks": "notify-on-question",
  "notify-off-guards": "notify-on-other_guards",
  "notify-off-proposals": "notify-on-proposals",
  "notify-off-chats": "notify-on-chats",
  "notify-off-releases": "notify-on-releases",
};

const parts = (address: string) => {
  const [, page, search = "", hash = ""] = /^([^?#]*)(?:\?([^#]*))?(#.*)?$/.exec(address) || ["", address];
  return { page, search, hash };
};

// withoutSettings is the address of the page behind the window.
export function withoutSettings(address: string): string {
  const { page, search, hash } = parts(address);
  const all = search.split("&");
  if (!all.some((p) => p.startsWith("settings="))) return address;
  const kept = all.filter((p) => p && !p.startsWith("settings=")).join("&");
  return page + (kept && "?" + kept) + (hash.startsWith("#opt-") ? "" : hash);
}

// settingsOver is the window over the page of an address, at a section and, when it is given, at the row of a setting.
export function settingsOver(address: string, section: string, row = ""): string {
  const { page, search } = parts(withoutSettings(address));
  return `${page}?${search && search + "&"}settings=${section}${row && "#opt-" + row}`;
}

// settingsMoved is where an address of the settings of before opens in the new app: the window over the board, when it has
// what the address opens. A setting has its section, whatever page it was on.
export function settingsMoved(address: string): string | undefined {
  const { page, search, hash } = parts(address);
  const [, name = ""] = /^\/settings(?:\/([^/]+))?\/?$/.exec(page) || ["", undefined];
  // The window is already open over one of the pages that are left.
  if (/(^|&)settings=/.test(search)) return undefined;
  if (!name && !/^\/settings\/?$/.test(page)) return undefined;
  if (hash.startsWith("#opt-")) {
    const old = hash.slice("#opt-".length);
    const row = switches[old] ?? old;
    const place = placeOfRow(row);
    return place && settingsOver("/", place, row);
  }
  if (!name) return settingsOver("/", whole);
  // How each agent does is still in the page of before.
  if (name === "agents" && /(^|&)(view|agent)=/.test(search)) return undefined;
  // GitHub's last step comes back here saying how it went.
  const went = /(?:^|&)(github=[a-z]+)/.exec(search)?.[1];
  return pages[name] && settingsOver(went ? "/?" + went : "/", pages[name]);
}

// agentsWeek is the page of before with how each agent does this week.
export const agentsWeek = "/settings/agents?view=week";
