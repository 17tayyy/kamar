import type { BoardEnded } from "~/data/board";
import type { Work } from "~/data/whole";
import type { Round, TaskView } from "~/data/work";
import { t, type Key } from "~/i18n";
import { stopText, whyWords } from "~/work/format";
import { reasonsOf } from "~/work/reasons";
import { placeName } from "~/components/work/MachinePicker";
import type { Deed } from "./workActions";

// Why a work did not work out, what the user can do about it and what each button does: in words of the user's, with the
// error of a program apart, for whoever wants it.

// What kamar would have the user do, by the reason: tells says that it has them write to its agent, which a work that
// cannot go on no longer has.
type Advice = "again" | "nothing" | "define" | "setup" | "checks" | "missing" | "reviewer" | "computer" | "worker" | "paused" | "disk" | "pull" | "base" | "publish" | "unknown";
const advice: Record<string, Advice | undefined> = {
  noChanges: "nothing",
  plannerAnswer: "define",
  setupFailed: "setup",
  gates: "checks",
  gatesUnchanged: "checks",
  proofs: "missing",
  proofsUnchanged: "missing",
  workMap: "missing",
  workMapUnchanged: "missing",
  reviewer: "reviewer",
  reviewerUnchanged: "reviewer",
  reviewerAgain: "reviewer",
  computerGone: "computer",
  computerGoneSince: "computer",
  workerStopped: "worker",
  workerStoppedByHand: "worker",
  computerPaused: "paused",
  conflicts: "pull",
  conflictsStill: "pull",
  failsMerged: "pull",
  baseBroken: "base",
  publishing: "publish",
  updatingPull: "publish",
};
const tells: Advice[] = ["again", "nothing", "checks", "missing", "reviewer", "pull"];
// What these say already ends with what to do.
const complete = ["noClaude", "signedOut", "mcpSecret"];

// What follows these is of the work, as a point it lacks or what the reviewer sees, and not the error of a program.
const spoken = ["proofs", "proofsUnchanged", "workMap", "workMapUnchanged", "reviewer", "reviewerUnchanged", "reviewerAgain"];
const named = ["gates", "gatesUnchanged"];

const full = /no space left on device|not enough space on the disk|disk quota exceeded|database or disk is full|enospc(?!.*file watchers)/i;

// first starts as a sentence, but for a name: kamar's, or that of a computer, is written as it is wherever it goes.
const first = (text: string, name?: string | null) => (/^kamar\b/.test(text) || (name && text.startsWith(name)) ? text : text.charAt(0).toUpperCase() + text.slice(1));
const sentence = (text: string, name?: string) => first(text, name) + (/[.!?…]$/.test(text) ? "" : ".");

const nameOf = (machine?: string) => (!machine || machine === "server" ? t("short.server") : placeName(machine));

export interface Short {
  // says is what happened, in the middle of a sentence.
  says: string;
  // seen is what it lacks or what the reviewer sees, and error what a program said, as they came.
  seen?: string;
  error?: string;
  code?: string;
  full?: boolean;
}

// shortOf is why a work did not work out: machine is the computer it was on, none for kamar's server, and null when it is
// not known.
export function shortOf(why?: string, machine?: string | null): Short {
  const reasons = reasonsOf(why).filter((r) => r.code || r.args.what);
  const whats = (from: (code: string) => boolean) =>
    reasons
      .filter((r) => r.args.what && from(r.code || ""))
      .map((r) => r.args.what)
      .join("\n");
  const error = whats((code) => !spoken.includes(code) && !named.includes(code)) || undefined;
  const isFull = !!error && full.test(error);
  const disk = machine === null ? t("short.diskFull") : !machine || machine === "server" ? t("short.diskServer") : t("short.disk", { name: placeName(machine) });
  const says = isFull ? disk : whyWords(why) || t("short.unknown");
  return { says, seen: whats((code) => spoken.includes(code)) || undefined, error, code: reasons.find((r) => r.code)?.code, full: isFull };
}

const numberOf = (work: Work) => work.pull?.pull.split("#")[1] ?? "";

// rowOf is that same in a row: in a line, with no error.
export function rowOf(card: Pick<BoardEnded, "why" | "why_code" | "after_merge" | "machine">): string {
  if (card.after_merge && card.why_code !== "baseBroken") return t("short.after.row");
  return card.why ? first(shortOf(card.why, card.machine).says, card.machine) : "";
}

