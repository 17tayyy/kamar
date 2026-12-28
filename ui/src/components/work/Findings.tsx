import type { Finding } from "~/data/work";
import { t, tn } from "~/i18n";
import { severitySays } from "~/work/format";

// unconfirmed is why a finding that blocked is minor, for one a second reading of the code did not confirm.
export const unconfirmed = (f: Finding) => t("findings.unconfirmed", { was: severitySays(f.was || ""), why: f.unconfirmed! });

// stillOpen are the findings somebody has to look at: not those a second reading of the code showed do not hold.
export const stillOpen = (findings: Finding[] = []) => findings.filter((f) => !f.unconfirmed);

// countText is how many findings are open, and how many a second reading did not confirm.
export function countText(findings: Finding[]): string {
  const open = stillOpen(findings).length;
  const dropped = findings.length - open;
  return [open && tn("task.fact.findingsN", open), dropped && tn("review.unconfirmedN", dropped)].filter(Boolean).join(" · ");
}
