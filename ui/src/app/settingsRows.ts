import { Bell, Bot, Folder, Monitor, Plug, Settings, Smartphone, User, Zap, type LucideIcon } from "lucide-react";
import { connectionOfRow, connections, placeOfRow, settingsMoved, type Connection, type Inside, type Section } from "~/data/settingsAt";
import { repoRef } from "~/data/projectSettings";
import { accountsIn, takesWork } from "~/data/computers";
import { restRows, type RestRow } from "./restRows";
import { catalogued, type Catalogued, type SettingNow, type SettingsData } from "~/data/settingsWindow";
import type { SettingText } from "~/data/work";
import { locale, t, type Key } from "~/i18n";
import { anchor, plain } from "~/work/options";

export const sectionGroups: { group: Key; sections: { id: Section; icon: LucideIcon }[] }[] = [
  {
    group: "set.you",
    sections: [
      { id: "general", icon: Settings },
      { id: "notices", icon: Bell },
      { id: "devices", icon: Smartphone },
    ],
  },
  {
    group: "set.work",
    sections: [
      { id: "projects", icon: Folder },
      { id: "agents", icon: Bot },
      { id: "auto", icon: Zap },
    ],
  },
  {
    group: "set.where",
    sections: [
      { id: "accounts", icon: User },
      { id: "computers", icon: Monitor },
      { id: "connections", icon: Plug },
    ],
  },
];
const order = sectionGroups.flatMap((g) => g.sections.map((s) => s.id));
export const sectionName = (id: Section) => t(`set.s.${id}`);
export const connectionName = (id: Connection) => t(`set.c.${id}`);

// Own are the rows that are no setting of kamar.yaml: what is of this device, and what is only read or leads elsewhere.
export type Own = "look" | "version" | "windows" | "file" | "agents-week" | "pauses" | "automatic" | "device" | "looking";

export interface Row {
  key: string;
  label: string;
  // says is its phrase, and all of what kamar says of it, for the search.
  says: string;
  all: string;
  setting?: SettingNow;
  own?: Own;
}

export interface Group {
  title?: Key;
  rows: Row[];
}

export interface Rows {
  groups: Group[];
  folded: Group[];
}

// The groups of each section, in order: a row by its key, or all those whose key starts so. A setting that is in none goes
// last, so that a new one is never lost.
const groups: Record<Catalogued, [Key | undefined, string[]][]> = {
  general: [
    [undefined, ["look", "strange.language", "strange.zone"]],
    ["set.g.app", ["version", "windows"]],
  ],
  agents: [
    ["set.g.who", ["agents.task.", "agents.reviewer.", "agents-week"]],
    ["set.g.insist", ["rounds"]],
    ["set.g.asks", ["linear.plan", "github.plan", "pull_decisions."]],
    ["set.g.learns", ["learn", "review_notes", "brain.", "librarian."]],
  ],
  auto: [
    ["set.g.start", ["autostart."]],
    ["set.g.follow", ["ci_fix"]],
    ["set.g.plan", ["pauses"]],
    ["set.g.watch", ["automatic"]],
  ],
  notices: [
    [undefined, ["device"]],
    ["set.g.now", ["notify.on."]],
    ["set.g.daily", ["notify.summary"]],
    ["set.g.quiet", ["looking"]],
  ],
  accounts: [["set.a.tasks", ["claude_config"]]],
  computers: [["set.m.new", ["machine", "autostart.fallback"]]],
  connections: [
    ["set.g.issues", ["github.label", "github.every", "linear.label", "linear.every"]],
    ["set.g.expires", ["github_token_notice"]],
  ],
};
const folds: Record<Catalogued, [Key | undefined, string[]][]> = {
  general: [
    ["set.g.changes", ["fold_lines", "generated", "live_changes."]],
    ["set.g.updates", ["update."]],
    ["set.g.chat", ["chat."]],
    ["set.g.review", ["inbox_review."]],
    ["set.g.file", ["file"]],
  ],
  agents: [
    ["set.g.models", ["agents.", "strange.model"]],
    ["set.g.notes", ["learn_notes", "brain.", "librarian.", "prompt_notes.", "note_use."]],
  ],
  auto: [["set.g.briefs", ["brief_wait", "briefs_per_day"]]],
  notices: [
    ["set.g.types", ["notify.on."]],
    ["set.g.releases", ["notify.release."]],
    ["set.g.elsewhere", ["notify.webhook.", "notify.desktop."]],
    ["set.g.contact", ["notify.contact"]],
  ],
  accounts: [["set.a.chats", ["chat.claude_config"]]],
  computers: [
    ["set.g.server", ["memory"]],
    ["set.g.fine", ["ready_every", "oom_score_adj"]],
  ],
  connections: [["set.g.address", ["github.web", "github.api"]]],
};
const own: Record<Catalogued, Own[]> = {
  general: ["look", "version", "windows"],
  agents: ["agents-week"],
  auto: ["pauses", "automatic"],
  notices: ["device", "looking"],
  accounts: [],
  computers: [],
  connections: [],
};

