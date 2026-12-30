import type { WaitsTurn } from "~/data/work";
import { t } from "~/i18n";

// turnText says that a pull request waits for its turn to catch up with its base, why and behind which one, and that its
// computer is off when it is; short, only behind which one.
export function turnText(w: WaitsTurn, short = false): string {
  const { base, behind: n, computer = "" } = w;
  if (short) return t(computer ? "prs.turn.shortOff" : "prs.turn.short", { base, n, computer });
  const text = t(w.breaks ? "prs.turn.breaks" : "prs.turn.conflicts", { base, n });
  return computer ? `${text}. ${t("prs.turn.off", { computer })}` : text;
}

// firstText says when one that waits for its turn goes once the user asks to merge it.
export const firstText = ({ computer }: Partial<WaitsTurn> = {}) => (computer ? t("prs.turn.firstOff", { computer }) : t("prs.turn.first"));

// pullIn is the pull request whose address on GitHub, the public one or a company's, a text has: its repository as
// owner/name and that repository's address, and its number.
export function pullIn(text: string | undefined): { repo: string; home: string; number: string } | undefined {
  const m = text ? /(https?:\/\/[^/\s"]+\/([^/\s"]+\/[^/\s"]+))\/pull\/(\d+)/.exec(text) : null;
  return m ? { repo: m[2], home: m[1], number: m[3] } : undefined;
}
