import { Archive, ArrowUpRight, ChevronRight, CircleCheck, Clock, FileText, Folder, Plus, Search, TriangleAlert } from "lucide-react";
import { useMemo, useState } from "react";
import { useData } from "../../api";
import { Skeleton } from "../../components/Skeleton";
import { Topbar } from "../../components/Topbar";
import { t, tn } from "../../i18n";
import { link, navigate, query } from "../../router";
import { corrections, ViewTabs } from "./Wong";
import { asOf, day, KindTag, kindName, kinds, NoteItems, notePath, Select, shelfName, StatusPill, When, type Library, type LibNote } from "./shared";
import { contextMenu } from "../../components/ContextMenu";

const filters = [
  { id: "", key: "wong.all" },
  { id: "pending", key: "wong.pending" },
  { id: "old", key: "wong.old" },
  { id: "week", key: "wong.changedWeek" },
] as const;

const keep: Record<string, (n: LibNote) => boolean> = {
  pending: (n) => !!n.findings?.length,
  old: (n) => Date.now() - new Date(asOf(n)).getTime() > 60 * 86400000,
  week: (n) => !!n.changed,
};

function libraryPath(params: Record<string, string>) {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v) q.set(k, v);
  const s = q.toString();
  return "/memory" + (s ? "?" + s : "");
}

function Row({ n }: { n: LibNote }) {
  return (
    <tr {...contextMenu((close) => <NoteItems n={n} close={close} />)}>
      <td className="name">
        <a {...link(notePath(n.path))}>
          <FileText size={13} />
          <span className="lines">
            <span className="n">{n.name}</span>
            {n.description && n.description.toLowerCase() !== n.name.toLowerCase() && <span className="d">{n.description}</span>}
          </span>
        </a>
      </td>
      <td className="c-kind">
        <KindTag kind={n.kind} />
      </td>
      <td className="c-status" title={(n.findings || []).map((f) => f.message).join("\n")}>
        <StatusPill status={n.status} n={n.findings?.length} />
      </td>
      <td className="c-date">{n.verified ? day(n.verified) : ""}</td>
      <td className="c-date c-edited">
        {n.changed ? (
          <a className="edited" {...link("/memory/changes/" + n.changed.seq)}>
            {t(("wong.action." + n.changed.action) as never)} <When at={n.changed.at} /> · {n.changed.machine}
          </a>
        ) : (
          <span className="faint">{day(n.written)}</span>
        )}
      </td>
    </tr>
  );
}

