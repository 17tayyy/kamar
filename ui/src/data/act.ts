import { dismiss, toast } from "~/components/Toast";
import { t as say } from "~/i18n";
import { navigate } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { hold } from "~/version";
import { api, apply, changed } from "./api";
import { anew, withOrder, withTasks, type Board } from "./board";
import { withTasks as withoutRows, type History } from "./history";
import type { Change } from "./live";
import { withTasks as withRows, type Prs } from "./prs";
import type { AutostartLook, Status, TaskLine } from "./work";
import type { Work } from "./whole";

interface Said {
  // change is what the action does to what is on screen, shown as the user presses.
  change?: Change;
  // says announces the action as the user presses; leave it out when the change is in sight.
  says?: string;
  sub?: string;
  // failed says that it was not done, given kamar's reason; without it the reason goes alone.
  failed?: (why: string) => void;
}

// act does something the user asked for: it shows at once, then goes to kamar, and goes back with the reason when
// kamar does not take it. It tells whether kamar did.
export async function act(run: () => Promise<unknown>, { change, says, sub, failed }: Said = {}): Promise<boolean> {
  const pending = change && apply(change);
  const said = says ? toast(says, { sub }) : undefined;
  try {
    await run();
    if (pending) pending.done();
    else changed();
    return true;
  } catch (e) {
    pending?.undo();
    if (said !== undefined) dismiss(said);
    const why = (e as Error).message;
    if (failed) failed(why);
    else toast(why, { kind: "error", sub });
    return false;
  }
}

// Held is what waits to be done, stopped, until one of these is called, once. again lets it go on, with its whole time to
// undo it, unless another still holds it. drop leaves it for good, and says whether it was still to be done.
export interface Held {
  again: () => void;
  drop: () => boolean;
}

// undoable does it once the time to undo it is over: what it changes shows at once, and comes back when the user undoes
// it or kamar does not take it. undone runs in both cases. It gives back how to hold it, still changed on screen, which
// gives nothing once it is done or undone.
export function undoable(
  says: string,
  run: () => Promise<unknown>,
  { change, sub, undone, ms = 5000 }: Omit<Said, "failed"> & { undone?: () => void; ms?: number } = {},
): () => Held | undefined {
  const pending = change && apply(change);
  const release = hold();
  const back = () => {
    release();
    pending?.undo();
    undone?.();
  };
  let over = false;
  let holders = 0;
  let stop = () => {};
  const start = () => {
    const timer = window.setTimeout(async () => {
      over = true;
      try {
        await run();
        release();
        if (pending) pending.done();
        else changed();
      } catch (e) {
        back();
        toast((e as Error).message, { kind: "error", sub });
      }
    }, ms);
    const undo = () => {
      if (over) return;
      over = true;
      stop();
      back();
    };
    const id = toast(says, { sub, kind: "info", ms, undo });
    stop = () => {
      window.clearTimeout(timer);
      dismiss(id);
    };
  };
  start();
  return () => {
    if (over) return undefined;
    holders++;
    stop();
    // Its notice takes a moment to leave, and may still be undone in it: then there is nothing to start nor to drop.
    return {
      again: () => {
        holders--;
        if (!over && !holders) start();
      },
      drop: () => {
        if (over) return false;
        over = true;
        stop();
        release();
        pending?.done();
        return true;
      },
    };
  };
}

// onTasks changes these tasks wherever they are listed, or takes them out when to gives nothing.
export function onTasks(ids: string[], to: (t: TaskLine) => TaskLine | undefined): Change {
  const list = (tasks: TaskLine[]) => (tasks.some((t) => ids.includes(t?.id)) ? tasks.flatMap((t) => (ids.includes(t.id) ? (to(t) ?? []) : t)) : tasks);
  return (path, data) => {
    const page = path.split("?")[0];
    if (page === "/tasks" && Array.isArray(data)) return list(data as TaskLine[]);
    if (ids.some((id) => page === "/tasks/" + id)) return to(data as TaskLine) ?? data;
    if (page === "/board") return withTasks(data as Board, ids, to);
    if (page === "/prs") return withRows(data as Prs, ids, to);
    if (page === "/history") return withoutRows(data as History, ids, (id) => to({ id, state: "done", repo: "", task: "", created: "" })?.state);
    if (page.startsWith("/work/")) return onWork(data as Work, ids, to);
    if (page !== "/status") return data;
    const s = data as Status;
    const next = { ...s };
    let same = true;
    for (const key of ["running", "queued", "waiting_for_user", "ended_last_day", "asking_ok", "demoted"] as const) {
      if (!s[key]) continue;
      next[key] = list(s[key]);
      same &&= next[key] === s[key];
    }
    return same ? data : next;
  };
}

function onWork(work: Work, ids: string[], to: (t: TaskLine) => TaskLine | undefined): Work {
  const task = work.task && ids.includes(work.task.id) ? to(work.task) : undefined;
  return task ? { ...work, task: task as Work["task"] } : work;
}

// answered is a task that goes on with what the user told it.
export function answered(id: string): Change {
  return onTasks([id], (t) => ({ ...t, state: "queued", question: undefined, secret: undefined, decision: undefined }));
}

