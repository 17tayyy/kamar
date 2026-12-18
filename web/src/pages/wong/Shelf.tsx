import { Archive, BookOpen, ChevronDown, ChevronRight, Download, FileText, CircleDashed, CircleHelp, History, Plus, Rocket, Search, Sparkles, Waypoints, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useData, type Proposal } from "../../api";
import { Chip, type Tone } from "../../components/Chip";
import { contextMenu } from "../../components/ContextMenu";
import { Empty } from "../../components/Empty";
import { Kbd } from "../../components/Kbd";
import { ProposalCard } from "../../components/Proposal";
import { Skeleton } from "../../components/Skeleton";
import { Topbar } from "../../components/Topbar";
import { t, tn } from "../../i18n";
import { link, navigate, query, usePath } from "../../router";
import { NotePeek } from "./Peek";
import { Select } from "../../components/Select";
import { confuses, day, KindChip, kindName, kinds, NoteItems, shelfName, taskLabel, type Library, type LibNote } from "./shared";

const shelvesShown = 7;
const week = 7 * 86400000;

const marks: Tone[] = ["blue", "purple", "green", "orange", "yellow", "red"];

function markTone(shelf: string): Tone {
  if (shelf === "me") return "gray";
  let h = 0;
  for (const c of shelf) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return marks[h % marks.length];
}

export function ShelfMark({ shelf }: { shelf: string }) {
  return <span className={"cb-mark " + markTone(shelf)}>{shelfName(shelf).slice(0, 1).toUpperCase()}</span>;
}

const live = (lib?: Library) => (lib?.notes || []).filter((n) => !n.archived);
const mayBeOld = (n: LibNote) => !!n.findings?.length;
const forRelease = (n: LibNote) => n.pending === "release";
const learnedLately = (n: LibNote) => !!n.learned && Date.now() - new Date(n.learned.at).getTime() < week;

// listPath is the list of notes with what it shows: a shelf, a tab, a search and the note open beside it.
export function listPath(params: Record<string, string>) {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v) q.set(k, v);
  const s = q.toString();
  return "/memory" + (s ? "?" + s : "");
}

function listState() {
  return { shelf: query("shelf"), show: query("show"), q: query("q").trim(), kind: query("kind"), tag: query("tag"), note: query("note") };
}

