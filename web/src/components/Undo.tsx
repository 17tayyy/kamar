import { CircleAlert, GitPullRequest, Undo2 } from "lucide-react";
import { useState } from "react";
import { api, ApiError, changed } from "../api";
import { t } from "../i18n";
import { link, navigate } from "../router";
import { toast } from "./Toast";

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
      <a className="btn undo-done" {...link(`${base}/${revertedBy}`)}>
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
    <div className={"undo" + (wide ? " wide" : "")}>
      {conflicts && (
        <div className="undo-conflict" role="alert">
          <CircleAlert size={15} />
          <div>
            <b>{t("undo.conflict")}</b>
            <ul>
              {conflicts.map((f) => (
                <li key={f} className="mono">
                  {f}
                </li>
              ))}
            </ul>
            <span className="faint">{t("undo.conflictWhat")}</span>
          </div>
        </div>
      )}
      {asking ? (
        <div className="ib-ask">
          <div className="undo-what">{t("undo.what")}</div>
          <textarea
            className="textarea"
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
          <div className="ib-ask-buttons">
            <button className="btn quiet" disabled={busy} onClick={() => setAsking(false)}>
              {t("common.cancel")}
            </button>
            <button className="btn primary" disabled={busy} onClick={run}>
              <Undo2 size={14} /> {busy ? t("undo.busy") : t("undo.go")}
            </button>
          </div>
        </div>
      ) : (
        <button className="btn ib-foot-btn" onClick={() => setAsking(true)}>
          <Undo2 size={14} /> {t("undo.button")}
        </button>
      )}
    </div>
  );
}
