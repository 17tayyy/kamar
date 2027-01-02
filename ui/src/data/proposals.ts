import { act, undoable } from "./act";
import { again, api, ApiError, often, peek, watchAll } from "./api";
import { both, oneLess, type Board } from "./board";
import type { Change } from "./live";
import type { Item, Proposal } from "./work";
import { toast } from "~/components/Toast";
import { t, tn, type Key } from "~/i18n";

// What the user decides of what kamar proposes, and what came of it. internal/store/strange.go says what each field is.
export interface IssueMade {
  state: "waits" | "creating" | "created" | "failed" | "unsure" | "left";
  ref?: string;
  why?: string;
  detail?: string;
  missing?: string[];
  // maybe says that one left uncreated may be there.
  maybe?: boolean;
}

export interface ProposalView extends Omit<Proposal, "items" | "state"> {
  state: "pending" | "approved" | "rejected" | "superseded";
  replaced_by?: string;
  // task is the work that proposes it as it ended.
  task?: string;
  // report is the work whose report proposes the issues, or that learned what it has, and report_of what it was asked for.
  report?: string;
  report_of?: string;
  // missed is when an issue of an accepted one was last not created, until none is missing.
  missed?: string;
  items: ProposedItem[];
}

export type ProposedItem = Item & { made?: IssueMade; public?: boolean; reported?: boolean };

export const proposalPath = (id: string) => "/proposals/" + id;
export const proposalWork = (id: string) => "wait:proposal:" + id;

// onlyIssues says whether all a proposal has are issues to create.
export const onlyIssues = (p: ProposalView) => p.items.length > 0 && p.items.every((i) => i.kind === "issue");

// onlyNotes says whether all it has are changes to the brain, which wait for the user when they review the notes themselves.
export const onlyNotes = (p: ProposalView) => p.items.length > 0 && p.items.every((i) => i.kind === "note");

// ofTask says whether a task proposes it, as the issues of its report or what fixes its mistakes: the user picks what of
// it kamar does. What is of before can only be read and discarded.
export const ofTask = (p: ProposalView) => onlyIssues(p) || (!!p.task && p.items.length > 0);

// isPublic says whether anyone will read an issue. A proposal of before said it only in its text.
export const isPublic = (p: ProposalView, i: ProposedItem) => !!i.public || (!!i.repo && /( is public| es público): /.test(p.why));

// placeOf is where an issue is created, in words.
export const whereOf = (i: ProposedItem) => (i.repo ? `GitHub · ${i.repo}` : i.team ? `Linear · ${i.team}` : "Linear");

const whys: Record<string, Key> = {
  no_team: "prop.why.no_team",
  no_linear: "prop.why.no_linear",
  no_github: "prop.why.no_github",
  moved: "prop.why.moved",
  no_such_team: "prop.why.no_such_team",
  not_allowed: "prop.why.not_allowed",
  issues_off: "prop.why.issues_off",
  unreached: "prop.why.unreached",
};

// whyNot is why an issue was not created, in the user's language, with what Linear or GitHub said when only they know.
export function whyNot(i: ProposedItem): string {
  const { why = "", detail = "" } = i.made ?? {};
  const place = i.repo ? "GitHub" : "Linear";
  return why in whys ? t(whys[why], { place, repo: i.repo ?? "", team: i.team ?? "" }) : t("prop.why.refused", { place, why: detail.replace(/^(linear|github): /, "") });
}

// whyUnsure is what is known of an issue that may be there: that its answer was lost, or why kamar could not look for it.
export function whyUnsure(i: ProposedItem): string {
  if (i.repo) return t("prop.unsure", { place: "GitHub" });
  const { why, detail = "" } = i.made ?? {};
  if (!why) return t("prop.unsureLinear");
  return t("prop.notLooked", { why: why in whys ? whyNot(i) : t("prop.why.said", { why: detail.replace(/^linear: /, "") }) });
}

const states = (p: ProposalView, state: IssueMade["state"]) => p.items.filter((i) => i.made?.state === state).length;
export const failedOf = (p: ProposalView) => states(p, "failed");

// isBack says whether an accepted proposal waits for the user again, as some of its issues were not created.
export const isBack = (p: ProposalView) => !!p.missed && failedOf(p) + states(p, "unsure") > 0 && !states(p, "waits") && !states(p, "creating");

// notes are the accepted changes to the brain that were done, or those that were not, as when a note changed meanwhile.
// One that goes with its issue is neither: the issue says what comes of it.
const notes = (p: ProposalView, done: boolean) =>
  p.items.filter((i) => i.kind === "note" && i.kept && (done ? /^(wrote|rewrote|archived) / : /^not /).test(i.outcome ?? "")).length;

// summaryOf says in a line what came of a proposal.
export const summaryOf = (p: ProposalView) =>
  [
    [states(p, "created"), "prop.n.created"] as const,
    [states(p, "failed"), "prop.n.failed"] as const,
    [states(p, "unsure"), "prop.n.unsure"] as const,
    [states(p, "left"), "prop.n.left"] as const,
    [states(p, "waits") + states(p, "creating"), "prop.n.creating"] as const,
    [p.items.filter((i) => i.kept && i.task_id).length, "prop.n.queued"] as const,
    [notes(p, true), "prop.n.saved"] as const,
    [notes(p, false), "prop.n.unsaved"] as const,
  ]
    .filter(([n]) => n)
    .map(([n, key]) => tn(key, n))
    .join(" · ");