const spanish = locale.toLowerCase().startsWith("es");
export const wordsOf = (o: { en: SettingText; es: SettingText }) => (spanish ? o.es : o.en);

// phraseOf is the first sentence of what kamar says of a folded setting, without the limits some start with. The others
// have a phrase of their own.
export function phraseOf(desc: string): string {
  const rest = desc.replace(/^(?:De|From) [\d.,]+ (?:a|to) [\d.,]+\.\s+/, "");
  return rest.split(/(?<=\.)\s+/)[0].replace(/\.$/, "");
}

const settingRow = (s: SettingNow): Row => {
  const { label, desc, says = phraseOf(desc) } = wordsOf(s);
  // The page of before calls it the summary of the day.
  if (s.key === "notify.summary") return { key: s.key, label: t("set.morning"), says, all: [label, desc].join(". "), setting: s };
  return { key: s.key, label, says, all: desc, setting: s };
};
const ownRow = (key: Own): Row => {
  const says = t(`set.${key}.says`);
  return { key, own: key, label: t(`set.${key}`), says, all: says };
};

function grouped(rows: Row[], into: [Key | undefined, string[]][]): Group[] {
  const left = new Set(rows);
  const out: Group[] = into.map(([title, keys]) => {
    const has = keys.flatMap((k) => [...left].filter((r) => (k.endsWith(".") ? r.key.startsWith(k) : r.key === k)));
    has.forEach((r) => left.delete(r));
    return { title, rows: has };
  });
  return [...out, { rows: [...left] }].filter((g) => g.rows.length);
}

// rowsOf are the rows of a section or, with one, of one of the connections.
export function rowsOf(data: SettingsData, section: Catalogued, one?: Connection): Rows {
  const all = data[section].settings.filter((s) => !one || connectionOfRow(s.key) === one);
  const at = all.filter((s) => !s.folded).map(settingRow);
  const folded = all.filter((s) => s.folded).map(settingRow);
  if (section === "general") folded.push(ownRow("file"));
  return { groups: grouped([...own[section].map(ownRow), ...at], groups[section]), folded: grouped(folded, folds[section]) };
}

// Hit is what the search finds: a row of the window, or where a page of before has it.
export interface Hit {
  key: string;
  label: string;
  says: string;
  section: Section;
  // place is what opens in the window when it is not the section alone, row that of one of its settings, and to the address of
  // what is not in it.
  place?: string;
  row?: string;
  to?: string;
  // inside is the project it is of, and alike says that each project has one like it, as nothing asked names this one.
  inside?: Inside;
  alike?: boolean;
}

// The pages the settings had before that are found by their name too, by the section they go with, and the two that are in
// Automatic.
const pagesOf: { label: Key; to: string; section: Section }[] = [
  { label: "settings.repos", to: "/settings/repos", section: "projects" },
  { label: "secrets.title", to: "/settings/secrets", section: "projects" },
  { label: "nav.schedules", to: "/schedules", section: "auto" },
  { label: "nav.guards", to: "/guards", section: "auto" },
  { label: "settings.pageAutomerge", to: "/settings/automerge", section: "projects" },
];

