import {
  AssistantRuntimeProvider,
  ComposerPrimitive,
  MessagePrimitive,
  ThreadPrimitive,
  useAuiState,
  useExternalStoreRuntime,
  type AppendMessage,
  type ThreadMessageLike,
} from "@assistant-ui/react";
import { ArrowDown, ArrowUp, Ellipsis, Folder, Plus, Search, Server, Square, SquareTerminal } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useStickToBottom } from "use-stick-to-bottom";
import { api, ApiError, useData, useLive, type Machine, type Status } from "../api";
import { addDelta, askTool, day, orbitOf, pendingAsk, questionsOf, toMessages, turnOf, type ChatEvent, type ClaudeChat, type Draft } from "../chat";
import { AskCard, answerEvent } from "../components/ChatAsk";
import { ReasoningGroup, ReasoningPart, TextPart, ToolCard, ToolGroup, Notices } from "../components/ChatParts";
import { Keys } from "../components/Keys";
import { Orbit, type OrbitState } from "../components/Orbit";
import { Select, type Option } from "../components/Select";
import { toast } from "../components/Toast";
import { at, shortRepo, took, usd } from "../format";
import { t, tn, type Key } from "../i18n";
import { link, navigate } from "../router";

interface ChatSettings {
  server_slots: number;
  permission: string;
  modes: string[];
}

let settingsOnce: Promise<ChatSettings> | null = null;

// useChatSettings is how conversations run, read once: it changes only in Settings.
function useChatSettings(): ChatSettings | undefined {
  const [s, setS] = useState<ChatSettings>();
  useEffect(() => {
    settingsOnce ??= api<{ chat: ChatSettings }>("/settings").then((r) => r.chat);
    settingsOnce.then(setS, () => (settingsOnce = null));
  }, []);
  return s;
}

const page = 60;

// Room is how many conversations and tasks take the slots of each place a conversation may run.
interface Room {
  machines: { name: string; online: boolean; seen?: string; used: number; slots: number }[];
  server: { used: number; slots: number };
}

function useRoom(chats: ClaudeChat[] | undefined): Room | undefined {
  const { data: machines } = useData<Machine[]>("/machines");
  const settings = useChatSettings();
  if (!machines || !settings) return undefined;
  const running = (where: string) => (chats || []).filter((c) => c.running && c.machine === where).length;
  return {
    machines: machines.map((m) => ({ name: m.name, online: m.online, seen: m.seen, used: m.running + running(m.name), slots: m.slots })),
    server: { used: running(""), slots: settings.server_slots },
  };
}

const days = ["today", "yesterday", "week", "earlier"] as const;
const dayKeys: Record<(typeof days)[number], Key> = { today: "chat.today", yesterday: "chat.yesterday", week: "chat.week", earlier: "chat.earlier" };

