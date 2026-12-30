import { closesError, needsAgent } from "~/components/work/Decision";
import { effectOf, labelOf } from "~/components/work/PullDecision";
import { toast } from "~/components/Toast";
import { act, answered, begin, onTasks, undoable } from "~/data/act";
import { api, apply, peek } from "~/data/api";
import { both, oneLess, type Board, type BoardWait } from "~/data/board";
import { draftOf, send as sendDraft } from "~/data/drafts";
import type { Change } from "~/data/live";
import { pullOf, pullWork, type Work } from "~/data/whole";
import { drafted, type Decision, type PullQuestion, type PullQuestions, type TaskView, type WaitsTurn } from "~/data/work";
import { t, type Key } from "~/i18n";
import { checkState, type Activity } from "~/components/work/PullActivity";
import { plain as unmarked } from "~/work/fold";
import { turnText } from "~/work/pull";
import { onGitHub, type Action, type Lacking } from "./boardActions";
import { close, reopen, revert, type Sure, type Target } from "./land";
import { askedAfter, isAfter } from "./short";

export type Deed = "start" | "tell" | "stop" | "answer" | "secret" | "without" | "merge" | "hold" | "changes" | "publish" | "resume" | "anew" | "apart" | "leave" | "drop";

// asksOf is the question a task waits on: its agent's, or that of one of kamar's own stops.
export const asksOf = (task?: TaskView): Decision | undefined => (task && (task.state === "waiting" || task.state === "needs_human") ? task.decision : undefined);

// deedsOf are what can be done with a work as it stands, the main one first. One behind another does not start.
export function deedsOf(work: Work, behind = false): Deed[] {
  const { task, pull, auto, marked, own, went_in } = work;
  const merge: Deed[] = pull?.state !== "open" && pull?.state !== "draft" ? [] : auto ? (pull.waits_turn ? ["merge", "hold"] : ["hold"]) : marked ? ["merge", "hold"] : ["merge"];
  const lacks: Deed[] = pull?.state !== "merged" && (task?.unopened || task?.unpushed) ? ["publish"] : [];
  // GitHub takes no review of one's own pull request.
  if (!task) return merge.length && !own ? [...merge, "changes"] : merge;
  switch (task.state) {
    case "backlog":
      return behind ? ["drop"] : ["start", "drop"];
    case "queued":
      return ["stop"];
    case "running":
      return ["tell", "stop"];
    case "waiting":
      if (task.secret) return task.can_go_on ? ["secret", "without"] : ["secret"];
      return task.decision || task.can_go_on ? ["answer"] : [];
    case "done":
      if (task.unopened) return task.can_go_on ? ["publish", "changes"] : ["publish"];
      // Its agent goes on until its pull request is merged or closed, and with none at all too.
      return task.can_go_on && (merge.length || !pull) ? [...merge, "changes"] : merge;
    case "needs_human":
    case "not_done":
    case "failed":
    case "cancelled": {
      // What got in is not done again, though its task did not end well.
      if (went_in) return [];
      if (asksOf(task)) return ["answer", ...lacks, ...merge];
      if (!task.can_go_on && pull?.state === "merged") return isAfter(work) && askedAfter(task) ? ["apart"] : [];
      // To merge what did not work out is for the user to choose, and not what kamar would do.
      const again: Deed = task.can_go_on ? "resume" : "anew";
      return task.state === "cancelled" ? [...lacks, ...merge, again] : [...lacks, again, ...merge];
    }
    default:
      return [];
  }
}

// goesInOf says whether a pull request goes in on its own, and when, or why it did not, and behind which one it waits for
// its turn to catch up with its base; nothing when none is so.
export function goesInOf({ auto, stayed, marked, waits_turn }: Pick<Work, "auto" | "stayed" | "marked"> & { waits_turn?: WaitsTurn }): string {
  const why = !auto && stayed ? t(`prs.${marked ? "marked" : "stayed"}.${stayed}` as Key) : "";
  if (waits_turn) return [why, turnText(waits_turn), auto && t("prs.turn.then")].filter(Boolean).join(". ");
  return auto ? t("prs.waits") : why;
}

// undoneOf says which pull request undoes a merged one, or that kamar is making it.
export const undoneOf = ({ reverted_by: n, undoing }: { reverted_by?: number; undoing?: boolean }) => (n ? t("prs.undone", { n }) : undoing ? t("prs.undoing") : "");

// lackOf is a task whose pull request or branch kamar could not publish, as its card says it.
export const lackOf = (task: TaskView): Lacking => ({ task: task.id, title: task.task, machine: task.machine, lacks: task.unpushed ? "branch" : "pull" });

