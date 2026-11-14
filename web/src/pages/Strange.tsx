import { ArrowUp, Info, MessageCircle, Newspaper, SquarePen, Wrench, X } from "lucide-react";
import { Fragment, useEffect, useLayoutEffect, useRef, useState } from "react";
import { api, useData, useLive, type Conversation, type ConversationLine, type Part, type Proposal } from "../api";
import { Markdown } from "../components/Markdown";
import { ProposalCard } from "../components/Proposal";
import { Topbar } from "../components/Topbar";
import { ago } from "../format";
import { t } from "../i18n";
import { link, navigate } from "../router";

function Composer({ disabled, onSend }: { disabled: boolean; onSend: (text: string) => void }) {
  const [text, setText] = useState("");
  const ref = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = Math.min(el.scrollHeight, 220) + "px";
  }, [text]);
  useEffect(() => ref.current?.focus(), []);
  function send() {
    if (!text.trim() || disabled) return;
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
          placeholder={t("strange.placeholder")}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              send();
            }
          }}
        />
        <div className="composer-foot">
          <span className="desktop-only">{t("strange.keys")}</span>
          <button className="send" disabled={disabled || !text.trim()} onClick={send} aria-label={t("strange.send")}>
            <ArrowUp size={15} />
          </button>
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
              {t("strange.digestGo")}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

function List({ id, onDigest }: { id?: string; onDigest: () => void }) {
  const { data } = useData<ConversationLine[]>("/conversations");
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
        {data?.length === 0 && <div className="faint" style={{ padding: 10 }}>{t("strange.none")}</div>}
        {data?.map((c) => (
          <a key={c.id} className={"conv" + (c.id === id ? " on" : "")} {...link("/strange/" + c.id)}>
            <div className="t">
              {c.kind === "digest" ? <Newspaper size={13} className="faint" style={{ flex: "none" }} /> : <MessageCircle size={13} className="faint" style={{ flex: "none" }} />}
              <span>{c.title || "…"}</span>
            </div>
            <div className="m" style={{ paddingLeft: 20 }}>
              <span>{ago(c.updated)}</span>
              {c.busy && <span className="pulse" style={{ width: 6, height: 6, borderRadius: 3, background: "var(--accent)" }} />}
              {c.waiting > 0 && <span className="waiting">· {t("strange.waiting", { n: c.waiting })}</span>}
            </div>
          </a>
        ))}
      </div>
    </div>
  );
}

type Entry = { kind: "message"; key: string; role: string; text: string } | { kind: "proposal"; key: string; proposal: Proposal };

// forStrange are kamar's notes that only tell Strange what the user decided, which the cards already show.
const forStrange = /^(The user (approved|rejected) your proposal|Your proposal )/;

// timeline puts each proposal after the reply of Strange's that made it.
function timeline(c: Conversation): Entry[] {
  const out: Entry[] = [];
  const left = [...c.proposals];
  for (const m of c.messages) {
    if (m.role === "kamar" && forStrange.test(m.text)) continue;
    out.push({ kind: "message", key: "m" + m.seq, role: m.role, text: m.text });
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

function Avatar() {
  return (
    <div className="avatar">
      <img src="/icon.svg" alt="" />
    </div>
  );
}

function Uses({ parts }: { parts: Part[] }) {
  const tools = parts.filter((p) => p.kind === "tool");
  if (!tools.length) return null;
  return (
    <div className="uses">
      {tools.map((p, i) => (
        <div className="use" key={i}>
          <Wrench size={12} />
          <span>
            <b>{p.tool}</b> {p.detail}
          </span>
        </div>
      ))}
    </div>
  );
}

function Live({ parts }: { parts: Part[] }) {
  return (
    <div className="msg-strange">
      <Avatar />
      <div className="body">
        <Uses parts={parts} />
        {parts
          .filter((p) => p.kind === "text")
          .map((p, i) => (
            <Markdown key={i} text={p.text || ""} />
          ))}
        <div className="thinking" style={{ marginTop: 6 }}>
          <span className="pulse" style={{ width: 6, height: 6, borderRadius: 3, background: "var(--accent)" }} /> {t("strange.thinking")}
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
  const [failed, setFailed] = useState<string>();
  const scroll = useRef<HTMLDivElement>(null);

  useLive((e) => {
    if (e.data?.conversation !== id) return;
    if (e.type === "strange") setLive((l) => [...l, e.data as Part]);
    if (e.type === "turn" && e.data.state === "started") setAnswering(true);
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
    try {
      await api(`/conversations/${id}/messages`, { text });
    } catch (e) {
      setAnswering(false);
      setSent(undefined);
      setFailed((e as Error).message);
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
                    <ProposalCard proposal={e.proposal} onDecided={reload} />
                  </div>
                ) : e.role === "user" ? (
                  <div className="msg-user">{e.text}</div>
                ) : e.role === "strange" ? (
                  <div className="msg-strange">
                    <Avatar />
                    <div className="body">
                      <Markdown text={e.text} />
                    </div>
                  </div>
                ) : (
                  <div className="msg-note">
                    <Info size={13} style={{ flex: "none" }} />
                    <span>{e.text}</span>
                  </div>
                )}
              </Fragment>
            ))}
          {sent && <div className="msg-user">{sent}</div>}
          {busy && <Live parts={live} />}
          {failed && <div className="error">{t("strange.error", { why: failed })}</div>}
        </div>
      </div>
      <Composer disabled={busy} onSend={send} />
    </div>
  );
}

function Start() {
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
  const suggestions = [t("strange.s1"), t("strange.s2"), t("strange.s3"), t("strange.s4")];
  return (
    <div className="chat">
      <Topbar crumbs={[{ to: "/strange", label: t("nav.strange") }, t("strange.new")]} back="/strange" />
      <div className="chat-scroll">
        <div className="chat-blank">
          <img src="/icon.svg" alt="" />
          <h2>{t("strange.hello")}</h2>
          <p>{t("strange.empty")}</p>
          <div className="suggestions">
            {suggestions.map((s) => (
              <button key={s} disabled={busy} onClick={() => start(s)}>
                {s}
              </button>
            ))}
          </div>
          {error && <div className="error" style={{ marginTop: 14 }}>{error}</div>}
        </div>
      </div>
      <Composer disabled={busy} onSend={start} />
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
