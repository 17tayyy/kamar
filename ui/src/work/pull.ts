import type { WaitsTurn } from "~/data/work";
import { t } from "~/i18n";

// turnText says that a pull request waits for its turn to catch up with its base, why and behind which one.
export function turnText(w: WaitsTurn): string {
  return t(w.breaks ? "pull.turn.breaks" : "pull.turn.conflicts", { base: w.base, n: w.behind });
}

// pullIn is the pull request whose address on GitHub, the public one or a company's, a text has: its repository as
// owner/name and that repository's address, and its number.
export function pullIn(text: string | undefined): { repo: string; home: string; number: string } | undefined {
  const m = text ? /(https?:\/\/[^/\s"]+\/([^/\s"]+\/[^/\s"]+))\/pull\/(\d+)/.exec(text) : null;
  return m ? { repo: m[2], home: m[1], number: m[3] } : undefined;
}
