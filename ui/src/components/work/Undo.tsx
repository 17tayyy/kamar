import { CircleAlert, GitPullRequest, Undo2 } from "lucide-react";
import { useState } from "react";
import { api, ApiError, changed } from "~/data/api";
import { t } from "~/i18n";
import { link, navigate } from "~/router";
import { toast } from "~/components/Toast";
import { Button, buttonVariants } from "~/components/ui/button";
import { cn } from "~/lib/utils";

// Undo is how the user undoes a pull request kamar merged by itself: kamar opens the pull request that reverts it, with
// the reason the user writes, if any, and leaves it for them to merge. When undoing it conflicts with what merged
// after it, it says with which files, and opens nothing. Once a pull request undoes it, Undo links to that one.
export function Undo({ path, revertedBy, wide }: { path: string; revertedBy?: number; wide?: boolean }) {
  const [asking, setAsking] = useState(false);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [conflicts, setConflicts] = useState<string[]>();
  const base = path.replace(/\/\d+$/, "");

  if (revertedBy)
    return (
      <a className={buttonVariants({ variant: "outline" })} {...link(`${base}/${revertedBy}`)}>
        <GitPullRequest size={14} /> {t("undo.by", { n: revertedBy })}
      </a>
    );

  const run = async () => {
    if (busy) return;
    setBusy(true);
    setConflicts(undefined);
    try {
      const out = await api<{ number: number; html_url: string }>(path + "/revert", { reason: reason.trim() });
      changed();
      setAsking(false);
      setReason("");
      toast(t("undo.opened", { n: out.number }), { sub: t("undo.openedSub"), open: () => navigate(`${base}/${out.number}`) });
    } catch (e) {
      const files = e instanceof ApiError ? (e.data?.conflicts as string[] | undefined) : undefined;
      if (files?.length) setConflicts(files);
      else toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className={cn("flex flex-col gap-2" + (wide ? " w-full" : ""))}>
      {conflicts && (
        <div
          className="flex items-start gap-2.5 px-3.5 py-3 rounded-lg bg-[color-mix(in_oklch,_var(--destructive-foreground)_9%,_var(--card))] leading-normal [&_svg]:flex-none [&_svg]:mt-[3px] [&_svg]:text-destructive-foreground [&_b]:font-medium [&_ul]:mx-0 [&_ul]:mt-1 [&_ul]:mb-1.5 [&_ul]:pl-4"
          role="alert"
        >
          <CircleAlert size={15} />
          <div>
            <b>{t("undo.conflict")}</b>
            <ul>
              {conflicts.map((f) => (
                <li key={f} className="font-mono text-[0.92em]">
                  {f}
                </li>
              ))}
            </ul>
            <span className="text-muted-foreground">{t("undo.conflictWhat")}</span>
          </div>
        </div>
      )}
      {asking ? (
        <div className="flex flex-col gap-2 w-full">
          <div className="text-muted-foreground leading-normal">{t("undo.what")}</div>
          <textarea
            className="w-full min-h-18 resize-y rounded-lg border border-input bg-popover px-3 py-2 text-sm leading-normal outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
            rows={3}
            autoFocus
            value={reason}
            disabled={busy}
            maxLength={4000}
            placeholder={t("undo.reason")}
            onChange={(e) => setReason(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                e.preventDefault();
                run();
              } else if (e.key === "Escape") setAsking(false);
            }}
          />
          <div className="flex justify-end gap-1.5 flex-wrap">
            <Button variant="ghost-muted" disabled={busy} onClick={() => setAsking(false)}>
              {t("common.cancel")}
            </Button>
            <Button disabled={busy} onClick={run}>
              <Undo2 size={14} /> {busy ? t("undo.busy") : t("undo.go")}
            </Button>
          </div>
        </div>
      ) : (
        <Button variant="outline" className="h-8.5 px-3.5 py-0 text-sm max-md:flex-1 max-md:h-11 max-md:text-base" onClick={() => setAsking(true)}>
          <Undo2 size={14} /> {t("undo.button")}
        </Button>
      )}
    </div>
  );
}
