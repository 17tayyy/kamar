import type { Plan } from "~/data/work";
import { ago, at } from "~/work/format";
import { t } from "~/i18n";

// PlanWeek is how much of the week's plan is used, in a line with its ring, for a page's head on a phone.
export function PlanWeek({ plan }: { plan?: Plan }) {
  if (!plan) return null;
  const percent = plan.week_used_percent;
  const color = percent >= 90 ? "var(--destructive-foreground)" : percent >= 70 ? "var(--warning-foreground)" : "var(--muted-foreground)";
  const c = 2 * Math.PI * 5;
  return (
    <span className="inline-flex items-center gap-1.5 text-muted-foreground [&_b]:font-medium [&_b]:tabular-nums">
      <svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true">
        <circle cx="7" cy="7" r="5" fill="none" stroke="var(--accent)" strokeWidth="2.2" />
        <circle
          cx="7"
          cy="7"
          r="5"
          fill="none"
          stroke={color}
          strokeWidth="2.2"
          strokeDasharray={`${(c * Math.min(100, percent)) / 100} ${c}`}
          transform="rotate(-90 7 7)"
          strokeLinecap="round"
        />
      </svg>
      {t("inbox.planWeek")} <b style={{ color }}>{plan.week_started_over ? t("plan.startedOver") : percent + " %"}</b>
      {plan.stale && <span title={t("plan.stale", { when: ago(plan.as_of) })}>{" · " + t("plan.old")}</span>}
    </span>
  );
}

// planRead says when the usage that holds the queue is from and when kamar reads it again.
export function planRead(plan: Plan): string {
  const asOf = t("plan.asOf", { when: at(plan.as_of) });
  return plan.next_read ? asOf + " · " + t("plan.nextRead", { when: at(plan.next_read) }) : asOf;
}