// ChatNav is the sidebar of the chat: the conversations by day, each with how it stands and where it runs, the search,
// a new conversation and where the chat runs.
export function ChatNav({ current }: { current?: string }) {
  const { data: chats } = useData<ClaudeChat[]>("/chats");
  const room = useRoom(chats);
  const [q, setQ] = useState("");
  // The tool each one uses now comes with the list, and then as kamar tells it.
  const [tools, setTools] = useState<Record<string, string>>({});
  useEffect(() => setTools(Object.fromEntries((chats || []).filter((c) => c.tool).map((c) => [c.id, c.tool!]))), [chats]);
  useLive((e) => {
    if (e.type !== "chat") return;
    const { id, tool } = e.data as { id: string; tool: string };
    setTools((t) => ({ ...t, [id]: tool }));
  });
  const shown = (chats || []).filter((c) => !q || (c.title || "").toLowerCase().includes(q.toLowerCase()));
  return (
    <>
      <a className="btn primary ch-new-btn" {...link("/chat")}>
        <Plus size={14} /> {t("chat.new")}
        <Keys k={["C"]} />
      </a>
      <label className="search-btn ch-search">
        <Search size={14} />
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("chat.search")} onKeyDown={(e) => e.key === "Escape" && (e.currentTarget.blur(), setQ(""))} />
        <Keys k={["/"]} />
      </label>
      <div className="ch-list">
        {days.map((d) => {
          const these = shown.filter((c) => day(c.updated) === d);
          if (these.length === 0) return null;
          return (
            <div key={d}>
              <div className="side-label">{t(dayKeys[d])}</div>
              {these.map((c) => {
                const o = orbitOf(c, tools[c.id]);
                return (
                  <a key={c.id} className={"nav ch-conv" + (c.id === current ? " on" : "") + (c.state === "closed" ? " closed" : "")} {...link("/chat/" + c.id)} title={c.title}>
                    {o ? <Orbit size={13} state={o} /> : <span className={"ch-dot" + (c.lost ? " lost" : "")} />}
                    <span className="ch-conv-title">{c.title || t("chat.untitled")}</span>
                    {!c.machine && <span className="ch-conv-where">{t("chat.server")}</span>}
                  </a>
                );
              })}
            </div>
          );
        })}
        {chats && chats.length === 0 && <p className="ch-none">{t("chat.none")}</p>}
      </div>
      {room && (
        <div className="side-foot ch-room">
          <div className="ch-room-title">{t("chat.where")}</div>
          {room.machines.map((m) => (
            <div key={m.name} className="ch-room-row">
              <span className={"ch-dot" + (m.online ? " on" : "")} />
              <span className="ch-room-name">{m.name}</span>
              <span>{m.online ? t("chat.slotsUsed", { n: m.used, of: m.slots }) : t("chat.off")}</span>
            </div>
          ))}
          <div className="ch-room-row">
            <span className={"ch-dot" + (room.server.slots > 0 ? " on" : "")} />
            <span className="ch-room-name">{t("chat.server")}</span>
            <span>{t("chat.slotsUsed", { n: room.server.used, of: room.server.slots })}</span>
          </div>
        </div>
      )}
    </>
  );
}

// Chat is a conversation with Claude Code, or a new one without id.
export function Chat({ id, waiting }: { id?: string; waiting: number }) {
  return id ? (
    <ThreadChat.Provider value={id} key={id}>
      <Thread id={id} />
    </ThreadChat.Provider>
  ) : (
    <NewChat waiting={waiting} />
  );
}

interface Feed {
  chat?: ClaudeChat;
  events: ChatEvent[];
  draft: Draft | null;
  missing?: boolean;
}

// useFeed follows a conversation's stream: what was said in it, what Claude is writing now and how it stands, picking
// up where it was when the connection comes back.
function useFeed(id: string): Feed {
  const [feed, setFeed] = useState<Feed>({ events: [], draft: null });
  useEffect(() => {
    let last = 0;
    let chat: ClaudeChat | undefined;
    const events: ChatEvent[] = [];
    let draft: Draft | null = null;
    let source: EventSource | null = null;
    let retry = 0;
    let frame = 0;
    let gone = false;
    const show = () => {
      if (frame) return;
      frame = requestAnimationFrame(() => {
        frame = 0;
        setFeed({ chat, events: events.slice(), draft });
      });
    };
    const open = () => {
      source = new EventSource(`/api/chats/${encodeURIComponent(id)}/events?after=${last}`);
      source.onmessage = (m) => {
        let e: { type: string; data: any };
        try {
          e = JSON.parse(m.data);
        } catch {
          return;
        }
        if (e.type === "chat") chat = e.data;
        else if (e.type === "draft") {
          if (e.data.after === last) draft = e.data;
        } else if (e.type === "event") {
          const ev = e.data as ChatEvent;
          if (ev.kind === "delta") {
            if ((ev.after ?? 0) !== last) return;
            draft = addDelta(draft, last, ev);
          } else if (ev.seq) {
            if (ev.seq <= last) return;
            last = ev.seq;
            events.push(ev);
            draft = null;
          } else return;
        } else return;
        show();
      };
      source.onerror = () => {
        source?.close();
        if (gone) return;
        api(`/chats/${encodeURIComponent(id)}?after=${1e15}`).then(
          () => (retry = window.setTimeout(open, 1500)),
          (err) => {
            if (err instanceof ApiError && err.status === 404) setFeed((f) => ({ ...f, missing: true }));
            else retry = window.setTimeout(open, 3000);
          },
        );
      };
    };
    open();
    return () => {
      gone = true;
      source?.close();
      window.clearTimeout(retry);
      cancelAnimationFrame(frame);
    };
  }, [id]);
  return feed;
}

