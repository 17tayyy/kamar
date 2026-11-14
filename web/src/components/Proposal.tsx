import { ArrowRight, Check, CircleSlash, Sparkles, X } from "lucide-react";
import { useState } from "react";
import { api, type Proposal } from "../api";
import { t } from "../i18n";
import { link } from "../router";
import { Label } from "./Status";

function ItemText({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  const long = text.split("\n").length > 3 || text.length > 260;
  return (
    <>
      <div className={"text" + (long && !open ? " clamped" : "")}>{text}</div>
      {long && (
        <button className="link" onClick={() => setOpen(!open)}>
          {open ? t("proposal.less") : t("proposal.more")}
        </button>
      )}
    </>
  );
}

// ProposalCard shows what Strange proposes and lets the user approve all of it, part or none.
export function ProposalCard({ proposal, onDecided }: { proposal: Proposal; onDecided?: () => void }) {
  const [keep, setKeep] = useState<number[]>(proposal.items.map((_, i) => i + 1));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [decided, setDecided] = useState<Proposal>();
  const p = decided || proposal;
  const open = (!p.state || p.state === "pending") && !decided;

  async function decide(chosen: number[]) {
    setBusy(true);
    setError(undefined);
    try {
      setDecided(await api<Proposal>(`/proposals/${proposal.id}/decide`, { keep: chosen }));
      onDecided?.();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="proposal">
      <div className="proposal-head">
        <Sparkles size={15} style={{ color: "var(--accent)", marginTop: 2, flex: "none" }} />
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="kicker">{t("proposal.title")}</div>
          <div className="why">{p.why}</div>
        </div>
        {p.state === "approved" && <Label color="green">{t("proposal.approved")}</Label>}
        {p.state === "rejected" && <Label>{t("proposal.rejected")}</Label>}
      </div>
      {p.items.map((it, i) => {
        const n = i + 1;
        const on = open ? keep.includes(n) : !!it.kept;
        return (
          <div className={"proposal-item" + (on ? "" : " off")} key={i}>
            {open && (
              <input
                type="checkbox"
                className="check"
                checked={on}
                onChange={() => setKeep(on ? keep.filter((k) => k !== n) : [...keep, n].sort((a, b) => a - b))}
              />
            )}
            <div className="body">
              <div className="what">
                {it.kind === "task" && (
                  <>
                    <span>{it.repo}</span>
                    <span className="faint" style={{ fontWeight: 400 }}>
                      · {it.pr ? t("proposal.draftPR") : t("proposal.noPR")}
                      {it.base ? " · " + t("proposal.from", { base: it.base }) : ""}
                    </span>
                  </>
                )}
                {it.kind === "stop" && <span>{t("proposal.stop", { id: it.target || "" })}</span>}
                {it.kind === "publish" && <span>{t("proposal.publish", { id: it.target || "" })}</span>}
              </div>
              {it.task && <ItemText text={it.task} />}
              {!open && (
                <div className="outcome">
                  {it.kept ? (
                    it.task_id ? (
                      <a className="link" {...link("/tasks/" + it.task_id)}>
                        <ArrowRight size={12} style={{ verticalAlign: -2 }} /> {it.outcome}
                      </a>
                    ) : (
                      <span className="muted">{it.outcome}</span>
                    )
                  ) : (
                    <span className="faint inline">
                      <CircleSlash size={12} /> {t("proposal.dropped")}
                    </span>
                  )}
                </div>
              )}
            </div>
          </div>
        );
      })}
      {open && (
        <div className="proposal-foot">
          {error && <span className="error">{error}</span>}
          <span className="spacer" />
          <button className="btn quiet" disabled={busy} onClick={() => decide([])}>
            <X size={13} /> {t("proposal.reject")}
          </button>
          <button className="btn primary" disabled={busy || keep.length === 0} onClick={() => decide(keep)}>
            <Check size={13} />
            {keep.length === p.items.length ? t("proposal.approveAll") : t("proposal.approve", { n: keep.length })}
          </button>
        </div>
      )}
    </div>
  );
}
