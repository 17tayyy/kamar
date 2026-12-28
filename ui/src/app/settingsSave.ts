import { toast } from "~/components/Toast";
import { act, undoable, type Held } from "~/data/act";
import { api, ApiError } from "~/data/api";
import type { Change } from "~/data/live";
import { windowPath, withValue, type SettingNow, type SettingsData } from "~/data/settingsWindow";
import { t, type Key } from "~/i18n";
import { wordsOf } from "./settingsRows";

const said = (key: string, vars?: Record<string, string | number>) => (t(key as Key) === key ? undefined : t(key as Key, vars));

// limitsSay says the least and the most a setting may be, or the most letters or things it may have.
function limitsSay(s: SettingNow, { min, max }: { min?: unknown; max?: unknown }): string {
  const shown = (v: unknown) => (typeof v === "number" && s.percent ? Math.round(v * 100) : (v as number | string));
  const kind = s.type === "list" ? "list" : s.type === "text" && !s.form ? "text" : "";
  if (kind && max !== undefined) return t(`set.no.${kind}`, { max: shown(max) });
  if (min !== undefined && max !== undefined) return t("set.no.between", { min: shown(min), max: shown(max) });
  return min !== undefined ? t("set.no.least", { min: shown(min) }) : t("set.no.most", { max: shown(max) });
}

// whyNot says in the language of the app why kamar did not take a change, by the code of its refusal.
export function whyNot(s: SettingNow, e: unknown): string {
  if (!(e instanceof ApiError)) return t("set.no.lost");
  const data = (e.data.data || {}) as Record<string, unknown>;
  switch (e.data.code) {
    case "limits":
      return limitsSay(s, data);
    case "type":
      return said("set.no.type." + (data.whole ? "whole" : data.type)) ?? t("set.no.other", { why: e.message });
    case "form":
      return said("set.no.form." + data.form) ?? t("set.no.other", { why: e.message });
    case "connected":
      return t("set.held");
    case "empty":
      return t("set.no.empty");
    case "file":
      return t("set.no.file");
  }
  return t("set.no.other", { why: e.message });
}

// trackerRefused is why kamar did not take an error tracker, and which of its fields is wrong.
export function trackerRefused(e: unknown): { field?: string; why: string } {
  if (!(e instanceof ApiError)) return { why: t("set.no.lost") };
  const { field, repeats } = (e.data.data || {}) as { field?: string; repeats?: number };
  if (e.data.code === "gone") return { why: t("set.t.no.gone") };
  if (e.data.code === "file") return { why: t("set.no.file") };
  if (repeats) return { field: "name", why: t("set.t.no.repeats") };
  return { field, why: said("set.t.no." + field) ?? t("set.no.other", { why: e.message }) };
}

export const refuse = (s: SettingNow, why: string) => void toast(why, { kind: "error", sub: wordsOf(s).label });

// The changes of one setting go to kamar one after another, for the last to be the one that stays.
const last = new Map<string, Promise<unknown>>();

function send(s: SettingNow, value: unknown) {
  const run = () =>
    api("/settings/one", { key: s.key, value }).catch((e) => {
      throw new Error(whyNot(s, e));
    });
  // With nothing before it on its way it goes at once, for what is sent as the page goes away to reach kamar.
  const before = last.get(s.key);
  const sent = before ? before.then(run) : run();
  const over: Promise<unknown> = sent
    .catch(() => {})
    .then(() => {
      if (last.get(s.key) === over) last.delete(s.key);
    });
  last.set(s.key, over);
  return sent;
}

// saveSetting keeps a setting: it shows at once, and goes back with the reason when kamar does not take it.
export function saveSetting(s: SettingNow, value: unknown) {
  return anew(s.key, () => {
    const sent = send(s, value);
    return act(() => sent, { change: (path, data) => (path === windowPath ? withValue(data as SettingsData, s.key, value) : data), sub: wordsOf(s).label });
  });
}

// What is on its way out, by its name: how to hold it, and how to take out what was to go with it.
const leaving = new Map<string, { hold: () => Held | undefined; rest?: () => void }>();

// removing takes out what cannot be read again once the time to undo it is over. rest takes out what goes with it when
// something new has its place before that.
export function removing(name: string, says: string, run: () => Promise<unknown>, change: Change, rest?: () => void) {
  leaving.set(name, { hold: undoable(says, run, { change }), rest });
}

// anew writes something in the place of what may be on its way out, which waits meanwhile, still out of sight. Once kamar
// takes the new one, the old one is gone; when it does not, the old one is on its way out again, with its notice, once no
// other is being written in its place.
export async function anew(name: string, save: () => Promise<boolean>): Promise<boolean> {
  const old = leaving.get(name);
  const held = old?.hold();
  const took = await save();
  if (!took) held?.again();
  else if (held?.drop()) old?.rest?.();
  return took;
}

// removeSetting empties a setting kamar does not say whole, and with it those that go with it.
export const removeSetting = (s: SettingNow, says: string, ...also: SettingNow[]) =>
  removing(
    s.key,
    says,
    () => send(s, ""),
    (path, data) => (path === windowPath ? [s, ...also].reduce((all, { key }) => withValue(all, key, ""), data as SettingsData) : data),
    () => also.forEach((one) => void saveSetting(one, "")),
  );
