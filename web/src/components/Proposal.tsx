import { Brain, ArrowRight, Check, CircleDot, ExternalLink, GitPullRequest, Square } from "lucide-react";
import { useState } from "react";
import { api, useData, type Proposal, type TaskLine } from "../api";
import { ago } from "../format";
import { t, tn } from "../i18n";
import { link } from "../router";
import { Markdown } from "./Markdown";
import { StrangeMark } from "./Orbit";
import { StatusIcon } from "./Status";
import { later, toast } from "./Toast";

function Text({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  const long = text.split("\n").length > 3 || text.length > 240;
  return (
    <>
      <div className={"text task-md" + (long && !open ? " folded" : "")}>
        <Markdown text={text} />
      </div>
      {long && (
        <button
          className="link"
          onClick={(e) => {
            e.stopPropagation();
            setOpen(!open);
          }}
        >
          {open ? t("proposal.less") : t("proposal.more")}
        </button>
      )}
    </>
  );
}

function Receipt({ id, outcome, url, tasks }: { id?: string; outcome?: string; url?: string; tasks?: TaskLine[] }) {
  if (url)
    return (
      <a className="receipt" href={url} target="_blank" rel="noopener noreferrer" onClick={(e) => e.stopPropagation()}>
        <span>{outcome}</span>
        <ExternalLink size={12} className="faint" />
      </a>
    );
  const task = id ? tasks?.find((x) => x.id === id) : undefined;
  if (task)
    return (
      <a className="receipt" {...link("/tasks/" + task.id)}>
        <StatusIcon state={task.state} size={13} />
        <span className="mono faint">{task.id}</span>
        <span>{t(("state." + task.state) as any)}</span>
        <ArrowRight size={12} className="faint" />
      </a>
    );
  return <div className="receipt">{outcome}</div>;
}

// ProposalCard shows what Strange proposes; the user keeps the items they want and approves them, or turns it down,
// with a few seconds to take that back.
// NoteText is a note Strange proposes: what it is in a line, and the note whole, folded.
function NoteText({ note, summary }: { note: string; summary: string }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="p-note" onClick={(e) => e.stopPropagation()}>
      <div className="p-note-sum">{summary}</div>
      <button className="link p-note-toggle" onClick={() => setOpen(!open)}>
        {open ? t("proposal.noteHide") : t("proposal.noteShow")}
      </button>
      {open && <pre className="p-note-body">{note}</pre>}
    </div>
  );
}