// useSteady keeps the messages that did not change as they were, so that only the ones that did render again.
function useSteady(messages: ThreadMessageLike[]): ThreadMessageLike[] {
  const kept = useRef(new Map<string, { sig: string; m: ThreadMessageLike }>());
  return useMemo(() => {
    const next = new Map<string, { sig: string; m: ThreadMessageLike }>();
    const out = messages.map((m) => {
      const sig = turnOf(m as never)?.sig ?? (m.role + ":" + JSON.stringify(m.content));
      const was = kept.current.get(m.id || "");
      const use = was && was.sig === sig ? was.m : m;
      next.set(m.id || "", { sig, m: use });
      return use;
    });
    kept.current = next;
    return out;
  }, [messages]);
}

// ThreadChat is the id of the conversation a thread shows, for what Claude asks in it to be answered there.
const ThreadChat = createContext("");

function focusComposer() {
  document.querySelector<HTMLTextAreaElement>(".ch-input")?.focus();
}

function Thread({ id }: { id: string }) {
  const feed = useFeed(id);
  const c = feed.chat;
  const ask = useMemo(() => (c?.state === "waiting" ? pendingAsk(feed.events) : undefined), [c?.state, feed.events]);
  const [pending, setPending] = useState<{ text: string; after: number }[]>([]);
  const [count, setCount] = useState(page);
  const running = !!c && (c.state === "answering" || c.state === "waiting");
  const lastSeq = feed.events.length ? feed.events[feed.events.length - 1].seq || 0 : 0;
  useEffect(() => {
    setPending((p) => p.filter((x) => !feed.events.some((e) => e.kind === "user" && (e.seq || 0) > x.after && e.text === x.text)));
  }, [feed.events]);
  const all = useMemo(
    () => toMessages(feed.events, { draft: feed.draft, running, pending: pending.map((p) => p.text) }),
    [feed.events, feed.draft, running, pending],
  );
  const steady = useSteady(all);
  const messages = useMemo(() => (steady.length > count ? steady.slice(steady.length - count) : steady), [steady, count]);
  const seconds = useMemo(() => all.reduce((n, m) => n + (turnOf(m as never)?.seconds || 0), 0), [all]);
  const stick = useStickToBottom({ initial: "instant", resize: "smooth" });

  const onNew = useCallback(
    async (m: AppendMessage) => {
      const text = m.content.map((p) => (p.type === "text" ? p.text : "")).join("");
      if (!text.trim()) return;
      // While Claude waits on a permission, what the user writes denies it and tells Claude what to do instead; while it
      // waits on a question, it answers it in the user's words.
      if (ask) {
        // Several questions are answered one at a time, on the card: the box answers the one it is on.
        if (ask.tool === askTool && questionsOf(ask.input).length > 1) {
          window.dispatchEvent(new CustomEvent(answerEvent, { detail: text.trim() }));
          return;
        }
        const body =
          ask.tool === askTool
            ? { decision: "answer", answers: Object.fromEntries(questionsOf(ask.input).map((q) => [q.question, text.trim()])) }
            : { decision: "deny", message: text.trim() };
        try {
          await api(`/chats/${encodeURIComponent(id)}/permissions/${encodeURIComponent(ask.request)}`, body);
        } catch (e) {
          toast(t("chat.notAnswered"), { sub: (e as Error).message, kind: "error" });
          throw e;
        }
        return;
      }
      setPending((p) => [...p, { text, after: lastSeq }]);
      stick.scrollToBottom();
      try {
        await api(`/chats/${encodeURIComponent(id)}/messages`, { text });
      } catch (e) {
        setPending((p) => p.filter((x) => x.text !== text));
        toast(t("chat.notSent"), { sub: (e as Error).message, kind: "error" });
      }
    },
    [id, lastSeq, stick, ask],
  );
  const onCancel = useCallback(async () => {
    await api(`/chats/${encodeURIComponent(id)}/interrupt`, {}).catch((e: Error) => toast(t("chat.notStopped"), { sub: e.message, kind: "error" }));
  }, [id]);
  const runtime = useExternalStoreRuntime<ThreadMessageLike>({
    messages,
    convertMessage: (m) => m,
    // While Claude waits on the user, the box answers it, as a turn that does not run.
    isRunning: running && !ask,
    isDisabled: !c || c.state === "closed" || !!c.lost,
    hasEarlier: all.length > count,
    onLoadEarlier: async () => setCount((n) => n + page),
    onNew,
    onCancel,
  });

  if (feed.missing)
    return (
      <div className="ch-gone">
        <p>{t("chat.missing")}</p>
        <a className="btn" {...link("/chat")}>
          {t("chat.new")}
        </a>
      </div>
    );
  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <ThreadPrimitive.Root className="ch-page">
        <Head chat={c} seconds={seconds} />
        <div className="ch-scroll" ref={stick.scrollRef}>
          <div className="ch-thread" ref={stick.contentRef}>
            {all.length > count && (
              <ThreadPrimitive.LoadEarlier className="btn quiet ch-earlier">{t("chat.earlier.load")}</ThreadPrimitive.LoadEarlier>
            )}
            <ThreadPrimitive.Messages components={{ UserMessage, AssistantMessage }} />
          </div>
        </div>
        {!stick.isAtBottom && (
          <button className="ch-down" onClick={() => stick.scrollToBottom()} aria-label={t("chat.toBottom")}>
            <ArrowDown size={15} />
          </button>
        )}
        <div className="ch-foot">
          {c?.lost ? (
            <Lost chat={c} />
          ) : c?.state === "closed" ? (
            <div className="ch-closed">{t("chat.closed")}</div>
          ) : (
            <Composer
              placeholder={!ask ? t("chat.reply") : ask.tool === askTool ? t("chat.replyAnswer") : t("chat.replyInstead")}
              state={c?.state}
              question={ask?.tool === askTool}
              onStop={ask ? onCancel : undefined}
            />
          )}
          {c && <p className="ch-note">{t("chat.note", { where: c.machine || t("chat.server") })}</p>}
        </div>
      </ThreadPrimitive.Root>
    </AssistantRuntimeProvider>
  );
}

