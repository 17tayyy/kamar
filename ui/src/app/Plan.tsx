import { Cloud, Monitor } from "lucide-react";
import { fiveHours, passed, warnsAt, week, type FrameAccount, type FrameComputer } from "~/data/frame";
import { locale, t, tn } from "~/i18n";
import { cn } from "~/lib/utils";

const around = 35.2;

// Ring is how much of an account's week is used.
export function Ring({ percent, className }: { percent?: number; className?: string }) {
  const used = Math.min(100, percent || 0);
  return (
    <svg aria-hidden="true" className={cn("size-3.5 shrink-0 -rotate-90", className)} fill="none" strokeWidth="2.6" viewBox="0 0 14 14">
      <circle className="stroke-app-track" cx="7" cy="7" r="5.6" />
      {used > 0 && (
        <circle
          className={used >= warnsAt ? "stroke-app-on" : "stroke-app-meter"}
          cx="7"
          cy="7"
          r="5.6"
          strokeDasharray={`${((around * used) / 100).toFixed(1)} 36`}
          strokeLinecap="round"
        />
      )}
    </svg>
  );
}

const day = new Intl.DateTimeFormat(locale, { weekday: "long", hour: "numeric", minute: "2-digit" });
const time = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" });

function Window({ label, used, renews, clock }: { label: string; used: number; renews?: string; clock?: number }) {
  return (
    <div className="mt-2.25 grid grid-cols-[1fr_auto] gap-x-2 gap-y-1.25 text-app-sm phone:text-app">
      <span className="min-w-0">
        <span className="font-medium">{label}</span>
        {renews && <span className="text-app-mut"> · {renews}</span>}
      </span>
      <span className="font-medium tabular-nums">{used} %</span>
      <span aria-label={label} aria-valuemax={100} aria-valuemin={0} aria-valuenow={used} className="relative col-span-2 h-1.5 rounded-full bg-app-track" role="meter">
        <span className={cn("block h-full rounded-full", used >= warnsAt ? "bg-app-on" : "bg-app-meter")} style={{ width: Math.min(100, used) + "%" }} />
        {clock !== undefined && (
          <span
            className="absolute -top-0.5 h-2.5 w-0.5 -translate-x-1/2 rounded-full bg-app-fg ring-[1.5px] ring-app-card"
            data-slot="clock"
            style={{ left: clock + "%" }}
            title={t(used > clock ? "frame.faster" : "frame.slower")}
          />
        )}
      </span>
    </div>
  );
}

// Usage is how much of an account's week and of its five hours is used, and when each renews.
export function Usage({ usage, now = Date.now() }: { usage: FrameAccount["usage"]; now?: number }) {
  if (!usage) return <p className="mt-1.5 text-app-mut text-app-sm">{t("frame.noUsage")}</p>;
  return (
    <>
      <Window
        clock={passed(usage.week_resets, week, now)}
        label={t("frame.week")}
        renews={usage.week_resets && t("frame.renewsOn", { when: day.format(new Date(usage.week_resets)) })}
        used={usage.week_used_percent}
      />
      <Window
        clock={passed(usage.five_hour_resets, fiveHours, now)}
        label={t("frame.fiveHours")}
        renews={usage.five_hour_resets && t("frame.renewsAt", { when: time.format(new Date(usage.five_hour_resets)) })}
        used={usage.five_hour_used_percent}
      />
      {usage.stale && <p className="mt-1.5 text-app-mut text-app-sm">{t("frame.oldUsage")}</p>}
    </>
  );
}

export const accountName = (a: FrameAccount) => a.name || t("frame.claude");

// Plan is the panel the foot opens: how much of each account is used, when it renews and how much of that time has
// passed, and the computers with their slots.
export function Plan({ accounts, computers, now = Date.now() }: { accounts: FrameAccount[]; computers: FrameComputer[]; now?: number }) {
  return (
    <>
      {accounts.map((a, i) => (
        <section aria-label={accountName(a)} className={cn("px-4", i > 0 && "mt-4")} data-account={a.email || ""} key={a.email || i}>
          <h2 className="flex flex-wrap items-baseline gap-x-2">
            <span className="min-w-0 max-w-full grow truncate font-semibold text-app" title={a.email}>
              {accountName(a)}
            </span>
            <span className="min-w-0 text-app-mut text-app-sm phone:text-app">{t(a.tasks ? "frame.byTasks" : a.chats ? "frame.byChats" : "frame.bySessions")}</span>
          </h2>
          <Usage now={now} usage={a.usage} />
        </section>
      ))}
      <ul aria-label={t("computers.title")} className={cn("px-4", accounts.length > 0 && "mt-4 border-app-line border-t pt-2.5")}>
        {computers.map((c) => (
          <li className="flex h-app-row items-center gap-2 text-app phone:text-app-touch" data-computer={c.name} key={c.name}>
            {c.name ? <Monitor className="size-4 shrink-0 text-app-mut" /> : <Cloud className="size-4 shrink-0 text-app-mut" />}
            <span className={cn("min-w-0 flex-1 truncate font-medium", !c.online && "text-app-mut")}>{c.name || t("computers.server")}</span>
            {c.online && (
              <span aria-hidden="true" className="flex shrink-0 gap-0.75">
                {Array.from({ length: Math.min(8, Math.max(c.slots, c.running)) }, (_, i) => (
                  <i className={cn("size-2.25 rounded-[2.5px]", i < c.running ? "bg-app-on" : "bg-app-track")} key={i} />
                ))}
              </span>
            )}
            <span className="min-w-10.5 shrink-0 text-end text-app-mut text-app-sm tabular-nums phone:text-app">
              {c.paused && !c.running
                ? t("frame.paused")
                : !c.online
                  ? t("frame.off")
                  : c.no_room && !c.running
                    ? t("frame.noRoom")
                    : c.slots
                      ? t("frame.busy", { n: c.running, all: c.slots })
                      : tn("frame.running", c.running)}
            </span>
          </li>
        ))}
      </ul>
    </>
  );
}
