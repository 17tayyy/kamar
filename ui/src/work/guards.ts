import type { Guard } from "~/data/work";
import { t, tn } from "~/i18n";

// subText is what sets a guard off and what it does, in a line.
export function subText(g: Pick<Guard, "kind" | "start" | "source" | "days">): { when: string; does: string } {
  switch (g.kind) {
    case "errors":
      return { when: t("guard.sub.errors", { source: g.source || "" }), does: t(`guard.does.errors.${g.start}`) };
    case "stale_pulls":
      return { when: tn("guard.sub.stale_pulls", g.days || 3), does: t("guard.does.stale_pulls.notify") };
  }
  return { when: t("guard.sub.ci"), does: t(`guard.does.ci.${g.start}`) };
}