// CerebroNav is the brain's bar beside the rail: search, what waits for the user, the other views, and the shelves,
// the biggest first.
export function CerebroNav({ view }: { view: string }) {
  usePath();
  const { data: lib } = useData<Library>("/wong/library");
  const here = listState();
  const [q, setQ] = useState(here.q);
  const [all, setAll] = useState(false);
  useEffect(() => setQ(here.q), [here.q]);
  const notes = live(lib);
  const shelves = useMemo(() => {
    const by = new Map<string, number>();
    for (const n of notes) by.set(n.shelf, (by.get(n.shelf) || 0) + 1);
    return [...by.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
  }, [lib]); // eslint-disable-line react-hooks/exhaustive-deps
  const shown = all ? shelves : shelves.slice(0, shelvesShown);
  const list = view === "";
  const old = notes.filter(mayBeOld).length;
  const release = notes.filter(forRelease).length;
  const items = [
    // Nothing waits for the user while the reviewer of the notes settles it.
    ...(lib?.waiting ? [{ to: "/memory/waiting", icon: CircleHelp, label: t("cb.waiting"), n: lib.waiting, on: view === "waiting", hot: true, tone: "orange" }] : []),
    { to: "/memory/corrections", icon: CircleDashed, label: t("cb.mayBeOld"), n: old, on: view === "corrections", tone: "orange" },
    { to: listPath({ show: "release" }), icon: Rocket, label: t("cb.forRelease"), n: release, on: list && here.show === "release" && !here.shelf, tone: "blue" },
    { to: "/memory/history", icon: History, label: t("wong.history"), on: view === "history" || view === "changes" },
    { to: "/memory/graph", icon: Waypoints, label: t("wong.graph"), on: view === "graph" },
    { to: "/memory/skills", icon: Sparkles, label: t("wong.skills"), on: view === "skills" },
  ];
  return (
    <div className="cb-nav">
      <div className="side-head">
        <span>{t("nav.memory")}</span>
        <a className="square-btn" {...link("/memory/new")} title={t("wong.new")} aria-label={t("wong.new")}>
          <Plus size={15} />
        </a>
      </div>
      <form
        className="cb-search"
        role="search"
        onSubmit={(e) => {
          e.preventDefault();
          navigate(listPath({ q: q.trim() }));
        }}
      >
        <Search size={14} />
        <input type="search" placeholder={t("memory.search")} value={q} onChange={(e) => setQ(e.target.value)} aria-label={t("memory.search")} />
        {q && (
          <button
            type="button"
            className="icon-btn"
            aria-label={t("common.close")}
            onClick={() => {
              setQ("");
              if (here.q) navigate(listPath({ shelf: here.shelf }));
            }}
          >
            <X size={12} />
          </button>
        )}
      </form>
      <nav className="cb-views" aria-label={t("nav.memory")}>
        {items.map((v) => (
          <a key={v.to} className={"nav" + (v.on ? " on" : "")} {...link(v.to)} aria-current={v.on ? "page" : undefined}>
            <v.icon size={15} className={v.tone && v.n ? "cb-tone-" + v.tone : undefined} />
            {v.label}
            {v.n !== undefined && v.n > 0 && <span className={"count" + (v.hot ? " hot" : "")}>{v.n}</span>}
          </a>
        ))}
      </nav>
      <div className="side-label cb-shelves-head">
        {t("wong.shelves")}
        {lib && <span>{tn("cb.notesN", notes.length)}</span>}
      </div>
      <nav className="cb-shelves" aria-label={t("wong.shelves")}>
        {shown.map(([id, n]) => {
          const on = list && here.shelf === id && !here.q;
          return (
            <a key={id} className={"nav" + (on ? " on" : "")} {...link(listPath({ shelf: id }))} aria-current={on ? "page" : undefined}>
              <ShelfMark shelf={id} />
              <span className="cb-shelf-name">{shelfName(id)}</span>
              <span className="count">{n}</span>
            </a>
          );
        })}
        {shelves.length > shelvesShown && (
          <button className="nav cb-more" onClick={() => setAll(!all)} aria-expanded={all}>
            <ChevronDown size={14} className={all ? "cb-flip" : ""} />
            {all ? t("proposal.less") : t("wong.moreN", { n: shelves.length - shelvesShown })}
          </button>
        )}
      </nav>
      <a className="nav cb-export" href="/api/wong/export" download>
        <Download size={15} />
        {t("wong.export")}
      </a>
    </div>
  );
}

// edited is when a note was last written, as the list says it: the hour today, yesterday, or the day.
function edited(n: LibNote) {
  const at = new Date(n.changed?.at || n.written);
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  if (at >= today) return at.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
  if (at.getTime() >= today.getTime() - 86400000) return t("cb.yesterday");
  return day(at.toISOString());
}

function Mark({ n }: { n: LibNote }) {
  if (confuses(n.utility)) return <Chip tone="orange">{t("cb.mark.confuses")}</Chip>;
  if (mayBeOld(n)) return <Chip tone="orange">{t("cb.mark.old")}</Chip>;
  if (forRelease(n)) return <Chip tone="blue">{t("cb.mark.release")}</Chip>;
  if (learnedLately(n)) return <Chip tone="purple">{t("cb.learnedBy", { task: taskLabel(n.learned!) })}</Chip>;
  return null;
}

const tabs = [
  { id: "", key: "cb.all", keep: () => true },
  { id: "week", key: "cb.thisWeek", keep: (n: LibNote) => !!n.changed },
  { id: "pitfalls", key: "cb.pitfalls", keep: (n: LibNote) => n.kind === "pitfall" },
] as const;

const release = { id: "release", key: "cb.mark.release", keep: forRelease } as const;

function typing(e: KeyboardEvent) {
  const el = e.target as HTMLElement;
  return el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName);
}

