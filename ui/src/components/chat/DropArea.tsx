import { Upload } from "lucide-react";
import { useState, type DragEvent, type ReactNode } from "react";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";

// DropArea takes the files dropped anywhere on it.
export function DropArea({ onFiles, className, children }: { onFiles: (files: File[]) => void; className?: string; children: ReactNode }) {
  const [over, setOver] = useState(false);
  const has = (e: DragEvent) => Array.from(e.dataTransfer.types).includes("Files");
  return (
    <div
      className={cn("relative", className)}
      onDragLeave={(e) => !e.currentTarget.contains(e.relatedTarget as Node | null) && setOver(false)}
      onDragOver={(e) => {
        if (!has(e)) return;
        e.preventDefault();
        setOver(true);
      }}
      onDropCapture={(e) => {
        if (!has(e)) return;
        e.preventDefault();
        e.stopPropagation();
        setOver(false);
        onFiles(Array.from(e.dataTransfer.files));
      }}
    >
      {children}
      {over && (
        <div className="dialog-backdrop pointer-events-none absolute inset-2 z-30 flex items-center justify-center gap-2 rounded-2xl border-2 border-dashed font-medium text-sm">
          <Upload className="size-4" />
          {t("chat.drop")}
        </div>
      )}
    </div>
  );
}
