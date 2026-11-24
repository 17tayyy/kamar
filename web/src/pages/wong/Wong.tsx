import { BookOpen, Calendar, ChevronRight, Download, FileText, Folder, History, Plus, Puzzle, Search, TriangleAlert, Waypoints, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { api, useData } from "../../api";
import { toast } from "../../components/Toast";
import { t } from "../../i18n";
import { link, match, navigate, query, usePath } from "../../router";
import { ChangePage, HistoryPage } from "./History";
import { GraphPage } from "./Graph";
import { LibraryPage } from "./Library";
import { NewNote } from "./NewNote";
import { NotePage } from "./Note";
import { CorrectionsPage, SkillsPage, WeekPage } from "./Pages";
import { NoteItems, notePath, shelfName, type Library, type LibNote } from "./shared";
import { contextMenu } from "../../components/ContextMenu";

// Wong is the brain's librarian inside kamar, as wong's dashboard was: the library as a database with views, each
// note as a page with its properties, links and history, the graph, the corrections, the history with undo, the week
// and the skills.

export const views = [
  { id: "", icon: BookOpen, key: "wong.library" },
  { id: "graph", icon: Waypoints, key: "wong.graph" },
  { id: "corrections", icon: TriangleAlert, key: "wong.corrections" },
  { id: "history", icon: History, key: "wong.history" },
  { id: "week", icon: Calendar, key: "wong.week" },
  { id: "skills", icon: Puzzle, key: "wong.skills" },
] as const;

export function corrections(lib?: Library) {
  return (lib?.notes || []).filter((n) => !n.archived && n.findings?.length).length;
}

function Rail({ lib, view, note }: { lib?: Library; view: string; note?: string }) {
  const [q, setQ] = useState(query("q"));
  const shelves = useMemo(() => {
    const by = new Map<string, LibNote[]>();
    for (const n of lib?.notes || []) {
      if (n.archived) continue;
      if (!by.has(n.shelf)) by.set(n.shelf, []);
      by.get(n.shelf)!.push(n);
    }
    return [...by.entries()];
  }, [lib]);
  const current = lib?.notes.find((n) => n.path === note)?.shelf;
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const live = (lib?.notes || []).filter((n) => !n.archived).length;
  const fix = corrections(lib);
  return (
    <div className="convs wong-rail">
      <div className="topbar">
        <div className="crumbs">
          <span className="here">{t("nav.memory")}</span>
        </div>
        <div className="right">
          <a className="icon-btn" {...link("/memory/new")} title={t("wong.new")} aria-label={t("wong.new")}>
            <Plus size={15} />
          </a>
        </div>
      </div>
      <form
        className="wong-search"
        role="search"
        onSubmit={(e) => {
          e.preventDefault();
          navigate(q.trim() ? "/memory?q=" + encodeURIComponent(q.trim()) : "/memory");
        }}
      >
        <Search size={13} className="faint" />
        <input type="search" placeholder={t("memory.search")} value={q} onChange={(e) => setQ(e.target.value)} aria-label={t("memory.search")} />
        {q && (
          <button
            type="button"
            className="icon-btn"
            aria-label={t("common.close")}
            onClick={() => {
              setQ("");
              if (query("q")) navigate("/memory");
            }}
          >
            <X size={12} />
          </button>
        )}
      </form>
      <div className="convs-list">
        <nav className="wong-nav" aria-label={t("nav.memory")}>
          {views.map((v) => {
            const to = v.id ? "/memory/" + v.id : "/memory";
            const on = !note && view === v.id;
            return (
              <a key={v.id} className={"conv wong-nav-item" + (on ? " on" : "")} {...link(to)} aria-current={on ? "page" : undefined}>
                <v.icon size={14} />
                <span className="t">{t(v.key)}</span>
                {v.id === "" && <span className="faint wong-count">{live || ""}</span>}
                {v.id === "corrections" && fix > 0 && <span className="wong-badge">{fix}</span>}
              </a>
            );
          })}
        </nav>
        <div className="conv-group">{t("wong.shelves")}</div>
        <div className="wong-tree">
          {shelves.map(([id, notes]) => {
            const isOpen = open[id] ?? id === current;
            return (
              <div key={id} className="wong-shelf">
                <button className="conv wong-shelf-head" onClick={() => setOpen({ ...open, [id]: !isOpen })} aria-expanded={isOpen}>
                  <ChevronRight size={12} className={"wong-chev" + (isOpen ? " open" : "")} />
                  <Folder size={13} />
                  <span className="t">{shelfName(id)}</span>
                  <span className="faint wong-count">{notes.length}</span>
                </button>
                {isOpen && (
                  <div className="wong-leaves">
                    {notes.map((n) => (
                      <a
                        key={n.path}
                        className={"conv wong-leaf" + (n.path === note ? " on" : "")}
                        {...link(notePath(n.path))}
                        {...contextMenu((close) => <NoteItems n={n} close={close} />)}
                        title={n.description}
                      >
                        <FileText size={12} />
                        <span className="t">{n.name}</span>
                        {n.findings?.length ? <span className={"memory-flag" + (n.status === "stale" ? " stale" : "")} /> : null}
                      </a>
                    ))}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      </div>
      <div className="wong-rail-foot">
        <a className="btn quiet" href="/api/wong/export" download>
          <Download size={13} /> {t("wong.export")}
        </a>
      </div>
    </div>
  );
}

export function Wong() {
  const path = usePath();
  const view = match("/memory/:view", path)?.view || "";
  const seq = match("/memory/changes/:seq", path)?.seq;
  const note = query("note");
  const find = query("find");
  const { data: lib, error: libError } = useData<Library>("/wong/library");

  useEffect(() => {
    if (!find) return;
    const hit = lib?.notes.find((n) => n.name === find || n.path.endsWith("/" + find + ".md"));
    if (hit) {
      navigate(notePath(hit.path), true);
      return;
    }
    if (!lib) return;
    api<{ path: string; name: string }[]>("/memory/notes?q=" + encodeURIComponent(find))
      .then((found) => {
        if (found[0]) navigate(notePath(found[0].path), true);
        else {
          toast(t("memory.notFound", { name: find }), { kind: "info" });
          navigate("/memory", true);
        }
      })
      .catch(() => {});
  }, [find, lib]);

  let page;
  if (note) page = <NotePage key={note} path={note} lib={lib} />;
  else if (seq) page = <ChangePage key={seq} seq={seq} />;
  else if (view === "graph") page = <GraphPage />;
  else if (view === "corrections") page = <CorrectionsPage lib={lib} />;
  else if (view === "history") page = <HistoryPage />;
  else if (view === "week") page = <WeekPage />;
  else if (view === "skills") page = <SkillsPage />;
  else if (view === "new") page = <NewNote lib={lib} />;
  else page = <LibraryPage lib={lib} error={libError} />;

  return (
    <div className="strange wong chatting">
      <Rail lib={lib} view={seq ? "history" : view} note={note} />
      <div className="chat wong-main">{page}</div>
    </div>
  );
}

// ViewTabs are the views as tabs, for a phone, where the rail does not show.
export function ViewTabs({ lib, view }: { lib?: Library; view: string }) {
  const fix = corrections(lib);
  return (
    <nav className="wong-phone-tabs mobile-only" aria-label={t("nav.memory")}>
      {views.map((v) => (
        <a key={v.id} className={view === v.id ? "on" : ""} {...link(v.id ? "/memory/" + v.id : "/memory")}>
          <v.icon size={13} />
          {t(v.key)}
          {v.id === "corrections" && fix > 0 && <span className="wong-badge">{fix}</span>}
        </a>
      ))}
    </nav>
  );
}
