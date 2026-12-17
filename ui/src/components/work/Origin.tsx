import { CalendarClock, ShieldCheck } from "lucide-react";
import type { TaskLine } from "~/data/work";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { navigate } from "~/router";

// Origin says which scheduled task or guard made a task, and opens it; nothing for one the user made. It is a button,
// as it goes inside the links of the cards and the rows.
export function Origin({ task, className }: { task: Pick<TaskLine, "scheduled" | "guard">; className?: string }) {
  const from = task.scheduled || task.guard;
  if (!from) return null;
  const Icon = task.scheduled ? CalendarClock : ShieldCheck;
  // One that is gone keeps its id only, and has no page to open.
  const text = t(task.scheduled ? "origin.schedule" : "origin.guard", { name: from.name || from.id });
  const look = cn("inline-flex min-w-0 max-w-full items-center gap-1.25 text-muted-foreground text-xs [&_svg]:size-3 [&_svg]:shrink-0", className);
  if (!from.name)
    return (
      <span className={look}>
        <Icon /> <span className="truncate">{text}</span>
      </span>
    );
  return (
    <button
      className={cn(look, "cursor-pointer rounded-sm outline-none hover:text-foreground hover:underline focus-visible:ring-2 focus-visible:ring-ring")}
      onClick={(e) => {
        e.preventDefault();
        e.stopPropagation();
        navigate((task.scheduled ? "/schedules" : "/guards") + "?open=" + from.id);
      }}
      title={text}
      type="button"
    >
      <Icon /> <span className="truncate">{text}</span>
    </button>
  );
}
