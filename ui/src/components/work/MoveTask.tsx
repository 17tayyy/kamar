import { X } from "lucide-react";
import { useState, useSyncExternalStore } from "react";
import { act, onTasks } from "~/data/act";
import { api, useData } from "~/data/api";
import type { TaskLine, TaskView } from "~/data/work";
import { t } from "~/i18n";
import { useEscape } from "~/lib/escape";
import { plain as unmarked } from "~/work/fold";
import { Button } from "~/components/ui/button";
import { anyMachine, MachineOptions, placeName } from "~/components/work/MachinePicker";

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

// movedTo is the task as it is once its computer changes to another, while kamar has not said so.
function movedTo(task: TaskLine, to: string): TaskLine {
  const next = to || "server";
  if (task.state === "backlog" || task.state === "queued") return { ...task, machine: to, placed: true };
  if (task.state === "running" && to !== anyMachine && next !== (task.machine || "server")) return { ...task, state: "stopping", moving: true, next_machine: next };
  return { ...task, next_machine: next === (task.machine || "server") ? undefined : next };
}

function Dialog({ task: opened }: { task: TaskLine }) {
  // What changing it does depends on what the task does now, which may have changed since the dialog opened.
  const task = useData<TaskView>("/tasks/" + opened.id).data ?? opened;
  const now = task.next_machine ? (task.next_machine === "server" ? "" : task.next_machine) : task.machine || "";
  const [to, setTo] = useState(now);
  const stops = task.state === "running" && to !== anyMachine && to !== now;

  function move() {
    if (to === now) return;
    close();
    act(() => api(`/tasks/${task.id}/machine`, { machine: to || "server", stop: stops }), {
      change: onTasks([task.id], (x) => movedTo(x, to)),
      says: t("move.done", { name: placeName(to) }),
      sub: unmarked(task.task),
    });
  }

  useEscape(close);

  return (
    <div
      className="dialog-backdrop fixed inset-0 z-[110] flex items-start justify-center overflow-y-auto px-4 pt-[12vh] pb-4"
      onMouseDown={(e) => e.target === e.currentTarget && close()}
    >
      <div className="dialog-glass flex max-w-xl flex-col rounded-xl border text-sm w-[min(480px,_100%)]" role="dialog" aria-label={t("move.title")}>
        <div className="flex items-center gap-2 px-4 pt-3.5 pb-1 text-sm">
          <span className="text-foreground">{t("move.title")}</span>
          <Button variant="ghost-muted" size="icon-sm" className="ms-auto" onClick={close} aria-label={t("common.close")} autoFocus>
            <X size={15} />
          </Button>
        </div>
        <div className="flex flex-col gap-2 px-4 py-2">
          <div className="truncate text-muted-foreground text-sm">{unmarked(task.task)}</div>
          <div className="-mx-2.5 flex flex-col" role="listbox" aria-label={t("move.title")}>
            <MachineOptions value={to} onPick={setTo} repo={task.repo} />
          </div>
          {to !== now && <div className="mb-2 rounded-lg bg-muted px-3 py-2.5 text-muted-foreground text-xs leading-normal">{effect(task, to)}</div>}
        </div>
        <div className="flex items-center justify-end gap-2 border-t px-4 py-3">
          <Button variant="ghost-muted" onClick={close}>
            {t("common.cancel")}
          </Button>
          <Button variant={stops ? "destructive-outline" : "default"} disabled={to === now} onClick={move}>
            {stops ? t("move.stopAndMove") : t("move.change")}
          </Button>
        </div>
      </div>
    </div>
  );
}
