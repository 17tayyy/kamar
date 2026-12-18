import {
  Archive,
  ArchiveRestore,
  ArrowUpRight,
  CircleCheck,
  Code,
  Eye,
  FileText,
  FolderInput,
  Globe,
  GitCompare,
  Hash,
  History as HistoryIcon,
  Info,
  Link2,
  MoreHorizontal,
  Pencil,
  Plus,
  Tag,
  Trash2,
  TriangleAlert,
  Undo2,
  Waypoints,
  Wrench,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Select } from "../../components/Select";
import { api, changed, useData, type UpkeepNote } from "../../api";
import { useFix, findingText } from "../../components/Upkeep";
import { Empty } from "../../components/Empty";
import { Markdown } from "../../components/Markdown";
import { Skeleton } from "../../components/Skeleton";
import { toast } from "../../components/Toast";
import { Topbar } from "../../components/Topbar";
import { t } from "../../i18n";
import { link, navigate } from "../../router";
import { LocalGraph } from "./Graph";
import { copyLink } from "../../components/Menu";
import {
  ActionPill,
  Delta,
  day,
  daysAgo,
  KindTag,
  kindName,
  kinds,
  linked,
  Menu,
  noteOp,
  notePath,
  pagePath,
  shelfName,
  Source,
  StatusPill,
  When,
  type Change,
  type Library,
  type LibNote,
} from "./shared";
import type { GraphData } from "../../components/graph";

interface Ref {
  path: string;
  name: string;
  kind?: string;
  archived?: boolean;
  status?: string;
}

interface Block {
  from: number;
  to: number;
  text: string;
}

export interface NoteView {
  note: LibNote;
  sha: string;
  content: string;
  body?: string;
  scope?: string;
  sources?: string[];
  applies_to?: string[];
  // audience is "sessions" for a note only for the user's sessions, which kamar gives no task.
  audience?: string;
  blocks?: Block[];
  links: Ref[];
  mentions: Ref[];
  superseded_by: Ref[];
  related?: Ref[];
  graph: GraphData;
  history: Change[];
}

function grow(el: HTMLTextAreaElement | null) {
  if (!el) return;
  el.style.height = "auto";
  el.style.height = el.scrollHeight + 2 + "px";
}

// Editable is a block of the body that turns into its markdown when clicked, and saves on Ctrl+Enter or leaving it.
function BlockEditor({ text, onSave, onCancel }: { text: string; onSave: (text: string) => Promise<void>; onCancel: () => void }) {
  const [value, setValue] = useState(text);
  const [busy, setBusy] = useState(false);
  const ref = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    grow(ref.current);
    ref.current?.focus();
  }, []);
  async function save() {
    if (value === text) return onCancel();
    setBusy(true);
    try {
      await onSave(value);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="wong-blk-edit">
      <textarea
        ref={ref}
        className="input mono"
        value={value}
        spellCheck={false}
        disabled={busy}
        onChange={(e) => {
          setValue(e.target.value);
          grow(e.target);
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape") onCancel();
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) save();
        }}
      />
      <div className="wong-blk-foot">
        <span className="faint">{t("wong.blockHint")}</span>
        <button className="btn quiet" onClick={onCancel}>
          {t("common.cancel")}
        </button>
        <button className="btn primary" disabled={busy} onClick={save}>
          {t("settings.save")}
        </button>
      </div>
    </div>
  );
}

