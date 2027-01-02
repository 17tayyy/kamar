import { needsAgent } from "~/components/work/Decision";
import { copyLink } from "~/components/work/Menu";
import { movable, moveTask } from "~/components/work/MoveTask";
import { stopTask } from "~/components/work/StopTask";
import { toast } from "~/components/Toast";
import { act, answered, begin, duplicateTask, moved, onTasks, sayOverlaps, undoable, type Overlap } from "~/data/act";
import { api, peek } from "~/data/api";
import { answeredOne, asks, both, goesIn, lineOf, onEnded, taken, type BoardEnded, type BoardIssue, type BoardOption, type BoardWait, type Group, type Placed } from "~/data/board";
import { draftOf, send as sendDraft, setDraft } from "~/data/drafts";
import type { FrameComputer, FrameData, FrameProject } from "~/data/frame";
import { leaveProposal, proposalWork } from "~/data/proposals";
import { workHere } from "~/data/prs";
import { issueWork, setupAddress, workAddress, workOf } from "~/data/whole";
import { t, type Key } from "~/i18n";
import { navigate } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { unsettle } from "./inboxView";
import { hold, landFrom } from "./land";
import { dropIdea, dropIssue, ideaToIssue, moveOwn, putIdeaFirst, putOwnFirst, repoFor, started } from "./ownActions";
import { dropWait } from "./waitActions";

// addressOf is where a card opens: beside the board in the group that shows it, in the inbox when it asks the user or no
// group does, or the pull request itself where nothing of kamar's has it.
export function addressOf(p: Placed, group?: Group): string | undefined {
  const id = workOf(p);
  if (id) {
    const its = p.column === "waiting" && goesIn(p.card) ? "working" : p.column;
    return setupAddress(id) ?? workAddress(id, p.column === "waiting" && asks(p.card) ? its : (group ?? its));
  }
  return p.column === "ended" ? p.card.url : undefined;
}

export const isAway = (address?: string) => !!address && /^https?:/.test(address);

function openAt(to: string) {
  if (isAway(to)) window.open(to, "_blank", "noopener");
  else navigate(to);
}

// startIssue starts an issue, or says why it does not when it goes after another. It asks for the repository when kamar
// does not know it, and gives the task once there is one.
export async function startIssue(issue: BoardIssue, projects: FrameProject[]): Promise<string | undefined> {
  if (issue.starts === "after") {
    toast(t("board.behind", { title: behind(issue) }), { kind: "info", ms: 6_000, sub: unmarked(issue.title) });
    return undefined;
  }
  const line = lineOf({ column: "issues", card: issue });
  if (line) return (await act(() => begin(line.id), { change: onTasks([line.id], (x) => ({ ...x, state: "queued" })) })) ? line.id : undefined;
  const repo = await repoFor(issue, projects);
  if (!repo) return undefined;
  const { issue: ref = "", kind } = issue;
  let task: string | undefined;
  await act(
    async () => {
      const took = await api<{ id: string; overlaps?: Overlap[] }>("/issues/take", { ref, kind, repo, start: true });
      task = took.id;
      sayOverlaps(took);
    },
    { change: kind ? both(taken(issue), started(kind, ref)) : taken(issue) },
  );
  return task;
}

export const behind = (issue: BoardIssue) => (issue.after || []).map((a) => (a.title && unmarked(a.title)) || a.issue || a.task).join(", ");

// answerWith picks an option of a question. It goes to kamar once there is no undoing it.
export function answerWith(wait: BoardWait, o: BoardOption) {
  const id = wait.task!;
  const send = () => api(`/tasks/${id}/answer`, { option: o.option });
  // Looking at it oneself leaves the question where it is.
  if (o.does === "look") {
    navigate(workHere(id));
    return void act(send);
  }
  // Any other that has no agent go on ends the task, one way or another. What was half written is not for the next question.
  undoable(t("board.answered", { label: unmarked(o.label) }), () => send().then(() => setDraft(id, "")), {
    change: both(needsAgent(o) ? answered(id) : onTasks([id], () => undefined), answeredOne(wait, !needsAgent(o))),
    sub: unmarked(wait.title),
  });
}

// answerText answers a question in words, which come back to their box when the user undoes it or kamar refuses it.
export function answerText(wait: BoardWait) {
  const id = wait.task!;
  const answer = draftOf(id).trim();
  if (!answer) return;
  const settle = sendDraft(id, answer);
  undoable(t("board.answeredText"), () => api(`/tasks/${id}/answer`, { answer }).then(() => settle(true)), {
    change: both(answered(id), answeredOne(wait)),
    sub: unmarked(wait.title),
    undone: () => settle(false),
  });
}

