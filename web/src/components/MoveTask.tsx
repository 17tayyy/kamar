import { X } from "lucide-react";
import { useState, useSyncExternalStore } from "react";
import { api, changed, useData, type TaskLine, type TaskView } from "../api";
import { t } from "../i18n";
import { anyMachine, MachineOptions, placeName } from "./MachinePicker";
import { toast } from "./Toast";

let asked: TaskLine | null = null;
const watchers = new Set<() => void>();
const emit = () => watchers.forEach((w) => w());

// movable says whether a task may still run, so that its computer matters.
export function movable(task: Pick<TaskLine, "state" | "pr_state" | "moving">): boolean {
  return (task.state !== "stopping" || !!task.moving) && !(task.state === "done" && (task.pr_state === "merged" || task.pr_state === "closed"));
}

// moveTask opens where a task runs, for the user to change it.
export function moveTask(task: TaskLine) {
  asked = task;
  emit();
}

const close = () => {
  asked = null;
  emit();
};

// MoveTask is the dialog moveTask opens, mounted once in the app.
export function MoveTask() {
  const now = useSyncExternalStore(
    (w) => {
      watchers.add(w);
      return () => watchers.delete(w);
    },
    () => asked,
  );
  return now ? <Dialog key={now.id} task={now} /> : null;
}

// effect says what changing the computer of a task to another does, as it is now.
function effect(task: TaskLine & Partial<Pick<TaskView, "rounds">>, to: string): string {
  const name = placeName(to);
  const any = to === anyMachine;
  const worked = task.worked_on === "server" ? "" : task.worked_on;
  // The computer it goes back to still has what it did there.
  const before = task.rounds?.some((r) => r.machine === (to || "server"));
  const unpublished = task.pr || worked === undefined || worked === to ? "" : " " + t(before ? "move.unpublishedBack" : "move.unpublished", { name, from: placeName(worked) });
  switch (task.state) {
    case "backlog":
    case "queued":
      return (any ? t("move.queuedAny") : t("move.queued", { name })) + unpublished;
    case "running":
      if (any) return t("move.runningAny") + unpublished;
      return t(task.pr && worked !== to ? "move.runningPublished" : "move.running", { name }) + unpublished;
    case "stopping":
      return t("move.stopping", { name });
  }
  if (worked === to) return t("move.ended", { name });
  return (any ? t(task.pr ? "move.endedAnyPublished" : "move.endedAny") : t(task.pr ? "move.endedPublished" : "move.ended", { name })) + unpublished;
}

function Dialog({ task: opened }: { task: TaskLine }) {
  // What changing it does depends on what the task does now, which may have changed since the dialog opened.
  const task = useData<TaskView>("/tasks/" + opened.id).data ?? opened;
  const now = task.next_machine ? (task.next_machine === "server" ? "" : task.next_machine) : task.machine || "";
  const [to, setTo] = useState(now);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const stops = task.state === "running" && to !== anyMachine && to !== now;

  async function move() {
    if (busy || to === now) return;
    setBusy(true);
    setError(undefined);
    try {
      await api(`/tasks/${task.id}/machine`, { machine: to || "server", stop: stops });
      toast(t("move.done", { name: placeName(to) }), { sub: task.task });
      close();
      changed();
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }

  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && close()} onKeyDown={(e) => e.key === "Escape" && close()}>
      <div className="dialog stop-dialog" role="dialog" aria-label={t("move.title")}>
        <div className="dialog-head">
          <span className="stop-dialog-what">{t("move.title")}</span>
          <button className="icon-btn close" onClick={close} aria-label={t("common.close")} autoFocus>
            <X size={15} />
          </button>
        </div>
        <div className="dialog-body">
          <div className="stop-dialog-task">{opened.task}</div>
          <div className="move-options" role="listbox" aria-label={t("move.title")}>
            <MachineOptions value={to} onPick={setTo} repo={task.repo} />
          </div>
          {to !== now && <div className="move-effect">{effect(task, to)}</div>}
          {error && <div className="error">{error}</div>}
        </div>
        <div className="dialog-foot">
          <div className="right">
            <button className="btn quiet" onClick={close}>
              {t("common.cancel")}
            </button>
            <button className={"btn " + (stops ? "danger" : "primary")} disabled={busy || to === now} onClick={move}>
              {stops ? t("move.stopAndMove") : t("move.change")}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
