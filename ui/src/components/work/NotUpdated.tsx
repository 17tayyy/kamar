import { CloudOff } from "lucide-react";
import { t } from "~/i18n";

// NotUpdated says that kamar did not answer and what is on screen may be old.
export function NotUpdated({ why }: { why: string }) {
  return (
    <p className="flex shrink-0 items-center gap-2 border-b px-4 py-1.5 text-muted-foreground text-xs" role="status" title={why}>
      <CloudOff className="size-3.5 shrink-0" />
      {t("task.updateFailed")}
    </p>
  );
}