function startScheduled(wait: BoardWait) {
  const line = lineOf({ column: "waiting", card: wait })!;
  return act(async () => sayOverlaps(await api<{ overlaps?: Overlap[] }>(`/tasks/${line.id}/start`, {})), {
    change: both(
      onTasks([line.id], (x) => ({ ...x, state: "queued" })),
      answeredOne(wait),
    ),
  });
}

// tryAgain has a task that did not work out go on, with what the user says to change if they say it.
export function tryAgain(id: string, title: string, answer = t("board.again")) {
  return act(() => api(`/tasks/${id}/answer`, { answer }), {
    change: onTasks([id], (x) => ({ ...x, state: "queued" })),
    says: t("board.againSaid"),
    sub: unmarked(title),
  });
}

export type Lacking = Pick<BoardEnded, "task" | "title" | "machine" | "lacks">;

// publishingSays is what becomes of a pull request its computer is to open: now, or once that is on or connected again.
// computers are those of the frame, kamar's server always among them: with none it has not loaded, and nothing is said.
export function publishingSays(machine: string | undefined, computers: FrameComputer[] = []): string | undefined {
  if (!machine || machine === "server") return t("board.publishing");
  if (!computers.length) return undefined;
  const its = computers.find((c) => c.name === machine);
  if (its?.online) return t("board.publishing");
  return t(its ? "board.publishLater" : "board.publishAway", { machine });
}

// publishAgain has kamar open the pull request it could not, or push the branch, on the computer that has it.
// publishes says it of a card whose pull request is on its way.
export const publishes = (card: BoardEnded, { computers }: Pick<FrameData, "computers">) => (card.publishing ? publishingSays(card.machine, computers) : undefined);

export function publishAgain({ task: id = "", title, lacks }: Lacking) {
  const sub = unmarked(title);
  return act(
    async () => {
      const took = await api<{ publishing?: boolean; machine?: string }>(`/tasks/${id}/publish`, {});
      if (!took.publishing) return void toast(t(lacks === "branch" ? "board.pushed" : "board.published"), { sub });
      // kamar may have waited a minute for that computer: what counts is how it is by now.
      const says = publishingSays(took.machine, (peek("/frame").data as FrameData | undefined)?.computers);
      if (says) toast(says, { kind: "info", ms: 8_000, sub });
    },
    {
      change: both(
        onEnded(id, (c) => ({ ...c, publishing: true })),
        onTasks([id], (x) => ({ ...x, publishing: true })),
      ),
      sub,
    },
  );
}

// leaveIt takes a work that did not work out, or has no pull request, off the inbox and the board, and leaves it in the
// history as it is.
export const leaveIt = ({ task: id = "", title }: Pick<BoardEnded, "task" | "title">) =>
  undoable(t("board.leftSaid"), () => api(`/tasks/${id}/leave`, {}), { change: onEnded(id, () => undefined), sub: unmarked(title) });

// leaveMissing takes an accepted proposal off the inbox, with the issues that are missing left uncreated.
function leaveMissing({ proposal = "", title }: BoardWait) {
  return leaveProposal(proposal, unmarked(title), () => unsettle(proposalWork(proposal)));
}

function putFirst(id: string, title: string) {
  return act(() => api(`/tasks/${id}/start-mode`, { move: "top" }), { change: moved(id, "top"), says: t("board.isFirst"), sub: unmarked(title) });
}

export function copyAddress(to: string) {
  const done = () => toast(t("common.linkCopied"));
  if (isAway(to)) navigator.clipboard?.writeText(to).then(done, () => {});
  else copyLink(to, done);
}

export type Does =
  | "open"
  | "page"
  | "issue"
  | "start"
  | "first"
  | "again"
  | "publish"
  | "leave"
  | "anew"
  | "move"
  | "merge"
  | "hold"
  | "github"
  | "link"
  | "close"
  | "reopen"
  | "revert"
  | "stop"
  | "drop"
  | "duplicate"
  | "delete"
  | "on"
  | "off";

export interface Action {
  does: Does;
  label: Key;
  // run gives what comes after it, as the task of an issue that starts, for who had the card open.
  run: () => unknown;
}

// onGitHub is the way to a pull request there, in the menu of all that has one.
export const onGitHub = (url: string): Action => ({ does: "github", label: "prs.github", run: () => window.open(url, "_blank", "noopener") });

// Around is what a card does not say of itself: the projects and the computers there are, whether it is the first of its
// column, whatever project is shown, and the group of the board it is in, on the board.
export interface Around {
  frame: Pick<FrameData, "projects" | "computers">;
  first: boolean;
  group?: Group;
}

