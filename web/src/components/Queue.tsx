import { Pause } from "lucide-react";
import type { Key } from "../i18n";
import { api, type Status } from "../api";
import { ago } from "../format";
import { t, tn } from "../i18n";
import { link } from "../router";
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

// updateLine says which new version of kamar waits, for what on the server, and since when it holds the server.
export function updateLine(u: NonNullable<Status["update"]>): string {
  const line = t("update.waits", { version: u.version, what: serverWork(u.here) });
  return u.holding_since ? line + " · " + t("update.holding", { when: ago(u.holding_since) }) : line;
}

// Activity says what kamar is doing now, how many tasks run and wait, and leads to them; while the queue is paused, it
// says so and resumes it. Pausing is in the menus, as a brake: tasks only start when the user starts them.
export function Activity({ status }: { status?: Status }) {
  if (!status) return null;
  const since = status.queue_paused_since;
  const running = status.running.length;
  const queued = status.queued.length;
  const update = status.update;
  if (since)
    return (
      <button className="activity paused" onClick={() => setPaused(false)} title={t("queue.since", { when: ago(since) }) + (status.queue_paused_why ? " · " + status.queue_paused_why : "")}>
        <Pause size={13} />
        <span className="label">{queued > 0 ? tn("activity.pausedWaiting", queued) : t("queue.paused")}</span>
        <span className="act">{t("queue.resume")}</span>
      </button>
    );
  return (
    <a className={"activity" + (running ? " busy" : "")} {...link("/tasks")} title={update ? updateLine(update) : undefined}>
      {running ? <span className="pulse" /> : <span className="idle" />}
      <span className="label">
        {running ? tn("activity.running", running) : t("activity.idle")}
        {queued > 0 && <span className="faint"> · {tn("activity.queued", queued)}</span>}
        {update && <span className="faint"> · {t(update.holding_since ? "activity.updateHolding" : "activity.updateWaiting")}</span>}
      </span>
      {status.backlog > 0 && <span className="act">{tn("activity.backlog", status.backlog)}</span>}
    </a>
  );
}
