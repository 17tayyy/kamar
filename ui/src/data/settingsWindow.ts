import type { ServerUpdate, SettingText } from "./work";
import type { ProjectsNow } from "./projectSettings";

// What the settings of the new app show, as GET /settings/window answers it whole. internal/api/settings_window.go says
// what each field is.
export interface SettingsData {
  problem?: string;
  file: string;
  folded_changed: number;
  general: SectionNow & { update?: ServerUpdate; windows?: { version: string } };
  agents: SectionNow & { sources: Sources };
  auto: SectionNow & { sources: Sources; pauses: { five_hour_percent: number; week_percent: number } };
  projects: ProjectsNow;
  others: OtherSetting[];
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

// catalogued are the sections made of the settings of kamar's catalog; that of the projects has its own.
export const catalogued = ["general", "agents", "auto"] as const;
export type Catalogued = (typeof catalogued)[number];
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

// withValue is the settings with one of them changed, as kamar will say they are.
export function withValue(data: SettingsData, key: string, value: unknown): SettingsData {
  const next = { ...data };
  for (const name of catalogued) {
    const section = data[name];
    if (!section.settings.some((s) => s.key === key)) continue;
    const settings = section.settings.map((s) => (s.key === key ? { ...s, value, changed: !same(value, s.default) } : s));
    const folded_changed = settings.filter((s) => s.folded && s.changed).length;
    next.folded_changed += folded_changed - section.folded_changed;
    Object.assign(next, { [name]: { ...section, settings, folded_changed } });
  }
  return next;
}