function Head({ chat: c, seconds }: { chat?: ClaudeChat; seconds: number }) {
  const [menu, setMenu] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!menu) return;
    const away = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setMenu(false);
    document.addEventListener("mousedown", away);
    return () => document.removeEventListener("mousedown", away);
  }, [menu]);
  if (!c) return <header className="ch-head" />;
  const resume = c.session ? `claude --resume ${c.session}` : "";
  const copy = () =>
    navigator.clipboard?.writeText(resume).then(
      () => toast(t("chat.copied"), { sub: t("chat.copiedSub", { where: c.machine || t("chat.server") }) }),
      () => toast(resume),
    );
  const close = () => {
    setMenu(false);
    api(`/chats/${c.id}/close`, {}).catch((e: Error) => toast(e.message, { kind: "error" }));
  };
  return (
    <header className="ch-head">
      <h1 title={c.title}>{c.title || t("chat.untitled")}</h1>
      <span className="ch-chip">
        {c.machine ? <SquareTerminal size={12} /> : <Server size={12} />}
        {c.machine || t("chat.server")} · {c.repo ? shortRepo(c.repo) : "~"}
      </span>
      {c.model && <span className="ch-chip">{c.model}</span>}
      <span className="ch-chip">
        <span className="ch-dot on" />
        {t("chat.permission", { mode: modeName(c.permission) })}
      </span>
      <span className="ch-head-end">
        <span className="ch-spent">
          {usd(c.cost_usd)}
          {seconds > 0 && " · " + took(seconds)}
        </span>
        <button className="btn" disabled={!resume} onClick={copy} title={resume}>
          <SquareTerminal size={13} /> {t("chat.resume")}
        </button>
        <div className="ch-menu" ref={box}>
          <button className="btn quiet icon-only" onClick={() => setMenu(!menu)} aria-label={t("chat.more")} aria-expanded={menu}>
            <Ellipsis size={15} />
          </button>
          {menu && (
            <div className="wong-menu-pop right" role="menu">
              {c.state !== "closed" && (
                <button role="menuitem" onClick={close}>
                  {t("chat.close")}
                </button>
              )}
              {c.machine && <ContinueItem chat={c} done={() => setMenu(false)} />}
            </div>
          )}
        </div>
      </span>
    </header>
  );
}

