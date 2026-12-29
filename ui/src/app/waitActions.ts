import { toast } from "~/components/Toast";
import { act, onTasks, undoable } from "~/data/act";
import { again, api, peek } from "~/data/api";
import { afterKey, both, leftBehind, oneLess, onWaiting, startsOnce, type After, type Board } from "~/data/board";
import { firstLine } from "~/data/own";
import { workPath } from "~/data/whole";
import type { TaskLine } from "~/data/work";
import { t } from "~/i18n";
import { plain as unmarked } from "~/work/fold";

// What can be done with a work that waits to start: change it while it does, and discard it.

type Waiting = Pick<TaskLine, "id" | "task" | "start">;

export interface WaitEdit {
  text?: string;
  start_mode?: "manual" | "auto";
  after?: After[];
  machine?: string;
}

// whyNot is why a work that was to wait takes no change, when it is that it waits no more.
async function whyNot(id: string): Promise<string | undefined> {
  const now = await api<TaskLine>("/tasks/" + id).catch(() => undefined);
  if (!now || now.state === "backlog") return undefined;
  if (now.state === "queued") return t("detail.wait.queued");
  return t(["running", "stopping", "waiting"].includes(now.state) ? "detail.wait.started" : "detail.wait.over");
}

// editWait changes a work that waits, on the board and where it is open, and says whether kamar took it.
export function editWait({ id, task }: Pick<Waiting, "id" | "task">, { text, start_mode, after, machine }: WaitEdit): Promise<boolean> {
  const sub = unmarked(task);
  const restarts = !!start_mode || !!after;
  const title = text === undefined ? undefined : firstLine(text);
  const run = async () => {
    if (text !== undefined) await api(`/tasks/${id}/edit`, { text });
    if (restarts) await api(`/tasks/${id}/start-mode`, { start_mode, after: after?.map(afterKey) });
    if (!machine) return;
    // One that started meanwhile is not stopped for this, and only what it does next runs there. One in the queue moves whole.
    const took = await api<{ state?: string }>(`/tasks/${id}/machine`, { machine, stop: false });
    if (took.state && !["backlog", "queued"].includes(took.state)) toast(t("detail.wait.goesOn"), { kind: "info", ms: 6_000, sub });
  };
  return act(run, {
    change: both(
      onTasks([id], (x) => ({
        ...x,
        ...(text !== undefined && { asked: text, task: title }),
        ...(start_mode && { start: start_mode }),
        ...(after && { after: after.map(afterKey) }),
        ...(restarts && { demoted: undefined }),
        ...(machine && { machine: machine === "server" ? undefined : machine, placed: true }),
      })),
      onWaiting(
        id,
        (c) => ({ ...c, title: title ?? c.title }),
        (c) => ({ ...c, after: after ?? c.after, starts: restarts ? startsOnce(c, { after, start_mode }) : c.starts }),
      ),
    ),
    failed: async (why) => {
      const left = await whyNot(id);
      if (left) again(workPath(id)!);
      toast(left ?? why, { kind: "error", sub });
    },
  });
}

// dropWait discards a work that waits once there is no undoing it, and says which others went behind it.
export function dropWait({ id, task, start }: Waiting) {
  const behind = ((peek("/board").data as Board | undefined)?.issues ?? []).filter((i) => i.after?.some((a) => a.task === id));
  const left = behind.map((i) => unmarked(i.title)).join(", ");
  const run = async (leaving: boolean) => {
    // Cancelling stops one that runs, which is not what the user asked. As the page goes away there is no time to look.
    if (!leaving) {
      const { state } = await api<TaskLine>("/tasks/" + id);
      if (state === "cancelled") return;
      if (state !== "backlog") throw new Error(t(state === "queued" ? "detail.wait.notDroppedQueued" : "detail.wait.notDropped"));
    }
    await api(`/tasks/${id}/cancel`, { reason: "" });
  };
  undoable(t("detail.wait.dropped"), run, {
    change: both(
      onTasks([id], (x) => ({ ...x, state: "cancelled" })),
      leftBehind(id),
      ...(start === "ask" ? [oneLess] : []),
    ),
    sub: unmarked(task) + (left && "\n" + t("detail.wait.leaves", { titles: left })),
    ms: left ? 8_000 : 5_000,
  });
}
