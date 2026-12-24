import { needsAgent } from "~/components/work/Decision";
import { copyLink } from "~/components/work/Menu";
import { movable, moveTask } from "~/components/work/MoveTask";
import { stopTask } from "~/components/work/StopTask";
import { toast } from "~/components/Toast";
import { act, answered, moved, onTasks, sayOverlaps, startTask, undoable, type Overlap } from "~/data/act";
import { api } from "~/data/api";
import { both, lineOf, oneLess, taken, type BoardIssue, type BoardOption, type BoardWait, type Placed } from "~/data/board";
import { draftOf, giveBack, setDraft } from "~/data/drafts";
import { workHere } from "~/data/prs";
import { workAddress, workOf } from "~/data/whole";
import { t, type Key } from "~/i18n";
import { navigate } from "~/router";
import { hold, landFrom } from "./land";

// addressOf is where a card opens: its work beside the board, the inbox for what is decided there, or the issue itself
// where nothing of kamar's has it yet.
export function addressOf(p: Placed): string | undefined {
  const id = workOf(p);
  if (id) return workAddress(id, p.column);
  if (p.column === "waiting" && (p.card.kind === "proposal" || p.card.kind === "setup")) return "/inbox";
  return p.column === "issues" || p.column === "ended" ? p.card.url : undefined;
}

export const isAway = (address?: string) => !!address && /^https?:/.test(address);

export function openCard(p: Placed) {
  const to = addressOf(p);
  if (!to) return;
  if (isAway(to)) window.open(to, "_blank", "noopener");
  else navigate(to);
}

// startIssue starts an issue, or says why it does not when it goes after another.
export function startIssue(issue: BoardIssue) {
  if (issue.starts === "after") return toast(t("board.behind", { title: behind(issue) }), { kind: "info", ms: 6_000, sub: issue.title });
  const line = lineOf({ column: "issues", card: issue });
  if (line) return startTask(line);
  const { issue: ref = "", kind, repo = "" } = issue;
  return act(async () => sayOverlaps(await api<{ overlaps?: Overlap[] }>("/issues/take", { ref, kind, repo, start: true })), { change: taken(issue) });
}

export const behind = (issue: BoardIssue) => (issue.after || []).map((a) => a.title || a.task).join(", ");

// answerWith picks an option of a question. It goes to kamar once there is no undoing it.
export function answerWith(wait: BoardWait, o: BoardOption) {
  const id = wait.task!;
  const send = () => api(`/tasks/${id}/answer`, { option: o.option });
  // Looking at it oneself leaves the question where it is.
  if (o.does === "look") {
    navigate(workHere(id));
    return void act(send);
  }
  // Any other that has no agent go on ends the task, one way or another.
  undoable(t("board.answered", { label: o.label }), send, { change: both(needsAgent(o) ? answered(id) : onTasks([id], () => undefined), oneLess), sub: wait.title });
}

// answerText answers a question in words, which come back to their box when the user undoes it or kamar refuses it.
export function answerText(wait: BoardWait) {
  const id = wait.task!;
  const answer = draftOf(id).trim();
  if (!answer) return;
  setDraft(id, "");
  undoable(t("board.answeredText"), () => api(`/tasks/${id}/answer`, { answer }), {
    change: both(answered(id), oneLess),
    sub: wait.title,
    undone: () => giveBack(id, answer),
  });
}

export function startScheduled(wait: BoardWait) {
  const line = lineOf({ column: "waiting", card: wait })!;
  return act(async () => sayOverlaps(await api<{ overlaps?: Overlap[] }>(`/tasks/${line.id}/start`, {})), {
    change: both(
      onTasks([line.id], (x) => ({ ...x, state: "queued" })),
      oneLess,
    ),
  });
}

// tryAgain has a task that did not work out go on, with what the user says to change if they say it.
export function tryAgain(id: string, title: string, answer = t("board.again")) {
  return act(() => api(`/tasks/${id}/answer`, { answer }), {
    change: onTasks([id], (x) => ({ ...x, state: "queued" })),
    says: t("board.againSaid"),
    sub: title,
  });
}

function putFirst(id: string, title: string) {
  return act(() => api(`/tasks/${id}/start-mode`, { move: "top" }), { change: moved(id, "top"), says: t("board.isFirst"), sub: title });
}

export function copyAddress(to: string) {
  const done = () => toast(t("common.linkCopied"));
  if (isAway(to)) navigator.clipboard?.writeText(to).then(done, () => {});
  else copyLink(to, done);
}

export type Does = "open" | "start" | "first" | "again" | "move" | "merge" | "hold" | "github" | "link" | "close" | "reopen" | "revert" | "stop" | "duplicate" | "delete";

export interface Action {
  does: Does;
  label: Key;
  run: () => unknown;
}

// Around is what a card does not say of itself: how many computers there are, and whether it is the first of the issues.
export interface Around {
  computers: number;
  first: boolean;
}

// actionsOf are what can be done now with a card, in the order of its menu.
export function actionsOf(p: Placed, { computers, first }: Around): Action[] {
  const line = lineOf(p);
  const to = addressOf(p);
  const out: Action[] = [];
  if (to) out.push({ does: "open", label: "board.menu.open", run: () => openCard(p) });
  if (p.column === "issues") {
    if (p.card.starts !== "after") out.push({ does: "start", label: "board.menu.start", run: () => startIssue(p.card) });
    if (line && !first) out.push({ does: "first", label: "board.menu.first", run: () => putFirst(line.id, line.task) });
  }
  if (p.column === "waiting" && p.card.kind === "scheduled") out.push({ does: "start", label: "board.menu.start", run: () => startScheduled(p.card) });
  if (p.column === "ended" && p.card.kind === "failed" && p.card.can_go_on && line) out.push({ does: "again", label: "board.menu.again", run: () => tryAgain(line.id, line.task) });
  if (p.column === "waiting" && p.card.kind === "pull" && p.card.pull) {
    const { pull, head_sha: sha, risk, auto, pending, red } = p.card.pull;
    const { title } = p.card;
    if (auto) out.push({ does: "hold", label: "prs.hold", run: () => hold({ pull, title }) });
    else out.push({ does: "merge", label: "detail.merge", run: () => landFrom({ pull, title, sha, high: risk === "high", unsure: red, pending }) });
  }
  if (line && computers > 1 && movable(line) && line.state !== "done") out.push({ does: "move", label: "board.menu.move", run: () => moveTask(line) });
  if (to) out.push({ does: "link", label: "board.menu.link", run: () => copyAddress(to) });
  if (line && (line.state === "running" || line.state === "queued" || line.state === "waiting"))
    out.push({ does: "stop", label: line.state === "queued" ? "board.menu.unqueue" : "board.menu.stop", run: () => stopTask(line) });
  return out;
}