function goOnServer(c: ClaudeChat) {
  return api<ClaudeChat>(`/chats/${c.id}/continue`, {}).then(
    (n) => navigate("/chat/" + n.id),
    (e: Error) => toast(t("chat.notContinued"), { sub: e.message, kind: "error" }),
  );
}

function ContinueItem({ chat, done }: { chat: ClaudeChat; done: () => void }) {
  return (
    <button
      role="menuitem"
      onClick={() => {
        done();
        goOnServer(chat);
      }}
    >
      {t("chat.continue")}
    </button>
  );
}

function Lost({ chat }: { chat: ClaudeChat }) {
  return (
    <div className="ch-lost">
      <span>{t("chat.lost", { machine: chat.machine })}</span>
      <button className="btn primary" onClick={() => goOnServer(chat)}>
        {t("chat.continue")}
      </button>
    </div>
  );
}

function modeName(mode: string): string {
  const key = ("chat.mode." + mode) as Key;
  const s = t(key);
  return s === key ? mode : s;
}

function UserMessage() {
  const pending = useAuiState((s) => !!s.message.metadata?.isOptimistic);
  return (
    <MessagePrimitive.Root className={"ch-msg ch-user" + (pending ? " pending" : "")}>
      <div className="ch-bubble">
        <MessagePrimitive.Parts components={{ Text: ({ text }) => <>{text}</> }} />
      </div>
    </MessagePrimitive.Root>
  );
}

const parts = {
  Text: TextPart,
  Reasoning: ReasoningPart,
  ReasoningGroup,
  ToolGroup,
  tools: { Fallback: ToolCard },
};

function AssistantMessage() {
  return (
    <MessagePrimitive.Root className="ch-msg ch-ai">
      <MessagePrimitive.Parts components={parts} />
      <Tail />
    </MessagePrimitive.Root>
  );
}

// Tail is what goes after Claude's turn: the permission or the question it waits on, to answer here, kamar's notices,
// and, while it answers, the mark that says what it does now.
function Tail() {
  const chat = useContext(ThreadChat);
  const status = useAuiState((s) => s.message.status);
  const turn = useAuiState((s) => turnOf(s.message));
  // The tool it uses now is the latest called of those whose result has not come, as several may run at once.
  const last = useAuiState((s) => {
    const open = s.message.parts.findLast((p) => p.type === "tool-call" && p.result === undefined);
    return open?.type === "tool-call" ? open.toolName : "";
  });
  const out: ReactNode[] = [];
  if (turn) {
    if (turn.waiting && status?.type === "running") out.push(<AskCard key={turn.waiting.request} chat={chat} ask={turn.waiting} onWrite={focusComposer} />);
    out.push(<Notices key="n" turn={turn} />);
  }
  if (status?.type === "running") {
    const state: OrbitState = turn?.waiting ? "waiting" : last ? "tool" : "thinking";
    const say = turn?.waiting ? (turn.waiting.tool === askTool ? t("chat.waitingAnswer") : t("chat.waitingYou")) : last ? t("chat.using", { tool: last.replace(/^mcp__(.+?)__/, "$1 · ") }) : t("chat.answering");
    out.push(
      <div key="s" className={"ch-live " + state}>
        <Orbit size={16} state={state} />
        {say}
      </div>,
    );
  } else if (status?.type === "incomplete" && status.reason === "cancelled") {
    out.push(
      <div key="s" className="ch-live stopped">
        {t("chat.stopped")}
      </div>,
    );
  } else if (status?.type === "incomplete" && status.reason === "error" && turn?.error) {
    out.push(
      <div key="s" className="ch-live failed">
        <Orbit size={16} state="error" />
        {turn.error}
      </div>,
    );
  }
  return <>{out}</>;
}

