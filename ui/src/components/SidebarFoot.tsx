import { Settings } from "lucide-react";
import type { Computer } from "~/data/sidebar";
import type { Plan } from "~/data/types";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { sidebarRow } from "./ui/sidebar";

// Meter is one window of the plan: its name, a bar and the share used, which warns as it nears where kamar stops.
function Meter({ label, percent, pause }: { label: string; percent: number; pause?: number }) {
  const stop = pause || 100;
  const tone = percent >= stop ? "bg-destructive" : percent >= stop - 15 ? "bg-warning" : "bg-foreground/45";
  return (
    <div className="flex items-center gap-2 text-sidebar-muted-foreground text-xs">
      <span className="w-14 shrink-0 truncate">{label}</span>
      <span
        aria-label={`${t("plan.title")}: ${label}`}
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

// SidebarFoot is what kamar runs on and how much of the plan is used, with the settings below.
export function SidebarFoot({ computers, plan, path }: { computers: Computer[]; plan?: Plan; path: string }) {
  return (
    <div className="flex shrink-0 flex-col gap-2 border-sidebar-border border-t px-2 py-2">
      {computers.length > 0 && (
        <ul aria-label={t("computers.title")} className="flex max-h-28 flex-col gap-1 overflow-y-auto px-2.5 pt-1">
          {computers.map((c) => (
            <li className="flex items-center gap-2 text-xs" data-computer={c.name} key={c.name}>
              <span
                aria-hidden="true"
                className={cn("size-1.5 shrink-0 rounded-full", !c.online ? "border border-sidebar-muted-foreground/60" : c.running ? "bg-info" : "bg-success")}
              />
              <span className={cn("min-w-0 flex-1 truncate", c.online ? "text-sidebar-foreground/85" : "text-sidebar-muted-foreground")}>{c.name || t("computers.server")}</span>
              <span className="shrink-0 text-sidebar-muted-foreground tabular-nums">
                {c.running ? t(c.running === 1 ? "computers.running.one" : "computers.running", { n: c.running }) : t(c.online ? "computers.idle" : "computers.offline")}
              </span>
            </li>
          ))}
        </ul>
      )}
      {plan && (
        <div aria-label={t("plan.title")} className="flex flex-col gap-1 px-2.5" role="group">
          <Meter label={t("plan.fiveHours")} pause={plan.five_hour_pause_percent} percent={plan.five_hour_used_percent} />
          <Meter label={t("plan.week")} pause={plan.week_pause_percent} percent={plan.week_used_percent} />
        </div>
      )}
      <a aria-current={path === "/settings" ? "page" : undefined} className={sidebarRow()} {...link("/settings")}>
        <Settings />
        {t("nav.settings")}
      </a>
    </div>
  );
}
