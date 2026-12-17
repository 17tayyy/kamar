import { Check, ScanSearch, Settings2, X } from "lucide-react";
import { useState } from "react";
import { api, changed } from "~/data/api";
import { whyText } from "~/work/format";
import { t } from "~/i18n";
import { navigate } from "~/router";
import { Markdown } from "~/components/work/Markdown";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";

export interface Suggestion {
  state: "detecting" | "ready" | "failed" | "dismissed" | "applied";
  setup?: string;
  gates?: { name: string; command: string; why: string }[];
  verify?: string;
  notes?: string;
  error?: string;
  // blocked says it failed because Claude Code is not installed or not signed in, which error says how to fix.
  blocked?: boolean;
  at: string;
}

export interface SuggestionLine extends Suggestion {
  source: string;
  repo: string;
}

// decide accepts or dismisses what an agent proposed for a repository.
export async function decideSuggestion(source: string, action: "accept" | "dismiss", change: { setup?: string; gates?: string[] } = {}) {
  try {
    await api("/settings/repos/suggestion", { source, action, ...change });
    changed();
    toast(action === "accept" ? t("suggest.accepted") : t("suggest.dismissed"));
    return true;
  } catch (e) {
    toast((e as Error).message, { kind: "error" });
    return false;
  }
}

// SetupSuggestion is what an agent proposed for how to ready a repository's worktrees and what its changes must
// pass, for the user to accept, adjust in the repository's settings, or dismiss.
export function SetupSuggestion({ s, onAdjust }: { s: SuggestionLine; onAdjust?: () => void }) {
  const [busy, setBusy] = useState(false);
  if (s.state === "detecting")
    return (
      <div className="border p-0 rounded-xl bg-popover overflow-hidden">
        <div className="flex items-center gap-[9px] px-3.5 pt-3 pb-1 text-sm">
          <ScanSearch size={15} className="flex-none text-warning-foreground" />
          <span>{t("suggest.reading", { repo: s.repo })}</span>
        </div>
      </div>
    );
  // Claude Code could not read the repository, missing or signed out: the card says how to fix it and asks again.
  if (s.state === "failed")
    return (
      <div className="border p-0 rounded-xl bg-popover overflow-hidden">
        <div className="flex items-center gap-[9px] px-3.5 pt-3 pb-1 text-sm">
          <ScanSearch size={15} className="flex-none text-warning-foreground" />
          <span>
            <b>{t("suggest.blocked", { repo: s.repo })}</b>
          </span>
        </div>
        <div className="flex flex-col gap-2 pr-3.5 pl-9.5 pt-1 pb-3 max-[640px]:pl-3.5">
          <p>{whyText(s.error)}</p>
        </div>
        <div className="flex items-center gap-1.5 px-3 py-2.5 border-t bg-muted/60">
          <Button variant="ghost-muted" disabled={busy} onClick={() => decideSuggestion(s.source, "dismiss")}>
            <X size={13} /> {t("suggest.dismiss")}
          </Button>
          <span className="flex-1 max-md:basis-full max-md:h-0" />
          <Button
            disabled={busy}
            onClick={async () => {
              setBusy(true);
              try {
                await api("/settings/repos/detect", { source: s.source });
                changed();
              } catch (e) {
                toast((e as Error).message, { kind: "error" });
              }
              setBusy(false);
            }}
          >
            <ScanSearch size={13} /> {t("suggest.again")}
          </Button>
        </div>
      </div>
    );
  return (
    <div className="border p-0 rounded-xl bg-popover overflow-hidden">
      <div className="flex items-center gap-[9px] px-3.5 pt-3 pb-1 text-sm">
        <ScanSearch size={15} className="flex-none text-warning-foreground" />
        <span>
          <b>{t("suggest.title", { repo: s.repo })}</b>
        </span>
      </div>
      {s.notes && (
        <div className="mr-3.5 ml-9.5 mt-1 mb-2 text-muted-foreground text-xs leading-normal max-[640px]:ml-3.5">
          <Markdown text={s.notes} />
        </div>
      )}
      <div className="flex flex-col gap-2 pr-3.5 pl-9.5 pt-1 pb-3 max-[640px]:pl-3.5">
        {s.setup && (
          <div className="[&_code]:block [&_code]:mt-[3px] [&_code]:px-[9px] [&_code]:py-1.5 [&_code]:rounded-md [&_code]:bg-muted [&_code]:font-mono [&_code]:text-xs [&_code]:whitespace-pre-wrap [&_code]:wrap-anywhere">
            <div className="text-xs text-muted-foreground">{t("settings.setup")}</div>
            <code>{s.setup}</code>
          </div>
        )}
        {(s.gates || []).map((g) => (
          <div
            className="[&_code]:block [&_code]:mt-[3px] [&_code]:px-[9px] [&_code]:py-1.5 [&_code]:rounded-md [&_code]:bg-muted [&_code]:font-mono [&_code]:text-xs [&_code]:whitespace-pre-wrap [&_code]:wrap-anywhere"
            key={g.name}
          >
            <div className="text-xs text-muted-foreground">
              {t("suggest.gate")} <b>{g.name}</b>
              {g.why && <span className="text-muted-foreground"> · {g.why}</span>}
            </div>
            <code>{g.command}</code>
          </div>
        ))}
        {s.verify && (
          <div className="[&_code]:block [&_code]:mt-[3px] [&_code]:px-[9px] [&_code]:py-1.5 [&_code]:rounded-md [&_code]:bg-muted [&_code]:font-mono [&_code]:text-xs [&_code]:whitespace-pre-wrap [&_code]:wrap-anywhere">
            <div className="text-xs text-muted-foreground">{t("settings.verify")}</div>
            <div>{s.verify}</div>
          </div>
        )}
        {!s.setup && !(s.gates || []).length && !s.verify && <p className="text-muted-foreground">{t("suggest.nothing")}</p>}
      </div>
      <div className="flex items-center gap-1.5 px-3 py-2.5 border-t bg-muted/60">
        <Button variant="ghost-muted" disabled={busy} onClick={() => decideSuggestion(s.source, "dismiss")}>
          <X size={13} /> {t("suggest.dismiss")}
        </Button>
        <span className="flex-1 max-md:basis-full max-md:h-0" />
        <Button variant="outline" onClick={onAdjust || (() => navigate("/settings/repos?open=" + encodeURIComponent(s.source)))}>
          <Settings2 size={13} /> {t("suggest.adjust")}
        </Button>
        <Button
          disabled={busy}
          onClick={async () => {
            setBusy(true);
            await decideSuggestion(s.source, "accept");
            setBusy(false);
          }}
        >
          <Check size={13} /> {t("suggest.accept")}
        </Button>
      </div>
    </div>
  );
}
