import { useSyncExternalStore } from "react";
import { inboxOf, ofProject, type Board, type BoardResolved, type BoardWait, type Placed } from "~/data/board";
import { inboxHome, pullWork, workAddress, workOf } from "~/data/whole";
import { t, tn } from "~/i18n";
import { plain as unmarked } from "~/work/fold";
import { boardPlace, cardOf, type Around, type Beside } from "./beside";
import { rowOf } from "./short";

// What the user settled and kamar may still have as waiting, as a pull request until it is read again from GitHub. It is
// out of the inbox at once, for as long as that takes: one that still waits after it is back.
const forget = 60_000;
// Each goes with what it was waiting for.
type Settled = ReadonlyMap<string, string>;
let settled: Settled = new Map();
const listeners = new Set<() => void>();
const change = (to: Settled) => {
  settled = to;
  listeners.forEach((l) => l());
};

// forOf is what a proposal waits for: to be decided, or what it is missing since it last failed. One that waits for
// something else than what the user settled is back, and is seen at once. Anything else waits for the same.
const forOf = (p?: Placed) =>
  p?.column === "waiting" && p.card.kind === "proposal" ? [p.card.missing ? p.card.since : "", p.card.missing?.failed, p.card.missing?.unsure].join(" ") : "";

export function settle(work: string, placed?: Placed) {
  change(new Map([...settled, [work, forOf(placed)]]));
  window.setTimeout(() => unsettle(work), forget);
}

// unsettle has what the user settled back, as when they undo it or kamar does not take it.
export const unsettle = (work: string) => change(new Map([...settled].filter(([w]) => w !== work)));

const useSettled = () =>
  useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => settled,
  );

const left = (board: Board, gone: Settled) => inboxOf(board).filter((p) => gone.get(workOf(p) ?? "") !== forOf(p));

// useInbox is what is in the inbox, of any project: the same for its page, its number and what opens in it.
export function useInbox(board: Board | undefined): Placed[] {
  const gone = useSettled();
  return board ? left(board, gone) : [];
}

// firstIn is what the inbox opens by itself where there is room beside its list.
export function firstIn(board: Board, project: string): string | undefined {
  return left(ofProject(board, project), settled).map(workOf).find(Boolean);
}

// useInboxBeside is the inbox as the page a work opens in: J and K go through what waits, and so does settling one.
export function useInboxBeside(all: Board | undefined, { id, project, frame }: Around): Beside {
  const board = all && ofProject(all, project);
  const place = (p: Placed) => ({ ...boardPlace(p, all!, frame), where: whereOf(p) });
  const list = useInbox(board).filter(workOf).map(place);
  const card = cardOf(all, id);
  return {
    page: "inbox",
    known: !!board,
    at: list.find((p) => p.id === id) ?? (card && place(card)),
    list,
    review: list,
    address: (p) => workAddress(p.id, "waiting"),
    closed: inboxHome,
    seen: '[data-inbox] [aria-current="true"]',
    split: true,
  };
}

// whereOf names what one in the inbox is, where a page would say its column.
export function whereOf(p: Placed): string {
  if (p.column === "ended") return t("frame.state.failed");
  if (p.column !== "waiting") return t(`board.${p.column}`);
  switch (p.card.kind) {
    case "secret":
      return t("frame.state.key");
    case "proposal":
      if (!p.card.missing) return t("inbox.is.proposal");
      return p.card.missing.failed ? t("inbox.is.missing") : tn("inbox.is.unsure", p.card.missing.unsure || 0);
    case "setup":
      return t("inbox.is.setup");
    case "decisions":
      return t("inbox.is.decisions");
    case "pull":
      return t(p.card.task ? "frame.state.review" : "frame.state.other");
    default:
      return t("frame.state.asks");
  }
}

const missingIn = ({ failed, unsure }: NonNullable<BoardWait["missing"]>) =>
  [failed && tn("prop.n.failed", failed), unsure && tn("prop.n.unsure", unsure)].filter(Boolean).join(" · ");

// moreOf is the line under the title of one in the inbox: what it is of, or what it needs.
export function moreOf(p: Placed): string {
  if (p.column === "ended") return rowOf(p.card) || t("frame.state.failed");
  if (p.column !== "waiting") return "";
  const { kind, pull, decisions, more, missing } = p.card;
  switch (kind) {
    case "question":
    case "secret":
      return unmarked(p.card.title);
    case "scheduled":
      return t("board.scheduled");
    case "proposal":
      if (missing) return missingIn(missing);
      return more ? tn("board.proposalMore", more) : t("board.proposal");
    case "setup":
      return t(p.card.setup === "failed" ? "board.setupFailed" : "board.setup");
    case "decisions":
      return tn("board.decisions", decisions?.questions.length || 0, { number: decisions?.number || "" });
    case "pull": {
      if (!pull) return "";
      if (decisions) return tn("board.decisions", decisions.questions.length, { number: decisions.number });
      const says = pull.state === "draft" && !p.card.task ? "draft" : pull.red ? "red" : pull.pending ? "pending" : p.card.task ? "ready" : "other";
      return t(`inbox.pull.${says}`, { n: pull.number, who: pull.author });
    }
  }
}

// resolvedAt is where something settled opens; what was proposed and settled says there what came of it.
export function resolvedAt({ task, pull, proposal }: BoardResolved): string | undefined {
  const work = task || (pull && pullWork(pull)) || (proposal && "wait:proposal:" + proposal);
  return work && workAddress(work, "waiting");
}
