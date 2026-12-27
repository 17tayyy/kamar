import { Square, X } from "lucide-react";
import { useEscape } from "~/lib/escape";
import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { act, onTasks } from "~/data/act";
import { api } from "~/data/api";
import type { TaskLine } from "~/data/work";
import { t, tn } from "~/i18n";
import { plain as unmarked } from "~/work/fold";
import { Keys } from "~/components/work/Keys";
import { Button } from "~/components/ui/button";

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
  const [reason, setReason] = useState("");
  const field = useRef<HTMLTextAreaElement>(null);
  useEffect(() => field.current?.focus(), []);
  const running = many || task.state === "running";
  const waits = !many && (task.state === "waiting" || task.state === "needs_human");
  const label = many ? tn("select.stop", tasks.length) : running ? t("task.stop") : task.state === "backlog" ? t("task.drop") : waits ? t("task.cancelWaiting") : t("task.cancel");
  const title = many ? t("stop.titleMany", { n: tasks.length }) : running ? t("stop.title") : t("stop.titleQueued");

  function stop() {
    close();
    done?.();
    act(() => Promise.all(tasks.map((x) => api(`/tasks/${x.id}/cancel`, { reason: reason.trim() }))), {
      change: onTasks(
        tasks.map((x) => x.id),
        (x) => ({ ...x, state: x.state === "running" ? "stopping" : "cancelled" }),
      ),
      says: many ? tn("select.stopping", tasks.length) : running ? t("toast.stopping") : waits ? t("toast.cancelledWaiting") : t("toast.cancelled"),
      sub: many ? undefined : unmarked(task.task),
    });
  }

  useEscape(close);

  return (
    <div
      className="dialog-backdrop fixed inset-0 z-[110] flex items-start justify-center overflow-y-auto px-4 pt-[12vh] pb-4"
      onMouseDown={(e) => e.target === e.currentTarget && close()}
    >
      <div className="dialog-glass flex max-w-xl flex-col rounded-xl border text-sm w-[min(480px,_100%)]" role="dialog" aria-label={title}>
        <div className="flex items-center gap-2 px-4 pt-3.5 pb-1 text-sm">
          <span className="text-foreground">{title}</span>
          <Button variant="ghost-muted" size="icon-sm" className="ms-auto" onClick={close} aria-label={t("common.close")}>
            <X size={15} />
          </Button>
        </div>
        <div className="flex flex-col gap-3 px-4 py-2">
          <div className="mb-2 text-muted-foreground text-sm overflow-hidden text-ellipsis whitespace-nowrap">{tasks.map((x) => unmarked(x.task)).join(" · ")}</div>
          <textarea
            ref={field}
            className="w-full min-h-18 resize-y rounded-lg border border-input bg-popover px-3 py-2 text-sm leading-normal outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
            placeholder={t("stop.why")}
            aria-label={t("stop.why")}
            maxLength={maxReason}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey) {
                e.preventDefault();
                stop();
              }
            }}
          />
          <div className="text-muted-foreground text-xs">{t("stop.whyHint")}</div>
        </div>
        <div className="flex flex-wrap items-center gap-2 border-t px-4 py-3">
          <span className="flex items-center gap-1.5 text-muted-foreground text-xs">
            <Keys k={["↵"]} /> {label}
          </span>
          <div className="ms-auto flex items-center gap-2">
            <Button variant="ghost-muted" onClick={close}>
              {waits ? t("stop.keep") : t("common.cancel")}
            </Button>
            <Button variant="destructive-outline" onClick={stop}>
              <Square size={12} /> {label}
            </Button>
          </div>
        </div>
      </div>
    </div>
  );
}
