import { Check, ScanSearch, Settings2, X } from "lucide-react";
import { useState } from "react";
import { api, changed } from "../api";
import { whyText } from "../format";
import { t } from "../i18n";
import { navigate } from "../router";
import { Markdown } from "./Markdown";
import { toast } from "./Toast";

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
      <div className="card suggest">
        <div className="suggest-head">
          <ScanSearch size={15} className="suggest-icon pulse-soft" />
          <span>{t("suggest.reading", { repo: s.repo })}</span>
        </div>
      </div>
    );
  // Claude Code could not read the repository, missing or signed out: the card says how to fix it and asks again.
  if (s.state === "failed")
    return (
      <div className="card suggest">
        <div className="suggest-head">
          <ScanSearch size={15} className="suggest-icon" />
          <span>
            <b>{t("suggest.blocked", { repo: s.repo })}</b>
          </span>
        </div>
        <div className="suggest-body">
          <p>{whyText(s.error)}</p>
        </div>
        <div className="suggest-foot">
          <button className="btn quiet" disabled={busy} onClick={() => decideSuggestion(s.source, "dismiss")}>
            <X size={13} /> {t("suggest.dismiss")}
          </button>
          <span className="spacer" />
          <button
            className="btn primary"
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
          </button>
        </div>
      </div>
    );
  return (
    <div className="card suggest">
      <div className="suggest-head">
        <ScanSearch size={15} className="suggest-icon" />
        <span>
          <b>{t("suggest.title", { repo: s.repo })}</b>
        </span>
      </div>
      {s.notes && (
        <div className="suggest-notes">
          <Markdown text={s.notes} />
        </div>
      )}
      <div className="suggest-body">
        {s.setup && (
          <div className="suggest-item">
            <div className="suggest-label">{t("settings.setup")}</div>
            <code>{s.setup}</code>
          </div>
        )}
        {(s.gates || []).map((g) => (
          <div className="suggest-item" key={g.name}>
            <div className="suggest-label">
              {t("suggest.gate")} <b>{g.name}</b>
              {g.why && <span className="faint"> · {g.why}</span>}
            </div>
            <code>{g.command}</code>
          </div>
        ))}
        {s.verify && (
          <div className="suggest-item">
            <div className="suggest-label">{t("settings.verify")}</div>
            <div>{s.verify}</div>
          </div>
        )}
        {!s.setup && !(s.gates || []).length && !s.verify && <p className="faint">{t("suggest.nothing")}</p>}
      </div>
      <div className="suggest-foot">
        <button className="btn quiet" disabled={busy} onClick={() => decideSuggestion(s.source, "dismiss")}>
          <X size={13} /> {t("suggest.dismiss")}
        </button>
        <span className="spacer" />
        <button className="btn" onClick={onAdjust || (() => navigate("/settings/repos?open=" + encodeURIComponent(s.source)))}>
          <Settings2 size={13} /> {t("suggest.adjust")}
        </button>
        <button
          className="btn primary"
          disabled={busy}
          onClick={async () => {
            setBusy(true);
            await decideSuggestion(s.source, "accept");
            setBusy(false);
          }}
        >
          <Check size={13} /> {t("suggest.accept")}
        </button>
      </div>
    </div>
  );
}
