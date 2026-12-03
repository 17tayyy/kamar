import { useState } from "react";
import { api, changed, type AutostartLook, type Plan } from "../api";
import { ago, at } from "../format";
import { t } from "../i18n";
import { machineName } from "./StartPanel";
import { toast } from "./Toast";

// FactoryBar is the switch of the factory working alone, above the work: what it does, the slots of each computer and
// how much of the plan is used, with the share at which it stops.
export function FactoryBar({ look, plan, onChange }: { look?: AutostartLook; plan?: Plan; onChange: () => void }) {
  const [busy, setBusy] = useState(false);
  if (!look) return null;
  const on = look.settings.on;
  async function toggle() {
    if (busy || !look) return;
    setBusy(true);
    try {
      await api("/settings", { autostart: { ...look.settings, on: !on } });
      changed();
      onChange();
      toast(on ? t("factory.turnedOff") : t("factory.turnedOn"));
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  // Each window of the plan with its use and the share at which the queue stops; the one that holds it, when one does.
  const windows = plan
    ? [
        {
          week: false,
          text: plan.five_hour_started_over ? t("factory.window5hStartedOver") : t("factory.window5h", { n: plan.five_hour_used_percent }),
          pause: plan.five_hour_pause_percent,
        },
        {
          week: true,
          text: plan.week_started_over ? t("factory.windowWeekStartedOver") : t("factory.windowWeek", { n: plan.week_used_percent }),
          pause: plan.week_pause_percent,
        },
      ]
    : [];
  const shown = (w: (typeof windows)[number]) => w.text + (w.pause ? t("factory.stopsAt", { n: w.pause }) : "");
  const holding = windows.find((w) => w.week === /week/i.test(look.held_why || ""));
  return (
    <div className="fb-bar">
      <button
        role="switch"
        aria-checked={on}
        aria-label={t("factory.title")}
        title={on ? (look.settings.manual ? t("factory.onAll") : t("factory.on")) : t("factory.off")}
        className={"rp-switch" + (on ? " on" : "")}
        disabled={busy}
        onClick={toggle}
      >
        <span />
      </button>
      <span className="fb-title">{t("factory.title")}</span>
      <span className="fb-facts">
        <span className="fb-slots">
          {look.slots.map((s) => (
            <span key={s.machine} className="fb-slot">
              <span className="ui-dot" style={{ background: s.online ? (s.updating || s.taken >= s.slots ? "var(--orange)" : "var(--green)") : "var(--text-4)" }} />
              {s.updating
                ? t("factory.slotUpdating", { name: machineName(s.machine), n: s.taken, of: s.slots })
                : s.online
                  ? t("factory.slot", { name: machineName(s.machine), n: s.taken, of: s.slots })
                  : t("factory.slotOff", { name: machineName(s.machine) })}
            </span>
          ))}
        </span>
        {plan && (
          <span className="fb-plan">
            {look.held_until && holding
              ? t("factory.planHeld", { window: shown(holding), at: at(look.held_until) })
              : t("factory.plan", { windows: windows.map(shown).join(" · ") })}
            {plan.stale && " · " + t("plan.staleShort", { when: ago(plan.as_of) })}
          </span>
        )}
      </span>
    </div>
  );
}