// Composer is the box to write to Claude: Enter sends and Shift+Enter goes to a new line; while Claude answers, a
// button stops it, and it says what Claude does. While Claude waits on the user, onStop stops the turn beside Send.
function Composer({ placeholder, state, question, onStop, tools }: { placeholder: string; state?: string; question?: boolean; onStop?: () => void; tools?: ReactNode }) {
  const running = useAuiState((s) => s.thread.isRunning);
  return (
    <ComposerPrimitive.Root className="ch-box">
      <ComposerPrimitive.Input className="ch-input" placeholder={placeholder} submitMode="enter" autoFocus rows={1} maxRows={14} />
      <div className="ch-box-foot">
        {tools}
        <span className="ch-box-end">
          {state === "waiting" ? (
            <span className="ch-state waiting">
              <span className="ch-dot" /> {question ? t("chat.waitingAnswer") : t("chat.waitingYou")}
            </span>
          ) : state === "answering" ? (
            <span className="ch-state">
              <span className="ch-dot" /> {t("chat.answering")}
            </span>
          ) : null}
          {onStop && (
            <button type="button" className="ch-send stop" onClick={onStop} aria-label={t("chat.stop")} title={t("chat.stop")}>
              <Square size={11} fill="currentColor" />
            </button>
          )}
          {running ? (
            <ComposerPrimitive.Cancel className="ch-send stop" aria-label={t("chat.stop")} title={t("chat.stop") + " (Esc)"}>
              <Square size={11} fill="currentColor" />
            </ComposerPrimitive.Cancel>
          ) : (
            <ComposerPrimitive.Send className="ch-send" aria-label={t("chat.send")} title={t("chat.send") + " (Enter)"}>
              <ArrowUp size={15} />
            </ComposerPrimitive.Send>
          )}
        </span>
      </div>
    </ComposerPrimitive.Root>
  );
}

const models = (): Option[] => [
  { value: "", label: t("chat.model.default") },
  { value: "opus", label: "Opus" },
  { value: "sonnet", label: "Sonnet" },
  { value: "haiku", label: "Haiku" },
];

const suggestions: { title: Key; sub: Key; prompt: Key }[] = [
  { title: "chat.sug.waits", sub: "chat.sug.waitsSub", prompt: "chat.sug.waitsAsk" },
  { title: "chat.sug.release", sub: "chat.sug.releaseSub", prompt: "chat.sug.releaseAsk" },
  { title: "chat.sug.failed", sub: "chat.sug.failedSub", prompt: "chat.sug.failedAsk" },
  { title: "chat.sug.repo", sub: "chat.sug.repoSub", prompt: "chat.sug.repoAsk" },
];