function Inline({
  value,
  onSave,
  className,
  placeholder,
  multiline,
  open,
  onClose,
}: {
  value: string;
  onSave: (v: string) => Promise<void>;
  className: string;
  placeholder?: string;
  multiline?: boolean;
  open?: boolean;
  onClose?: () => void;
}) {
  const [editing, setEditingState] = useState(!!open);
  const setEditing = (on: boolean) => {
    setEditingState(on);
    if (!on) onClose?.();
  };
  const [text, setText] = useState(value);
  useEffect(() => setText(value), [value]);
  if (!editing)
    return (
      <div className={className + " wong-inline" + (value ? "" : " empty")} onClick={() => setEditing(true)} title={t("wong.clickToEdit")}>
        {value || placeholder}
      </div>
    );
  const done = async () => {
    setEditing(false);
    if (text.trim() && text !== value) {
      try {
        await onSave(text.trim());
      } catch (e) {
        setText(value);
        toast((e as Error).message, { kind: "error" });
      }
    } else setText(value);
  };
  const props = {
    className: className + " wong-inline-input",
    value: text,
    autoFocus: true,
    onChange: (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => setText(e.target.value),
    onBlur: done,
    onKeyDown: (e: React.KeyboardEvent) => {
      if (e.key === "Enter" && !e.shiftKey) {
        e.preventDefault();
        (e.target as HTMLElement).blur();
      }
      if (e.key === "Escape") {
        setText(value);
        setEditing(false);
      }
    },
  };
  return multiline ? <textarea rows={2} {...props} /> : <input {...props} />;
}

function Prop({ icon, label, children }: { icon: React.ReactNode; label: string; children: React.ReactNode }) {
  return (
    <div className="wong-prop">
      <span className="k">
        {icon}
        {label}
      </span>
      <span className="v">{children}</span>
    </div>
  );
}

function Sources({ sources }: { sources: string[] }) {
  const [all, setAll] = useState(false);
  if (!sources.length) return <span className="faint">{t("wong.noSources")}</span>;
  const shown = all ? sources : sources.slice(0, 8);
  return (
    <span className="wong-chips">
      {shown.map((s) => (
        <Source key={s} s={s} />
      ))}
      {sources.length > shown.length && (
        <button className="wong-more-chips" onClick={() => setAll(true)}>
          {t("wong.moreN", { n: sources.length - shown.length })}
        </button>
      )}
    </span>
  );
}

function Refs({ items, empty }: { items: Ref[]; empty: string }) {
  if (items.length === 0) return <p className="faint wong-aside-empty">{empty}</p>;
  return (
    <ul className="wong-refs">
      {items.map((r) => (
        <li key={r.path}>
          <a {...link(notePath(r.path))} className={r.archived ? "archived" : ""}>
            <FileText size={12} />
            <span>{r.name}</span>
            {r.status === "stale" || r.status === "review" ? <span className={"memory-flag" + (r.status === "stale" ? " stale" : "")} /> : null}
          </a>
        </li>
      ))}
    </ul>
  );
}

function TagsEditor({ tags, onSave, known }: { tags: string[]; onSave: (tags: string[]) => Promise<void>; known: string[] }) {
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState(tags.join(", "));
  if (!editing)
    return (
      <span className="wong-chips wong-inline" onClick={() => setEditing(true)} title={t("wong.clickToEdit")}>
        {tags.length ? (
          tags.map((x) => (
            <span key={x} className="tag">
              #{x}
            </span>
          ))
        ) : (
          <span className="faint">{t("wong.none")}</span>
        )}
      </span>
    );
  return (
    <>
      <input
        className="input wong-tags-input"
        autoFocus
        list="wong-known-tags"
        value={text}
        placeholder="deploy, billing"
        onChange={(e) => setText(e.target.value)}
        onBlur={async () => {
          setEditing(false);
          const next = text
            .split(",")
            .map((x) => x.trim())
            .filter(Boolean);
          if (next.join(",") !== tags.join(",")) await onSave(next).catch((e) => toast((e as Error).message, { kind: "error" }));
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter") (e.target as HTMLElement).blur();
          if (e.key === "Escape") setEditing(false);
        }}
      />
      <datalist id="wong-known-tags">
        {known.map((k) => (
          <option key={k} value={k} />
        ))}
      </datalist>
    </>
  );
}

// NotePage is a note as a page: its properties, what is wrong with it, its text to edit in place, and beside it the
// notes around it and its history.
export function NotePage({ path, lib }: { path: string; lib?: Library }) {
  const { data, error, reload } = useData<NoteView>("/wong/note?path=" + encodeURIComponent(path));
  const [raw, setRaw] = useState(false);
  const [editing, setEditing] = useState<number | null>(null);
  const [source, setSource] = useState("");
  const [renaming, setRenaming] = useState(false);
  const { fixing, fix } = useFix();

  if (error)
    return (
      <div className="memory-view">
        <Topbar crumbs={[{ to: "/memory", label: t("nav.memory") }]} back="/memory" />
        <Empty kind="search" title={t("memory.gone")} desc={error} />
      </div>
    );
  if (!data)
    return (
      <div className="memory-view">
        <Topbar crumbs={[{ to: "/memory", label: t("nav.memory") }]} back="/memory" />
        <div className="wong-page">
          <Skeleton rows={8} />
        </div>
      </div>
    );

  const n = data.note;
  const editable = !n.error;
  const base = data.sha;
  const findings = n.findings || [];
  const stale = n.status === "stale";

  async function op(name: string, body: object, done?: string) {
    try {
      const out = await noteOp<{ path?: string; sha?: string; op?: string }>(name, { path: n.path, base, ...body }, done, n.name);
      if (out.path && out.path !== n.path) navigate(pagePath(out.path), true);
      else reload();
      return out;
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
      reload();
      throw e;
    }
  }

  async function saveBlock(b: Block | null, text: string) {
    await op("block", { from: b ? b.from : -1, until: b ? b.to : 0, text });
    setEditing(null);
  }

  const knownTags = (lib?.tags || []).map((x) => x.tag);
  const shelves = [...new Set((lib?.notes || []).map((x) => x.shelf))];

  return (
    <div className="memory-view">
      <Topbar crumbs={[{ to: "/memory", label: t("nav.memory") }, { to: "/memory#shelf-" + n.shelf, label: shelfName(n.shelf) }, n.name]} back="/memory">
        <div className="seg inline" role="group" aria-label={t("wong.view")}>
          <button className={raw ? "" : "on"} onClick={() => setRaw(false)} title={t("wong.page")}>
            <Eye size={13} /> <span className="desktop-only">{t("wong.page")}</span>
          </button>
          <button
            className={raw ? "on" : ""}
            onClick={() => {
              setSource(data.content);
              setRaw(true);
            }}
            title="Markdown"
          >
            <Code size={13} /> <span className="desktop-only">Markdown</span>
          </button>
        </div>
        <Menu label={t("wong.actions")} icon={<MoreHorizontal size={15} />}>
          {(close) => (
            <>
              {editable && !n.archived && (
                <button
                  role="menuitem"
                  onClick={() => {
                    close();
                    setRenaming(true);
                  }}
                >
                  <Pencil size={13} /> {t("wong.rename")}
                </button>
              )}
              {editable && !n.archived && (
                <div className="wong-menu-sub">
                  <span className="wong-menu-label">
                    <FolderInput size={13} /> {t("wong.moveTo")}
                  </span>
                  {shelves
                    .filter((s) => s !== n.shelf)
                    .map((s) => (
                      <button
                        key={s}
                        role="menuitem"
                        onClick={() => {
                          close();
                          op("move", { to: s }, t("wong.moved", { shelf: shelfName(s) }));
                        }}
                      >
                        {shelfName(s)}
                      </button>
                    ))}
                </div>
              )}
              <button
                role="menuitem"
                onClick={() => {
                  close();
                  op("archive", { back: !!n.archived }, n.archived ? t("memory.unarchivedOne") : t("memory.archivedOne"));
                }}
              >
                {n.archived ? <ArchiveRestore size={13} /> : <Archive size={13} />} {n.archived ? t("wong.bringBack") : t("memory.archive")}
              </button>
              <button
                role="menuitem"
                onClick={() => {
                  close();
                  copyLink(notePath(n.path), () => toast(t("common.linkCopied")));
                }}
              >
                <Link2 size={13} /> {t("common.copyLink")}
              </button>
              <button
                role="menuitem"
                className="danger"
                onClick={async () => {
                  close();
                  try {
                    await noteOp("delete", { path: n.path }, t("wong.deleted"), n.name);
                    navigate("/memory", true);
                  } catch (e) {
                    toast((e as Error).message, { kind: "error" });
                  }
                }}
              >
                <Trash2 size={13} /> {t("memory.remove")}
              </button>
            </>
          )}
        </Menu>
      </Topbar>
      <div className="scroll">
        <div className="wong-note">
          <article className="wong-page">
            {renaming ? (
              <Inline
                className="memory-title"
                value={n.name}
                open
                onClose={() => setRenaming(false)}
                onSave={async (v) => {
                  await op("rename", { name: v }, t("wong.renamed"));
                }}
              />
            ) : (
              <h1 className="memory-title" onDoubleClick={() => editable && !n.archived && setRenaming(true)}>
                {n.name}
              </h1>
            )}
            {editable ? (
              <Inline
                className="memory-lead"
                value={n.description}
                placeholder={t("wong.addDescription")}
                multiline
                onSave={(v) => op("describe", { description: v }).then(() => {})}
              />
            ) : (
              <p className="memory-lead">{n.description}</p>
            )}
            <div className="wong-props">
              <Prop icon={<Hash size={13} />} label={t("wong.tags")}>
                {editable ? <TagsEditor tags={n.tags || []} known={knownTags} onSave={(tags) => op("props", { tags }).then(() => {})} /> : (n.tags || []).join(", ")}
              </Prop>
              <Prop icon={<Tag size={13} />} label={t("wong.kind")}>
                {editable ? (
                  <Select
                    className="select"
                    value={n.kind || ""}
                    label={t("wong.kind")}
                    placeholder={t("wong.empty")}
                    onChange={(kind) => op("props", { kind })}
                    options={kinds.map((k) => ({ value: k, label: kindName(k) }))}
                  />
                ) : (
                  <KindTag kind={n.kind} />
                )}
              </Prop>
              <Prop icon={<Info size={13} />} label={t("wong.col.status")}>
                {n.status ? <StatusPill status={n.status} n={findings.length} /> : <span className="faint">{t("wong.notVerifiedYet")}</span>}
              </Prop>
              <Prop icon={<CircleCheck size={13} />} label={t("wong.col.verified")}>
                {n.verified ? (
                  <>
                    {day(n.verified)} <span className="faint">· {t("wong.daysAgo", { n: daysAgo(n.verified) })}</span>
                  </>
                ) : (
                  <span className="faint">{t("wong.never", { when: day(n.written) })}</span>
                )}
              </Prop>
              <Prop icon={<Link2 size={13} />} label={t("wong.sources")}>
                <Sources sources={data.sources || []} />
              </Prop>
              {data.applies_to && data.applies_to.length > 0 && (
                <Prop icon={<FileText size={13} />} label={t("wong.appliesTo")}>
                  <span className="wong-chips">
                    {data.applies_to.map((g) => (
                      <code key={g} className="chip">
                        {g}
                      </code>
                    ))}
                  </span>
                </Prop>
              )}
              {n.pending && (
                <Prop icon={<HistoryIcon size={13} />} label={t("wong.pendingLabel")}>
                  <span className="tag tint orange">{t("memory.pending", { what: n.pending })}</span>
                </Prop>
              )}
              <Prop icon={<Globe size={13} />} label={t("wong.scope")}>
                {data.scope || <span className="faint">{t("wong.empty")}</span>}
                {n.local && <span className="tag">{t("memory.local")}</span>}
              </Prop>
              <Prop icon={<FileText size={13} />} label={t("wong.file")}>
                <code className="chip">{n.path}</code>
              </Prop>
            </div>
            {n.archived && (
              <div className="wong-callout gray">
                <Archive size={15} />
                <div>
                  <p>
                    <b>{t("wong.archivedNote")}</b> {t("wong.archivedNoteDesc")}
                  </p>
                  <button className="btn" onClick={() => op("archive", { back: true }, t("memory.unarchivedOne"))}>
                    <ArchiveRestore size={13} /> {t("wong.bringBack")}
                  </button>
                </div>
              </div>
            )}
            {n.error && (
              <div className="wong-callout red">
                <TriangleAlert size={15} />
                <p>
                  <b>{t("wong.noParse")}</b> {t("wong.noParseDesc")}
                </p>
              </div>
            )}
            {data.superseded_by.length > 0 && (
              <div className="wong-callout gray">
                <Info size={15} />
                <p>
                  <b>{t("wong.superseded")}</b>{" "}
                  {data.superseded_by.map((r, i) => (
                    <span key={r.path}>
                      {i > 0 && ", "}
                      <a {...link(notePath(r.path))}>{r.name}</a>
                    </span>
                  ))}
                  . {t("wong.supersededDesc")}
                </p>
              </div>
            )}
            {findings.length > 0 && (
              <div className={"wong-callout " + (stale ? "red" : "yellow")}>
                <TriangleAlert size={15} />
                <div>
                  {findings.length === 1 ? (
                    <p>
                      <b>{stale ? t("wong.contradicts") : t("wong.mayBeOld")}</b> {findings[0].deploy ? t("upkeep.deploy") : findingText(findings[0].message)}.
                      <br />
                      <span className="faint mono">{findings[0].ref}</span>
                    </p>
                  ) : (
                    <>
                      <p>
                        <b>{stale ? t("wong.contradictsN") : t("wong.mayBeOldN")}</b> · {findings.length}
                      </p>
                      <ul className="wong-findings">
                        {findings.map((f, i) => (
                          <li key={i}>
                            {f.deploy ? t("upkeep.deploy") : findingText(f.message)} <span className="faint mono">· {f.ref}</span>
                          </li>
                        ))}
                      </ul>
                    </>
                  )}
                  <p className="faint">{t("wong.fixHint")}</p>
                  {findings.some((f) => !f.deploy) && (
                    <button
                      className="btn"
                      disabled={!!fixing}
                      onClick={() => fix({ path: n.path, name: n.name, shelf: n.shelf, stale, findings: findings as UpkeepNote["findings"] })}
                    >
                      <Wrench size={13} /> {fixing ? t("upkeep.fixing") : t("upkeep.fix")}
                    </button>
                  )}
                </div>
              </div>
            )}
            <hr className="wong-divider" />
            {raw ? (
              <div className="memory-edit">
                <textarea className="input mono" value={source} onChange={(e) => setSource(e.target.value)} spellCheck={false} />
                <div className="memory-edit-foot">
                  <span className="faint">{t("wong.rawHint")}</span>
                  <button className="btn quiet" onClick={() => setRaw(false)}>
                    {t("common.cancel")}
                  </button>
                  <button
                    className="btn primary"
                    disabled={source === data.content}
                    onClick={() =>
                      op("save", { content: source }, t("memory.saved")).then(
                        () => setRaw(false),
                        () => {},
                      )
                    }
                  >
                    {t("settings.save")}
                  </button>
                </div>
              </div>
            ) : editable ? (
              <div className="wong-blocks answer">
                {(data.blocks || []).map((b, i) =>
                  editing === i ? (
                    <BlockEditor key={b.from} text={b.text} onSave={(text) => saveBlock(b, text)} onCancel={() => setEditing(null)} />
                  ) : (
                    <div
                      key={b.from}
                      className="wong-blk"
                      onClick={(e) => {
                        if ((e.target as HTMLElement).closest("a, button, input")) return;
                        if (window.getSelection()?.toString()) return;
                        setEditing(i);
                      }}
                    >
                      <Markdown text={linked(b.text)} />
                    </div>
                  ),
                )}
                {editing === -1 ? (
                  <BlockEditor text="" onSave={(text) => saveBlock(null, text)} onCancel={() => setEditing(null)} />
                ) : (
                  <button className="wong-add-blk" onClick={() => setEditing(-1)}>
                    <Plus size={13} /> {(data.blocks || []).length ? t("wong.addBlock") : t("wong.writeSomething")}
                  </button>
                )}
              </div>
            ) : (
              <pre className="wong-raw">{data.content}</pre>
            )}
          </article>
          <aside className="wong-aside">
            {data.graph.nodes.length > 1 && (
              <section>
                <h2>
                  <Waypoints size={13} /> {t("wong.localGraph")}
                </h2>
                <LocalGraph data={data.graph} focus={n.path} />
              </section>
            )}
            <section>
              <h2>
                <ArrowUpRight size={13} /> {t("wong.links")} <span className="faint">{data.links.length}</span>
              </h2>
              <Refs items={data.links} empty={t("wong.noLinks")} />
            </section>
            <section>
              <h2>
                <Link2 size={13} /> {t("wong.mentions")} <span className="faint">{data.mentions.length}</span>
              </h2>
              <Refs items={data.mentions} empty={t("wong.noMentions")} />
            </section>
            {data.related && data.related.length > 0 && (
              <section>
                <h2>
                  <Hash size={13} /> {t("wong.related")} <span className="faint">{data.related.length}</span>
                </h2>
                <Refs items={data.related} empty="" />
              </section>
            )}
            <section>
              <h2>
                <HistoryIcon size={13} /> {t("memory.history")} <span className="faint">{data.history.length}</span>
              </h2>
              <ol className="wong-timeline">
                {data.history.map((c, i) => (
                  <li key={c.seq}>
                    <p>
                      <ActionPill action={c.action} />
                      <Delta plus={c.plus} minus={c.minus} />
                    </p>
                    <p className="faint">
                      {c.machine} · <When at={c.at} />
                    </p>
                    <p className="wong-timeline-acts">
                      <a className="btn quiet small" {...link("/memory/changes/" + c.seq)}>
                        <GitCompare size={12} /> {t("wong.compare")}
                      </a>
                      {i === 0 && c.latest && data.history.length > 1 && (
                        <button
                          className="btn quiet small"
                          onClick={() =>
                            api("/wong/changes/" + c.seq + "/undo", {})
                              .then(() => {
                                changed();
                                toast(t("wong.undone"));
                              })
                              .catch((e) => toast((e as Error).message, { kind: "error" }))
                          }
                        >
                          <Undo2 size={12} /> {t("wong.undo")}
                        </button>
                      )}
                    </p>
                  </li>
                ))}
              </ol>
            </section>
          </aside>
        </div>
      </div>
    </div>
  );
}