// ShelfList is the notes of a shelf, or of every shelf, with tabs, and the note chosen open in a panel beside them.
export function ShelfList({ lib, error }: { lib?: Library; error?: string }) {
  usePath();
  const here = listState();
  const { data: matched } = useData<{ path: string }[]>(here.q ? "/memory/notes?q=" + encodeURIComponent(here.q) : null);
  const { data: archivedHits } = useData<{ path: string }[]>(here.q ? "/memory/notes?archived=1&q=" + encodeURIComponent(here.q) : null);
  // hits maps each note the search found to its place, the best first, so that the list keeps the search's order.
  const hits = useMemo(() => (here.q ? new Map([...(matched || []), ...(archivedHits || [])].map((m, i) => [m.path, i])) : null), [here.q, matched, archivedHits]);
  const listRef = useRef<HTMLDivElement>(null);
  const lastG = useRef(0);

  const opened = lib?.notes.find((n) => n.path === here.note);
  const shelf = here.q ? "" : here.shelf;
  const fits = (n: LibNote) =>
    (!shelf || n.shelf === shelf) && (!hits || hits.has(n.path)) && (!here.kind || n.kind === here.kind) && (!here.tag || (n.tags || []).includes(here.tag));
  const inShelf = live(lib).filter(fits);
  const archived = here.kind || here.tag || here.show ? [] : (lib?.notes || []).filter((n) => n.archived && fits(n));
  const shownTabs = here.show === "release" ? [...tabs, release] : tabs;
  const tab = shownTabs.find((x) => x.id === here.show) || tabs[0];
  const rows = inShelf
    .filter(tab.keep)
    .sort((a, b) => (hits ? (hits.get(a.path) ?? 0) - (hits.get(b.path) ?? 0) : new Date(b.changed?.at || b.written).getTime() - new Date(a.changed?.at || a.written).getTime()));
  if (opened && !opened.archived && !rows.includes(opened)) rows.unshift(opened);
  const close = listPath({ ...here, note: "" });

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (typing(e) || e.metaKey || e.ctrlKey || e.altKey) return;
      if (document.querySelector('.dialog, .overlay, .ctx-menu, [role="menu"], .more-sheet')) return;
      const k = e.key.toLowerCase();
      if (k === "g") {
        lastG.current = Date.now();
        return;
      }
      if (Date.now() - lastG.current < 900) return;
      if (e.key === "Escape" && here.note) {
        e.preventDefault();
        navigate(close);
      } else if (k === "n") {
        e.preventDefault();
        navigate("/memory/new" + (shelf ? "?shelf=" + encodeURIComponent(shelf) : ""));
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [here.note, close, shelf]);

  useEffect(() => {
    listRef.current?.querySelector(".cb-row.on")?.scrollIntoView({ block: "nearest" });
  }, [here.note, lib]);

  const filters = lib && (lib.tags.length > 0 || here.kind) && (
    <>
      <Select
        className="select pick"
        label={t("wong.kind")}
        value={here.kind}
        align="right"
        onChange={(v) => navigate(listPath({ ...here, kind: v, note: "" }))}
        options={[{ value: "", label: t("wong.allKinds") }, ...kinds.map((k) => ({ value: k, label: kindName(k) }))]}
      />
      {lib.tags.length > 0 && (
        <Select
          className="select pick"
          label={t("wong.tag")}
          value={here.tag}
          align="right"
          onChange={(v) => navigate(listPath({ ...here, tag: v, note: "" }))}
          options={[{ value: "", label: t("wong.allTags") }, ...lib.tags.map((x) => ({ value: x.tag, label: "#" + x.tag + " · " + x.n }))]}
        />
      )}
    </>
  );
  const title = here.q ? t("cb.searching", { q: here.q }) : shelf ? shelfName(shelf) : here.show === "release" ? t("cb.releaseTitle") : t("cb.allShelves");
  const shelves = [...new Set(live(lib).map((n) => n.shelf))].sort();

  return (
    <div className={"cb" + (here.note ? " peeking" : "")}>
      <div className="cb-list">
        <div className="topbar cb-top">
          <div className="crumbs cb-title">
            {shelf ? <ShelfMark shelf={shelf} /> : here.q ? <Search size={15} className="faint" /> : <BookOpen size={15} className="faint" />}
            <span className="here">{title}</span>
          </div>
          <nav className="cb-tabs" aria-label={t("wong.view")}>
            {shownTabs.map((x) => (
              <a key={x.id} className={tab.id === x.id ? "on" : ""} {...link(listPath({ ...here, show: x.id, note: "" }))} aria-current={tab.id === x.id ? "page" : undefined}>
                {t(x.key)} <span className="n">{inShelf.filter(x.keep).length}</span>
              </a>
            ))}
          </nav>
          <div className="cb-top-end">
            {filters && <span className="cb-filters desktop-only">{filters}</span>}
            <a className="btn primary cb-new" {...link("/memory/new" + (shelf ? "?shelf=" + encodeURIComponent(shelf) : ""))}>
              <Plus size={13} className="mobile-only" />
              <span className="desktop-only">{t("wong.new")}</span>
              <Kbd k="N" />
            </a>
          </div>
        </div>
        <div className="cb-phone mobile-only">
          <form
            className="list-search"
            role="search"
            onSubmit={(e) => {
              e.preventDefault();
              const v = new FormData(e.currentTarget).get("q") as string;
              navigate(listPath({ q: v.trim() }));
            }}
          >
            <Search size={13} className="faint" />
            <input type="search" name="q" key={here.q} defaultValue={here.q} placeholder={t("memory.search")} />
          </form>
          <div className="cb-phone-shelves">
            <a className={!shelf && !here.q ? "on" : ""} {...link("/memory")}>
              {t("cb.allShelves")}
            </a>
            {shelves.map((id) => (
              <a key={id} className={shelf === id ? "on" : ""} {...link(listPath({ shelf: id }))}>
                <ShelfMark shelf={id} /> {shelfName(id)}
              </a>
            ))}
          </div>
          {filters && <div className="cb-filters">{filters}</div>}
          <div className="cb-phone-views">
            {!!lib?.waiting && (
              <a {...link("/memory/waiting")}>
                {t("cb.waiting")} <span className="n">{lib.waiting}</span>
              </a>
            )}
            <a {...link("/memory/corrections")}>
              {t("cb.mayBeOld")} <span className="n">{live(lib).filter(mayBeOld).length}</span>
            </a>
            <a {...link("/memory/history")}>{t("wong.history")}</a>
            <a {...link("/memory/graph")}>{t("wong.graph")}</a>
            <a {...link("/memory/skills")}>{t("wong.skills")}</a>
          </div>
        </div>
        <div className="scroll cb-scroll" ref={listRef}>
          {(lib?.waiting || 0) > 0 && (
            <div className="cb-waiting">
              <CircleHelp size={16} />
              <span>
                <b>{tn("cb.waitingBanner", lib!.waiting!)}.</b> {t("cb.waitingBannerDesc")}
              </span>
              <a className="btn small" {...link("/memory/waiting")}>
                {t("cb.review")}
              </a>
            </div>
          )}
          {error && <div className="error">{t("common.error", { why: error })}</div>}
          {!lib && !error && <Skeleton rows={8} />}
          {lib && rows.length === 0 && archived.length === 0 && (
            <p className="wong-empty cb-empty">{here.q ? t("memory.noMatch") : live(lib).length ? t("wong.noneFits") : t("wong.emptyBrain")}</p>
          )}
          {rows.length > 0 && (
            <div className="cb-table" role="table">
              <div className="cb-head" role="row">
                <span role="columnheader">{t("cb.col.note")}</span>
                <span role="columnheader" className="cb-kind">
                  {t("cb.col.kind")}
                </span>
                <span role="columnheader" className="cb-when">
                  {t("cb.col.edited")}
                </span>
              </div>
              {rows.map((n) => {
                const to = listPath({ ...here, note: n.path });
                return (
                  <a
                    key={n.path}
                    role="row"
                    className={"cb-row" + (n.path === here.note ? " on" : "")}
                    aria-current={n.path === here.note ? "true" : undefined}
                    {...link(to)}
                    onFocus={(e) => {
                      if (here.note && here.note !== n.path && e.currentTarget.matches(":focus-visible")) navigate(to, true);
                    }}
                    {...contextMenu((closeMenu) => <NoteItems n={n} close={closeMenu} />)}
                  >
                    <span className="cb-name" role="cell">
                      <span className="cb-line">
                        <span className="cb-n">{n.name}</span>
                        <Mark n={n} />
                      </span>
                      {n.description && <span className="cb-d">{n.description}</span>}
                    </span>
                    <span className="cb-kind" role="cell">
                      <KindChip kind={n.kind} />
                    </span>
                    <span className="cb-when" role="cell" title={new Date(n.changed?.at || n.written).toLocaleString()}>
                      {edited(n)}
                    </span>
                  </a>
                );
              })}
            </div>
          )}
          {archived.length > 0 && (
            <details className="wong-archived cb-archived" open={!!here.q || !!opened?.archived}>
              <summary>
                <ChevronRight size={12} className="wong-chev" />
                <Archive size={13} /> {t("wong.archive")} <span className="faint">{archived.length}</span>
              </summary>
              <ul>
                {archived.map((n) => (
                  <li key={n.path} className={n.path === here.note ? "on" : ""}>
                    <a {...link(listPath({ ...here, note: n.path }))} aria-current={n.path === here.note ? "true" : undefined}>
                      <FileText size={12} /> {n.name}
                    </a>
                    <span className="faint">{n.description}</span>
                  </li>
                ))}
              </ul>
            </details>
          )}
        </div>
      </div>
      {here.note && <NotePeek key={here.note} path={here.note} close={close} />}
    </div>
  );
}

// WaitingPage is the proposals with notes tasks learned that wait for the user, to keep or turn down.
export function WaitingPage() {
  const { data, error, reload } = useData<Proposal[]>("/proposals");
  const waiting = (data || []).filter((p) => p.items.some((it) => it.kind === "note"));
  return (
    <div className="memory-view">
      <Topbar crumbs={[{ to: "/memory", label: t("nav.memory") }, t("cb.waiting")]} back="/memory" />
      <div className="scroll">
        <div className="wong-page">
          <h1 className="memory-title">{t("cb.waitingTitle")}</h1>
          <p className="memory-lead">{t("cb.waitingLead")}</p>
          {error && <div className="error">{t("common.error", { why: error })}</div>}
          {!data && !error && <Skeleton rows={4} />}
          {data && waiting.length === 0 && <Empty kind="done" title={t("cb.noneWaiting")} />}
          <div className="stack">
            {waiting.map((p) => (
              <ProposalCard key={p.id} proposal={p} onDecided={reload} />
            ))}
          </div>
        </div>
      </div>
    </div>
  );
}
