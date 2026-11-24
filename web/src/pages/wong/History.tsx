import { FileText, GitCompare, Info, TriangleAlert, Undo2 } from "lucide-react";
import { useEffect, useState } from "react";
import { api, changed, useData } from "../../api";
import { Empty } from "../../components/Empty";
import { Skeleton } from "../../components/Skeleton";
import { toast } from "../../components/Toast";
import { Topbar } from "../../components/Topbar";
import { t } from "../../i18n";
import { link, navigate } from "../../router";
import { ViewTabs } from "./Wong";
import { ActionPill, Delta, notePath, shelfName, When, type Change } from "./shared";

async function undo(c: Change) {
  try {
    await api("/wong/changes/" + c.seq + "/undo", {});
    changed();
    toast(t("wong.undone"), { sub: c.name });
  } catch (e) {
    toast((e as Error).message, { kind: "error" });
  }
}

// HistoryPage is every change to the brain, newest first, signed by who made it, each with its way back.
export function HistoryPage() {
  const [before, setBefore] = useState(0);
  const { data, error } = useData<{ changes: Change[]; older?: number }>("/wong/changes" + (before ? "?before=" + before : ""));
  const [shown, setShown] = useState<Change[]>([]);
  useEffect(() => {
    if (!data) return;
    setShown((prev) => (before ? [...prev.filter((c) => !data.changes.some((d) => d.seq === c.seq)), ...data.changes] : data.changes));
  }, [data, before]);
  return (
    <div className="memory-view">
      <Topbar crumbs={[{ to: "/memory", label: t("nav.memory") }, t("wong.history")]} back="/memory" />
      <div className="scroll">
        <div className="wong-page wide">
          <ViewTabs view="history" />
          <h1 className="memory-title">{t("wong.history")}</h1>
          <p className="memory-lead">{t("wong.historyDesc")}</p>
          {error && <div className="error">{t("common.error", { why: error })}</div>}
          {!data && !error && <Skeleton rows={8} />}
          {data && shown.length === 0 && <p className="wong-empty">{t("wong.noChanges")}</p>}
          {shown.length > 0 && (
            <div className="wong-table-wrap">
              <table className="wong-db">
                <thead>
                  <tr>
                    <th className="name">{t("wong.col.note")}</th>
                    <th>{t("wong.col.change")}</th>
                    <th className="c-by">{t("wong.col.by")}</th>
                    <th className="c-date">{t("wong.col.when")}</th>
                    <th className="c-act" />
                  </tr>
                </thead>
                <tbody>
                  {shown.map((c) => (
                    <tr key={c.seq}>
                      <td className="name">
                        <a {...link("/memory/changes/" + c.seq)}>
                          <FileText size={13} />
                          <span className="lines">
                            <span className="n">{c.name}</span>
                          </span>
                        </a>
                        {c.shelf && <span className="tag">{shelfName(c.shelf)}</span>}
                      </td>
                      <td className="c-change">
                        <ActionPill action={c.action} />
                        <Delta plus={c.plus} minus={c.minus} />
                        {c.also ? <span className="faint wong-also">{t("wong.alsoFiles", { n: c.also })}</span> : null}
                      </td>
                      <td className="c-by faint">{c.machine}</td>
                      <td className="c-date faint">
                        <When at={c.at} />
                      </td>
                      <td className="c-act">
                        {c.latest ? (
                          c.action === "created" ? (
                            <a className="btn quiet small" {...link("/memory/changes/" + c.seq)}>
                              <Undo2 size={12} /> {t("wong.undo")}…
                            </a>
                          ) : (
                            <button className="btn quiet small" onClick={() => undo(c)}>
                              <Undo2 size={12} /> {t("wong.undo")}
                            </button>
                          )
                        ) : (
                          <a className="btn quiet small" {...link("/memory/changes/" + c.seq)}>
                            <GitCompare size={12} /> {t("wong.restore")}…
                          </a>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {data?.older && (
            <p className="wong-more">
              <button className="btn" onClick={() => setBefore(data.older!)}>
                {t("wong.older")}
              </button>
            </p>
          )}
        </div>
      </div>
    </div>
  );
}

interface DiffLine {
  op: "same" | "added" | "removed";
  text: string;
}

interface ChangeFile {
  path: string;
  from?: string;
  deleted?: boolean;
  created?: boolean;
  lines: DiffLine[];
}

// Diff is a file's change line by line, with the unchanged runs folded but for three lines around each change.
function Diff({ lines }: { lines: DiffLine[] }) {
  const [unfolded, setUnfolded] = useState<Set<number>>(new Set());
  const keep = new Array(lines.length).fill(false);
  lines.forEach((l, i) => {
    if (l.op === "same") return;
    for (let j = Math.max(0, i - 3); j <= Math.min(lines.length - 1, i + 3); j++) keep[j] = true;
  });
  if (!lines.some((l) => l.op !== "same")) keep.fill(true);
  let left = 0;
  let right = 0;
  const rows: React.ReactNode[] = [];
  for (let i = 0; i < lines.length; ) {
    if (!keep[i] && !unfolded.has(i)) {
      const start = i;
      while (i < lines.length && !keep[i]) {
        left++;
        right++;
        i++;
      }
      rows.push(
        <tr key={"f" + start} className="fold">
          <td colSpan={3}>
            <button onClick={() => setUnfolded(new Set([...unfolded, ...Array.from({ length: i - start }, (_, k) => start + k)]))}>
              ⋯ {t("wong.sameLines", { n: i - start })}
            </button>
          </td>
        </tr>,
      );
      continue;
    }
    const l = lines[i];
    if (l.op !== "added") left++;
    if (l.op !== "removed") right++;
    rows.push(
      <tr key={i} className={l.op}>
        <td className="num">{l.op !== "added" ? left : ""}</td>
        <td className="num">{l.op !== "removed" ? right : ""}</td>
        <td className="line">
          <span className="sign">{l.op === "added" ? "+" : l.op === "removed" ? "−" : " "}</span>
          {l.text}
        </td>
      </tr>,
    );
    i++;
  }
  return (
    <table className="wong-diff">
      <tbody>{rows}</tbody>
    </table>
  );
}

// ChangePage is one change: what it did to each file, and the way to undo it or bring back the version it made.
export function ChangePage({ seq }: { seq: string }) {
  const { data, error } = useData<{ change: Change; files: ChangeFile[]; base?: string }>("/wong/changes/" + seq);
  const [busy, setBusy] = useState(false);
  if (error)
    return (
      <div className="memory-view">
        <Topbar crumbs={[{ to: "/memory/history", label: t("wong.history") }]} back="/memory/history" />
        <Empty kind="search" title={t("wong.noChange")} desc={error} />
      </div>
    );
  if (!data)
    return (
      <div className="memory-view">
        <Topbar crumbs={[{ to: "/memory/history", label: t("wong.history") }]} back="/memory/history" />
        <div className="wong-page">
          <Skeleton rows={8} />
        </div>
      </div>
    );
  const c = data.change;
  const isNote = /\.md$/.test(c.path) && !/MEMORY\.md$/.test(c.path);
  async function act(what: "undo" | "restore") {
    setBusy(true);
    try {
      await api("/wong/changes/" + c.seq + "/" + what, what === "restore" ? { base: data!.base || "" } : {});
      changed();
      toast(what === "undo" ? t("wong.undone") : t("memory.restored"), { sub: c.name });
      if (isNote && !(what === "undo" && c.action === "created")) navigate(notePath(c.path));
      else navigate("/memory/history");
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="memory-view">
      <Topbar crumbs={[{ to: "/memory", label: t("nav.memory") }, { to: "/memory/history", label: t("wong.history") }, c.name]} back="/memory/history">
        {!c.deleted && isNote && (
          <a className="btn quiet" {...link(notePath(c.path))}>
            <FileText size={13} /> {t("wong.open")}
          </a>
        )}
        {c.latest ? (
          <button className={"btn " + (c.action === "created" ? "danger" : "primary")} disabled={busy} onClick={() => act("undo")}>
            <Undo2 size={13} /> {c.action === "created" ? t("wong.deleteNote") : t("wong.undoChange")}
          </button>
        ) : (
          !c.deleted && (
            <button className="btn primary" disabled={busy} onClick={() => act("restore")}>
              <Undo2 size={13} /> {t("wong.restoreVersion")}
            </button>
          )
        )}
      </Topbar>
      <div className="scroll">
        <div className="wong-page wide">
          <h1 className="memory-title">{c.name}</h1>
          <p className="memory-lead wong-change-head">
            <ActionPill action={c.action} /> {t("wong.byOn", { who: c.machine })} <When at={c.at} />
            <Delta plus={c.plus} minus={c.minus} /> · <code className="chip">{c.path}</code>
          </p>
          {c.latest && c.action === "created" && (
            <div className="wong-callout yellow">
              <Info size={15} />
              <p>{t("wong.undoCreated")}</p>
            </div>
          )}
          {!c.latest && !c.deleted && (
            <div className="wong-callout gray">
              <Info size={15} />
              <p>{t("wong.laterExists")}</p>
            </div>
          )}
          {!c.latest && c.deleted && (
            <div className="wong-callout gray">
              <TriangleAlert size={15} />
              <p>{t("wong.deletedVersion")}</p>
            </div>
          )}
          {data.files.map((f) => (
            <section key={f.path} className="wong-diff-file">
              <h2>
                {f.from && (
                  <>
                    <code>{f.from}</code> →
                  </>
                )}
                <code>{f.path}</code>
                {f.created && <span className="tag tint green">{t("wong.action.created")}</span>}
                {f.deleted && <span className="tag tint red">{t("wong.action.deleted")}</span>}
              </h2>
              <div className="wong-table-wrap">
                <Diff lines={f.lines} />
              </div>
            </section>
          ))}
        </div>
      </div>
    </div>
  );
}
