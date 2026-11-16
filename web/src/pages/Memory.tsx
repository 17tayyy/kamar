import { Archive, ArchiveRestore, ChevronDown, History, Pencil, Search, Trash2, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { api, useData } from "../api";
import { Empty } from "../components/Empty";
import { Markdown } from "../components/Markdown";
import { Skeleton } from "../components/Skeleton";
import { NoteFindings, UpkeepPanel, useFlagged } from "../components/Upkeep";
import { later, toast } from "../components/Toast";
import { Topbar } from "../components/Topbar";
import { ago } from "../format";
import { t, tn } from "../i18n";
import { link, navigate, query } from "../router";

// The brain's page: its shelves, the user's own and one per project, their notes, and each note with what it says,
// where it comes from and every version it had.

interface Shelf {
  id: string;
  notes: number;
  archived: number;
}

interface NoteLine {
  path: string;
  shelf: string;
  name: string;
  description: string;
  kind: string;
  tags?: string[];
  verified?: string;
  updated: string;
  archived?: boolean;
  pending?: string;
  local?: boolean;
  error?: string;
}

interface NoteDetail extends NoteLine {
  sha: string;
  content: string;
  body: string;
  scope?: string;
  sources?: string[];
  applies_to?: string[];
}

interface Version {
  seq: number;
  at: string;
  machine: string;
  op: string;
  removed?: boolean;
}

const kinds = ["preference", "project", "decision", "pitfall", "reference", "person", "client"] as const;

function shelfName(id: string) {
  return id === "me" ? t("memory.me") : id;
}

function kindName(kind: string) {
  const key = ("memory.kind." + kind) as never;
  const said = t(key);
  return said === key ? kind : said;
}

function KindTag({ kind }: { kind: string }) {
  return <span className={"tag tint kind-" + (kinds.includes(kind as never) ? kind : "other")}>{kindName(kind)}</span>;
}

function memoryPath(shelf: string, note?: string, archived?: boolean) {
  const q = new URLSearchParams({ shelf });
  if (note) q.set("note", note);
  if (archived) q.set("archived", "1");
  return "/memory?" + q.toString();
}

// linked turns the brain's [[name]] links into links to those notes.
function linked(body: string) {
  return body.replace(/\[\[([^\]|]+)(?:\|([^\]]+))?\]\]/g, (_, name: string, label?: string) => `[${label || name}](/memory?find=${encodeURIComponent(name.trim())})`);
}