export function ProposalCard({ proposal, onDecided }: { proposal: Proposal; onDecided?: () => void }) {
  const [keep, setKeep] = useState<number[]>(proposal.items.map((_, i) => i + 1));
  const [busy, setBusy] = useState(false);
  const [decided, setDecided] = useState<Proposal>();
  const [rejecting, setRejecting] = useState(false);
  const p = decided || proposal;
  const open = (!p.state || p.state === "pending") && !decided && !rejecting;
  const queued = p.items.some((it) => it.task_id);
  const { data: tasks } = useData<TaskLine[]>(queued ? "/tasks?limit=300" : null);
  const allTasks = p.items.every((it) => it.kind === "task");

  const hasTasks = p.items.some((it, i) => it.kind === "task" && keep.includes(i + 1));

  async function approve(start: boolean) {
    setBusy(true);
    try {
      const d = await api<Proposal>(`/proposals/${proposal.id}/decide`, { keep, start });
      setDecided(d);
      toast(allTasks ? tn(start ? "toast.queued" : "toast.backlog", keep.length) : t("toast.approved"), { sub: p.why });
      onDecided?.();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }

  function reject() {
    setRejecting(true);
    later(t("toast.rejected"), async () => {
      const d = await api<Proposal>(`/proposals/${proposal.id}/decide`, { keep: [] });
      setDecided(d);
      onDecided?.();
    });
    window.setTimeout(() => setRejecting((r) => (decided ? r : r)), 0);
  }

  const toggle = (n: number) => open && setKeep((k) => (k.includes(n) ? k.filter((x) => x !== n) : [...k, n].sort((a, b) => a - b)));
  const state = open ? "waiting" : "idle";

  return (
    <div className="proposal">
      <div className="proposal-head">
        <StrangeMark state={state} size={26} />
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="who">
            <b>Strange</b> {t("proposal.proposes")} · {ago(p.created)}
          </div>
          <div className="why">{p.why}</div>
        </div>
        {p.state === "approved" && <span className="tag tint green">{t("proposal.approved")}</span>}
        {(p.state === "rejected" || rejecting) && <span className="tag">{t("proposal.rejected")}</span>}
      </div>
      <div className="proposal-items">
        {p.items.map((it, i) => {
          const n = i + 1;
          const on = open ? keep.includes(n) : !!it.kept;
          const cls = open ? (on ? " on" : "") : " decided" + (it.kept ? "" : " dropped");
          return (
            <div className={"p-item" + cls} key={i} onClick={() => toggle(n)} role={open ? "checkbox" : undefined} aria-checked={open ? on : undefined}>
              <span className="kind">
                {open ? (
                  <input type="checkbox" className="check" checked={on} onChange={() => toggle(n)} onClick={(e) => e.stopPropagation()} />
                ) : it.kind === "task" ? (
                  <StatusIcon state="queued" />
                ) : it.kind === "stop" ? (
                  <Square size={13} />
                ) : it.kind === "note" ? (
                  <Brain size={13} />
                ) : it.kind === "issue" ? (
                  <CircleDot size={13} />
                ) : (
                  <GitPullRequest size={13} />
                )}
              </span>
              <div className="body">
                <div className="what">
                  {it.kind === "task" && (
                    <>
                      <span>{it.repo}</span>
                      <span className="meta">
                        {it.base || "main"} → {it.pr ? t("proposal.draftPR") : t("proposal.noPR")}
                      </span>
                    </>
                  )}
                  {it.kind === "stop" && <span>{t("proposal.stop", { id: it.target || "" })}</span>}
                  {it.kind === "publish" && <span>{t("proposal.publish", { id: it.target || "" })}</span>}
                  {it.kind === "issue" && (
                    <>
                      <span>{it.title}</span>
                      <span className="meta">{[it.team ? t("proposal.issueIn", { team: it.team }) : t("proposal.issueNoTeam"), ...(it.labels || [])].join(" · ")}</span>
                    </>
                  )}
                  {it.kind === "note" && (
                    <>
                      <span>{it.archive ? t("proposal.noteArchive") : it.path ? t("proposal.noteRewrite") : t("proposal.noteNew")}</span>
                      <span className="meta">{it.path || (it.shelf === "me" ? t("memory.me") : it.shelf)}</span>
                    </>
                  )}
                </div>
                {it.kind === "note" ? (
                  <NoteText note={it.note || ""} summary={it.task || ""} />
                ) : it.kind === "issue" ? (
                  it.body && <Text text={it.body} />
                ) : (
                  it.task && <Text text={it.task} />
                )}
                {it.assumed && (
                  <div className="p-assumed">
                    <b>{t("proposal.assumed")}</b> {it.assumed}
                  </div>
                )}
                {!open &&
                  !rejecting &&
                  (it.kept ? <Receipt id={it.task_id} outcome={it.outcome} url={it.url} tasks={tasks} /> : <div className="receipt faint">{t("proposal.dropped")}</div>)}
              </div>
            </div>
          );
        })}
      </div>
      {open && (
        <div className="proposal-foot">
          <span className="spacer" />
          <button className="btn quiet" disabled={busy} onClick={reject}>
            {t("proposal.notNow")}
          </button>
          {hasTasks && (
            <button className="btn" disabled={busy || keep.length === 0} onClick={() => approve(true)}>
              {t("proposal.start")}
            </button>
          )}
          <button className="btn primary" disabled={busy || keep.length === 0} onClick={() => approve(false)}>
            <Check size={13} />
            {allTasks ? tn("proposal.queue", keep.length) : tn("proposal.approveN", keep.length)}
          </button>
        </div>
      )}
    </div>
  );
}
