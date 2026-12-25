import { toast } from "~/components/Toast";
import { act, undoable } from "~/data/act";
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
  const sent = (last.get(s.key) ?? Promise.resolve()).then(run);
  last.set(
    s.key,
    sent.catch(() => {}),
  );
  return sent;
}

// saveSetting keeps a setting: it shows at once, and goes back with the reason when kamar does not take it.
export function saveSetting(s: SettingNow, value: unknown) {
  stays(s.key);
  const sent = send(s, value);
  return act(() => sent, { change: (path, data) => (path === windowPath ? withValue(data as SettingsData, s.key, value) : data), sub: wordsOf(s).label });
}

// What is on its way out, by its name, with how to undo it.
const leaving = new Map<string, () => void>();

// removing takes out what cannot be read again once the time to undo it is over.
export function removing(name: string, says: string, run: () => Promise<unknown>, change: Change) {
  stays(name);
  leaving.set(name, undoable(says, run, { change }));
}

// stays undoes what was on its way out as it is written anew, or what is written would go with it.
export function stays(name: string) {
  leaving.get(name)?.();
  leaving.delete(name);
}

// removeSetting empties a setting kamar does not say whole, and with it those that go with it.
export const removeSetting = (s: SettingNow, says: string, ...also: string[]) =>
  removing(
    s.key,
    says,
    () => send(s, ""),
    (path, data) => (path === windowPath ? [s.key, ...also].reduce((all, key) => withValue(all, key, ""), data as SettingsData) : data),
  );
