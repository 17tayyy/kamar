import type { Alert, Device, ServerUpdate, SettingText } from "./work";
import type { Here } from "./settingsAt";

// What the settings of the new app show, as GET /settings/window answers it whole. internal/api/settings_window.go says
// what each field is.
export interface SettingsData {
  problem?: string;
  file: string;
  folded_changed: number;
  general: SectionNow & { update?: ServerUpdate; windows?: { version: string } };
  agents: SectionNow & { sources: Sources };
  auto: SectionNow & { sources: Sources; pauses: { five_hour_percent: number; week_percent: number } };
  projects: { projects: { name: string; repos: { source: string; name: string; keys: string[] }[] }[]; problem?: string };
  notices: SectionNow & { push: Push };
  devices: { devices: Device[]; computers: Device[] };
  connections: SectionNow & { github: GitHubNow; linear: Source; trackers: Tracker[]; tracker_kinds: string[] };
  others: OtherSetting[];
}

// Push is what this device needs to take notices, and the subscriptions it has.
export interface Push {
  ready: boolean;
  key?: string;
  subscriptions: { endpoint: string; service: string; sent?: string; error?: string }[];
}

export interface GitHubNow {
  // web is where the user opens GitHub.
  web: string;
  connected: boolean;
  login?: string;
  // accounts are none until kamar hears of them.
  accounts: string[] | null;
  problem?: string;
  keys: ({ name: string; owner?: string } & Source)[];
  // held says its address cannot change.
  held: boolean;
}

export interface Tracker {
  name: string;
  kind?: string;
  url: string;
  // secret_name is the name of the secret with its token, never its value.
  secret_name: string;
  project?: string;
  environment?: string;
  query?: string;
  every?: string;
  guards: string[];
  alerts: Alert[];
}

export interface SectionNow {
  settings: SettingNow[];
  folded_changed: number;
}

export interface SettingNow {
  key: string;
  folded?: boolean;
  type: "yes_no" | "number" | "text" | "time" | "duration" | "list" | "one_of";
  whole?: boolean;
  min?: number | string;
  max?: number | string;
  options?: string[];
  form?: string;
  percent?: boolean;
  value: unknown;
  default: unknown;
  changed?: boolean;
  en: SettingText;
  es: SettingText;
}

// OtherSetting is one of a section the window does not have yet, by the page of before that has it.
export interface OtherSetting {
  key: string;
  section: string;
  page: string;
  en: SettingText;
  es: SettingText;
}

export interface Source {
  state: string;
  who?: string;
  at?: string;
  problem?: string;
}
type Sources = Record<"github" | "linear", Source>;

export const windowPath = "/settings/window";

const sections = ["general", "notices", "agents", "auto", "connections"] as const;

// settingsOf are the settings of a section, none in one that is something else.
export const settingsOf = (data: SettingsData, section: Here): SettingNow[] => (section === "devices" ? [] : data[section].settings);

// hostOf is the server of an address, which is all that kamar says of the webhook's.
export const hostOf = (address: string) => /^[a-z]+:\/\/(?:[^/?#]*@)?([^/?#]*)/i.exec(address.trim())?.[1] ?? "";

// shownAs is a new value as kamar will answer it: what may be a secret does not go in what the device keeps.
const shownAs = (key: string, value: unknown) => (key === "notify.webhook.url" ? hostOf(String(value)) : key === "notify.webhook.secret" ? !!value : value);
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

// withValue is the settings with one of them changed, as kamar will say they are.
export function withValue(data: SettingsData, key: string, saved: unknown): SettingsData {
  const value = shownAs(key, saved);
  const next = { ...data };
  for (const name of sections) {
    const section = data[name];
    if (!section.settings.some((s) => s.key === key)) continue;
    const settings = section.settings.map((s) => (s.key === key ? { ...s, value, changed: !same(value, s.default) } : s));
    const folded_changed = settings.filter((s) => s.folded && s.changed).length;
    next.folded_changed += folded_changed - section.folded_changed;
    Object.assign(next, { [name]: { ...section, settings, folded_changed } });
  }
  return next;
}
