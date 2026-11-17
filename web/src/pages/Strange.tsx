import { Archive, ArchiveRestore, ArrowLeft, ArrowRight, Download, Info, LayoutGrid, Link2, SquareTerminal, MessageCircle, MoreHorizontal, Newspaper, Pencil, Pin, PinOff, Search, SquarePen, Trash2, X } from "lucide-react";
import { Fragment, useEffect, useRef, useState } from "react";
import { api, changed, useData, useLive, usePaged, type Attached, type Conversation, type ConversationLine, type Part, type Proposal, type Status } from "../api";
import { Chip, Composer, modelName, type Command } from "../components/Composer";
import { Orbit, StrangeMark } from "../components/Orbit";
import { ProposalCard } from "../components/Proposal";
import { SecretForm, secretAsked } from "../components/SecretForm";
import { Answer, withPart, Working } from "../components/Turn";
import { dismiss, later, toast } from "../components/Toast";
import { contextMenu } from "../components/ContextMenu";
import { copyLink, Menu } from "../components/Menu";
import { discardSession, sessionToTask } from "../components/sessionActions";
import { More } from "../components/More";
import { Topbar } from "../components/Topbar";
import { ago } from "../format";
import { t, tn } from "../i18n";
import { currentProject, scoped, useProject } from "../project";
import { link, navigate, query } from "../router";

type Me = { strange?: { model: string; effort: string } };

const refs = (attached: Attached[]) => attached.map((a) => ({ kind: a.kind, ref: a.ref }));

