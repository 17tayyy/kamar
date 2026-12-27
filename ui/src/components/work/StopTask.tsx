import { CornerDownLeft, Square } from "lucide-react";
import { useSyncExternalStore } from "react";
import { Layer } from "~/app/Layer";
import { field, focus, keycap, mainButton, plainButton } from "~/app/look";
import { act, onTasks } from "~/data/act";
import { api } from "~/data/api";
import { draftOf, giveBack, setDraft, useDraft } from "~/data/drafts";
import type { TaskLine } from "~/data/work";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { plain as unmarked } from "~/work/fold";
import { usePhone } from "~/work/phone";

// maxReason is the most characters kamar keeps of why a task was stopped.
const maxReason = 500;

type Stoppable = Pick<TaskLine, "id" | "task" | "state">;
type Asked = { tasks: Stoppable[]; done?: () => void };

let asked: Asked | null = null;
const watchers = new Set<() => void>();
const emit = () => watchers.forEach((w) => w());

// stopTask asks why before it stops a running task, takes a queued one out of the queue or cancels one that waits for a
// person; the reason may stay empty.
export function stopTask(task: Stoppable) {
  stopTasks([task]);
}

// stopTasks asks why once for several tasks, and stops each with that reason.
export function stopTasks(tasks: Stoppable[], done?: () => void) {
  if (tasks.length === 0) return;
  asked = { tasks, done };
  emit();
}

const close = () => {
  asked = null;
  emit();
};

// StopTask is the dialog stopTask opens, mounted once in the app.
export function StopTask() {
  const now = useSyncExternalStore(
    (w) => {
      watchers.add(w);
      return () => watchers.delete(w);
    },
    () => asked,
  );
  return now ? <Dialog key={now.tasks.map((x) => x.id).join()} asked={now} /> : null;
}

function Dialog({ asked: { tasks, done } }: { asked: Asked }) {
  const task = tasks[0];
  const many = tasks.length > 1;
  // What is written stays in its field when the window is closed without stopping anything.
  const key = "stop:" + tasks.map((x) => x.id).join();
  const reason = useDraft(key);
  const running = many || task.state === "running";
  const waits = !many && (task.state === "waiting" || task.state === "needs_human");
  const label = many ? tn("select.stop", tasks.length) : running ? t("task.stop") : task.state === "backlog" ? t("task.drop") : waits ? t("task.cancelWaiting") : t("task.cancel");
  const title = many ? t("stop.titleMany", { n: tasks.length }) : running ? t("stop.title") : t("stop.titleQueued");

  async function stop() {
    const why = draftOf(key).trim();
    close();
    done?.();
    setDraft(key, "");
    const took = await act(() => Promise.all(tasks.map((x) => api(`/tasks/${x.id}/cancel`, { reason: why }))), {
      change: onTasks(
        tasks.map((x) => x.id),
        (x) => ({ ...x, state: x.state === "running" ? "stopping" : "cancelled" }),
      ),
      says: many ? tn("select.stopping", tasks.length) : running ? t("toast.stopping") : waits ? t("toast.cancelledWaiting") : t("toast.cancelled"),
      sub: many ? undefined : unmarked(task.task),
    });
    if (!took && why) giveBack(key, why);
  }

  return (
    <Layer label={title} narrow onClose={close} open phone={usePhone()}>
      <div className="min-h-0 overflow-y-auto px-4.5 pt-4 pb-1">
        <h2 className="font-semibold phone:text-app-touch">{title}</h2>
        <p className="mt-1 mb-3 line-clamp-2 wrap-anywhere text-app-fg2">{tasks.map((x) => unmarked(x.task)).join(" · ")}</p>
        <textarea
          aria-label={t("stop.why")}
          className={field}
          maxLength={maxReason}
          onChange={(e) => setDraft(key, e.target.value)}
          onKeyDown={(e) => {
            if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing) return;
            e.preventDefault();
            void stop();
          }}
          placeholder={t("stop.why")}
          rows={3}
          value={reason}
        />
        <p className="mt-1.5 flex items-start gap-3 text-app-mut text-app-sm">
          <span className="min-w-0 flex-1">{t("stop.whyHint")}</span>
          <span className="flex shrink-0 items-center gap-1.5 phone:hidden">
            <kbd className={keycap}>
              <CornerDownLeft aria-label="Enter" className="size-2.5" />
            </kbd>
            {label}
          </span>
        </p>
      </div>
      <div className="flex shrink-0 flex-wrap gap-2 px-4.5 pt-3 pb-4 [&>button]:flex-[1_0_auto]">
        <button className={cn(mainButton, focus)} data-deed="stop-sure" onClick={() => void stop()} type="button">
          <Square />
          {label}
        </button>
        <button className={cn(plainButton, focus)} onClick={close} type="button">
          {waits ? t("stop.keep") : t("common.cancel")}
        </button>
      </div>
    </Layer>
  );
}
