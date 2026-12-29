import { useSyncExternalStore } from "react";
import { inboxOf, ofProject, type Board, type BoardResolved, type Placed } from "~/data/board";
import { inboxHome, pullWork, workAddress, workOf } from "~/data/whole";
import { t, tn } from "~/i18n";
import { plain as unmarked } from "~/work/fold";
import { whyText } from "~/work/format";
import { boardPlace, cardOf, type Around, type Beside } from "./beside";

// What the user settled and kamar may still have as waiting, as a pull request until it is read again from GitHub. It is
// out of the inbox at once, for as long as that takes: one that still waits after it is back.
const forget = 60_000;
let settled: ReadonlySet<string> = new Set();
const listeners = new Set<() => void>();
const change = (to: ReadonlySet<string>) => {
  settled = to;
  listeners.forEach((l) => l());
};

export function settle(work: string) {
  change(new Set([...settled, work]));
  window.setTimeout(() => change(new Set([...settled].filter((w) => w !== work))), forget);
}

const useSettled = () =>
  useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => settled,
  );

const left = (board: Board, gone: ReadonlySet<string>) => inboxOf(board).filter((p) => !gone.has(workOf(p) ?? ""));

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
      return t("inbox.is.proposal");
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

// moreOf is the line under the title of one in the inbox: what it is of, or what it needs.
export function moreOf(p: Placed): string {
  if (p.column === "ended") return whyText(p.card.why) || t("frame.state.failed");
  if (p.column !== "waiting") return "";
  const { kind, pull, decisions, more } = p.card;
  switch (kind) {
    case "question":
    case "secret":
      return unmarked(p.card.title);
    case "scheduled":
      return t("board.scheduled");
    case "proposal":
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
