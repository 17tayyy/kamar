import { Pause, Play } from "lucide-react";
import { api, type Status } from "../api";
import { ago } from "../format";
import { t } from "../i18n";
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

// QueueToggle shows whether queued tasks may start, and pauses or resumes the queue.
export function QueueToggle({ status }: { status?: Status }) {
  if (!status) return null;
  const since = status.queue_paused_since;
  return (
    <button className={"queue-toggle" + (since ? " paused" : "")} onClick={() => setPaused(!since)} title={since ? t("queue.since", { when: ago(since) }) : t("queue.pauseHint")}>
      {since ? <Play size={13} /> : <Pause size={13} />}
      <span className="label">{since ? t("queue.paused") : t("queue.running")}</span>
      <span className="act">{since ? t("queue.resume") : t("queue.pause")}</span>
    </button>
  );
}