// Place is where a task of the backlog goes: first, last, or just before or below another.
export type Place = "top" | "bottom" | { before: string } | { below: string };

// below is the place just under the task that follows id in a list, or none for the last of it. The backlog may have more
// in between than the list shows, such as tasks of other projects and issues of kamar's own: one place down would only
// pass one of them.
export function below(id: string, list: { id: string }[]): Place | undefined {
  const at = list.findIndex((t) => t.id === id);
  return at >= 0 && at + 1 < list.length ? { below: list[at + 1].id } : undefined;
}

// place puts a task of the backlog somewhere else in it.
export function place(id: string, to: Place) {
  return act(() => api(`/tasks/${id}/start-mode`, typeof to === "string" ? { move: to } : to), { change: moved(id, to) });
}

// moved is the backlog with a task in another place.
export function moved(id: string, to: Place): Change {
  return (path, data) => {
    if (path.split("?")[0] === "/board") return withOrder(data as Board, (list) => placed(list, (i) => i.task || "", id, to));
    if (path.split("?")[0] === "/autostart") {
      const look = data as AutostartLook;
      return look.tasks ? { ...look, tasks: placed(look.tasks, (o) => o.task, id, to) } : data;
    }
    if (path.split("?")[0] !== "/tasks" || !Array.isArray(data)) return data;
    const backlog = (data as TaskLine[]).filter((t) => t.state === "backlog").sort((a, b) => (a.position ?? 0) - (b.position ?? 0));
    const at = new Map(placed(backlog, (t) => t.id, id, to).map((t, i) => [t.id, i]));
    return (data as TaskLine[]).map((t) => (at.has(t.id) ? { ...t, position: at.get(t.id) } : t));
  };
}

function placed<T>(list: T[], idOf: (x: T) => string, id: string, to: Place): T[] {
  const from = list.findIndex((x) => idOf(x) === id);
  if (from < 0) return list;
  const rest = list.filter((_, i) => i !== from);
  const find = (other: string) => rest.findIndex((x) => idOf(x) === other);
  const beside = typeof to === "string" ? -1 : "below" in to ? find(to.below) + 1 || -1 : find(to.before);
  const at = to === "top" ? 0 : beside >= 0 ? beside : rest.length;
  return [...rest.slice(0, at), list[from], ...rest.slice(at)];
}

// onStatus changes kamar's status, in every project it is shown for.
export function onStatus(to: (s: Status) => Status): Change {
  return (path, data) => (path.split("?")[0] === "/status" ? to(data as Status) : data);
}

// duplicateTask makes another task that asks the same, and starts it or leaves it in the backlog. It gives its id once
// kamar has it.
export async function duplicateTask(task: Pick<TaskLine, "id" | "task">, start: boolean): Promise<string | undefined> {
  const says = start ? say("task.retried") : say("task.duplicated");
  const sub = unmarked(task.task);
  const said = toast(says, { sub });
  const pending = start ? apply(anew(task.id)) : undefined;
  try {
    const added = await api<{ id: string; overlaps?: Overlap[] }>(`/tasks/${task.id}/duplicate`, { start });
    if (pending) pending.done();
    else changed();
    dismiss(said, true);
    toast(says, { sub, open: () => navigate("/tasks/" + added.id), ms: 4_000 });
    sayOverlaps(added);
    return added.id;
  } catch (e) {
    pending?.undo();
    dismiss(said);
    toast((e as Error).message, { kind: "error", sub });
    return undefined;
  }
}

// Overlap is another task at work or an open pull request that touches the files of a task.
export interface Overlap {
  task?: string;
  pull?: number;
  title: string;
  // queued says the task waits in the queue.
  queued?: boolean;
}

// sayOverlaps says which other work touches the files of a task just started, or left in the backlog to start on its own,
// by what kamar answered to it.
export function sayOverlaps({ overlaps, state }: { overlaps?: Overlap[]; state?: string }) {
  if (!overlaps?.length) return;
  const named = overlaps.map((o) => `${o.pull ? "#" + o.pull : o.task} ${unmarked(o.title)}` + (o.queued ? ` (${say("state.queued").toLowerCase()})` : ""));
  toast(say(state === "backlog" ? "task.overlapsWaiting" : "task.overlaps"), { kind: "info", ms: 10_000, sub: named.join(", ") });
}

// begin asks kamar to start a task of the backlog, and says which other work touches its files.
export async function begin(id: string, machine?: string) {
  sayOverlaps(await api<{ overlaps?: Overlap[] }>(`/tasks/${id}/start`, machine ? { machine } : {}));
}

// startTask queues a task of the backlog.
export function startTask(task: TaskLine, machine?: string) {
  return act(() => begin(task.id, machine), { change: onTasks([task.id], (t) => ({ ...t, state: "queued" })) });
}

// deleteTasks takes tasks out of sight at once, and deletes them once there is no undoing it.
export function deleteTasks(ids: string[], says: string, undone?: () => void) {
  undoable(says, () => Promise.all(ids.map((id) => api(`/tasks/${id}/delete`, {}))), { change: onTasks(ids, () => undefined), undone });
}
