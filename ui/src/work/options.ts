import type { SettingOption, SettingText } from "~/data/work";

// What Settings shows of each of kamar's own settings, and how its search finds them. Nothing here touches the page,
// so that it can be tested on its own; the words of the interface come from the page.

export type Lang = "es" | "en";

// Words are the few words of the interface a value is told with.
export interface Words {
  on: string;
  off: string;
  none: string;
}

export function textOf(o: SettingOption, lang: Lang): SettingText {
  return lang === "es" ? o.es : o.en;
}

// shown tells a value of a setting: on or off, a share in percent, a list, or a number with its unit.
export function shown(o: SettingOption, v: unknown, lang: Lang, w: Words): string {
  const unit = textOf(o, lang).unit;
  if (typeof v === "boolean") return v ? w.on : w.off;
  if (Array.isArray(v)) return v.length ? v.map((x) => (typeof x === "string" ? x : JSON.stringify(x))).join(", ") : w.none;
  if (typeof v === "number") {
    if (o.percent) return Math.round(v * 100) + " %";
    return unit ? v + " " + unit : String(v);
  }
  if (v === "" || v === null || v === undefined) return w.none;
  return String(v);
}

// defaultOf tells the default of a setting, in words where its value alone says little.
export function defaultOf(o: SettingOption, lang: Lang, w: Words): string {
  return textOf(o, lang).default || shown(o, o.default, lang, w);
}

// switchOf is the key of the row that changes a setting: its own, but for a type of notice, which this app switches with
// all of its kind.
export function switchOf(key: string): string {
  const type = key.startsWith("notify.on.") ? key.slice("notify.on.".length) : "";
  if (!type) return key;
  if (type === "serious" || type === "other_guards") return "notify.off.guards";
  return "notify.off." + (["proposals", "chats", "releases"].includes(type) ? type : "tasks");
}

// plain is a text for searching: lowercase, without accents.
export function plain(s: string): string {
  return s
    .normalize("NFD")
    .replace(/\p{Diacritic}/gu, "")
    .toLowerCase();
}

// Found is what the search of Settings finds: the settings that have every word, in their name, what they do or their
// key, the best first, and the pages whose name has them.
export interface Found {
  options: SettingOption[];
  pages: string[];
}

export function search(options: SettingOption[], pages: { id: string; label: string }[], query: string, lang: Lang): Found {
  const words = plain(query).split(/\s+/).filter(Boolean);
  if (!words.length) return { options: [], pages: [] };
  const has = (text: string) => words.every((w) => plain(text).includes(w));
  const label = (o: SettingOption) => textOf(o, lang).label;
  const scored = options.filter((o) => has([label(o), textOf(o, lang).desc, o.key, o.key.replace(/[._]/g, " ")].join(" "))).map((o) => ({ o, score: has(label(o)) ? 0 : 1 }));
  scored.sort((a, b) => a.score - b.score);
  return { options: scored.map((x) => x.o), pages: pages.filter((p) => has(p.label)).map((p) => p.id) };
}

// anchor is the id of a setting's row on its page.
export function anchor(key: string): string {
  return "opt-" + key.replace(/\./g, "-");
}
