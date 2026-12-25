import { Bell, Bot, Folder, Monitor, Plug, Settings, Smartphone, User, Zap, type LucideIcon } from "lucide-react";
import { connectionOfRow, connections, elsewhere, here, isHere, placeOfRow, type Connection, type Here, type Section } from "~/data/settingsAt";
import { settingsOf, type OtherSetting, type SettingNow, type SettingsData } from "~/data/settingsWindow";
import type { SettingText } from "~/data/work";
import { locale, t, type Key } from "~/i18n";
import { settingsPages } from "~/pages/SettingsPage";
import { anchor, plain, switchOf } from "~/work/options";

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
const groups: Record<Here, [Key | undefined, string[]][]> = {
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
  devices: [],
  connections: [
    ["set.g.issues", ["github.label", "github.every", "linear.label", "linear.every"]],
    ["set.g.expires", ["github_token_notice"]],
  ],
};
const folds: Record<Here, [Key | undefined, string[]][]> = {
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
    ["set.g.webhook", ["notify.webhook."]],
    ["set.g.system", ["notify.desktop."]],
    ["set.g.contact", ["notify.contact"]],
  ],
  devices: [],
  connections: [["set.g.address", ["github.web", "github.api"]]],
};
const own: Record<Here, Own[]> = {
  general: ["look", "version", "windows"],
  agents: ["agents-week"],
  auto: ["pauses", "automatic"],
  notices: ["device", "looking"],
  devices: [],
  connections: [],
};

const spanish = locale.toLowerCase().startsWith("es");
export const wordsOf = (o: { en: SettingText; es: SettingText }) => (spanish ? o.es : o.en);

// phraseOf is the first sentence of what kamar says of a setting, without the limits some start with.
export function phraseOf(desc: string): string {
  const rest = desc.replace(/^(?:De|From) [\d.,]+ (?:a|to) [\d.,]+\.\s+/, "");
  return rest.split(/(?<=\.)\s+/)[0].replace(/\.$/, "");
}

const settingRow = (s: SettingNow): Row => {
  const { label, desc } = wordsOf(s);
  // The page of before calls it the summary of the day.
  if (s.key === "notify.summary") return { key: s.key, label: t("set.morning"), says: t("set.morning.says"), all: [label, desc].join(". "), setting: s };
  return { key: s.key, label, says: phraseOf(desc), all: desc, setting: s };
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

// rowsOf are the rows of a section or, with inside, of one of the connections.
export function rowsOf(data: SettingsData, section: Here, inside?: Connection): Rows {
  const all = settingsOf(data, section).filter((s) => !inside || connectionOfRow(s.key) === inside);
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
  // place is what opens in the window, row that of one of its settings, and to the address of what is not in it.
  place: string;
  row?: string;
  to?: string;
}

// The pages of before that are found by their name too, by the section they go with: those a section not made yet leads to
// one of, and the two that are in Automatic.
const pagesOf: Record<string, Section> = {
  repos: "projects",
  secrets: "projects",
  projects: "projects",
  automerge: "projects",
  schedules: "auto",
  guards: "auto",
};

const otherTo = (o: OtherSetting) => `/settings/${o.page}#${anchor(switchOf(o.key))}`;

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
  for (const id of order) look({ key: "section:" + id, label: sectionName(id), says: t("set.section"), section: id, place: id, to: isHere(id) ? undefined : elsewhere[id] });
  for (const id of connections) look({ key: "connection:" + id, label: connectionName(id), says: t("set.section"), section: "connections", place: "connections/" + id });
  for (const { label, to } of settingsPages()) {
    const section = pagesOf[to.slice(to.lastIndexOf("/") + 1)];
    if (!section || label === sectionName(section)) continue;
    if (to.startsWith("/settings/")) look({ key: "section:" + to, label, says: t("set.section"), section, place: section, to });
    else look({ key: "page:" + to, label, says: t("frame.auto"), section, place: section, to });
  }
  if (data) {
    for (const section of here) {
      const { groups, folded } = rowsOf(data, section);
      for (const r of [...groups, ...folded].flatMap((g) => g.rows)) {
        const row = anchor(r.key).slice("opt-".length);
        look({ key: r.key, label: r.label, says: r.says, section, place: placeOfRow(row) ?? section, row }, r.all);
      }
    }
    for (const d of data.devices.devices) look({ key: "device:" + d.id, label: d.name, says: t("set.found.device"), section: "devices", place: "devices" });
    for (const e of data.connections.trackers) look({ key: "tracker:" + e.name, label: e.name, says: t("set.found.tracker"), section: "connections", place: "connections/errors" });
    for (const p of data.projects.projects) {
      const repoTo = (source: string) => "/settings/repos/" + encodeURIComponent(source);
      look({
        key: "project:" + p.name,
        label: p.name,
        says: t("set.found.project"),
        section: "projects",
        place: "projects",
        to: p.repos.length === 1 ? repoTo(p.repos[0].source) : "/settings/projects",
      });
      for (const r of p.repos) {
        look({ key: "repo:" + r.source, label: r.name, says: t("set.found.repo", { project: p.name }), section: "projects", place: "projects", to: repoTo(r.source) });
        for (const k of r.keys)
          look({ key: `key:${r.source}:${k}`, label: k, says: t("set.found.key", { repo: r.name }), section: "projects", place: "projects", to: repoTo(r.source) + "/secrets" });
      }
    }
    for (const o of data.others) {
      const { label, desc } = wordsOf(o);
      look({ key: o.key, label, says: phraseOf(desc), section: o.section as Section, place: o.section, to: otherTo(o) }, desc);
    }
  }
  return found.toSorted((a, b) => order.indexOf(a.hit.section) - order.indexOf(b.hit.section) || a.at - b.at).map((f) => f.hit);
}
