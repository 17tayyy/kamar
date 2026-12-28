import { dismiss, toast } from "~/components/Toast";
import { act } from "~/data/act";
import { api, apply, ApiError } from "~/data/api";
import { did } from "~/data/prs";
import type { WaitsTurn } from "~/data/work";
import { pullWork } from "~/data/whole";
import { t, type Key } from "~/i18n";
import { plain as unmarked } from "~/work/fold";
import { firstText } from "~/work/pull";

// What a pull request can be asked from anywhere of the new app: the one button to merge it, and the rest of its menu.

// Target is a pull request as whoever asks to merge it knows it.
export interface Target {
  pull: string;
  title: string;
  sha?: string;
  high?: boolean;
  // red are the names of its checks in red, as far as they are known, and pending says some still run.
  red?: string[];
  pending?: boolean;
  // unsure says some check is red and not which: kamar is asked before anything is shown.
  unsure?: boolean;
  // turn says it waits for its turn to catch up with its base: it goes next, and in on its own once it is ready.
  turn?: WaitsTurn;
}

// Sure is why a merge asks first: its risk is high, or some checks are red.
export interface Sure {
  high: boolean;
  red: string[];
}

export type Landed = "merged" | "waits" | "first" | "refused" | Sure;

function method() {
  try {
    return localStorage.getItem("kamar:merge-method") || "squash";
  } catch {
    return "squash";
  }
}

export const actPath = (pull: string) => `/pulls/${pullWork(pull)}/act`;

const reasons = ["conflicts", "review", "closed", "moved"];
const whyNot = (e: Error) => {
  const code = e instanceof ApiError ? String(e.data.code) : "";
  return reasons.includes(code) ? t(`prs.not.${code}` as Key) : e.message;
};

// land merges a pull request, draft or not, or leaves it to be merged once its checks pass, or once it catches up with its
// base when it waits for its turn to; one of these with a failed check only goes next. It shows at once, and goes back
// with the reason when it cannot be. With a high risk or a check in red it changes nothing and says so.
export async function land(on: Target, sure = false): Promise<Landed> {
  const quiet = !sure && !!on.unsure;
  if (!sure && !quiet && (on.high || on.red?.length)) return { high: !!on.high, red: on.red ?? [] };
  const guess = on.pending || on.turn ? "waits" : "merged";
  const pending = quiet ? undefined : apply(did(on.pull, guess));
  const says = (what: "merged" | "waits", next = false) => (next ? firstText(on.turn) : t(what === "waits" ? "prs.waits" : "detail.merged"));
  const said = quiet ? undefined : toast(says(guess, !!on.turn), { sub: unmarked(on.title) });
  try {
    const { done } = await api<{ done?: string }>(actPath(on.pull), { action: "land", method: method(), sha: on.sha, ...(sure && { sure }) });
    if (done === "first") {
      pending?.undo();
      if (said !== undefined) dismiss(said);
      toast(t("prs.turn.firstRed"), { sub: unmarked(on.title) });
      return "first";
    }
    const next = done === "next";
    const what = next || done === "waits" ? "waits" : "merged";
    if (pending && what === guess && next === !!on.turn) pending.done();
    else {
      pending?.undo();
      apply(did(on.pull, what)).done();
      if (said !== undefined) dismiss(said);
      toast(says(what, next), { sub: unmarked(on.title) });
    }
    return what;
  } catch (e) {
    pending?.undo();
    if (said !== undefined) dismiss(said);
    if (e instanceof ApiError && e.data.code === "sure") return { high: !!e.data.high, red: (e.data.red as string[] | null) ?? [] };
    toast(whyNot(e as Error), { kind: "error", sub: unmarked(on.title) });
    return "refused";
  }
}

export const surely = ({ high, red }: Sure) => [high && t("detail.sure.high"), red.length > 0 && t("detail.sure.red", { names: red.join(", ") })].filter(Boolean).join(" ");

// The pull request a menu asks to merge and that takes a yes first, which a window over the app asks for.
let asking: { on: Target; why: Sure } | undefined;
const watchers = new Set<() => void>();
export const askingNow = () => asking;
export const watchAsking = (w: () => void) => {
  watchers.add(w);
  return () => watchers.delete(w);
};
export function ask(next?: typeof asking) {
  asking = next;
  watchers.forEach((w) => w());
}

// landFrom merges a pull request from a menu.
export async function landFrom(on: Target) {
  const out = await land(on);
  if (typeof out === "object") ask({ on, why: out });
}

type On = Pick<Target, "pull" | "title">;

const say = (on: On, action: string, what: Parameters<typeof did>[1], says: Key) =>
  act(() => api(actPath(on.pull), { action }), { change: did(on.pull, what), says: t(says), sub: unmarked(on.title) });

export const hold = (on: On) => say(on, "hold", "held", "prs.held");
export const close = (on: On) => say(on, "close", "closed", "prs.closedIt");
export const reopen = (on: On) => say(on, "reopen", "reopened", "prs.reopened");

// revert opens the pull request that undoes one kamar merged by itself.
export const revert = (on: On) => act(() => api(`/pulls/${pullWork(on.pull)}/revert`, {}), { change: did(on.pull, "undoing"), says: t("prs.reverting"), sub: unmarked(on.title) });
