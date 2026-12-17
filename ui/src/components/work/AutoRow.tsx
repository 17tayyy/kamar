import { Pencil, Play, Power, Trash2 } from "lucide-react";
import type { ReactNode } from "react";
import { toneDot } from "~/components/work/Chip";
import { contextMenu } from "~/components/work/ContextMenu";
import { Switch } from "~/components/work/Form";
import { RunText } from "~/components/work/LatestRuns";
import { t } from "~/i18n";
import { listRow } from "~/lib/listKeys";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import type { Said } from "~/work/schedules";

// AutoRow is a scheduled task or a guard in its list: its switch, what it does, how its last time went, with its task
// a press away, and what comes next. The row opens it, and a right click has all it can do.
export function AutoRow(p: {
  to: string;
  name: string;
  on: boolean;
  open: boolean;
  where: string;
  chips: ReactNode;
  when: string;
  what: string;
  last: Said;
  next: string;
  onSwitch: (on: boolean) => void;
  onEdit: () => void;
  onRun?: () => void;
  onRemove: () => void;
}) {
  const item = (close: () => void, run: () => void) => ({
    role: "menuitem",
    onClick: () => {
      close();
      run();
    },
  });
  return (
    <div
      className={cn("relative flex items-center gap-3.5 border-b px-5 py-2.5 hover:bg-accent/50 max-md:items-start max-md:px-4", p.open && "bg-accent")}
      {...contextMenu((close) => (
        <>
          <button {...item(close, p.onEdit)}>
            <Pencil size={13} /> {t("sched.edit")}
          </button>
          {p.onRun && (
            <button {...item(close, p.onRun)}>
              <Play size={13} /> {t("sched.runNow")}
            </button>
          )}
          <button {...item(close, () => p.onSwitch(!p.on))}>
            <Power size={13} /> {p.on ? t("sched.turnOff") : t("sched.turnOn")}
          </button>
          <div className="mx-2 my-1 h-px bg-border" />
          <button {...item(close, p.onRemove)} className="text-destructive-foreground [&_svg]:text-destructive-foreground!">
            <Trash2 size={13} /> {t("sched.remove")}
          </button>
        </>
      ))}
    >
      {/* The link covers the row, under its switch and the link of its last run. */}
      <a
        {...listRow}
        {...link(p.to)}
        aria-current={p.open || undefined}
        aria-label={p.name}
        className="absolute inset-0 outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
      />
      <span className="relative flex max-md:mt-0.5">
        <Switch label={(p.on ? t("sched.turnOff") : t("sched.turnOn")) + ": " + p.name} on={p.on} onChange={p.onSwitch} />
      </span>
      <div className="pointer-events-none flex min-w-0 flex-1 gap-x-4 gap-y-1 max-lg:flex-col">
        <div className={cn("min-w-0 flex-1", !p.on && "opacity-64")}>
          <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
            <span className="max-w-full truncate font-medium">{p.name}</span>
            <span className="max-w-full truncate text-muted-foreground text-xs">{p.where}</span>
            {p.chips}
          </div>
          <div className="truncate text-muted-foreground text-xs leading-5 max-md:whitespace-normal">
            <span className="text-foreground">{p.when}</span> · {p.what}
          </div>
        </div>
        <div className="flex min-w-0 flex-col text-xs leading-5 lg:max-w-[45%] lg:items-end">
          <span className="flex min-w-0 max-w-full items-start gap-1.5">
            <span aria-hidden="true" className={cn("mt-1.75 size-1.5 shrink-0 rounded-full", toneDot[p.last.tone])} />
            <span
              className={cn("pointer-events-auto relative min-w-0 truncate max-md:whitespace-normal", p.last.tone === "red" && "text-destructive-foreground")}
              title={p.last.text}
            >
              <RunText said={p.last} />
            </span>
          </span>
          <span className="text-muted-foreground">{p.next}</span>
        </div>
      </div>
    </div>
  );
}
