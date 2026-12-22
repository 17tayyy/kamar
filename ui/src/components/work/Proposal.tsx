import { Brain, ArrowRight, Check, CircleDot, ExternalLink, GitPullRequest, Square } from "lucide-react";
import { useState } from "react";
import { api, useData } from "~/data/api";
import type { Proposal, TaskLine } from "~/data/work";
import { ago } from "~/work/format";
import { t, tn } from "~/i18n";
import { link } from "~/router";
import { Markdown } from "~/components/work/Markdown";
import { StrangeMark } from "~/components/work/Orbit";
import { StatusIcon } from "~/components/work/Status";
import { act, undoable } from "~/data/act";
import { Button } from "~/components/ui/button";
import { cn } from "~/lib/utils";

function Text({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  const long = text.split("\n").length > 3 || text.length > 240;
  return (
    <>
      <div
        className={cn(
          "mt-1 text-muted-foreground text-xs whitespace-pre-wrap wrap-anywhere whitespace-normal" +
            (long && !open ? " max-h-24 overflow-hidden [mask-image:linear-gradient(to_bottom,_black_60%,_transparent)]" : ""),
        )}
      >
        <Markdown text={text} />
      </div>
      {long && (
        <button
          className="text-foreground underline decoration-foreground/24 underline-offset-3 hover:decoration-foreground"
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
      <a className="flex items-center gap-[7px] mt-2 text-xs text-muted-foreground" href={url} target="_blank" rel="noopener noreferrer" onClick={(e) => e.stopPropagation()}>
        <span>{outcome}</span>
        <ExternalLink size={12} className="text-muted-foreground" />
      </a>
    );
  const task = id ? tasks?.find((x) => x.id === id) : undefined;
  if (task)
    return (
      <a className="flex items-center gap-[7px] mt-2 text-xs text-muted-foreground" {...link("/tasks/" + task.id)}>
        <StatusIcon state={task.state} size={13} />
        <span className="font-mono text-[0.92em] text-muted-foreground">{task.id}</span>
        <span>{t(("state." + task.state) as any)}</span>
        <ArrowRight size={12} className="text-muted-foreground" />
      </a>
    );
  return <div className="flex items-center gap-[7px] mt-2 text-xs text-muted-foreground">{outcome}</div>;
}

// NoteText is a note Strange proposed: what it is in a line, and the note whole, folded.
function NoteText({ note, summary }: { note: string; summary: string }) {
  const [open, setOpen] = useState(false);
  return (
    <div onClick={(e) => e.stopPropagation()}>
      <div className="text-foreground leading-normal">{summary}</div>
      <button
        className="text-foreground underline decoration-foreground/24 underline-offset-3 hover:decoration-foreground mt-1 p-0 border-0 bg-transparent text-xs cursor-pointer"
        onClick={() => setOpen(!open)}
      >
        {open ? t("proposal.noteHide") : t("proposal.noteShow")}
      </button>
      {open && <pre className="mx-0 mt-2 mb-0 px-3 py-2.5 max-h-80 overflow-auto rounded-lg bg-muted font-mono text-xs leading-[1.55] whitespace-pre-wrap">{note}</pre>}
    </div>
  );
}

// issueGoesTo is where an issue is created once approved: the repository on GitHub, or a team of Linear.
function issueGoesTo({ repo, team }: { repo?: string; team?: string }) {
  if (repo) return t("proposal.issueOnGitHub", { repo });
  return team ? t("proposal.issueIn", { team }) : t("proposal.issueNoTeam");
}

// ProposalCard shows what Strange proposes; the user keeps the items they want and approves them, or turns it down,
// with a few seconds to take that back. The notes for the brain go with what they keep: they are not theirs to review.
export function ProposalCard({ proposal, onDecided }: { proposal: Proposal; onDecided?: () => void }) {
  const [keep, setKeep] = useState<number[]>(proposal.items.map((_, i) => i + 1));
  const [decided, setDecided] = useState<Proposal>();
  const [rejecting, setRejecting] = useState(false);
  const p = decided || proposal;
  const open = (!p.state || p.state === "pending") && !decided && !rejecting;
  const queued = p.items.some((it) => it.task_id);
  const { data: tasks } = useData<TaskLine[]>(queued ? "/tasks?limit=300" : null);
  const allTasks = p.items.every((it) => it.kind === "task");

  const notes = proposal.items.flatMap((it, i) => (it.kind === "note" ? [i + 1] : []));
  // The last items, its notes, may have been settled by their reviewer since the card was drawn.
  const kept = keep.filter((n) => n <= proposal.items.length && !notes.includes(n));
  const hasTasks = p.items.some((it, i) => it.kind === "task" && keep.includes(i + 1));

  async function approve(start: boolean) {
    setDecided({ ...proposal, state: "approved", items: proposal.items.map((it, i) => ({ ...it, kept: keep.includes(i + 1) })) });
    const took = await act(async () => setDecided(await api<Proposal>(`/proposals/${proposal.id}/decide`, { keep: keep.filter((n) => n <= proposal.items.length), start })), {
      says: allTasks ? tn(start ? "toast.queued" : "toast.backlog", kept.length) : t("toast.approved"),
      sub: p.why,
    });
    if (took) onDecided?.();
    else setDecided(undefined);
  }

  function reject() {
    setRejecting(true);
    undoable(
      t("toast.rejected"),
      async () => {
        setDecided(await api<Proposal>(`/proposals/${proposal.id}/decide`, { keep: [] }));
        onDecided?.();
      },
      { undone: () => setRejecting(false) },
    );
  }

  const toggle = (n: number) => open && setKeep((k) => (k.includes(n) ? k.filter((x) => x !== n) : [...k, n].sort((a, b) => a - b)));
  const state = open ? "waiting" : "idle";

  return (
    <div className="rounded-xl bg-popover border overflow-hidden">
      <div className="flex items-start gap-[11px] px-3.5 pt-[13px] pb-2">
        <StrangeMark state={state} size={26} />
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="flex items-center gap-1.5 text-muted-foreground [grid-column:2] text-2xs">
            <b>Strange</b> {t("proposal.proposes")} · {ago(p.created)}
          </div>
          <div className="mt-0.5 font-medium leading-[1.45] block text-inherit no-underline hover:underline">{p.why}</div>
        </div>
        {p.state === "approved" && (
          <span className="inline-flex h-5 max-w-full items-center gap-1 truncate rounded-md border px-1.5 font-medium text-2xs text-success-foreground">
            {t("proposal.approved")}
          </span>
        )}
        {(p.state === "rejected" || rejecting) && (
          <span className="inline-flex h-5 max-w-full items-center gap-1 truncate rounded-md border px-1.5 font-medium text-2xs text-muted-foreground">
            {t("proposal.rejected")}
          </span>
        )}
      </div>
      <div className="flex flex-col gap-1.5 px-2.5 pt-1 pb-3">
        {p.items.map((it, i) => {
          const n = i + 1;
          if (open && it.kind === "note") return null;
          const on = open ? keep.includes(n) : !!it.kept;
          const cls = open ? (on ? "border-solid border-warning/50 bg-warning/5" : "") : cn("cursor-default border-solid border-border", !it.kept && "opacity-50");
          return (
            <div
              className={cn("flex gap-2.5 px-3 py-2.5 border border-dashed border-input rounded-[9px] cursor-pointer", cls)}
              key={i}
              onClick={() => toggle(n)}
              role={open ? "checkbox" : undefined}
              aria-checked={open ? on : undefined}
            >
              <span className="flex-none mt-[1px] text-muted-foreground">
                {open ? (
                  <input
                    type="checkbox"
                    className="inline-grid [place-content:center] w-[15px] h-[15px] flex-none m-0 border border-input rounded-sm bg-card cursor-pointer pointer-events-none opacity-100"
                    checked={on}
                    onChange={() => toggle(n)}
                    onClick={(e) => e.stopPropagation()}
                  />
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
              <div className="flex-1 min-w-0">
                <div className="mx-0 mt-0.5 mb-2.5 flex flex-wrap items-center gap-[7px] text-muted-foreground font-normal text-xs">
                  {it.kind === "task" && (
                    <>
                      <span>{it.repo}</span>
                      <span className="text-muted-foreground font-mono text-2xs font-normal">
                        {it.base || "main"} → {it.pr ? t("proposal.draftPR") : t("proposal.noPR")}
                      </span>
                    </>
                  )}
                  {it.kind === "stop" && <span>{t("proposal.stop", { id: it.target || "" })}</span>}
                  {it.kind === "publish" && <span>{t("proposal.publish", { id: it.target || "" })}</span>}
                  {it.kind === "issue" && (
                    <>
                      <span>{it.title}</span>
                      <span className="text-muted-foreground font-mono text-2xs font-normal">{[issueGoesTo(it), ...(it.labels || [])].join(" · ")}</span>
                    </>
                  )}
                  {it.kind === "note" && (
                    <>
                      <span>{it.archive ? t("proposal.noteArchive") : it.path ? t("proposal.noteRewrite") : t("proposal.noteNew")}</span>
                      <span className="text-muted-foreground font-mono text-2xs font-normal">{it.path || (it.shelf === "me" ? t("memory.me") : it.shelf)}</span>
                    </>
                  )}
                </div>
                {it.kind === "note" ? (
                  <NoteText note={it.note || ""} summary={it.task || ""} />
                ) : it.kind === "issue" ? (
                  <>
                    {it.body && <Text text={it.body} />}
                    {it.note && (
                      <div className="mt-2">
                        <NoteText note={it.note} summary={t("proposal.issueNote")} />
                      </div>
                    )}
                  </>
                ) : (
                  it.task && <Text text={it.task} />
                )}
                {it.assumed && (
                  <div className="mt-1.5 text-muted-foreground text-xs leading-[1.45] [&_b]:text-muted-foreground [&_b]:font-medium">
                    <b>{t("proposal.assumed")}</b> {it.assumed}
                  </div>
                )}
                {!open &&
                  !rejecting &&
                  (it.kept ? (
                    <Receipt id={it.task_id} outcome={it.outcome} url={it.url} tasks={tasks} />
                  ) : (
                    <div className="flex items-center gap-[7px] mt-2 text-xs text-muted-foreground">{t("proposal.dropped")}</div>
                  ))}
              </div>
            </div>
          );
        })}
      </div>
      {open && notes.length > 0 && <p className="px-3.5 pb-3 text-muted-foreground text-xs">{tn("proposal.withNotes", notes.length)}</p>}
      {open && (
        <div className="flex items-center gap-1.5 px-3 py-2.5 border-t bg-muted/60 max-md:flex-wrap">
          <span className="flex-1 max-md:basis-full max-md:h-0" />
          <Button variant="ghost-muted" onClick={reject}>
            {t("proposal.notNow")}
          </Button>
          {hasTasks && (
            <Button variant="outline" disabled={kept.length === 0} onClick={() => approve(true)}>
              {t("proposal.start")}
            </Button>
          )}
          <Button disabled={kept.length === 0} onClick={() => approve(false)}>
            <Check size={13} />
            {allTasks ? tn("proposal.queue", kept.length) : tn("proposal.approveN", kept.length)}
          </Button>
        </div>
      )}
    </div>
  );
}
