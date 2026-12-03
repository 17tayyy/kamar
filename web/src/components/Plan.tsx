import type { Plan } from "../api";
import { ago, at } from "../format";
import { t } from "../i18n";

// Ring is a window of the plan, as a small filling ring; one that started over since kamar read it says so, without the
// percent it had used before.
// stale, when set, is what says the usage is old, which its title ends with.
function Ring({ percent, label, resets, startedOver, stale }: { percent: number; label: string; resets?: string; startedOver?: boolean; stale?: string }) {
  const c = 2 * Math.PI * 5;
  const color = percent >= 90 ? "var(--red)" : percent >= 70 ? "var(--orange)" : "var(--text-2)";
  const title = startedOver ? t("plan.startedOverTitle", { label }) : resets ? `${label}: ${percent}% · ${t("plan.resets", { when: ago(resets) })}` : `${label}: ${percent}%`;
  return (
    <span className="ring" title={stale ? title + " · " + stale : title}>
      <svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true">
        <circle cx="7" cy="7" r="5" fill="none" stroke="var(--active)" strokeWidth="2.2" />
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
      {label} <b>{startedOver ? t("plan.startedOver") : percent + "%"}</b>
    </span>
  );
}

// PlanRings are how much of the Claude plan is used: the five-hour window and the week, as small filling rings.
export function PlanRings({ plan }: { plan?: Plan }) {
  if (!plan) return null;
  const stale = plan.stale ? t("plan.stale", { when: ago(plan.as_of) }) : undefined;
  return (
    <div className="plan">
      <Ring label={t("plan.fiveHourShort")} percent={plan.five_hour_used_percent} resets={plan.five_hour_resets} startedOver={plan.five_hour_started_over} stale={stale} />
      <Ring label={t("plan.weekShort")} percent={plan.week_used_percent} resets={plan.week_resets} startedOver={plan.week_started_over} stale={stale} />
    </div>
  );
}

// PlanWeek is how much of the week's plan is used, in a line with its ring, for a page's head on a phone.
export function PlanWeek({ plan }: { plan?: Plan }) {
  if (!plan) return null;
  const percent = plan.week_used_percent;
  const color = percent >= 90 ? "var(--red)" : percent >= 70 ? "var(--orange)" : "var(--text-2)";
  const c = 2 * Math.PI * 5;
  return (
    <span className="plan-week">
      <svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true">
        <circle cx="7" cy="7" r="5" fill="none" stroke="var(--active)" strokeWidth="2.2" />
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