// optionsOf are the options of a question, the recommended one first, which is the order their numbers follow.
export function optionsOf(task: TaskView) {
  const d = asksOf(task);
  if (!d) return [];
  const no_agent = d.no_agent || !task.can_go_on;
  return [...d.options]
    .sort((x, y) => Number(y.option === d.recommended) - Number(x.option === d.recommended))
    .map((o) => ({ ...o, recommended: o.option === d.recommended, off: no_agent && needsAgent(o) }));
}

// unsettled are the decisions of a pull request that wait for the user: one they left to talk over still does.
export const unsettled = (pq?: PullQuestions) => (pq?.questions ?? []).filter((q) => !q.answer || q.answer.choice === "talk");

// drafting says whether kamar is to draft the review comment of a decision, as it does once the user has one of someone
// else's pull request changed.
export const drafting = (pq: PullQuestions, q: PullQuestion) => q.answer?.choice === "change" && !pq.task && !q.answer.task && !q.answer.draft;

// pending are the decisions that still take something of the user: those unsettled, and those whose review comment they
// have to publish or drop, already drafted or not.
export const pending = (pq: PullQuestions) => pq.questions.filter((q) => unsettled(pq).includes(q) || drafted(q.answer) || drafting(pq, q));

// chosen is what is left of the decisions once the user settles one, before kamar says what came of it.
export const chosen = (pq: PullQuestions, id: string, choice: "keep" | "change" | "talk"): PullQuestions => ({
  ...pq,
  questions: pq.questions.map((q) => (q.id === id ? { ...q, answer: { ...q.answer, choice, draft: undefined } as PullQuestion["answer"] } : q)),
});

// nextOf is the one the numbers pick an option of: those to talk over come last.
export const nextOf = (pq?: PullQuestions) => unsettled(pq).find((q) => !q.answer) ?? unsettled(pq)[0];

// choicesOf are the options of a decision of a pull request, in the order of those of a question.
export const choicesOf = (pq: PullQuestions, q: PullQuestion) =>
  q.ask.options
    .map((o, i) => ({ do: o.do, option: i + 1, label: labelOf(o.do, q), effect: effectOf(o.do, !!pq.task), recommended: i + 1 === q.ask.recommended }))
    .filter((o) => o.do !== "talk" || q.answer?.choice !== "talk")
    .sort((x, y) => Number(y.recommended) - Number(x.recommended));

// inWords says whether a question also takes an answer of the user's own.
export const inWords = (task: TaskView) => !!task.can_go_on && !(task.decision && closesError(task.decision));

// waitOf is the question of a task as the board's card has it, for what answers that.
export const waitOf = (task: TaskView): BoardWait => ({ key: "", kind: "question", task: task.id, title: task.task });

export async function start(task: TaskView) {
  await act(() => begin(task.id), { change: onTasks([task.id], (x) => ({ ...x, state: "queued" })) });
}

async function send(key: string, run: (text: string) => Promise<unknown>, said: { change?: Change; says: string; sub: string }) {
  const text = draftOf(key).trim();
  if (!text) return false;
  const settle = sendDraft(key, text);
  const took = await act(() => run(text), said);
  settle(took);
  return took;
}

export const tell = (task: TaskView) => send(task.id, (text) => api(`/tasks/${task.id}/say`, { text }), { says: t("detail.told"), sub: unmarked(task.task) });

// giveSecret shows the task going on only once kamar has the key: before, its field would leave with what was written.
export async function giveSecret(task: TaskView, value: string) {
  const took = await act(() => api(`/tasks/${task.id}/secret`, { name: task.secret, value }));
  if (!took) return false;
  apply(both(answered(task.id), oneLess)).done();
  toast(t("secret.saved", { name: task.secret! }), { sub: unmarked(task.task) });
  return true;
}

// goWithout has the agent of a task go on without the key it lacks.
export function goWithout(task: TaskView) {
  const name = task.secret!;
  undoable(t("detail.withoutSaid", { name }), () => api(`/tasks/${task.id}/answer`, { answer: t("detail.withoutSays", { name }) }), {
    change: both(answered(task.id), oneLess),
    sub: unmarked(task.task),
  });
}

// changesKey is where what the user wants changed waits until they send it.
export const changesKey = ({ task, pull }: Work) => task?.id ?? "changes:" + pull!.pull;

// askChanges has the agent of a task go on with what the user wants changed, and asks someone else for it on GitHub.
export function askChanges(work: Work) {
  const { task, pull } = work;
  if (task) {
    const goesOn = onTasks([task.id], (x) => ({ ...x, state: "queued" }));
    // Its pull request waited, unless it went in on its own, and waits no more.
    const waited = (pull?.state === "open" || pull?.state === "draft") && !work.auto && !pull.waits_turn && !(work.decisions && pending(work.decisions).length);
    return send(task.id, (answer) => api(`/tasks/${task.id}/answer`, { answer }), {
      change: waited ? both(goesOn, oneLess) : goesOn,
      says: t("detail.changesSent"),
      sub: unmarked(task.task),
    });
  }
  return send(changesKey(work), (body) => api(`/pulls/${pullWork(pull!.pull)}/act`, { action: "request_changes", body }), {
    says: t("detail.changesOnGitHub"),
    sub: unmarked(pull!.title),
  });
}