// actionsOf are what can be done now with a card, in the order of its menu.
export function actionsOf(p: Placed, { frame, first, group }: Around): Action[] {
  if ((p.column === "ideas" || p.column === "issues") && !workOf(p) && !p.card.task) return [];
  const computers = frame.computers.length;
  const line = lineOf(p);
  const own = p.column === "issues" && p.card.kind === "kamar" && !p.card.task ? p.card : undefined;
  const to = addressOf(p, group);
  const out: Action[] = [];
  if (to) out.push({ does: "open", label: "board.menu.open", run: () => openAt(to) });
  if (p.column === "ideas") {
    const make = async () => {
      const ref = await ideaToIssue(p.card, frame.projects);
      return ref && issueWork("kamar", ref);
    };
    out.push({ does: "issue", label: "own.isIssue", run: make });
    if (!first) out.push({ does: "first", label: "board.menu.first", run: () => putIdeaFirst(p.card) });
  }
  if (p.column === "issues") {
    if (p.card.starts !== "after") out.push({ does: "start", label: "board.menu.start", run: () => startIssue(p.card, frame.projects) });
    if (line && !first) out.push({ does: "first", label: "board.menu.first", run: () => putFirst(line.id, line.task) });
    if (own && !first) out.push({ does: "first", label: "board.menu.first", run: () => putOwnFirst(own) });
    if (own && computers > 1) out.push({ does: "move", label: "board.menu.move", run: () => moveOwn(own, frame.computers) });
  }
  if (p.column === "waiting" && p.card.kind === "scheduled") out.push({ does: "start", label: "board.menu.start", run: () => startScheduled(p.card) });
  const lacks = p.column === "ended" && p.card.lacks ? p.card : undefined;
  if (lacks && !lacks.publishing) out.push({ does: "publish", label: lacks.lacks === "branch" ? "board.menu.push" : "board.menu.publish", run: () => publishAgain(lacks) });
  // A work that is done and only lacks its pull request has nothing to go on with, nor to start again.
  const unfinished = p.column === "ended" && p.card.kind === "failed" && !(lacks?.lacks === "pull" && lacks.state === "done") ? p.card : undefined;
  if (lacks?.lacks === "branch" && lacks.can_go_on && line) out.push({ does: "again", label: "board.menu.goOn", run: () => tryAgain(line.id, line.task, t("board.goOnPush")) });
  else if (unfinished?.can_go_on && line) out.push({ does: "again", label: "board.menu.again", run: () => tryAgain(line.id, line.task) });
  if (unfinished && !unfinished.can_go_on && line) out.push({ does: "anew", label: "board.menu.anew", run: () => duplicateTask(line, true) });
  if (p.column === "waiting" && p.card.kind === "pull" && p.card.pull) {
    const { pull, head_sha: sha, risk, auto, pending, red, waits_turn: turn } = p.card.pull;
    const { title } = p.card;
    if (!auto || turn)
      out.push({ does: "merge", label: auto ? "prs.turn.next" : "detail.merge", run: () => landFrom({ pull, title, sha, high: risk === "high", unsure: red, pending, turn }) });
    if (auto) out.push({ does: "hold", label: "prs.hold", run: () => hold({ pull, title }) });
  }
  if (line && computers > 1 && movable(line) && line.state !== "done") out.push({ does: "move", label: "board.menu.move", run: () => moveTask(line) });
  const url = p.column === "waiting" ? p.card.pull?.url || p.card.decisions?.url : p.column === "ended" ? p.card.url : undefined;
  // One of nothing of kamar's opens there already.
  if (url && !isAway(to)) out.push(onGitHub(url));
  if (to) out.push({ does: "link", label: "board.menu.link", run: () => copyAddress(to) });
  if (line && (line.state === "running" || line.state === "queued" || line.state === "waiting"))
    out.push({ does: "stop", label: line.state === "queued" ? "board.menu.unqueue" : "board.menu.stop", run: () => stopTask(line) });
  if (p.column === "waiting" && p.card.missing && p.card.proposal) out.push({ does: "leave", label: "board.menu.leave", run: () => leaveMissing(p.card) });
  if (p.column === "ended" && p.card.kind === "failed") out.push({ does: "leave", label: "board.menu.leave", run: () => leaveIt(p.card) });
  if (p.column === "ideas") out.push({ does: "drop", label: "own.drop", run: () => dropIdea(p.card) });
  if (own) out.push({ does: "drop", label: "own.drop", run: () => dropIssue(own) });
  if (line?.state === "backlog") out.push({ does: "drop", label: "own.drop", run: () => dropWait({ ...line, start: p.column === "waiting" ? "ask" : undefined }) });
  return out;
}