const on =
  (id: string, to: (p: ProposalView) => ProposalView): Change =>
  (path, data) =>
    path === proposalPath(id) ? to(data as ProposalView) : data;

const offBoard =
  (id: string): Change =>
  (path, data) =>
    path.split("?")[0] === "/board" ? { ...(data as Board), waiting: (data as Board).waiting.filter((w) => w.key !== `proposal:${id}`) } : data;

const waits = (i: ProposedItem): ProposedItem => ({ ...i, kept: true, made: i.kind === "issue" ? { state: "waits" } : undefined });

// said tells what came of it where the panel is not there to say it.
function said(p: ProposalView, open?: () => void) {
  const bad = failedOf(p) + states(p, "unsure") + notes(p, false) > 0;
  toast(summaryOf(p) || t("prop.approved"), { kind: bad ? "error" : "ok", ms: 8_000, sub: p.report_of, open });
}

// whenMade gives a decided proposal once kamar has none of its issues left to create.
function whenMade(p: ProposalView, done: (p: ProposalView) => void) {
  const going = (now: ProposalView) => now.state === "pending" || states(now, "waits") + states(now, "creating") > 0;
  if (!going(p)) return done(p);
  const path = proposalPath(p.id);
  const stop = watchAll([path], often, () => {
    const now = peek(path).data as ProposalView | undefined;
    if (!now || going(now)) return;
    stop();
    done(now);
  });
}

// late says that a proposal was decided meanwhile, or that kamar did not answer, and reads how it stands: kamar goes on
// with what it took. undone has it back where it waited.
const late = (id: string, undone: () => void) => (why: string) => {
  undone();
  again(proposalPath(id));
  toast(why, { kind: "error" });
};

// decide has kamar settle a proposal, which answers as soon as that is done: it creates its issues after.
const decide = (id: string, keep: number[]) =>
  api<ProposalView>(`${proposalPath(id)}/decide`, { keep, start: false, soon: true }).catch((e) => {
    throw e instanceof ApiError && e.status === 409 ? new Error(t("prop.decidedElsewhere")) : e;
  });

// thenRead shows what kamar says of a proposal as soon as it took what was done with it.
async function thenRead(id: string, took: Promise<boolean>) {
  const ok = await took;
  if (ok) again(proposalPath(id));
  return ok;
}

// approve has kamar do the items at keep, counting from 0. undone runs when kamar does not take it, and tell has a notice
// say what came of them.
export const approve = (p: ProposalView, keep: number[], undone: () => void, tell?: () => void) =>
  thenRead(
    p.id,
    act(
      async () => {
        const now = await decide(
          p.id,
          keep.map((i) => i + 1),
        );
        if (tell) whenMade(now, (made) => said(made, tell));
      },
      {
        change: both(
          on(p.id, (now) => (now.state === "pending" ? { ...now, state: "approved", items: now.items.map((i, at) => (keep.includes(at) ? waits(i) : i)) } : now)),
          offBoard(p.id),
          oneLess,
        ),
        failed: late(p.id, undone),
      },
    ),
  );

// offInbox takes an accepted proposal off what waits. One that was not there, as an old one, is not counted once less.
const offInbox = (p: ProposalView) => (isBack(p) ? both(offBoard(p.id), oneLess) : offBoard(p.id));

// retryIssues has kamar create again the issues it did not, or only the one at one, which it may have. undone and tell are
// those of approve.
export const retryIssues = (p: ProposalView, one: number | undefined, undone: () => void, tell?: () => void) =>
  thenRead(
    p.id,
    act(
      async () => {
        const now = await api<ProposalView>(`${proposalPath(p.id)}/retry`, { items: one === undefined ? [] : [one + 1], soon: true });
        if (tell) whenMade(now, (made) => said(made, tell));
      },
      {
        change: both(
          on(p.id, (now) => ({
            ...now,
            items: now.items.map((i, at) => ((one === undefined ? i.made?.state === "failed" : at === one && i.made && i.made.state !== "created") ? waits(i) : i)),
          })),
          offInbox(p),
        ),
        failed: late(p.id, undone),
      },
    ),
  );

const leaveIssues = (id: string) =>
  api(`${proposalPath(id)}/leave`, {}).catch((e) => {
    again(proposalPath(id));
    throw e instanceof ApiError && e.status === 409 ? new Error(t(e.data.code === "trying" ? "prop.beingTried" : "prop.noneMissing")) : e;
  });

const leftIn = (now: ProposalView): ProposalView => ({
  ...now,
  missed: undefined,
  items: now.items.map((i) => (i.made?.state === "failed" || i.made?.state === "unsure" ? { ...i, made: { ...i.made, state: "left", maybe: i.made.state === "unsure" } } : i)),
});

// leaveProposal takes an accepted proposal off the inbox, with the issues that are missing left uncreated. undone runs when
// it comes back, by the user or by kamar.
export const leaveProposal = (id: string, sub: string | undefined, undone: () => void) =>
  undoable(t("prop.leftSaid"), () => leaveIssues(id), {
    change: both(
      on(id, (now) => (isBack(now) ? leftIn(now) : now)),
      offBoard(id),
      oneLess,
    ),
    sub,
    undone,
  });

export const dropProposal = (p: ProposalView, undone?: () => void) =>
  undoable(t("prop.dropped"), () => decide(p.id, []), {
    change: both(
      on(p.id, (now) => (now.state === "pending" ? { ...now, state: "rejected" } : now)),
      offBoard(p.id),
      oneLess,
    ),
    sub: p.report_of,
    undone,
  });