// isAfter says whether what did not work out is what the user asked for once its pull request had gone in, or as it did.
export const isAfter = ({ task, pull, went_in }: Work) => !!task && ["needs_human", "not_done", "failed"].includes(task.state) && pull?.state === "merged" && !went_in;

// askedAfter is the last the user told a work to go on with, whether an agent heard it or not.
export function askedAfter(task: TaskView): string {
  return task.unheard || [...(task.rounds ?? [])].reverse().find((r: Round) => r.user_said)?.user_said || "";
}

// ofTask is why a task did not work out, with what the setup of its repository printed when that is what failed.
function ofTask({ why, machine, setup }: TaskView): Short {
  const short = shortOf(why, machine);
  if (short.code !== "setupFailed" || !setup?.output) return short;
  const error = [short.error, setup.output].filter(Boolean).join("\n\n");
  return full.test(error) ? { ...shortOf(error, machine), code: short.code, error } : { ...short, error };
}

// labelOf is what the button of a deed says.
export function labelOf(deed: Deed, task: Pick<TaskView, "unpushed">, auto = false): string {
  switch (deed) {
    case "resume":
      return t(task.unpushed ? "board.menu.goOn" : "detail.resume");
    case "publish":
      return t(task.unpushed ? "board.menu.push" : "board.menu.publish");
    case "merge":
      return t(auto ? "prs.turn.next" : "detail.merge");
    case "anew":
      return t("board.menu.anew");
    case "leave":
      return t("board.menu.leave");
    case "changes":
      return t("detail.changes");
    default:
      return deed === "apart" ? t("short.apart") : "";
  }
}

// doesOf are the buttons of a work that did not work out, with what each does.
export function doesOf({ task, auto }: Work, deeds: Deed[]): { deed: Deed; label: string; does: string }[] {
  const says: Partial<Record<Deed, Key>> = {
    resume: task?.unpushed ? "short.is.goOn" : "short.is.resume",
    publish: task?.unpushed ? "short.is.push" : "short.is.publish",
    anew: "short.is.anew",
    merge: "short.is.merge",
    changes: "short.is.changes",
    apart: "short.is.apart",
    leave: "short.is.leave",
  };
  return deeds.flatMap((deed) => (says[deed] && task ? [{ deed, label: labelOf(deed, task, !!auto), does: t(says[deed]) }] : []));
}

// adviceOf is what kamar would do with a work that did not work out, with the button for it; nothing when somebody stopped
// it, or when why it did not already says it.
export function adviceOf(work: Work, deeds: Deed[]): string {
  const task = work.task!;
  if (task.state === "cancelled") return "";
  const { code, full: isFull } = ofTask(task);
  const of = isFull ? "disk" : code ? (advice[code] ?? "again") : "unknown";
  if (of === "base") return t("short.do.base", { base: work.pull?.base || "main" });
  if (isAfter(work) && !deeds.includes("resume")) return deeds.includes("apart") ? t("short.do.apart", { do: t("short.apart") }) : t("short.do.leave");
  const main = (["publish", "resume", "anew"] as const).find((d) => deeds.includes(d));
  if (!main || (code && complete.includes(code) && !isFull)) return "";
  const said = reasonsOf(task.why).find((r) => r.args.name)?.args.name ?? task.machine;
  const name = of === "computer" && !said ? t("short.thatComputer") : nameOf(said);
  if (main === "anew" && deeds.includes("merge")) return t("short.do.open", { n: numberOf(work), do: labelOf(main, task) });
  const says = main === "publish" && of !== "disk" ? "publish" : main === "anew" && tells.includes(of) ? "anew" : of;
  return t(`short.do.${says}`, { do: labelOf(main, task), name });
}

// whyShort is the whole of why a work did not work out, for what is open: who stopped it when somebody did.
export function whyShort(work: Work): Short & { title: string } {
  const task = work.task!;
  const short = ofTask(task);
  const by = task.stopped?.by;
  if (task.state === "cancelled" && !(by === "kamar" && short.code))
    return { title: t("detail.why"), says: stopText(task) || sentence(short.says, task.machine), code: short.code };
  if (isAfter(work) && short.code !== "baseBroken") return { ...short, title: t("short.after.title"), says: t("short.after.says", { n: numberOf(work), why: short.says }) };
  return { ...short, title: t("detail.why"), says: sentence(short.says, task.machine) };
}