export function DigestDialog({ onClose }: { onClose: () => void }) {
  const [ask, setAsk] = useState("");
  const [since, setSince] = useState("");
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  async function go() {
    setBusy(true);
    try {
      const c = await api<ConversationLine>("/digests", { ask, since, project: currentProject() });
      onClose();
      navigate("/strange/" + c.id);
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }
  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()} onKeyDown={(e) => e.key === "Escape" && onClose()}>
      <div className="dialog" role="dialog">
        <div className="dialog-head">
          <Newspaper size={14} />
          <span style={{ color: "var(--text)" }}>{t("strange.digest")}</span>
          <button className="icon-btn close" onClick={onClose} aria-label={t("common.close")}>
            <X size={15} />
          </button>
        </div>
        <div className="dialog-body">
          <textarea className="big" style={{ minHeight: 90 }} placeholder={t("strange.digestAsk")} value={ask} autoFocus onChange={(e) => setAsk(e.target.value)} />
        </div>
        <div className="dialog-props">
          <span className="faint" style={{ alignSelf: "center", fontSize: 12 }}>
            {t("strange.digestSince")}
          </span>
          <div className="seg">
            {["", "24h", "3d", "7d"].map((v) => (
              <button key={v} className={since === v ? "on" : ""} onClick={() => setSince(v)}>
                {v || t("strange.digestSinceHint")}
              </button>
            ))}
          </div>
        </div>
        {error && (
          <div style={{ padding: "0 16px 12px" }}>
            <div className="error">{error}</div>
          </div>
        )}
        <div className="dialog-foot">
          <div className="right">
            <button className="btn quiet" onClick={onClose}>
              {t("common.cancel")}
            </button>
            <button className="btn primary" disabled={busy} onClick={go}>
              <Newspaper size={13} /> {t("strange.digestGo")}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

const after = (c: ConversationLine) => c.updated + "," + c.id;

// home is where a conversation lives in the app: Strange's under /strange, sessions under /sessions.
export function home(kind?: string) {
  return kind === "session" ? "/sessions" : "/strange";
}

// arrange renames, pins, archives or deletes a conversation; archiving and deleting can be taken back from the toast.
export async function arrange(c: ConversationLine, change: { title?: string; pinned?: boolean; archived?: boolean; delete?: boolean }, current?: string) {
  const go = () => api(`/conversations/${c.id}/arrange`, change).then(() => changed());
  try {
    if (change.delete) {
      later(t("strange.deleting", { title: c.title || "…" }), async () => {
        await go();
        if (current === c.id) navigate(home(c.kind), true);
      });
      return;
    }
    await go();
    if (change.archived !== undefined) {
      const id: number = toast(change.archived ? t("strange.archived") : t("strange.unarchived"), {
        sub: c.title,
        undo: () => {
          dismiss(id);
          api(`/conversations/${c.id}/arrange`, { archived: !change.archived }).then(() => changed());
        },
      });
      if (change.archived && current === c.id) navigate(home(c.kind), true);
    }
  } catch (e) {
    toast((e as Error).message, { kind: "error" });
  }
}

// chatCommands are what the user can do from Strange's composer with a / command.
function chatCommands(c?: ConversationLine): Command[] {
  const out: Command[] = [
    { name: "nueva", desc: t("cmd.new"), run: () => navigate("/strange/new") },
    { name: "trabajo", desc: t("cmd.task"), takes: true, run: (rest) => window.dispatchEvent(new CustomEvent("kamar:newtask", { detail: rest })) },
    {
      name: "sesion",
      desc: t("cmd.session"),
      takes: true,
      run: (rest) => {
        try {
          if (rest) localStorage.setItem("kamar:draft:session:new", rest);
        } catch {
          /* the text just does not carry over */
        }
        navigate("/sessions/new");
      },
    },
    { name: "resumen", desc: t("cmd.digest"), run: () => window.dispatchEvent(new Event("kamar:digest")) },
  ];
  if (c) out.push({ name: "exportar", desc: t("strange.export"), run: () => exportMarkdown(c) });
  return out;
}

// exportMarkdown saves a conversation as a markdown file: who said what, and when.
async function exportMarkdown(c: ConversationLine) {
  try {
    const full = await api<Conversation>("/conversations/" + c.id);
    const who: Record<string, string> = { user: t("strange.you"), strange: "Strange", agent: t("strange.agentName"), kamar: "Kamar" };
    const parts = [`# ${full.title || c.id}`, ""];
    for (const m of full.messages) {
      parts.push(`**${who[m.role] || m.role}** · ${new Date(m.at).toLocaleString()}`, "", m.text.trim(), "");
    }
    const blob = new Blob([parts.join("\n")], { type: "text/markdown;charset=utf-8" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = (full.title || c.id).replace(/[^\p{L}\p{N}]+/gu, "-").replace(/^-|-$/g, "").slice(0, 60).toLowerCase() + ".md";
    document.body.appendChild(a);
    a.click();
    a.remove();
    window.setTimeout(() => URL.revokeObjectURL(a.href), 2000);
  } catch (e) {
    toast((e as Error).message, { kind: "error" });
  }
}

// ConvItems are what a conversation or a session can do, in its menu and on a right click.
export function ConvItems({ c, current, onRename, close }: { c: ConversationLine; current?: string; onRename: () => void; close: () => void }) {
  return (
    <>
      {c.kind === "session" && (
        <>
          <button role="menuitem" onClick={() => { close(); sessionToTask(c); }}>
            <LayoutGrid size={13} /> {t("sessions.toTask")}
          </button>
          {!c.archived && (
            <button role="menuitem" className="danger" disabled={c.busy} onClick={() => { close(); discardSession(c, current); }}>
              <Trash2 size={13} /> {t("sessions.discard")}
            </button>
          )}
          <div className="menu-sep" />
        </>
      )}
      <button role="menuitem" onClick={() => { close(); onRename(); }}>
        <Pencil size={13} /> {t("strange.rename")}
      </button>
      {!c.archived && (
        <button role="menuitem" onClick={() => { close(); arrange(c, { pinned: !c.pinned }, current); }}>
          {c.pinned ? <PinOff size={13} /> : <Pin size={13} />} {c.pinned ? t("strange.unpin") : t("strange.pin")}
        </button>
      )}
      <button role="menuitem" onClick={() => { close(); arrange(c, { archived: !c.archived }, current); }}>
        {c.archived ? <ArchiveRestore size={13} /> : <Archive size={13} />} {c.archived ? t("strange.unarchive") : t("strange.archive")}
      </button>
      <button role="menuitem" onClick={() => { close(); copyLink(home(c.kind) + "/" + c.id, () => toast(t("common.linkCopied"))); }}>
        <Link2 size={13} /> {t("common.copyLink")}
      </button>
      <button role="menuitem" onClick={() => { close(); exportMarkdown(c); }}>
        <Download size={13} /> {t("strange.export")}
      </button>
      <button role="menuitem" className="danger" onClick={() => { close(); arrange(c, { delete: true }, current); }}>
        <Trash2 size={13} /> {t("strange.delete")}
      </button>
    </>
  );
}

export function ConvMenu({ c, current, onRename }: { c: ConversationLine; current?: string; onRename: () => void }) {
  return (
    <Menu label={t("strange.actions")} icon={<MoreHorizontal size={14} />}>
      {(close) => <ConvItems c={c} current={current} onRename={onRename} close={close} />}
    </Menu>
  );
}

function Item({ c, id, project }: { c: ConversationLine; id?: string; project: string }) {
  const [renaming, setRenaming] = useState(false);
  const [title, setTitle] = useState(c.title);
  if (renaming)
    return (
      <div className="conv on">
        <MessageCircle size={14} />
        <input
          className="conv-rename"
          value={title}
          autoFocus
          onChange={(e) => setTitle(e.target.value)}
          onBlur={() => {
            setRenaming(false);
            if (title.trim() && title !== c.title) arrange(c, { title });
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter") (e.target as HTMLInputElement).blur();
            if (e.key === "Escape") {
              setTitle(c.title);
              setRenaming(false);
            }
          }}
        />
      </div>
    );
  return (
    <a
      className={"conv" + (c.id === id ? " on" : "")}
      {...link(home(c.kind) + "/" + c.id)}
      {...contextMenu((close) => (
        <ConvItems
          c={c}
          current={id}
          close={close}
          onRename={() => {
            setTitle(c.title);
            setRenaming(true);
          }}
        />
      ))}
    >
      {c.busy ? <Orbit size={14} state="thinking" /> : c.kind === "digest" ? <Newspaper size={14} /> : c.pinned ? <Pin size={14} /> : c.kind === "session" ? <SquareTerminal size={14} /> : <MessageCircle size={14} />}
      <div className="lines">
        <div className="t">
          {c.title || "…"}
          {c.id !== id && !c.busy && c.kind !== "digest" && seen()[c.id] && c.updated > seen()[c.id] && <span className="unread-dot" title={t("strange.unread")} />}
        </div>
        <div className="m">
          <span>{ago(c.updated)}</span>
          {c.kind === "session" && c.repo && <span className="conv-project">· {c.repo}{c.machine ? " · " + c.machine : ""}</span>}
          {c.kind !== "session" && !project && c.project && <span className="conv-project">· {c.project}</span>}
          {c.waiting > 0 && <span className="waiting">· {tn("strange.waiting", c.waiting)}</span>}
        </div>
      </div>
    </a>
  );
}

export function List({ id, onDigest, kind = "chat" }: { id?: string; onDigest?: () => void; kind?: "chat" | "session" }) {
  const project = useProject();
  const [q, setQ] = useState("");
  const [words, setWords] = useState("");
  const [archived, setArchived] = useState(false);
  useEffect(() => {
    const timer = window.setTimeout(() => setWords(q.trim()), 250);
    return () => window.clearTimeout(timer);
  }, [q]);
  const base = "/conversations?" + new URLSearchParams({ kind, project: project || "", q: words, ...(archived ? { archived: "1" } : {}) }).toString();
  const { items, more, loading, loadMore, error } = usePaged<ConversationLine>(base, after, 40);
  const { data: pinned } = useData<ConversationLine[]>(archived || words ? null : `/conversations?kind=${kind}&pinned=1&limit=200&project=` + encodeURIComponent(project || ""));
  return (
    <div className="convs">
      <div className="topbar">
        <div className="crumbs">
          <span className={"here" + (archived ? "" : " desktop-only")}>{archived ? t("strange.archivedTitle") : kind === "session" ? t("nav.sessions") : t("nav.strange")}</span>
          {!archived && (
            <div className="seg mobile-only conv-kinds" role="tablist">
              <a className={kind === "chat" ? "on" : ""} {...link("/strange")}>
                <MessageCircle size={13} /> {t("nav.strange")}
              </a>
              <a className={kind === "session" ? "on" : ""} {...link("/sessions")}>
                <SquareTerminal size={13} /> {t("nav.sessions")}
              </a>
            </div>
          )}
        </div>
        <div className="right">
          {onDigest && (
            <button className="icon-btn" onClick={onDigest} title={t("strange.digest")} aria-label={t("strange.digest")}>
              <Newspaper size={15} />
            </button>
          )}
          <a className="icon-btn" {...link(home(kind) + "/new")} title={kind === "session" ? t("sessions.new") : t("strange.new")} aria-label={t("strange.new")}>
            <SquarePen size={15} />
          </a>
        </div>
      </div>
      <label className="conv-search">
        <Search size={13} className="faint" />
        <input type="search" placeholder={t("strange.search")} value={q} onChange={(e) => setQ(e.target.value)} />
      </label>
      <div className="convs-list">
        {error && <div className="conv-group error-text">{t("common.error", { why: error })}</div>}
        {pinned && pinned.length > 0 && (
          <>
            <div className="conv-group">{t("strange.pinned")}</div>
            {pinned.map((c) => <Item key={c.id} c={c} id={id} project={project} />)}
          </>
        )}
        {items && items.length === 0 && (
          <div className="conv-group">{words ? t("strange.noMatch") : archived ? (kind === "session" ? t("sessions.noArchived") : t("strange.noArchived")) : kind === "session" ? t("sessions.none") : t("strange.none")}</div>
        )}
        {items && items.length > 0 && !archived && pinned && pinned.length > 0 && <div className="conv-group">{t("strange.recent")}</div>}
        {items?.map((c) => <Item key={c.id} c={c} id={id} project={project} />)}
        <More more={more} loading={loading} onMore={loadMore} />
        <button className="conv-group conv-toggle" onClick={() => setArchived(!archived)}>
          {archived ? <ArrowLeft size={12} /> : <Archive size={12} />}{" "}
          {kind === "session"
            ? archived
              ? t("sessions.backToSessions")
              : t("sessions.seeArchived")
            : archived
              ? t("strange.backToChats")
              : t("strange.seeArchived")}
        </button>
      </div>
    </div>
  );
}

type Entry =
  | { kind: "message"; key: string; role: string; text: string; tools?: Part[]; context?: Attached[]; model?: string }
  | { kind: "proposal"; key: string; proposal: Proposal };

// forStrange are kamar's notes that only tell Strange what the user decided, which the cards already show.
const forStrange = /^(The user (approved|rejected) your proposal|Your proposal )/;

// timeline puts each proposal after the reply of Strange's that made it.
// timeline puts a conversation's messages and proposals in order; with since, what the user said during the turn
// under way, which its agent reads as it works, is set apart to show after the turn's steps.
function timeline(c: Conversation, since?: string): { before: Entry[]; during: { text: string }[] } {
  const out: Entry[] = [];
  const during: { text: string }[] = [];
  const left = [...c.proposals];
  const lastAnswer = since ? Math.max(0, ...c.messages.filter((m) => m.role !== "user").map((m) => m.seq)) : 0;
  const firstOfTurn = since ? c.messages.find((m) => m.role === "user" && m.seq > lastAnswer)?.seq : undefined;
  for (const m of c.messages) {
    if (m.role === "kamar" && forStrange.test(m.text)) continue;
    if (c.kind === "session" && firstOfTurn !== undefined && m.role === "user" && m.seq > firstOfTurn) {
      during.push({ text: m.text });
      continue;
    }
    out.push({ kind: "message", key: "m" + m.seq, role: m.role, text: m.text, tools: m.tools, context: m.context, model: m.model });
    if (m.role === "strange") {
      while (left.length && left[0].created <= m.at) {
        const p = left.shift()!;
        out.push({ kind: "proposal", key: "p" + p.id, proposal: p });
      }
    }
  }
  left.forEach((p) => out.push({ kind: "proposal", key: "p" + p.id, proposal: p }));
  return { before: out, during };
}

// Chat is a conversation, with Strange or in a session; a session adds its own header, menu items and changes pane.
export function Chat({
  id,
  header,
  pane,
  strip,
  hint,
}: {
  id: string;
  header?: (c: Conversation) => React.ReactNode;
  pane?: (c: Conversation) => React.ReactNode;
  strip?: (c: Conversation) => React.ReactNode;
  hint?: string;
}) {
  const { data: c, error, reload } = useData<Conversation>("/conversations/" + id);
  const { data: me } = useData<Me>("/me");
  const [live, setLive] = useState<Part[]>([]);
  const [sent, setSent] = useState<{ text: string; context: Attached[] }>();
  const [answering, setAnswering] = useState(false);
  const [since, setSince] = useState(new Date().toISOString());
  const [failed, setFailed] = useState<string>();
  const [draft, setDraft] = useState<string>();
  const [renaming, setRenaming] = useState<string>();
  const [queued, setQueued] = useState<{ text: string; context: Attached[] }[]>([]);
  const [told, setTold] = useState<string[]>([]);
  const scroll = useRef<HTMLDivElement>(null);

  useLive((e) => {
    if (e.data?.conversation !== id) return;
    if (e.type === "strange") setLive((l) => withPart(l, e.data as Part));
    if (e.type === "turn" && e.data.state === "started") {
      setAnswering(true);
      setSince(new Date().toISOString());
    }
    if (e.type === "turn" && e.data.state === "done") {
      setAnswering(false);
      if (e.data.error) setFailed(e.data.error);
      reload();
    }
  });

  const restored = useRef(false);
  useEffect(() => {
    if (!c) return;
    if (c.live && !restored.current) {
      restored.current = true;
      setLive((l) => (l.length >= c.live!.parts.length ? l : c.live!.parts));
      setSince(c.live.since);
    }
    if (!c.busy && !answering) {
      setLive([]);
      restored.current = false;
    }
    if (sent && c.messages.some((m) => m.role === "user" && m.text === sent.text)) setSent(undefined);
    if (told.length) setTold((l) => l.filter((x) => !c.messages.some((m) => m.role === "user" && m.text === x)));
  }, [c, answering, sent]);

  const busy = answering || !!c?.busy;
  useEffect(() => {
    const el = scroll.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [c, live.length, sent]);

  async function send(text: string, attached: Attached[]) {
    if (busy && c?.kind === "session") {
      // A session's agent reads it while it works, or in a turn of its own right after.
      setTold((l) => [...l, text]);
      try {
        await api(`/conversations/${id}/messages`, { text });
        reload();
      } catch (e) {
        setTold((l) => l.filter((x) => x !== text));
        setFailed((e as Error).message);
        setDraft(text);
      }
      return;
    }
    if (busy) {
      setQueued((q) => [...q, { text, context: attached }]);
      return;
    }
    setSent({ text, context: attached });
    setFailed(undefined);
    setAnswering(true);
    setSince(new Date().toISOString());
    try {
      await api(`/conversations/${id}/messages`, { text, context: refs(attached) });
    } catch (e) {
      setAnswering(false);
      setSent(undefined);
      setFailed((e as Error).message);
      setDraft(text);
    }
  }

  useEffect(() => {
    if (busy || queued.length === 0) return;
    const [next, ...rest] = queued;
    setQueued(rest);
    send(next.text, next.context);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [busy, queued]);

  useEffect(() => {
    if (c?.updated) markSeen(c.id, c.updated);
  }, [c?.id, c?.updated]);

  const lastUser = c ? [...c.messages].reverse().find((m) => m.role === "user") : undefined;

  async function choose(model: string, effort: string) {
    try {
      await api(`/conversations/${id}/settings`, { model, effort });
      reload();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }

  async function stop() {
    try {
      await api(`/conversations/${id}/stop`, {});
      toast(t("toast.strangeStopped"), { kind: "info" });
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }

  return (
    <div className="chat">
      <Topbar crumbs={[{ to: home(c?.kind), label: c?.kind === "session" ? t("nav.sessions") : t("nav.strange") }, c?.title || "…"]} back={home(c?.kind)}>
        {c && header?.(c)}
        {c && <ConvMenu c={c} current={id} onRename={() => setRenaming(c.title || "")} />}
      </Topbar>
      {c && strip?.(c)}
      {renaming !== undefined && c && (
        <div className="chat-rename">
          <input
            className="input"
            autoFocus
            value={renaming}
            onChange={(e) => setRenaming(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                if (renaming.trim()) arrange(c, { title: renaming });
                setRenaming(undefined);
              }
              if (e.key === "Escape") setRenaming(undefined);
            }}
            onBlur={() => setRenaming(undefined)}
          />
        </div>
      )}
      {c && pane ? (
        pane(c)
      ) : (
      <>
      <div className="chat-scroll" ref={scroll}>
        <div className="chat-inner">
          {error && <div className="error">{error}</div>}
          {c &&
            timeline(c, busy ? since : undefined).before.map((e) => (
              <Fragment key={e.key}>
                {e.kind === "proposal" ? (
                  <ProposalCard proposal={e.proposal} onDecided={reload} onReply={() => setDraft(t("strange.aboutProposal"))} />
                ) : e.role === "user" ? (
                  <UserMessage text={e.text} context={e.context} onEdit={() => {
                      setDraft(undefined);
                      window.setTimeout(() => setDraft(e.text), 0);
                    }} />
                ) : e.role === "strange" || e.role === "agent" ? (
                  <>
                  <Answer
                    text={(c.kind === "session" && e.key === lastKey(c) && !busy && secretAsked(e.text)?.says) || e.text}
                    tools={e.tools}
                    model={e.model}
                    modelLabel={e.model ? modelName(e.model) : undefined}
                    onRetry={!busy && lastUser && e.key === lastKey(c) ? () => send(lastUser.text, lastUser.context || []) : undefined}
                  />
                  {c.kind === "session" && e.key === lastKey(c) && !busy && (() => {
                    const ask = secretAsked(e.text);
                    return ask && <SecretForm name={ask.name} why={ask.why} path={`/sessions/${c.id}/secret`} />;
                  })()}
                  </>
                ) : (
                  <div className="msg-note">
                    <Info size={13} style={{ flex: "none" }} />
                    <span>{e.text === "The user stopped this answer." ? t("strange.stoppedNote") : e.text}</span>
                  </div>
                )}
              </Fragment>
            ))}
          {sent && <UserMessage text={sent.text} context={sent.context} />}
          {busy && <Working parts={live} since={since} />}
          {busy &&
            c &&
            [...timeline(c, since).during.map((e) => e.text), ...told.filter((x) => !timeline(c, since).during.some((e) => e.text === x))].map((text, i) => (
              <UserMessage key={"told" + i} text={text} />
            ))}
          {queued.map((q, i) => (
            <div className="msg-user-wrap queued" key={i}>
              <div className="msg-user">{q.text}</div>
              <div className="queued-foot faint">
                {t("strange.queued")}
                <button className="icon-btn" onClick={() => setQueued(queued.filter((_, j) => j !== i))} aria-label={t("common.close")}>
                  <X size={12} />
                </button>
              </div>
            </div>
          ))}
          {failed && <div className="error">{t("strange.error", { why: failed })}</div>}
        </div>
      </div>
      <Composer busy={busy} queue storeKey={"strange:" + id} onSend={send} onStop={stop} draft={draft} model={c?.model} effort={c?.effort} fallback={me?.strange?.model} onModel={choose} placeholder={hint} busyHint={c?.kind === "session" ? t("sessions.busyHint") : undefined} commands={c?.kind === "session" ? undefined : chatCommands(c)} />
      </>
      )}
    </div>
  );
}

// lastKey is the key of the conversation's last message of Strange's, the one a retry replaces.
function lastKey(c?: Conversation): string | undefined {
  const m = c && [...c.messages].reverse().find((x) => x.role === "strange" || x.role === "agent");
  return m ? "m" + m.seq : undefined;
}

function seen(): Record<string, string> {
  try {
    return JSON.parse(localStorage.getItem("kamar:seen") || "{}");
  } catch {
    return {};
  }
}

// markSeen remembers that the user has read a conversation as far as it went then.
function markSeen(id: string, updated: string) {
  try {
    const all = seen();
    if (all[id] === updated) return;
    all[id] = updated;
    localStorage.setItem("kamar:seen", JSON.stringify(all));
  } catch {
    /* unread marks just do not stay */
  }
}

function UserMessage({ text, context, onEdit }: { text: string; context?: Attached[]; onEdit?: () => void }) {
  return (
    <div className="msg-user-wrap">
      {context && context.length > 0 && (
        <div className="chips sent">
          {context.map((a) => (
            <Chip key={a.kind + a.ref} a={a} />
          ))}
        </div>
      )}
      <div className="msg-user">{text}</div>
      {onEdit && (
        <button className="icon-btn msg-edit" onClick={onEdit} title={t("strange.editResend")} aria-label={t("strange.editResend")}>
          <Pencil size={12} />
        </button>
      )}
    </div>
  );
}

// starters are first questions built from what is happening now, not generic prompts.
function starters(s?: Status): string[] {
  const out: string[] = [t("strange.s1")];
  if (s?.pending_merge.open) out.push(t("strange.sMerge", { n: s.pending_merge.open }));
  const asking = s?.waiting_for_user?.[0];
  if (asking) out.push(t("strange.sAsks", { task: asking.task }));
  const stuck = s?.ended_last_day.find((x) => x.state === "needs_human");
  if (stuck) out.push(t("strange.sStuck", { task: stuck.task }));
  const rel = s?.latest_releases[0];
  if (rel) out.push(t("strange.sRelease", { name: rel.name }));
  if (out.length < 4) out.push(t("strange.s4"));
  return out.slice(0, 4);
}

function preset(): Attached[] {
  try {
    const v = JSON.parse(query("ctx") || "[]");
    return Array.isArray(v) ? v : [];
  } catch {
    return [];
  }
}

function Start() {
  const project = useProject();
  const { data: s } = useData<Status>(scoped("/status", project));
  const { data: me } = useData<Me>("/me");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [model, setModel] = useState({ model: "", effort: "" });
  const [initial] = useState(preset);
  async function start(text: string, attached: Attached[] = []) {
    setBusy(true);
    try {
      const c = await api<ConversationLine>("/conversations", { text, model: model.model, effort: model.effort, context: refs(attached), project });
      navigate("/strange/" + c.id, true);
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }
  return (
    <div className="chat">
      <Topbar crumbs={[{ to: "/strange", label: t("nav.strange") }, t("strange.new")]} back="/strange" />
      <div className="chat-scroll">
        <div className="chat-blank">
          <StrangeMark size={52} state={busy ? "thinking" : "idle"} />
          <h2>{t("strange.hello")}</h2>
          <p>{t("strange.empty")}</p>
          {project && (
            <div className="in-project">
              <span className="project-mark">{project[0].toUpperCase()}</span>
              {t("strange.inProject", { project })}
            </div>
          )}
          <div className="starters">
            {(initial.length > 1
              ? [t("strange.sCtxHowN"), t("strange.sCtxLeftN"), t("strange.sCtxDoN")]
              : initial.length
                ? [t("strange.sCtxHow"), t("strange.sCtxLeft"), t("strange.sCtxDo")]
                : starters(s)
            ).map((q) => (
              <button key={q} disabled={busy} onClick={() => start(q, initial)}>
                <MessageCircle size={14} />
                {q}
                <ArrowRight size={13} className="arrow faint" />
              </button>
            ))}
          </div>
          {error && <div className="error" style={{ marginTop: 14 }}>{error}</div>}
        </div>
      </div>
      <Composer
        busy={busy}
        onSend={start}
        initial={initial}
        model={model.model}
        effort={model.effort}
        fallback={me?.strange?.model}
        onModel={(m, e) => setModel({ model: m, effort: e })}
        commands={chatCommands()}
      />
    </div>
  );
}

export function Strange({ id, onDigest }: { id?: string; onDigest: () => void }) {
  return (
    <div className={"strange" + (id ? " chatting" : "")}>
      <List id={id} onDigest={onDigest} />
      {id && id !== "new" ? <Chat id={id} key={id} /> : <Start />}
    </div>
  );
}
