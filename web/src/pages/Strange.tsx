import { ArrowRight, ArrowUp, ChevronRight, Info, MessageCircle, Newspaper, SquarePen, Square, X } from "lucide-react";
import { Fragment, useEffect, useLayoutEffect, useRef, useState } from "react";
import { api, useData, useLive, type Conversation, type ConversationLine, type Part, type Proposal, type Status } from "../api";
import { Markdown } from "../components/Markdown";
import { Orbit, StrangeMark, type OrbitState } from "../components/Orbit";
import { ProposalCard } from "../components/Proposal";
import { useTick } from "../components/TaskRow";
import { toast } from "../components/Toast";
import { Topbar } from "../components/Topbar";
import { ago, clock } from "../format";
import { t, tn } from "../i18n";
import { link, navigate } from "../router";

// verb says what a tool of Strange's does, now or done: "Listing pull requests", "Listed pull requests".
function verb(tool: string | undefined, done: boolean): string {
  const key = ("tool." + tool + (done ? ".done" : ".doing")) as any;
  const said = t(key);
  return said === key ? (tool || "") : said;
}

function Composer({ busy, onSend, onStop, draft }: { busy: boolean; onSend: (text: string) => void; onStop?: () => void; draft?: string }) {
  const [text, setText] = useState("");
  const ref = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    if (draft) {
      setText(draft);
      ref.current?.focus();
    }
  }, [draft]);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = Math.min(el.scrollHeight, 220) + "px";
  }, [text]);
  useEffect(() => ref.current?.focus(), []);
  function send() {
    if (!text.trim() || busy) return;
    onSend(text.trim());
    setText("");
  }
  return (
    <div className="composer">
      <div className="composer-box">
        <textarea
          ref={ref}
          rows={1}
          value={text}
          enterKeyHint="send"
          placeholder={busy ? t("strange.placeholderBusy") : t("strange.placeholder")}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              send();
            } else if (e.key === "Escape" && busy && onStop) {
              onStop();
            }
          }}
        />
        <div className="composer-foot">
          <span className="desktop-only">{busy ? t("strange.keysBusy") : t("strange.keys")}</span>
          {busy && onStop ? (
            <button className="send stop" onClick={onStop} aria-label={t("strange.stop")}>
              <Square size={11} fill="currentColor" />
            </button>
          ) : (
            <button className="send" disabled={!text.trim()} onClick={send} aria-label={t("strange.send")}>
              <ArrowUp size={15} />
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

export function DigestDialog({ onClose }: { onClose: () => void }) {
  const [ask, setAsk] = useState("");
  const [since, setSince] = useState("");
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  async function go() {
    setBusy(true);
    try {
      const c = await api<ConversationLine>("/digests", { ask, since });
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

function List({ id, onDigest }: { id?: string; onDigest: () => void }) {
  const { data } = useData<ConversationLine[]>("/conversations");
  const chats = (data || []).filter((c) => c.kind === "chat");
  const digests = (data || []).filter((c) => c.kind === "digest");
  const item = (c: ConversationLine) => (
    <a key={c.id} className={"conv" + (c.id === id ? " on" : "")} {...link("/strange/" + c.id)}>
      {c.busy ? <Orbit size={14} state="thinking" /> : c.kind === "digest" ? <Newspaper size={14} /> : <MessageCircle size={14} />}
      <div className="lines">
        <div className="t">{c.title || "…"}</div>
        <div className="m">
          <span>{ago(c.updated)}</span>
          {c.waiting > 0 && <span className="waiting">· {tn("strange.waiting", c.waiting)}</span>}
        </div>
      </div>
    </a>
  );
  return (
    <div className="convs">
      <div className="topbar">
        <div className="crumbs">
          <span className="here">{t("nav.strange")}</span>
        </div>
        <div className="right">
          <button className="icon-btn" onClick={onDigest} title={t("strange.digest")} aria-label={t("strange.digest")}>
            <Newspaper size={15} />
          </button>
          <a className="icon-btn" {...link("/strange/new")} title={t("strange.new")} aria-label={t("strange.new")}>
            <SquarePen size={15} />
          </a>
        </div>
      </div>
      <div className="convs-list">
        {data?.length === 0 && <div className="conv-group">{t("strange.none")}</div>}
        {chats.length > 0 && <div className="conv-group">{t("strange.chats")}</div>}
        {chats.map(item)}
        {digests.length > 0 && <div className="conv-group">{t("strange.digests")}</div>}
        {digests.map(item)}
      </div>
    </div>
  );
}

type Entry = { kind: "message"; key: string; role: string; text: string; tools?: Part[] } | { kind: "proposal"; key: string; proposal: Proposal };

// forStrange are kamar's notes that only tell Strange what the user decided, which the cards already show.
const forStrange = /^(The user (approved|rejected) your proposal|Your proposal )/;

// timeline puts each proposal after the reply of Strange's that made it.
function timeline(c: Conversation): Entry[] {
  const out: Entry[] = [];
  const left = [...c.proposals];
  for (const m of c.messages) {
    if (m.role === "kamar" && forStrange.test(m.text)) continue;
    out.push({ kind: "message", key: "m" + m.seq, role: m.role, text: m.text, tools: (m as any).tools });
    if (m.role === "strange") {
      while (left.length && left[0].created <= m.at) {
        const p = left.shift()!;
        out.push({ kind: "proposal", key: "p" + p.id, proposal: p });
      }
    }
  }
  left.forEach((p) => out.push({ kind: "proposal", key: "p" + p.id, proposal: p }));
  return out;
}

function Used({ tools }: { tools: Part[] }) {
  const [open, setOpen] = useState(false);
  const verbs = Array.from(new Set(tools.map((p) => verb(p.tool, true))));
  const summary = verbs.slice(0, 2).join(", ") + (verbs.length > 2 ? "…" : "");
  return (
    <div className="used">
      <button className={"used-sum" + (open ? " open" : "")} onClick={() => setOpen(!open)}>
        <ChevronRight size={13} className="chev" />
        {summary} · {tn("strange.calls", tools.length)}
      </button>
      {open && (
        <div className="uses">
          {tools.map((p, i) => (
            <div className="use" key={i}>
              <span>
                <b>{verb(p.tool, true)}</b> <span className="detail">{p.detail}</span>
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function Live({ parts, since }: { parts: Part[]; since: string }) {
  useTick(true);
  const tools = parts.filter((p) => p.kind === "tool");
  const texts = parts.filter((p) => p.kind === "text");
  const last = parts[parts.length - 1];
  const state: OrbitState = last?.kind === "tool" ? "tool" : "thinking";
  const doing = last?.kind === "tool" ? verb(last.tool, false) : texts.length ? t("strange.writing") : t("strange.thinking");
  return (
    <div className="msg-strange">
      <StrangeMark state={state} />
      <div className="body">
        {tools.length > 0 && (
          <div className="uses" style={{ marginLeft: 0, marginBottom: 8 }}>
            {tools.map((p, i) => (
              <div className="use" key={i}>
                <span>
                  <b>{verb(p.tool, i < tools.length - 1 || last?.kind !== "tool")}</b> <span className="detail">{p.detail}</span>
                </span>
              </div>
            ))}
          </div>
        )}
        {texts.map((p, i) => (
          <Markdown key={i} text={p.text || ""} />
        ))}
        <div className="status-row">
          <span className="shimmer-text">{doing}…</span>
          <span className="num">· {clock(since)}</span>
          <span className="desktop-only">
            · <kbd>Esc</kbd> {t("strange.toStop")}
          </span>
        </div>
      </div>
    </div>
  );
}

function Chat({ id }: { id: string }) {
  const { data: c, error, reload } = useData<Conversation>("/conversations/" + id);
  const [live, setLive] = useState<Part[]>([]);
  const [sent, setSent] = useState<string>();
  const [answering, setAnswering] = useState(false);
  const [since, setSince] = useState(new Date().toISOString());
  const [failed, setFailed] = useState<string>();
  const [draft, setDraft] = useState<string>();
  const scroll = useRef<HTMLDivElement>(null);

  useLive((e) => {
    if (e.data?.conversation !== id) return;
    if (e.type === "strange") setLive((l) => [...l, e.data as Part]);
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

  useEffect(() => {
    if (!c) return;
    if (!c.busy && !answering) setLive([]);
    if (sent && c.messages.some((m) => m.role === "user" && m.text === sent)) setSent(undefined);
  }, [c, answering, sent]);

  const busy = answering || !!c?.busy;
  useEffect(() => {
    const el = scroll.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [c, live.length, sent]);

  async function send(text: string) {
    setSent(text);
    setFailed(undefined);
    setAnswering(true);
    setSince(new Date().toISOString());
    try {
      await api(`/conversations/${id}/messages`, { text });
    } catch (e) {
      setAnswering(false);
      setSent(undefined);
      setFailed((e as Error).message);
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
      <Topbar crumbs={[{ to: "/strange", label: t("nav.strange") }, c?.title || "…"]} back="/strange" />
      <div className="chat-scroll" ref={scroll}>
        <div className="chat-inner">
          {error && <div className="error">{error}</div>}
          {c &&
            timeline(c).map((e) => (
              <Fragment key={e.key}>
                {e.kind === "proposal" ? (
                  <div style={{ paddingLeft: 36 }}>
                    <ProposalCard proposal={e.proposal} onDecided={reload} onReply={() => setDraft(t("strange.aboutProposal"))} />
                  </div>
                ) : e.role === "user" ? (
                  <div className="msg-user">{e.text}</div>
                ) : e.role === "strange" ? (
                  <div className="msg-strange">
                    <StrangeMark />
                    <div className="body">
                      {e.tools && e.tools.length > 0 && <Used tools={e.tools} />}
                      <Markdown text={e.text} />
                    </div>
                  </div>
                ) : (
                  <div className="msg-note">
                    <Info size={13} style={{ flex: "none" }} />
                    <span>{e.text === "The user stopped this answer." ? t("strange.stoppedNote") : e.text}</span>
                  </div>
                )}
              </Fragment>
            ))}
          {sent && <div className="msg-user">{sent}</div>}
          {busy && <Live parts={live} since={since} />}
          {failed && <div className="error">{t("strange.error", { why: failed })}</div>}
        </div>
      </div>
      <Composer busy={busy} onSend={send} onStop={stop} draft={draft} />
    </div>
  );
}

// starters are first questions built from what is happening now, not generic prompts.
function starters(s?: Status): string[] {
  const out: string[] = [t("strange.s1")];
  if (s?.pending_merge.open) out.push(t("strange.sMerge", { n: s.pending_merge.open }));
  const stuck = s?.ended_last_day.find((x) => x.state === "needs_human");
  if (stuck) out.push(t("strange.sStuck", { task: stuck.task }));
  const rel = s?.latest_releases[0];
  if (rel) out.push(t("strange.sRelease", { name: rel.name }));
  if (out.length < 4) out.push(t("strange.s4"));
  return out.slice(0, 4);
}

function Start() {
  const { data: s } = useData<Status>("/status");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  async function start(text: string) {
    setBusy(true);
    try {
      const c = await api<ConversationLine>("/conversations", { text });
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
          <div className="starters">
            {starters(s).map((q) => (
              <button key={q} disabled={busy} onClick={() => start(q)}>
                <MessageCircle size={14} />
                {q}
                <ArrowRight size={13} className="arrow faint" />
              </button>
            ))}
          </div>
          {error && <div className="error" style={{ marginTop: 14 }}>{error}</div>}
        </div>
      </div>
      <Composer busy={busy} onSend={start} />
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
