import { CalendarClock, MessageCircle, ShieldCheck } from "lucide-react";
import type { TaskLine } from "~/data/work";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { navigate } from "~/router";

// from is what made a task when the user did not, and the page it opens: a scheduled task or a guard that is gone keeps
// its id only, and has none.
function from({ scheduled, guard, chat }: Pick<TaskLine, "scheduled" | "guard" | "chat">) {
  if (scheduled) return { icon: CalendarClock, text: t("origin.schedule", { name: scheduled.name || scheduled.id }), to: scheduled.name && "/schedules?open=" + scheduled.id };
  if (guard) return { icon: ShieldCheck, text: t("origin.guard", { name: guard.name || guard.id }), to: guard.name && "/guards?open=" + guard.id };
  if (chat) return { icon: MessageCircle, text: t("origin.chat"), to: "/chat/" + encodeURIComponent(chat) };
}

// Origin says which scheduled task, guard or conversation made a task, and opens it; nothing for one the user made. It
// is a button, as it goes inside the links of the cards and the rows.
export function Origin({ task, className }: { task: Pick<TaskLine, "scheduled" | "guard" | "chat">; className?: string }) {
  const made = from(task);
  if (!made) return null;
  const { icon: Icon, text, to } = made;
  const look = cn("inline-flex min-w-0 max-w-full items-center gap-1.25 text-muted-foreground text-xs [&_svg]:size-3 [&_svg]:shrink-0", className);
  if (!to)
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
        navigate(to);
      }}
      title={text}
      type="button"
    >
      <Icon /> <span className="truncate">{text}</span>
    </button>
  );
}
