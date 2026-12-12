import { Archive, ArchiveRestore, ArrowUpRight, CircleAlert, CircleCheck, CircleDashed, Code, Eye, Gauge, Sparkles, X } from "lucide-react";
import { useState } from "react";
import { api, changed, useData } from "../../api";
import { findingText } from "../../components/Upkeep";
import { Markdown } from "../../components/Markdown";
import { Skeleton } from "../../components/Skeleton";
import { t } from "../../i18n";
import { link, navigate } from "../../router";
import type { NoteView } from "./Note";
import { dismiss, toast } from "../../components/Toast";
import { confuses, day, KindChip, linked, noteOp, pagePath, taskLabel, uses, type WongFinding } from "./shared";

// givenTo says which tasks kamar gives a note to: none when it is only for the user's sessions, the ones that touch
// the paths it applies to, else every task of its project, else every task.
function givenTo(applies: string[] | undefined, scope: string | undefined, audience: string | undefined) {
  if (audience === "sessions") return <span>{t("cb.givenSessions")}</span>;
  if (applies?.length) {
    const path = <code>{applies[0]}</code>;
    const [before, after] = (applies.length > 1 ? t("cb.givenFilesMore", { path: "\u0000", n: applies.length - 1 }) : t("cb.givenFiles", { path: "\u0000" })).split("\u0000");
    return (
      <span title={applies.join("\n")}>
        {before}
        {path}
        {after}
      </span>
    );
  }
  const project = scope?.startsWith("project:") ? scope.slice("project:".length) : "";
  return <span>{project ? t("cb.givenProject", { project }) : t("cb.givenAll")}</span>;
}

