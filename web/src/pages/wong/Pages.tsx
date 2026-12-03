import { ArrowUpRight, CircleCheck, FileText, Info, Puzzle, TriangleAlert, X } from "lucide-react";
import { useState } from "react";
import { useData } from "../../api";
import { Markdown } from "../../components/Markdown";
import { Skeleton } from "../../components/Skeleton";
import { Topbar } from "../../components/Topbar";
import { LibrarianPanel } from "../../components/Librarian";
import { findingText, UpkeepPanel } from "../../components/Upkeep";
import { t, tn } from "../../i18n";
import { link } from "../../router";
import { ViewTabs } from "./Wong";
import { ActionPill, day, notePath, shelfName, When, type Change, type Library } from "./shared";

// CorrectionsPage is what the last check of the brain found wrong, and what came of each fix.
export function CorrectionsPage({ lib }: { lib?: Library }) {
  return (
    <div className="memory-view">
      <Topbar crumbs={[{ to: "/memory", label: t("nav.memory") }, t("wong.corrections")]} back="/memory" />
      <div className="scroll">
        <div className="wong-page">
          <ViewTabs lib={lib} view="corrections" />
          <h1 className="memory-title">{t("wong.corrections")}</h1>
          <p className="memory-lead">{t("wong.correctionsDesc")}</p>
          <UpkeepPanel />
          <LibrarianPanel />
        </div>
      </div>
    </div>
  );
}

interface Week {
  since: string;
  changed: Change[];
  fixed: { path: string; name: string; shelf: string; severity: string; ref: string; message: string; at: string }[];
  open: number;
  stale: number;
}

