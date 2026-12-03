import type { Key } from "../i18n";
import { api } from "../api";
import { t, tn } from "../i18n";
import { toast } from "./Toast";

// setPaused pauses the queue, so that no queued task starts, or lets it go on. The running tasks go on either way.
export async function setPaused(paused: boolean) {
  try {
    await api("/queue", { paused });
    toast(paused ? t("queue.pausedToast") : t("queue.resumedToast"), paused ? { sub: t("queue.pausedSub") } : {});
  } catch (e) {
    toast((e as Error).message, { kind: "error" });
  }
}

// serverWork says what runs on kamar's server itself, by kind, such as "2 tasks, 1 merge".
export function serverWork(here?: Record<string, number>): string {
  const parts = Object.entries(here || {})
    .filter(([, n]) => n > 0)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([kind, n]) => {
      const key = ("update.here." + kind) as Key;
      return t(key) === key ? `${n} ${kind}` : tn(key, n);
    });
  return parts.length ? parts.join(", ") : t("update.here.nothing");
}