// LibraryPage is every note of the brain by shelf, as a table, with views: all, the ones needing a correction, the
// ones over 60 days old and the ones changed this week; by kind and by tag.
export function LibraryPage({ lib, error }: { lib?: Library; error?: string }) {
  const show = keep[query("show")] ? query("show") : "";
  const q = query("q").trim();
  const tag = query("tag");
  const kind = query("kind");
  const { data: matched } = useData<{ path: string }[]>(q ? "/memory/notes?q=" + encodeURIComponent(q) : null);
  const { data: archivedHits } = useData<{ path: string }[]>(q ? "/memory/notes?archived=1&q=" + encodeURIComponent(q) : null);
  const [closed, setClosed] = useState<Record<string, boolean>>({});
  const hits = useMemo(() => (q ? new Set([...(matched || []), ...(archivedHits || [])].map((m) => m.path)) : null), [q, matched, archivedHits]);

  const live = (lib?.notes || []).filter((n) => !n.archived);
  const counts: Record<string, number> = { "": live.length };
  for (const [id, f] of Object.entries(keep)) counts[id] = live.filter(f).length;
  const pass = (n: LibNote) =>
    (!show || keep[show](n)) && (!q || hits?.has(n.path)) && (!tag || (n.tags || []).includes(tag)) && (!kind || n.kind === kind);
  const groups = useMemo(() => {
    const by = new Map<string, { live: LibNote[]; archived: LibNote[] }>();
    for (const n of lib?.notes || []) {
      if (!by.has(n.shelf)) by.set(n.shelf, { live: [], archived: [] });
      const g = by.get(n.shelf)!;
      if (n.archived) {
        if (!show && !tag && !kind && (!q || hits?.has(n.path))) g.archived.push(n);
      } else if (pass(n)) g.live.push(n);
    }
    return [...by.entries()].filter(([, g]) => g.live.length || g.archived.length);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lib, show, q, tag, kind, hits]);
  const fix = corrections(lib);
  const here = { show, q, tag, kind };

  return (
    <div className="memory-view">
      <Topbar crumbs={[t("nav.memory"), t("wong.library")]}>
        <a className="btn primary" {...link("/memory/new")}>
          <Plus size={13} /> {t("wong.new")}
        </a>
      </Topbar>
      <div className="scroll">
        <div className="wong-page wide">
          <ViewTabs lib={lib} view="" />
          <h1 className="memory-title">{t("wong.library")}</h1>
          <p className="memory-lead">
            {t("wong.libraryDesc")}
            {lib?.edition && <> {t("wong.lastChange", { when: "", who: lib.edition.machine }).trim()} <When at={lib.edition.at} />.</>}
          </p>
          {fix > 0 && (
            <a className="wong-callout red go" {...link("/memory/corrections")}>
              <TriangleAlert size={15} />
              <span>
                <b>{tn("wong.needFix", fix)}</b> {t("wong.needFixDesc")}
              </span>
              <span className="go-link">
                {t("wong.review.go")} <ArrowUpRight size={13} />
              </span>
            </a>
          )}
          <div className="wong-tabs">
            {filters.map((f) => (
              <a key={f.id} className={show === f.id ? "on" : ""} {...link(libraryPath({ ...here, show: f.id }))}>
                {f.id === "pending" ? <TriangleAlert size={13} /> : f.id === "old" ? <Clock size={13} /> : f.id === "week" ? <CircleCheck size={13} /> : null}
                {t(f.key)}
                <span className="faint">{counts[f.id]}</span>
              </a>
            ))}
            <span className="wong-tabs-gap" />
            <Select
              label={t("wong.kind")}
              value={kind}
              onChange={(v) => navigate(libraryPath({ ...here, kind: v }))}
              options={[{ value: "", label: t("wong.allKinds") }, ...kinds.map((k) => ({ value: k, label: kindName(k) }))]}
            />
            {lib && lib.tags.length > 0 && (
              <Select
                label={t("wong.tag")}
                value={tag}
                onChange={(v) => navigate(libraryPath({ ...here, tag: v }))}
                options={[{ value: "", label: t("wong.allTags") }, ...lib.tags.map((x) => ({ value: x.tag, label: "#" + x.tag + " · " + x.n }))]}
              />
            )}
          </div>
          {q && (
            <p className="wong-query">
              {t("wong.searching", { q })} <a {...link(libraryPath({ ...here, q: "" }))}>{t("wong.clearSearch")}</a>
            </p>
          )}
          <form
            className="list-search mobile-only wong-phone-search"
            role="search"
            onSubmit={(e) => {
              e.preventDefault();
              const v = new FormData(e.currentTarget).get("q") as string;
              navigate(libraryPath({ ...here, q: v.trim() }));
            }}
          >
            <Search size={13} className="faint" />
            <input type="search" name="q" defaultValue={q} placeholder={t("memory.search")} />
          </form>
          {error && <div className="error">{t("common.error", { why: error })}</div>}
          {!lib && !error && <Skeleton rows={8} />}
          {lib && groups.length === 0 && (
            <p className="wong-empty">{q ? t("memory.noMatch") : show === "pending" ? t("wong.noneToFix") : show || tag || kind ? t("wong.noneFits") : t("wong.emptyBrain")}</p>
          )}
          {groups.map(([id, g]) => {
            const isClosed = closed[id];
            return (
              <section key={id} className="wong-group" id={"shelf-" + id}>
                <div className="wong-group-head">
                  <button onClick={() => setClosed({ ...closed, [id]: !isClosed })} aria-expanded={!isClosed}>
                    <ChevronRight size={13} className={"wong-chev" + (isClosed ? "" : " open")} />
                    <Folder size={14} />
                    <span>{shelfName(id)}</span>
                    <span className="faint">{g.live.length}</span>
                  </button>
                  <a className="icon-btn" {...link("/memory/new?shelf=" + encodeURIComponent(id))} title={t("wong.newIn", { shelf: shelfName(id) })}>
                    <Plus size={13} />
                  </a>
                </div>
                {!isClosed && g.live.length > 0 && (
                  <div className="wong-table-wrap">
                    <table className="wong-db">
                      <thead>
                        <tr>
                          <th className="name">{t("wong.col.name")}</th>
                          <th className="c-kind">{t("wong.kind")}</th>
                          <th className="c-status">{t("wong.col.status")}</th>
                          <th className="c-date">{t("wong.col.verified")}</th>
                          <th className="c-date c-edited">{t("wong.col.edited")}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {g.live.map((n) => (
                          <Row key={n.path} n={n} />
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
                {!isClosed && g.archived.length > 0 && (
                  <details className="wong-archived" open={!!q}>
                    <summary>
                      <ChevronRight size={12} className="wong-chev" />
                      <Archive size={13} /> {t("wong.archive")} <span className="faint">{g.archived.length}</span>
                    </summary>
                    <ul>
                      {g.archived.map((n) => (
                        <li key={n.path}>
                          <a {...link(notePath(n.path))}>
                            <FileText size={12} /> {n.name}
                          </a>
                          <span className="faint">{n.description}</span>
                        </li>
                      ))}
                    </ul>
                  </details>
                )}
              </section>
            );
          })}
        </div>
      </div>
    </div>
  );
}
