import type { WaitsTurn } from "~/data/work";
import { t } from "~/i18n";

// turnText says that a pull request waits for its turn to catch up with its base, why and behind which one, and that its
// computer is off when it is.
export function turnText(w: WaitsTurn): string {
  const text = t(w.breaks ? "pull.turn.breaks" : "pull.turn.conflicts", { base: w.base, n: w.behind });
  return w.computer ? text + " " + t("pull.turn.off", { computer: w.computer }) : text;
}

// firstText says when one that waits for its turn goes once the user asks to merge it.
export function firstText(w: WaitsTurn): string {
  return w.computer ? t("pull.turn.firstOff", { computer: w.computer }) : t("pull.turn.first");
}

// pullIn is the pull request whose address on GitHub, the public one or a company's, a text has: its repository as
// owner/name and that repository's address, and its number.
export function pullIn(text: string | undefined): { repo: string; home: string; number: string } | undefined {
  const m = text ? /(https?:\/\/[^/\s"]+\/([^/\s"]+\/[^/\s"]+))\/pull\/(\d+)/.exec(text) : null;
  return m ? { repo: m[2], home: m[1], number: m[3] } : undefined;
}
