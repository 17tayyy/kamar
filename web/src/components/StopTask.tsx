import { Square, X } from "lucide-react";
import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { api, changed, type TaskLine } from "../api";
import { t, tn } from "../i18n";
import { Keys } from "./Keys";
import { toast } from "./Toast";

// maxReason is the most characters kamar keeps of why a task was stopped.
const maxReason = 500;

type Stoppable = Pick<TaskLine, "id" | "task" | "state">;
type Asked = { tasks: Stoppable[]; done?: () => void };

let asked: Asked | null = null;
const watchers = new Set<() => void>();
const emit = () => watchers.forEach((w) => w());

// stopTask asks why before it stops a running task, takes a queued one out of the queue or cancels one that waits for a
// person; the reason may stay empty.
export function stopTask(task: Stoppable, done?: () => void) {
  stopTasks([task], done);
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
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const field = useRef<HTMLTextAreaElement>(null);
  useEffect(() => field.current?.focus(), []);
  const running = many || task.state === "running";
  const waits = !many && (task.state === "waiting" || task.state === "needs_human");
  const label = many ? tn("select.stop", tasks.length) : running ? t("task.stop") : task.state === "backlog" ? t("task.drop") : waits ? t("task.cancelWaiting") : t("task.cancel");
  const title = many ? t("stop.titleMany", { n: tasks.length }) : running ? t("stop.title") : t("stop.titleQueued");

  async function stop() {
    if (busy) return;
    setBusy(true);
    setError(undefined);
    try {
      await Promise.all(tasks.map((x) => api(`/tasks/${x.id}/cancel`, { reason: reason.trim() })));
      if (many) toast(tn("select.stopping", tasks.length));
      else toast(running ? t("toast.stopping") : waits ? t("toast.cancelledWaiting") : t("toast.cancelled"), { sub: task.task });
      close();
      changed();
      done?.();
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }

  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && close()} onKeyDown={(e) => e.key === "Escape" && close()}>
      <div className="dialog stop-dialog" role="dialog" aria-label={title}>
        <div className="dialog-head">
          <span className="stop-dialog-what">{title}</span>
          <button className="icon-btn close" onClick={close} aria-label={t("common.close")}>
            <X size={15} />
          </button>
        </div>
        <div className="dialog-body">
          <div className="stop-dialog-task">{tasks.map((x) => x.task).join(" · ")}</div>
          <textarea
            ref={field}
            className="big stop-dialog-why"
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
          <div className="stop-dialog-hint">{t("stop.whyHint")}</div>
          {error && <div className="error">{error}</div>}
        </div>
        <div className="dialog-foot">
          <span className="hint">
            <Keys k={["↵"]} /> {label}
          </span>
          <div className="right">
            <button className="btn quiet" onClick={close}>
              {waits ? t("stop.keep") : t("common.cancel")}
            </button>
            <button className="btn danger" disabled={busy} onClick={stop}>
              <Square size={12} /> {label}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