// The rows of a repository and of its project, by the name each has.
const repoRows = ["automerge", "protected", "lines", "gates", "setup", "keys", "base", "issues", "linear-team", "linear-project", "computers"] as const;
const projectRows = ["name", "author"] as const;
type ProjectRow = (typeof repoRows)[number] | (typeof projectRows)[number] | RestRow;

// hitsOf are the settings that have every word in their name or in what they do, and the sections, projects, repositories
// and keys that have them in their name, by section and the best first.
export function hitsOf(data: SettingsData | undefined, query: string): Hit[] {
  const words = plain(query).split(/\s+/).filter(Boolean);
  if (!words.length) return [];
  const has = (text: string) => words.every((w) => plain(text).includes(w));
  const found: { hit: Hit; at: number }[] = [];
  const look = (hit: Hit, all = "") => {
    if (has(hit.label)) found.push({ hit, at: 0 });
    else if (has(hit.label + " " + all)) found.push({ hit, at: 1 });
  };
  // A setting of a project is found by its own name, alone or with that of its project.
  const ofProject = (key: string, says: string, repo: string, row: ProjectRow, project: string, inside: Inside) => {
    const label = t(`set.p.${row}`);
    const alike = has(label);
    if (alike || (words.some((w) => plain(label).includes(w)) && has([label, project, repo].join(" "))))
      found.push({ hit: { key, label, says, section: "projects", row, inside, alike }, at: 0 });
  };
  for (const id of order) look({ key: "section:" + id, label: sectionName(id), says: t("set.section"), section: id });
  for (const id of connections) look({ key: "connection:" + id, label: connectionName(id), says: t("set.section"), section: "connections", place: "connections/" + id });
  for (const { label: key, to, section } of pagesOf) {
    const label = t(key);
    if (to.startsWith("/settings/")) look({ key: "section:" + to, label, says: t("set.section"), section, to: settingsMoved(to) ? undefined : to });
    else look({ key: "page:" + to, label, says: t("frame.auto"), section, to });
  }
  if (data) {
    for (const section of catalogued) {
      const { groups, folded } = rowsOf(data, section);
      for (const r of [...groups, ...folded].flatMap((g) => g.rows)) {
        const row = anchor(r.key).slice("opt-".length);
        look({ key: r.key, label: r.label, says: r.says, section, place: placeOfRow(row), row }, r.says + " " + r.all);
      }
    }
    for (const d of data.devices.devices) look({ key: "device:" + d.id, label: d.name, says: t("set.found.device"), section: "devices" });
    for (const e of data.connections.trackers) look({ key: "tracker:" + e.name, label: e.name, says: t("set.found.tracker"), section: "connections", place: "connections/errors" });
    const { projects } = data.projects;
    for (const p of projects) {
      look({ key: "project:" + p.name, label: p.name, says: t("set.found.project"), section: "projects", inside: { project: p.name } });
      for (const row of projectRows) ofProject(p.name + ":" + row, p.name, "", row, p.name, { project: p.name });
      for (const r of p.repos) {
        const inside = { project: p.name, repo: p.repos.length > 1 ? repoRef(projects, r) : undefined };
        look({ key: "repo:" + r.source, label: r.name, says: t("set.found.repo", { project: p.name }), section: "projects", inside });
        const says = p.repos.length > 1 ? `${p.name} · ${r.name}` : p.name;
        for (const row of [...repoRows, ...restRows(r)]) ofProject(r.source + ":" + row, says, r.name, row, p.name, inside);
        for (const k of r.keys)
          look({ key: `key:${r.source}:${k.name}`, label: k.name, says: t("set.found.key", { repo: r.name }), section: "projects", row: "key-" + k.name, inside });
      }
    }
    for (const a of accountsIn(data.computers))
      if (a.email) look({ key: "account:" + a.key, label: a.email, says: t("set.found.account"), section: "accounts", row: "account-" + a.key });
    for (const m of data.computers.machines)
      look({ key: "computer:" + m.name, label: m.name, says: t(takesWork(m) ? "set.found.computer" : "set.m.sessions"), section: "computers", row: "computer-" + m.name });
  }
  return found.toSorted((a, b) => order.indexOf(a.hit.section) - order.indexOf(b.hit.section) || a.at - b.at).map((f) => f.hit);
}
