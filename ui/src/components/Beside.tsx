import { Columns2, X } from "lucide-react";
import { useState, type DragEvent, type ReactNode } from "react";
import { t } from "~/i18n";
import { besideKey, store, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { usePhone } from "~/work/phone";
import { Button } from "./ui/button";
import { Hint } from "./ui/tooltip";

const dragType = "application/x-kamar-chat";

export const openBeside = (id: string) => store(besideKey, id);
export const closeBeside = () => store(besideKey, "");

// besideOf is the conversation to show beside the page at path, if any: none on a phone, nor the one the page shows.
export function besideOf(beside: string, path: string, phone: boolean): string {
  if (phone || !beside) return "";
  return path === "/chat/" + encodeURIComponent(beside) ? "" : beside;
}

// dragChat lets a conversation of the sidebar be dragged to the main area, to open it beside the page.
export function dragChat(id: string) {
  return {
    draggable: true,
    onDragStart: (e: DragEvent) => {
      e.dataTransfer.setData(dragType, id);
      e.dataTransfer.effectAllowed = "copyMove";
    },
  };
}

// Split is the main area: the page, and the conversation the user opened beside it, which they close from its corner
// or by dropping another one there. A phone shows only the page.
export function Split({ path, page, chat }: { path: string; page: ReactNode; chat: (id: string) => ReactNode }) {
  const phone = usePhone();
  const beside = besideOf(useStored(besideKey), path, phone);
  const [over, setOver] = useState(false);
  const takes = (e: DragEvent) => !phone && e.dataTransfer.types.includes(dragType);
  return (
    <div
      className="relative flex min-h-0 flex-1"
      data-split={beside ? "two" : "one"}
      onDragLeave={(e) => !e.currentTarget.contains(e.relatedTarget as Node) && setOver(false)}
      onDragOver={(e) => {
        if (!takes(e)) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = "copy";
        setOver(true);
      }}
      onDrop={(e) => {
        setOver(false);
        const id = takes(e) && e.dataTransfer.getData(dragType);
        if (!id) return;
        e.preventDefault();
        openBeside(id);
      }}
    >
      <div className="flex min-w-0 flex-1 flex-col overflow-y-auto">{page}</div>
      {beside && (
        <section aria-label={t("split.beside")} className="relative flex min-w-0 flex-1 flex-col overflow-y-auto border-s" data-slot="beside">
          <Hint label={t("split.close")}>
            <Button aria-label={t("split.close")} className="absolute end-2 top-2.5 z-20" onClick={closeBeside} size="icon-xs" variant="ghost-muted">
              <X />
            </Button>
          </Hint>
          {chat(beside)}
        </section>
      )}
      {over && (
        <div
          aria-hidden="true"
          className={cn(
            "pointer-events-none absolute inset-y-2 end-2 z-30 flex w-[calc(50%-1rem)] items-center justify-center gap-2 rounded-xl border-2 border-info/50 border-dashed bg-info/8 text-info-foreground text-sm",
          )}
        >
          <Columns2 className="size-4" />
          {t("split.drop")}
        </div>
      )}
    </div>
  );
}