// WeekPage is what changed in the brain in the last seven days, what was fixed and what is left.
export function WeekPage() {
  const { data: w, error } = useData<Week>("/wong/week");
  return (
    <div className="memory-view">
      <Topbar crumbs={[{ to: "/memory", label: t("nav.memory") }, t("wong.week")]} back="/memory" />
      <div className="scroll">
        <div className="wong-page wide">
          <ViewTabs view="week" />
          <h1 className="memory-title">{t("wong.week")}</h1>
          <p className="memory-lead">{w ? t("wong.weekDesc", { since: day(w.since) }) : ""}</p>
          {error && <div className="error">{t("common.error", { why: error })}</div>}
          {!w && !error && <Skeleton rows={6} />}
          {w && (
            <>
              <p className="wong-tally">
                {tn("wong.tally.changed", w.changed.length)} · {tn("wong.tally.fixed", w.fixed.length)} · {tn("wong.tally.open", w.open)}
              </p>
              <section className="wong-week-part">
                <h2>
                  <FileText size={14} /> {t("wong.changed")} <span className="faint">{w.changed.length}</span>
                </h2>
                {w.changed.length ? (
                  <div className="wong-table-wrap">
                    <table className="wong-db">
                      <thead>
                        <tr>
                          <th className="name">{t("wong.col.note")}</th>
                          <th>{t("wong.col.lastChange")}</th>
                          <th className="c-by">{t("wong.col.by")}</th>
                          <th className="c-date">{t("wong.col.when")}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {w.changed.map((c) => (
                          <tr key={c.path}>
                            <td className="name">
                              <a {...link("/memory/changes/" + c.seq)}>
                                <FileText size={13} />
                                <span className="lines">
                                  <span className="n">{c.name}</span>
                                </span>
                              </a>
                              <span className="tag">{shelfName(c.shelf)}</span>
                            </td>
                            <td>
                              <ActionPill action={c.action} />
                              {c.count && c.count > 1 ? <span className="faint wong-also">{t("wong.changes", { n: c.count })}</span> : null}
                            </td>
                            <td className="c-by faint">{(c.machines || [c.machine]).join(", ")}</td>
                            <td className="c-date faint">
                              <When at={c.at} />
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                ) : (
                  <p className="wong-empty">{t("wong.noneChanged")}</p>
                )}
              </section>
              <section className="wong-week-part">
                <h2>
                  <CircleCheck size={14} /> {t("wong.fixed")} <span className="faint">{w.fixed.length}</span>
                </h2>
                {w.fixed.length ? (
                  <div className="wong-table-wrap">
                    <table className="wong-db">
                      <thead>
                        <tr>
                          <th className="name">{t("wong.col.note")}</th>
                          <th>{t("wong.col.wrong")}</th>
                          <th className="c-date">{t("wong.col.when")}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {w.fixed.map((f) => (
                          <tr key={f.path + f.ref}>
                            <td className="name">
                              <a {...link(notePath(f.path))}>
                                <FileText size={13} />
                                <span className="lines">
                                  <span className="n">{f.name}</span>
                                </span>
                              </a>
                              <span className="tag">{shelfName(f.shelf)}</span>
                            </td>
                            <td className="msg">
                              {findingText(f.message)} <code className="chip">{f.ref}</code>
                            </td>
                            <td className="c-date faint">
                              <When at={f.at} />
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                ) : (
                  <p className="wong-empty">{t("wong.noneFixed")}</p>
                )}
              </section>
              <section className="wong-week-part">
                <h2>
                  <TriangleAlert size={14} /> {t("wong.stillOpen")} <span className="faint">{w.open}</span>
                </h2>
                {w.open ? (
                  <a className={"wong-callout go " + (w.stale ? "red" : "yellow")} {...link("/memory/corrections")}>
                    <TriangleAlert size={15} />
                    <span>
                      <b>{tn("wong.openN", w.open)}</b> {w.stale ? tn("wong.staleN", w.stale) : ""}
                    </span>
                    <span className="go-link">
                      {t("wong.review.go")} <ArrowUpRight size={13} />
                    </span>
                  </a>
                ) : (
                  <div className="wong-callout green">
                    <CircleCheck size={15} />
                    <p>{t("wong.nothingOpen")}</p>
                  </div>
                )}
              </section>
            </>
          )}
        </div>
      </div>
    </div>
  );
}

interface Skill {
  name: string;
  description?: string;
  source: string;
  path?: string;
}

function SkillView({ path, onClose }: { path: string; onClose: () => void }) {
  const { data } = useData<{ content: string; updated: string; machine: string }>("/wong/skill?path=" + encodeURIComponent(path));
  const body = (data?.content || "").replace(/^---\n[\s\S]*?\n---\n/, "");
  return (
    <div className="wong-skill">
      <div className="wong-skill-head">
        <code className="chip">{path}</code>
        <button className="icon-btn" onClick={onClose} aria-label={t("common.close")}>
          <X size={14} />
        </button>
      </div>
      {!data ? (
        <Skeleton rows={4} />
      ) : (
        <div className="answer">
          <Markdown text={body} />
        </div>
      )}
    </div>
  );
}

function skillSource(s: string) {
  if (s === "copied into the brain") return t("wong.copiedIn");
  const m = /^copied from (.+)$/.exec(s);
  return m ? t("wong.copiedFrom", { from: m[1] }) : s;
}

// SkillsPage is the skills the computers have, by where they come from, and the copies the brain keeps.
export function SkillsPage() {
  const { data, error } = useData<Skill[]>("/wong/skills");
  const [open, setOpen] = useState<string>();
  return (
    <div className="memory-view">
      <Topbar crumbs={[{ to: "/memory", label: t("nav.memory") }, t("wong.skills")]} back="/memory" />
      <div className="scroll">
        <div className="wong-page wide">
          <ViewTabs view="skills" />
          <h1 className="memory-title">{t("wong.skills")}</h1>
          <p className="memory-lead">{t("wong.skillsDesc")}</p>
          {error && <div className="error">{t("common.error", { why: error })}</div>}
          {!data && !error && <Skeleton rows={5} />}
          {data && data.length === 0 && (
            <div className="wong-callout gray">
              <Info size={15} />
              <p>{t("wong.noSkills")}</p>
            </div>
          )}
          {data && data.length > 0 && (
            <div className="wong-table-wrap">
              <table className="wong-db">
                <thead>
                  <tr>
                    <th className="name">{t("wong.col.skill")}</th>
                    <th>{t("wong.col.source")}</th>
                  </tr>
                </thead>
                <tbody>
                  {data.map((s) => (
                    <tr key={s.name + s.source}>
                      <td className="name">
                        {s.path ? (
                          <a
                            href="#"
                            onClick={(e) => {
                              e.preventDefault();
                              setOpen(open === s.path ? undefined : s.path);
                            }}
                          >
                            <Puzzle size={13} />
                            <span className="lines">
                              <span className="n">{s.name}</span>
                              {s.description && <span className="d">{s.description}</span>}
                            </span>
                          </a>
                        ) : (
                          <span className="plain">
                            <Puzzle size={13} />
                            <span className="lines">
                              <span className="n">{s.name}</span>
                            </span>
                          </span>
                        )}
                      </td>
                      <td className="faint">{skillSource(s.source)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {open && <SkillView path={open} onClose={() => setOpen(undefined)} />}
        </div>
      </div>
    </div>
  );
}
