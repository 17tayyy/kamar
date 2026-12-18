import { api } from "~/data/api";
import { t } from "~/i18n";
import { act, onStatus } from "~/data/act";

// setPaused pauses the queue, so that no queued task starts, or lets it go on. The running tasks go on either way.
export async function setPaused(paused: boolean) {
  await act(() => api("/queue", { paused }), {
    change: onStatus((s) => ({ ...s, queue_paused_since: paused ? new Date().toISOString() : undefined })),
    says: paused ? t("queue.pausedToast") : t("queue.resumedToast"),
    sub: paused ? t("queue.pausedSub") : undefined,
  });
}