// Source is where a note's claims come from: a file, a commit, an issue, another note, or a page.
function Source({ s }: { s: string }) {
  if (/^https?:\/\//.test(s))
    return (
      <a className="link" href={s} target="_blank" rel="noreferrer">
        {s}
      </a>
    );
  const [kind, ...rest] = s.split(":");
  const what = rest.join(":");
  if (kind === "note")
    return (
      <a className="link mono" {...link("/memory?find=" + encodeURIComponent(what))}>
        {what}
      </a>
    );
  return (
    <span className="mono">
      <span className="faint">{kind}:</span>
      {what}
    </span>
  );
}

function List({ shelf, shelves, note, archived }: { shelf: string; shelves?: Shelf[]; note?: string; archived: boolean }) {
  const [q, setQ] = useState("");
  const [picking, setPicking] = useState(false);
  const { data: notes } = useData<NoteLine[]>(`/memory/notes?shelf=${encodeURIComponent(q ? "" : shelf)}&q=${encodeURIComponent(q)}${archived ? "&archived=1" : ""}`);
  const here = shelves?.find((s) => s.id === shelf);
  const flagged = useFlagged();
  return (
    <div className="convs memory-list">
      <div className="topbar">
        <div className="crumbs">
          <span className="here">{t("nav.memory")}</span>
        </div>
      </div>
      <div className="memory-tools">
        <div className="shelf-pick">
          <button className="shelf-btn" onClick={() => setPicking(!picking)}>
            <span>{shelfName(shelf)}</span>
            <span className="faint">{here ? here.notes : ""}</span>
            <ChevronDown size={13} className="faint" />
          </button>
          {picking && (
            <div className="shelf-menu" onMouseLeave={() => setPicking(false)}>
              {(shelves || []).map((s) => (
                <a
                  key={s.id}
                  className={"shelf-item" + (s.id === shelf ? " on" : "")}
                  {...link(memoryPath(s.id))}
                  onClick={(e) => {
                    link(memoryPath(s.id)).onClick(e);
                    setPicking(false);
                  }}
                >
                  <span>{shelfName(s.id)}</span>
                  <span className="faint">{s.notes}</span>
                </a>
              ))}
            </div>
          )}
        </div>
        <label className="filter">
          <Search size={13} className="faint" />
          <input placeholder={t("memory.search")} value={q} onChange={(e) => setQ(e.target.value)} />
          {q && (
            <button className="icon-btn" onClick={() => setQ("")} aria-label={t("common.close")}>
              <X size={12} />
            </button>
          )}
        </label>
      </div>
      <div className="convs-list">
        {!notes && <Skeleton rows={6} />}
        {notes?.length === 0 && <div className="conv-group">{q ? t("memory.noMatch") : t("memory.empty")}</div>}
        {notes?.map((n) => (
          <a key={n.path} className={"conv memory-note" + (n.path === note ? " on" : "")} {...link(memoryPath(n.shelf, n.path, n.archived))}>
            <span className={"kind-dot kind-" + n.kind} />
            <div className="lines">
              <div className="t">
                {n.name}
                {flagged.has(n.path) && <span className={"memory-flag" + (flagged.get(n.path) ? " stale" : "")} title={t("upkeep.title")} />}
              </div>
              <div className="m memory-desc">
                {q && n.shelf !== shelf && <span className="conv-project">{shelfName(n.shelf)} · </span>}
                {n.description}
              </div>
            </div>
          </a>
        ))}
        {here && here.archived > 0 && !q && (
          <a className="conv-group memory-archived" {...link(memoryPath(shelf, undefined, !archived))}>
            {archived ? t("memory.back") : tn("memory.archivedN", here.archived)}
          </a>
        )}
      </div>
    </div>
  );
}

function NoteView({ path, onGone }: { path: string; onGone: () => void }) {
  const { data, error, reload } = useData<{ note: NoteDetail; versions: Version[] }>("/memory/note?path=" + encodeURIComponent(path));
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [history, setHistory] = useState(false);
  const n = data?.note;

  async function save() {
    if (!n) return;
    setBusy(true);
    try {
      await api("/memory/note", { path: n.path, content: text, base: n.sha });
      toast(t("memory.saved"));
      setEditing(false);
      reload();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }

  async function archive(archived: boolean) {
    if (!n) return;
    try {
      const got = await api<{ path: string }>("/memory/archive", { path: n.path, archived });
      toast(archived ? t("memory.archivedOne") : t("memory.unarchivedOne"), { sub: n.name });
      navigate(memoryPath(n.shelf, got.path, archived), true);
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }

  async function restore(seq: number) {
    try {
      await api("/memory/restore", { seq });
      toast(t("memory.restored"));
      reload();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }

  if (error)
    return (
      <div className="memory-view">
        <Topbar crumbs={[t("nav.memory")]} back="/memory" />
        <Empty kind="search" title={t("memory.gone")} desc={error} />
      </div>
    );
  if (!n)
    return (
      <div className="memory-view">
        <Topbar crumbs={[t("nav.memory")]} back="/memory" />
        <Skeleton rows={8} />
      </div>
    );
  return (
    <div className="memory-view">
      <Topbar crumbs={[{ to: memoryPath(n.shelf), label: shelfName(n.shelf) }, n.name]} back={memoryPath(n.shelf)}>
        {!editing && (
          <>
            <button className="btn quiet" onClick={() => setHistory(!history)} title={t("memory.history")}>
              <History size={13} /> <span className="desktop-only">{t("memory.history")}</span>
            </button>
            <button className="btn quiet" onClick={() => archive(!n.archived)} title={n.archived ? t("memory.unarchive") : t("memory.archive")}>
              {n.archived ? <ArchiveRestore size={13} /> : <Archive size={13} />}{" "}
              <span className="desktop-only">{n.archived ? t("memory.unarchive") : t("memory.archive")}</span>
            </button>
            <button
              className="btn quiet danger"
              title={t("memory.remove")}
              onClick={() =>
                later(t("memory.removing", { name: n.name }), async () => {
                  await api("/memory/remove", { path: n.path });
                  onGone();
                  return true;
                })
              }
            >
              <Trash2 size={13} />
            </button>
            <button
              className="btn"
              onClick={() => {
                setText(n.content);
                setEditing(true);
              }}
            >
              <Pencil size={13} /> {t("memory.edit")}
            </button>
          </>
        )}
      </Topbar>
      <div className="scroll">
        <div className="memory-page">
          {editing ? (
            <div className="memory-edit">
              <textarea className="input mono" value={text} onChange={(e) => setText(e.target.value)} spellCheck={false} autoFocus />
              <div className="memory-edit-foot">
                <span className="faint">{t("memory.editHint")}</span>
                <button className="btn quiet" onClick={() => setEditing(false)}>
                  {t("common.cancel")}
                </button>
                <button className="btn primary" disabled={busy || text === n.content} onClick={save}>
                  {t("settings.save")}
                </button>
              </div>
            </div>
          ) : (
            <>
              <h1 className="memory-title">{n.name}</h1>
              {n.description && <p className="memory-lead">{n.description}</p>}
              <NoteFindings path={path} />
              <div className="memory-meta">
                <KindTag kind={n.kind} />
                {(n.tags || []).map((tag) => (
                  <span key={tag} className="tag">
                    #{tag}
                  </span>
                ))}
                {n.archived && <span className="tag tint yellow">{t("memory.archivedTag")}</span>}
                {n.local && <span className="tag">{t("memory.local")}</span>}
                {n.pending && <span className="tag tint orange">{t("memory.pending", { what: n.pending })}</span>}
                <span className="faint">{n.verified ? t("memory.verified", { when: ago(n.verified) }) : t("memory.unverified")}</span>
              </div>
              {n.error && <div className="error">{n.error}</div>}
              <div className="answer memory-body">
                <Markdown text={linked(n.body || "")} />
              </div>
              {n.sources && n.sources.length > 0 && (
                <section className="memory-sources">
                  <h2>{t("memory.sources")}</h2>
                  <ul>
                    {n.sources.map((s) => (
                      <li key={s}>
                        <Source s={s} />
                      </li>
                    ))}
                  </ul>
                </section>
              )}
              <p className="faint memory-file">
                {n.path} · {t("memory.changed", { when: ago(n.updated) })}
              </p>
            </>
          )}
          {history && data && (
            <section className="memory-history">
              <h2>{t("memory.history")}</h2>
              <div className="boxed">
                {data.versions.map((v, i) => (
                  <div className="row" key={v.seq}>
                    <span className="lines">
                      <span className="title">
                        {t(("memory.op." + v.op) as never) === "memory.op." + v.op ? v.op : t(("memory.op." + v.op) as never)}
                        {v.removed && " · " + t("memory.removedTag")}
                      </span>
                      <span className="sub">
                        {v.machine} · {ago(v.at)}
                      </span>
                    </span>
                    {i > 0 && (
                      <span className="end">
                        <button className="btn quiet" onClick={() => restore(v.seq)}>
                          {t("memory.restore")}
                        </button>
                      </span>
                    )}
                  </div>
                ))}
              </div>
            </section>
          )}
        </div>
      </div>
    </div>
  );
}

// Memory is the brain's page.
export function Memory() {
  const shelf = query("shelf") || "me";
  const note = query("note");
  const archived = query("archived") === "1";
  const find = query("find");
  const { data } = useData<{ shelves: Shelf[] }>("/memory");
  useEffect(() => {
    if (!find) return;
    api<NoteLine[]>("/memory/notes?q=" + encodeURIComponent(find))
      .then((found) => {
        const hit = found.find((n) => n.name === find || n.path.endsWith("/" + find + ".md")) || found[0];
        if (hit) navigate(memoryPath(hit.shelf, hit.path, hit.archived), true);
        else toast(t("memory.notFound", { name: find }), { kind: "info" });
      })
      .catch(() => {});
  }, [find]);
  const total = useMemo(() => (data?.shelves || []).reduce((n, s) => n + s.notes, 0), [data]);
  return (
    <div className={"strange memory" + (note ? " chatting" : "")}>
      <List shelf={shelf} shelves={data?.shelves} note={note} archived={archived} />
      {note ? (
        <NoteView key={note} path={note} onGone={() => navigate(memoryPath(shelf), true)} />
      ) : (
        <div className="memory-view memory-home scroll">
          <div className="memory-home-inner">
            <h1 className="memory-title">{t("memory.title")}</h1>
            <p className="memory-lead">{t("memory.desc", { n: String(total), shelves: String(data?.shelves.length || 0) })}</p>
            <UpkeepPanel />
          </div>
        </div>
      )}
    </div>
  );
}
