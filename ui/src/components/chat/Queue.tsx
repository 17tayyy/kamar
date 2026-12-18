import { ListPlus, Paperclip, SendHorizontal, X } from "lucide-react";
import { Button } from "~/components/ui/button";
import { Hint } from "~/components/ui/tooltip";
import { splitMentions } from "~/chat/mention";
import type { Queued } from "~/chat/types";
import { t } from "~/i18n";

// Queue is what the user said in the middle of a turn, in the order it goes, to take out or to send at once.
// agent is the name of the agent sending one now stops.
export function Queue({
  queue,
  held,
  onNow,
  onRemove,
  agent = "Claude",
}: {
  queue: Queued[];
  held: boolean;
  onNow: (id: number) => void;
  onRemove: (id: number) => void;
  agent?: string;
}) {
  if (!queue.length) return null;
  return (
    <section aria-label={t("queue.title")} className="mx-3 rounded-t-xl border border-b-0 bg-muted px-2 py-1.5" data-slot="queue">
      {held && <p className="px-1.5 pb-1 text-warning-foreground text-xs">{t("queue.held")}</p>}
      <ol>
        {queue.map((q) => (
          <li className="flex h-8 items-center gap-2 ps-1.5 text-sm" data-queued={q.id} key={q.id}>
            <ListPlus className="size-3.5 shrink-0 text-muted-foreground" />
            <span className="min-w-0 flex-1 truncate">{splitMentions(q.text).text || q.files?.map((f) => f.name).join(", ")}</span>
            {q.files && q.files.length > 0 && (
              <span className="flex shrink-0 items-center gap-1 text-muted-foreground text-xs">
                <Paperclip className="size-3" />
                {q.files.length}
              </span>
            )}
            {q.now ? (
              <span className="shrink-0 px-1.5 text-muted-foreground text-xs">{t("queue.next")}</span>
            ) : (
              <Hint label={t("queue.now", { agent })}>
                <Button aria-label={t("queue.now", { agent })} onClick={() => onNow(q.id)} size="icon-xs" variant="ghost-muted">
                  <SendHorizontal />
                </Button>
              </Hint>
            )}
            <Hint label={t("queue.remove")}>
              <Button aria-label={t("queue.remove")} onClick={() => onRemove(q.id)} size="icon-xs" variant="ghost-muted">
                <X />
              </Button>
            </Hint>
          </li>
        ))}
      </ol>
    </section>
  );
}