// whyKey is where the reason of a decision waits until the user takes it.
export const whyKey = (pq: PullQuestions, q: PullQuestion) => `why:${pq.pull}:${q.id}`;

const settled = (pull: string, id: string, choice: "keep" | "change" | "talk"): Change => {
  return (path, data) => {
    if (path.startsWith("/work/")) {
      const work = data as Work;
      return work.decisions?.pull === pull ? { ...work, decisions: chosen(work.decisions, id, choice) } : data;
    }
    if (path.split("?")[0] !== "/board") return data;
    const board = data as Board;
    const waiting = board.waiting.flatMap((w) => {
      if (w.decisions?.pull !== pull) return [w];
      const decisions = chosen(w.decisions, id, choice);
      if (pending(decisions).length) return [{ ...w, decisions }];
      // With them settled, the pull request or the question they came with still waits.
      return w.kind === "decisions" ? [] : [{ ...w, decisions: undefined }];
    });
    return { ...board, waiting };
  };
};

// sendsBack says whether an option of a decision has the pull request's task go on to change it: until that ends, there is
// nothing to merge.
export const sendsBack = (pq: PullQuestions, q: PullQuestion, o: { do?: string }) => o.do === "change" && !!pq.task && !q.answer?.task;

// decide settles a decision of a pull request, and says whether nothing else of them waits but what the user left to
// talk over. alone says its work waits for nothing but its decisions.
export function decide(pq: PullQuestions, q: PullQuestion, o: ReturnType<typeof choicesOf>[number], alone = true): boolean {
  const note = draftOf(whyKey(pq, q)).trim();
  const left = pending(chosen(pq, q.id, o.do));
  const back = sendsBack(pq, q, o);
  const chose = settled(pq.pull, q.id, o.do);
  const change = back
    ? both(
        chose,
        onTasks([pq.task!], (x) => (["running", "stopping", "queued"].includes(x.state) ? x : { ...x, state: "queued" })),
      )
    : chose;
  const settle = sendDraft(whyKey(pq, q), note);
  const run = () => api(`/pulls/${pq.repo}/${pq.number}/decisions/${q.id}`, note ? { option: o.option, note } : { option: o.option });
  undoable(t("pd.chose", { label: unmarked(o.label) }), () => run().then(() => settle(true)), {
    change: left.length || !(alone || back) ? change : both(change, oneLess),
    sub: unmarked(pq.title),
    undone: () => settle(false),
  });
  return left.every((x) => x.answer?.choice === "talk");
}

// sureOf says why to ask before merging, if there is a reason: nothing else asks.
export function sureOf({ task, pull }: Work, activity?: Pick<Activity, "checks">): Sure | undefined {
  const gates = task?.rounds?.findLast((r) => r.gates?.length)?.gates || [];
  const failed = (activity?.checks ?? []).filter((c) => checkState(c) === "fail");
  const red = [...gates.filter((g) => !g.passed && !g.skipped).map((g) => g.name), ...failed.map((c) => c.name)];
  const high = !!pull?.brief?.risks?.some((r) => r.level === "high");
  return high || red.length ? { high, red: [...new Set(red)] } : undefined;
}

// targetOf is the pull request of a work for its merge, with what the app knows of its checks: kamar reads them again
// from GitHub before it merges, and the commit the user saw is the one that goes in.
export function targetOf(work: Work): Target {
  const pull = work.pull!;
  const activity = peek(`/pulls/${pullWork(pull.pull)}/activity`).data as Activity | undefined;
  const sure = sureOf(work, activity);
  return {
    pull: pull.pull,
    title: pull.title,
    sha: pull.head_sha,
    high: sure?.high,
    red: sure?.red,
    pending: activity?.checks?.some((c) => checkState(c) === "running"),
    turn: pull.waits_turn,
  };
}

// pullActions are what the menu of a work has for its pull request, besides what can be done from its foot.
export function pullActions(work: Work): Action[] {
  const { pull, task } = work;
  const url = pullOf(work)?.url;
  const out: Action[] = url ? [onGitHub(url)] : [];
  if (!pull) return out;
  const on = { pull: pull.pull, title: pull.title };
  const busy = task && ["running", "stopping", "queued"].includes(task.state);
  if ((pull.state === "open" || pull.state === "draft") && !busy) out.push({ does: "close", label: "prs.closeIt", run: () => close(on) });
  if (pull.state === "closed") out.push({ does: "reopen", label: "prs.reopen", run: () => reopen(on) });
  if (pull.state === "merged" && pull.merged_alone && !pull.reverted_by && !pull.undoing) out.push({ does: "revert", label: "prs.revert", run: () => revert(on) });
  return out;
}
