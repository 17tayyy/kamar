import { TriangleAlert } from "lucide-react";
import { useBox } from "~/chat/outbox";
import { useStarts, type Start } from "~/chat/starts";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { StateDot } from "./ChatList";
import { SidebarLabel, sidebarRow } from "./ui/sidebar";

const pageOf = (start: Start) => "/chat/" + start.id;

// StartRow says how one goes: one this page knows nothing of started in another tab, or before the page was loaded again.
function StartRow({ start, path }: { start: Start; path: string }) {
  const { going, failed } = useBox(start.id);
  return (
    <a aria-current={path === pageOf(start) ? "page" : undefined} className={sidebarRow({ tone: "chat" })} data-start={start.id} title={start.title} {...link(pageOf(start))}>
      <span className="flex w-4 shrink-0 justify-center">
        {going ? <StateDot state="running" /> : <TriangleAlert className={cn("size-3.5", failed ? "text-destructive-foreground" : "text-warning-foreground")} />}
      </span>
      <span className="min-w-0 flex-1 truncate">{start.title}</span>
      <span
        className={cn("shrink-0 text-2xs", going ? "text-sidebar-muted-foreground" : failed ? "font-medium text-destructive-foreground" : "font-medium text-warning-foreground")}
      >
        {t(going ? "new.startingShort" : failed ? "new.notStarted" : "new.unsure")}
      </span>
    </a>
  );
}

// Starts are the conversations kamar is starting and those it did not start, over the ones there are.
export function Starts({ path }: { path: string }) {
  const starts = useStarts();
  if (!starts.length) return null;
  return (
    <section aria-label={t("new.starts")} className="flex flex-col gap-px pb-2">
      <SidebarLabel>{t("new.starts")}</SidebarLabel>
      {starts.map((s) => (
        <StartRow key={s.id} path={path} start={s} />
      ))}
    </section>
  );
}

function NotStarted({ start, path }: { start: Start; path: string }) {
  const { failed, seen } = useBox(start.id);
  if (!failed || seen || path === pageOf(start)) return null;
  return (
    <a
      className="flex shrink-0 items-center justify-center gap-2 border-b bg-destructive/8 px-4 py-2 text-destructive-foreground text-xs"
      data-slot="not-started"
      role="alert"
      {...link(pageOf(start))}
    >
      <TriangleAlert className="size-3.5 shrink-0" />
      <span className="min-w-0 truncate">
        «{start.title}» · {failed}
      </span>
      <span className="shrink-0 font-medium underline">{t("new.see")}</span>
    </a>
  );
}

// StartsFailed tells of the conversations that did not start on whatever page is open, until the user opens theirs.
export function StartsFailed({ path }: { path: string }) {
  return useStarts().map((s) => <NotStarted key={s.id} path={path} start={s} />);
}
