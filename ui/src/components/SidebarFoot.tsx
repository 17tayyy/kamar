import { Settings, Sparkles } from "lucide-react";
import type { Computer } from "~/data/sidebar";
import type { Plan } from "~/data/types";
import { t } from "~/i18n";
import { newAppKey, store } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { sidebarRow } from "./ui/sidebar";

// Meter is one window of the plan: its name, a bar and the share used, which warns as it nears where kamar stops.
function Meter({ label, percent, pause, of }: { label: string; percent: number; pause?: number; of?: string }) {
  const stop = pause || 100;
  const tone = percent >= stop ? "bg-destructive" : percent >= stop - 15 ? "bg-warning" : "bg-foreground/45";
  return (
    <div className="flex items-center gap-2 text-sidebar-muted-foreground text-xs">
      <span className="w-14 shrink-0 truncate">{label}</span>
      <span
        aria-label={[t("plan.title"), of, label].filter(Boolean).join(": ")}
        aria-valuemax={100}
        aria-valuemin={0}
        aria-valuenow={percent}
        className="h-1 flex-1 overflow-hidden rounded-full bg-foreground/10"
        role="meter"
      >
        <span className={cn("block h-full rounded-full", tone)} style={{ width: Math.min(100, percent) + "%" }} />
      </span>
      <span className="w-10 shrink-0 whitespace-nowrap text-end tabular-nums">{percent} %</span>
    </div>
  );
}

// PlanOf is how much of one account's plan is used, under what spends it and whose it is once there is more than one;
// missing is what it says in place of the meters when kamar has nothing to fill them with.
function PlanOf({ plan, name, missing }: { plan: Plan; name?: string; missing?: string }) {
  const of = [name, plan.account].filter(Boolean).join(" · ");
  return (
    <div aria-label={[t("plan.title"), name && of].filter(Boolean).join(": ")} className="flex flex-col gap-1 px-2.5" data-plan={name} role="group">
      {name && (
        <div className="flex items-baseline gap-2 text-xs" title={of}>
          <span className="shrink-0 text-sidebar-foreground/85">{name}</span>
          {plan.account && <span className="min-w-0 flex-1 truncate text-end text-sidebar-muted-foreground">{plan.account}</span>}
        </div>
      )}
      {missing ? (
        <span className="text-sidebar-muted-foreground text-xs">{missing}</span>
      ) : (
        <>
          <Meter label={t("plan.fiveHours")} of={name} pause={plan.five_hour_pause_percent} percent={plan.five_hour_used_percent} />
          <Meter label={t("plan.week")} of={name} pause={plan.week_pause_percent} percent={plan.week_used_percent} />
        </>
      )}
    </div>
  );
}

// SidebarFoot is what kamar runs on and how much of each account's plan is used, with the settings below.
export function SidebarFoot({ computers, plan, chatPlans = [], path }: { computers: Computer[]; plan?: Plan; chatPlans?: Plan[]; path: string }) {
  return (
    <div className="flex shrink-0 flex-col gap-2 border-sidebar-border border-t px-2 py-2">
      {computers.length > 0 && (
        <ul aria-label={t("computers.title")} className="flex max-h-28 flex-col gap-1 overflow-y-auto px-2.5 pt-1">
          {computers.map((c) => (
            <li className="flex items-center gap-2 text-xs" data-computer={c.name} key={c.name}>
              <span
                aria-hidden="true"
                className={cn(
                  "size-1.5 shrink-0 rounded-full",
                  !c.online ? "border border-sidebar-muted-foreground/60" : c.running ? "bg-info" : c.paused ? "bg-warning" : "bg-success",
                )}
              />
              <span className={cn("min-w-0 flex-1 truncate", c.online ? "text-sidebar-foreground/85" : "text-sidebar-muted-foreground")}>{c.name || t("computers.server")}</span>
              <span className="shrink-0 text-sidebar-muted-foreground tabular-nums">
                {c.running
                  ? t(c.running === 1 ? "computers.running.one" : "computers.running", { n: c.running })
                  : t(c.paused ? "computers.paused" : c.online ? "computers.idle" : "computers.offline")}
              </span>
            </li>
          ))}
        </ul>
      )}
      {plan && <PlanOf name={chatPlans.length ? t("plan.tasks") : undefined} plan={plan} />}
      {chatPlans.map((p) => (
        <PlanOf key={p.account || ""} missing={p.no_data ? t("plan.noData") : p.stale ? t("plan.old") : undefined} name={t("plan.chats")} plan={p} />
      ))}
      <button aria-checked="false" className={sidebarRow()} onClick={() => store(newAppKey, "on")} role="switch" title={t("frame.newHint")} type="button">
        <Sparkles />
        <span className="flex-1 truncate">{t("frame.new")}</span>
        <span aria-hidden="true" className="flex h-4 w-7 items-center rounded-full bg-foreground/15 p-0.5">
          <span className="size-3 rounded-full bg-background" />
        </span>
      </button>
      <a aria-current={path === "/settings" ? "page" : undefined} className={sidebarRow()} {...link("/settings")}>
        <Settings />
        {t("nav.settings")}
      </a>
    </div>
  );
}
