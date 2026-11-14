import type { Plan } from "../api";
import { ago } from "../format";
import { t } from "../i18n";

function Meter({ label, percent, resets }: { label: string; percent: number; resets?: string }) {
  const level = percent >= 90 ? "full" : percent >= 70 ? "warn" : "";
  return (
    <div className="meter" title={resets ? t("plan.resets", { when: ago(resets) }) : undefined}>
      <div className="top">
        <span>{label}</span>
        <b>{percent}%</b>
      </div>
      <div className="bar">
        <div className={"fill " + level} style={{ width: Math.max(2, Math.min(100, percent)) + "%" }} />
      </div>
    </div>
  );
}

export function PlanMeters({ plan }: { plan?: Plan }) {
  if (!plan) return null;
  return (
    <>
      <Meter label={t("plan.fiveHour")} percent={plan.five_hour_used_percent} resets={plan.five_hour_resets} />
      <Meter label={t("plan.week")} percent={plan.week_used_percent} resets={plan.week_resets} />
    </>
  );
}