// NewChat starts a conversation: where it runs, in which folder, with which model and permissions, and what to ask.
function NewChat({ waiting }: { waiting: number }) {
  const { data: me } = useData<{ name?: string }>("/me");
  const { data: status } = useData<Status>("/status");
  const { data: chats } = useData<ClaudeChat[]>("/chats");
  const room = useRoom(chats);
  const settings = useChatSettings();
  const [where, setWhere] = useState("");
  const [repo, setRepo] = useState("");
  const [model, setModel] = useState("");
  const [mode, setMode] = useState("");
  const [sent, setSent] = useState<string | null>(null);
  const permission = mode || settings?.permission || "auto";
  const free = room?.machines.find((m) => m.online && m.used < m.slots);
  const off = room?.machines.filter((m) => !m.online) || [];
  const full = room?.machines.filter((m) => m.online && m.used >= m.slots) || [];
  const on = where === "server" ? !!room && room.server.slots > 0 : where ? !!room?.machines.find((m) => m.name === where)?.online : !!free || (!!room && room.server.slots > 0);
  const goesToServer = !!room && room.machines.length > 0 && (where === "server" || (!where && !free));

  const onNew = useCallback(
    async (m: AppendMessage) => {
      const text = m.content.map((p) => (p.type === "text" ? p.text : "")).join("");
      if (!text.trim()) return;
      setSent(text);
      try {
        const c = await api<ClaudeChat>("/chats", { where, repo, model, permission, text });
        navigate("/chat/" + c.id);
      } catch (e) {
        setSent(null);
        toast(t("chat.notStarted"), { sub: (e as Error).message, kind: "error", ms: 8000 });
      }
    },
    [where, repo, model, permission],
  );
  const messages = useMemo<ThreadMessageLike[]>(() => (sent ? [{ id: "new", role: "user", content: [{ type: "text", text: sent }] }] : []), [sent]);
  const runtime = useExternalStoreRuntime<ThreadMessageLike>({ messages, convertMessage: (m) => m, isRunning: !!sent, onNew });

  const whereOptions: Option[] = [
    { value: "", label: t("chat.anywhere"), hint: free ? t("chat.anywhereNow", { where: free.name }) : t("chat.anywhereServer") },
    ...(room?.machines || []).map((m) => ({
      value: m.name,
      label: m.name,
      hint: !m.online ? (m.seen ? t("chat.offSince", { when: at(m.seen) }) : t("chat.off")) : t("chat.slotsFree", { n: Math.max(0, m.slots - m.used), of: m.slots }),
    })),
    { value: "server", label: t("chat.server"), hint: room ? t("chat.slotsFree", { n: Math.max(0, room.server.slots - room.server.used), of: room.server.slots }) : "" },
  ];
  const repoOptions: Option[] = [{ value: "", label: "~", hint: t("chat.home") }, ...(status?.repos || []).map((r) => ({ value: r.source, label: shortRepo(r.repo), hint: r.repo }))];
  const modeOptions: Option[] = (settings?.modes || ["auto"]).map((m) => ({ value: m, label: t("chat.permission", { mode: modeName(m) }) }));
  const name = (me?.name || "").split(" ")[0];
  const sub = [
    waiting > 0 ? tn("chat.hello.waits", waiting) : "",
    status?.running.length ? tn("chat.hello.running", status.running.length) : "",
    status?.plan ? t("chat.hello.plan", { n: Math.round(status.plan.week_used_percent) }) : "",
  ].filter(Boolean);

  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <div className="ch-page ch-new-page">
        <div className="ch-new">
          <img className="ch-new-mark" src="/icon.svg" alt="" />
          <h1>{name ? t("chat.hello", { name }) : t("chat.helloNoName")}</h1>
          {sub.length > 0 && <p className="ch-new-sub">{sub.join(" · ")}</p>}
          {goesToServer && (off.length > 0 || full.length > 0) && (
            <div className="ch-warn">
              <Server size={15} />
              <span>
                <b>
                  {off.length > 0
                    ? off[0].seen
                      ? t("chat.warnOffSince", { machine: off[0].name, when: at(off[0].seen) })
                      : t("chat.warnOff", { machine: off[0].name })
                    : t("chat.warnFull", { machine: full[0].name })}
                </b>{" "}
                {t("chat.warnServer")}
              </span>
            </div>
          )}
          <Composer
            placeholder={t("chat.ask")}
            tools={
              <span className="ch-picks">
                <Select value={where} onChange={setWhere} options={whereOptions} className="ch-pick" icon={<span className={"ch-dot" + (on ? " on" : "")} />} />
                <Select value={repo} onChange={setRepo} options={repoOptions} className="ch-pick" icon={<Folder size={13} />} />
                <Select value={model} onChange={setModel} options={models()} className="ch-pick" />
                <Select value={permission} onChange={setMode} options={modeOptions} className="ch-pick" />
              </span>
            }
          />
          {sent === null && (
            <div className="ch-sugs">
              {suggestions.map((s) => (
                <Suggestion key={s.title} title={t(s.title)} sub={t(s.sub)} prompt={t(s.prompt)} />
              ))}
            </div>
          )}
        </div>
      </div>
    </AssistantRuntimeProvider>
  );
}

function Suggestion({ title, sub, prompt }: { title: string; sub: string; prompt: string }) {
  return (
    <ThreadPrimitive.Suggestion prompt={prompt} send={false} className="ch-sug" asChild>
      <button>
        <b>{title}</b>
        <span>{sub}</span>
      </button>
    </ThreadPrimitive.Suggestion>
  );
}