function SourceLine({ s, findings }: { s: string; findings: WongFinding[] }) {
  const url = /^https?:\/\//.test(s);
  const [kind, ...rest] = url ? ["", s] : s.split(":");
  const what = url ? s.replace(/^https?:\/\//, "") : rest.join(":") || kind;
  const off = findings.some((f) => f.ref && !f.deploy && (f.ref === what || what.endsWith(f.ref) || f.ref.endsWith(what)));
  const icon = off ? <CircleAlert size={13} className="cb-off" /> : <CircleCheck size={13} className="cb-ok" />;
  let text;
  if (url)
    text = (
      <a href={s} target="_blank" rel="noreferrer">
        {what}
      </a>
    );
  else if (kind === "note") text = <a {...link("/memory?find=" + encodeURIComponent(what))}>{what}</a>;
  else if (kind === "file") text = <code>{what}</code>;
  else
    text = (
      <code>
        <span className="faint">{kind}:</span>
        {what}
      </code>
    );
  return (
    <li title={off ? t("cb.sourceOff") : t("cb.sourceOk")}>
      {icon}
      {text}
    </li>
  );
}

function Sources({ sources, findings }: { sources: string[]; findings: WongFinding[] }) {
  const [all, setAll] = useState(false);
  if (!sources.length) return <span className="faint">{t("wong.noSources")}</span>;
  const shown = all ? sources : sources.slice(0, 3);
  return (
    <ul className="cb-sources">
      {shown.map((s) => (
        <SourceLine key={s} s={s} findings={findings} />
      ))}
      {sources.length > shown.length && (
        <li>
          <button className="link" onClick={() => setAll(true)}>
            {t("cb.andMore", { n: sources.length - shown.length })}
          </button>
        </li>
      )}
    </ul>
  );
}

// NotePeek is a note beside the list: where it came from and who checked it, its kind and tags, the tasks kamar gives
// it to, its sources and its text, as a page or as its markdown.
export function NotePeek({ path, close }: { path: string; close: string }) {
  const { data, error } = useData<NoteView>("/wong/note?path=" + encodeURIComponent(path));
  const [raw, setRaw] = useState(false);
  const [busy, setBusy] = useState(false);
  const n = data?.note;
  const findings = n?.findings || [];
  return (
    <aside className="cb-peek" aria-label={n?.name || path}>
      <div className="cb-peek-bar">
        <div className="seg inline" role="group" aria-label={t("wong.view")}>
          <button className={raw ? "" : "on"} onClick={() => setRaw(false)} aria-pressed={!raw}>
            <Eye size={13} className="mobile-only" />
            <span>{t("wong.page")}</span>
          </button>
          <button className={raw ? "on" : ""} onClick={() => setRaw(true)} aria-pressed={raw}>
            <Code size={13} className="mobile-only" />
            <span>Markdown</span>
          </button>
        </div>
        <span className="cb-gap" />
        <a className="icon-btn" {...link(pagePath(path))} title={t("cb.openPage")} aria-label={t("cb.openPage")}>
          <ArrowUpRight size={15} />
        </a>
        <a className="icon-btn" {...link(close)} title={t("cb.close")} aria-label={t("cb.close")}>
          <X size={15} />
        </a>
      </div>
      <div className="cb-peek-body">
        {error && <div className="error">{t("common.error", { why: error })}</div>}
        {!data && !error && <Skeleton rows={6} />}
        {data && n && (
          <>
            <h2 className="cb-peek-title">{n.name}</h2>
            {n.description && <p className="cb-peek-desc">{n.description}</p>}
            {n.learned ? (
              <div className="cb-origin learned">
                <Sparkles size={15} />
                <p>
                  {t("cb.learnedTask", { task: "\u0000" }).split("\u0000")[0]}
                  <a {...link("/tasks/" + n.learned.task)}>{taskLabel(n.learned)}</a>
                  {t("cb.learnedTask", { task: "\u0000" }).split("\u0000")[1]} {n.learned.outcome === "kept" ? t("cb.keptByReviewer") : t("cb.acceptedByYou")}
                  {n.learned.why && <span className="cb-why">{n.learned.why}</span>}
                </p>
              </div>
            ) : (
              <div className="cb-origin">
                <CircleDashed size={15} />
                <p>
                  {t("cb.notFromTask")} {n.verified ? t("cb.verifiedOn", { day: day(n.verified) }) : t("cb.neverVerified")}
                </p>
              </div>
            )}
            {n.utility && (
              <div className={"cb-origin" + (confuses(n.utility) ? " old" : "")}>
                <Gauge size={15} />
                <p>
                  <b>{t("cb.utility", { n: Math.round(n.utility.score * 100) })}</b> {uses(n.utility)}
                  {confuses(n.utility) && n.utility.confused_why && (
                    <span className="cb-why">
                      {t("cb.confusedWhy", { why: n.utility.confused_why })}
                      {n.utility.confused_task && (
                        <>
                          {" "}
                          <a {...link("/tasks/" + n.utility.confused_task)}>{n.utility.confused_task}</a>
                        </>
                      )}
                    </span>
                  )}
                </p>
              </div>
            )}
            {n.archived && (
              <div className="cb-origin">
                <Archive size={15} />
                <div>
                  <p>
                    <b>{t("wong.archivedNote")}</b> {t("wong.archivedNoteDesc")}
                  </p>
                  <button
                    className="btn small cb-back"
                    disabled={busy}
                    onClick={async () => {
                      setBusy(true);
                      try {
                        const before = n.path;
                        const out = await noteOp<{ path?: string; op?: string }>("archive", { path: before, base: data.sha, back: true });
                        const at = (p: string) => {
                          const q = new URLSearchParams(location.search);
                          q.set("note", p);
                          navigate("/memory?" + q, true);
                        };
                        if (out.path && out.path !== before) at(out.path);
                        const id: number = toast(t("memory.unarchivedOne"), {
                          sub: n.name,
                          undo: out.op
                            ? () => {
                                dismiss(id);
                                api("/wong/ops/" + encodeURIComponent(out.op!) + "/undo", {})
                                  .then(() => {
                                    changed();
                                    if (new URLSearchParams(location.search).get("note") === out.path) at(before);
                                    toast(t("wong.undone"));
                                  })
                                  .catch((e) => toast((e as Error).message, { kind: "error" }));
                              }
                            : undefined,
                        });
                      } catch (e) {
                        toast((e as Error).message, { kind: "error" });
                      } finally {
                        setBusy(false);
                      }
                    }}
                  >
                    <ArchiveRestore size={13} /> {t("wong.bringBack")}
                  </button>
                </div>
              </div>
            )}
            {findings.length > 0 && (
              <div className="cb-origin old">
                <CircleAlert size={15} />
                <p>
                  <b>{t("cb.mark.old")}.</b> {findings[0].deploy ? t("upkeep.deploy") : findingText(findings[0].message)}
                  {findings.length > 1 && <> {t("cb.andMore", { n: findings.length - 1 })}</>} <a {...link(pagePath(path))}>{t("cb.openPage")}</a>
                </p>
              </div>
            )}
            <dl className="cb-props">
              <dt>{t("wong.kind")}</dt>
              <dd>
                <KindChip kind={n.kind} />
              </dd>
              <dt>{t("wong.tags")}</dt>
              <dd className="cb-tags">
                {n.tags?.length ? (
                  n.tags.map((x) => (
                    <span key={x} className="cb-tag">
                      {x}
                    </span>
                  ))
                ) : (
                  <span className="faint">{t("wong.none")}</span>
                )}
              </dd>
              <dt>{t("cb.givenTo")}</dt>
              <dd>{givenTo(data.applies_to, data.scope, data.audience)}</dd>
              <dt>{t("wong.sources")}</dt>
              <dd>
                <Sources sources={data.sources || []} findings={findings} />
              </dd>
            </dl>
            <hr className="cb-rule" />
            {raw ? (
              <pre className="cb-raw">{data.content}</pre>
            ) : (
              <div className="answer cb-text">
                <Markdown text={linked(data.body ?? data.content)} />
              </div>
            )}
          </>
        )}
      </div>
    </aside>
  );
}
