import { AssistantRuntimeProvider, ThreadPrimitive, useExternalStoreRuntime, type AppendMessage, type ThreadMessageLike } from "@assistant-ui/react";
import { Archive, ChevronLeft, Ellipsis, Folder, Paperclip, Pin, Search, Server, SquarePen, SquareTerminal, X } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useStickToBottom } from "use-stick-to-bottom";
import { api, ApiError, changed, useData, useLive, type ChatAccount, type Machine, type Status } from "../api";
import {
  addDelta,
  askTool,
  boxState,
  day,
  orbitOf,
  pendingAsk,
  questionsOf,
  toMessages,
  turnOf,
  type Ask,
  type ChatEvent,
  type ClaudeChat,
  type Draft,
  type Pending,
} from "../chat";
import { answerEvent } from "../components/ChatAsk";
import { asSent, BoxProvider, boxStateKeys, Composer, useBox, useDrop, type Box } from "../components/ChatBox";
import { ConvItems } from "../components/ChatMenu";
import { ChatFiles, page, ThreadAsk, ThreadChat, ThreadView, useSteady } from "../components/ChatThread";
import { contextMenu } from "../components/ContextMenu";
import { byPlace, resumeCommand, toolsOf } from "../chatmenu";
import { withMentions } from "../mention";
import { chatPlan, hasRoom, roomMachines, roomState, serverName, type RoomMachine } from "../room";
import { usePhone } from "./Settings";
import { Keys } from "../components/Keys";
import { Orbit } from "../components/Orbit";
import { Select, type Option } from "../components/Select";
import { toast } from "../components/Toast";
import { at, shortRepo, took, usd } from "../format";
import { t, tn, type Key } from "../i18n";
import { link, navigate, query } from "../router";

interface ChatSettings {
  server_slots: number;
  permission: string;
  attach_mb: number;
  dictation: boolean;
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

// Room is how many conversations and tasks take the slots of each place a conversation may run, and what kamar's server
// is called among them.
interface Room {
  machines: RoomMachine[];
  server: { used: number; slots: number; name: string };
}

function useRoom(chats: ClaudeChat[] | undefined): Room | undefined {
  const { data: machines } = useData<Machine[]>("/machines");
  // An archived conversation still takes its slot while its Claude Code runs.
  const { data: archived } = useData<ClaudeChat[]>("/chats?archived=1");
  const settings = useChatSettings();
  if (!machines || !settings) return undefined;
  const all = [...(chats || []), ...(archived || [])];
  const running = (where: string) => all.filter((c) => c.running && c.machine === where).length;
  const listed = roomMachines(machines, running);
  return {
    machines: listed,
    server: { used: running(""), slots: settings.server_slots, name: serverName(listed, t("chat.server"), t("chat.kamarServer")) },
  };
}

const roomWords = {
  off: t("chat.off"),
  updating: (n: number) => t("chat.updating", { n }),
  used: (n: number, of: number) => t("chat.slotsUsed", { n, of }),
};

const days = ["today", "yesterday", "week", "earlier"] as const;
const dayKeys: Record<(typeof days)[number], Key> = { today: "chat.today", yesterday: "chat.yesterday", week: "chat.week", earlier: "chat.earlier" };

// ChatNav is the sidebar of the chat: the pinned conversations and the rest by day, each with how it stands and where
// it runs, the search, the archived ones, a new conversation and where the chat runs.
export function ChatNav({ current, page }: { current?: string; page?: boolean }) {
  const { data: chats } = useData<ClaudeChat[]>("/chats");
  const [archived, setArchivedView] = useState(false);
  const { data: archive } = useData<ClaudeChat[]>(archived ? "/chats?archived=1" : null);
  const room = useRoom(chats);
  const [q, setQ] = useState("");
  const [renaming, setRenaming] = useState("");
  // The tool each one uses now comes with the list, and then as kamar tells it.
  const [tools, setTools] = useState<Record<string, string>>({});
  useEffect(() => setTools(toolsOf(chats, archive)), [chats, archive]);
  useLive((e) => {
    if (e.type !== "chat") return;
    const { id, tool } = e.data as { id: string; tool: string };
    setTools((t) => ({ ...t, [id]: tool }));
  });
  const list = archived ? archive : chats;
  const shown = (list || []).filter((c) => !q || (c.title || "").toLowerCase().includes(q.toLowerCase()));
  const { pinned, rest } = archived ? { pinned: [], rest: shown } : byPlace(shown);
  const row = (c: ClaudeChat) => {
    const o = orbitOf(c, tools[c.id]);
    const mark = o ? <Orbit size={13} state={o} /> : <span className={"ch-dot" + (c.lost ? " lost" : "")} />;
    const cls = "nav ch-conv" + (c.id === current ? " on" : "") + (c.state === "closed" ? " closed" : "");
    if (renaming === c.id) return <Rename key={c.id} c={c} className={cls} mark={mark} done={() => setRenaming("")} />;
    return (
      <a key={c.id} className={cls} {...link("/chat/" + c.id)} title={c.title} {...contextMenu((close) => <ConvItems c={c} close={close} rename={() => setRenaming(c.id)} />)}>
        {mark}
        <span className="ch-conv-title">{c.title || t("chat.untitled")}</span>
        {c.pinned && !archived && <Pin size={11} className="ch-conv-pin" aria-label={t("chat.ctx.pinned")} />}
        {!c.machine && <span className="ch-conv-where">{t("chat.server")}</span>}
      </a>
    );
  };
  return (
    <>
      {!page && (
        <div className="side-head">
          <span>{t("nav.chat")}</span>
          <a className="square-btn" {...link("/chat")} title={t("chat.new") + " (C)"} aria-label={t("chat.new")}>
            <SquarePen size={15} />
          </a>
        </div>
      )}
      <label className="search-btn ch-search">
        <Search size={14} />
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("chat.search")} onKeyDown={(e) => e.key === "Escape" && (e.currentTarget.blur(), setQ(""))} />
        <Keys k={["/"]} />
      </label>
      <div className="ch-list">
        {archived && (
          <div className="ch-filter">
            <Archive size={13} />
            <span>{t("chat.ctx.archived")}</span>
            <button className="btn quiet icon-only" onClick={() => setArchivedView(false)} aria-label={t("chat.ctx.archivedBack")} title={t("chat.ctx.archivedBack")}>
              <X size={13} />
            </button>
          </div>
        )}
        {pinned.length > 0 && (
          <div>
            <div className="side-label">{t("chat.ctx.pinned")}</div>
            {pinned.map(row)}
          </div>
        )}
        {days.map((d) => {
          const these = rest.filter((c) => day(c.updated) === d);
          if (these.length === 0) return null;
          return (
            <div key={d}>
              <div className="side-label">{t(dayKeys[d])}</div>
              {these.map(row)}
            </div>
          );
        })}
        {list && list.length === 0 && <p className="ch-none">{archived ? t("chat.ctx.archivedNone") : t("chat.none")}</p>}
        {!archived && (
          <button className="nav ch-archived-btn" onClick={() => setArchivedView(true)}>
            <Archive size={14} /> {t("chat.ctx.archived")}
          </button>
        )}
      </div>
      {room && (
        <div className="side-foot ch-room">
          <div className="ch-room-title">{t("chat.where")}</div>
          {room.machines.map((m) => (
            <div key={m.name} className="ch-room-row">
              <span className={"ch-dot" + (m.online || m.updating ? " on" : "")} />
              <span className="ch-room-name">{m.name}</span>
              <span>{roomState(m, roomWords)}</span>
            </div>
          ))}
          <div className="ch-room-row">
            <span className={"ch-dot" + (room.server.slots > 0 ? " on" : "")} />
            <span className="ch-room-name">{room.server.name}</span>
            <span>{t("chat.slotsUsed", { n: room.server.used, of: room.server.slots })}</span>
          </div>
        </div>
      )}
    </>
  );
}

// Rename is a conversation of the list while the user gives it a title: Enter or leaving keeps it, Escape does not.
function Rename({ c, className, mark, done }: { c: ClaudeChat; className: string; mark: ReactNode; done: () => void }) {
  const [title, setTitle] = useState(c.title);
  const kept = useRef(false);
  const keep = () => {
    if (kept.current) return;
    kept.current = true;
    done();
    const next = title.trim();
    if (!next || next === c.title) return;
    api(`/chats/${encodeURIComponent(c.id)}/title`, { title: next }).then(
      () => changed(),
      (e: Error) => toast(e.message, { kind: "error" }),
    );
  };
  return (
    <div className={className + " renaming"}>
      {mark}
      <input
        className="ch-rename"
        value={title}
        autoFocus
        onFocus={(e) => e.currentTarget.select()}
        onChange={(e) => setTitle(e.target.value)}
        onBlur={keep}
        onKeyDown={(e) => {
          e.stopPropagation();
          if (e.key === "Enter") keep();
          else if (e.key === "Escape") {
            kept.current = true;
            done();
          }
        }}
        aria-label={t("chat.ctx.rename")}
        maxLength={120}
      />
    </div>
  );
}

// Chat is a conversation with Claude Code, or a new one without id; on a phone, without id, the list of conversations,
// and a new one with ?new.
export function Chat({ id, waiting }: { id?: string; waiting: number }) {
  const phone = usePhone();
  if (id)
    return (
      <ThreadChat.Provider value={id} key={id}>
        <Thread id={id} />
      </ThreadChat.Provider>
    );
  if (phone && !query("new")) return <ChatList />;
  return <NewChat waiting={waiting} />;
}

// ChatList is the conversations on a phone, on a page of their own.
function ChatList() {
  return (
    <div className="ch-page ch-list-page">
      <header className="ch-head ch-list-head">
        <h1>{t("nav.chat")}</h1>
        <a className="btn quiet icon-only" {...link("/chat?new=1")} aria-label={t("chat.new")}>
          <SquarePen size={18} />
        </a>
      </header>
      <div className="ch-list-body">
        <ChatNav page />
      </div>
    </div>
  );
}

// toSend is what the box holds as a message carries it: the text with what it mentions, and the files.
function toSend(text: string, box: Box) {
  const files = asSent(box.files);
  return { text: withMentions(text, box.mentions), files: files.send, shown: files.shown };
}

function DropHint() {
  return (
    <div className="ch-drop">
      <Paperclip size={18} />
      {t("chat.attach.drop.here")}
    </div>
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

function Thread({ id }: { id: string }) {
  const feed = useFeed(id);
  const c = feed.chat;
  const ask = useMemo(() => (c?.state === "waiting" ? pendingAsk(feed.events) : undefined), [c?.state, feed.events]);
  const [pending, setPending] = useState<(Pending & { after: number })[]>([]);
  const settings = useChatSettings();
  const box = useBox(settings?.attach_mb || 20);
  const drop = useDrop(box);
  const [count, setCount] = useState(page);
  const running = !!c && (c.state === "answering" || c.state === "waiting");
  const lastSeq = feed.events.length ? feed.events[feed.events.length - 1].seq || 0 : 0;
  useEffect(() => {
    setPending((p) => p.filter((x) => !feed.events.some((e) => e.kind === "user" && (e.seq || 0) > x.after && (e.text || "") === x.text)));
  }, [feed.events]);
  const all = useMemo(() => toMessages(feed.events, { draft: feed.draft, running, pending }), [feed.events, feed.draft, running, pending]);
  const steady = useSteady(all);
  const messages = useMemo(() => (steady.length > count ? steady.slice(steady.length - count) : steady), [steady, count]);
  const seconds = useMemo(() => all.reduce((n, m) => n + (turnOf(m as never)?.seconds || 0), 0), [all]);
  const stick = useStickToBottom({ initial: "instant", resize: "smooth" });
  // What Claude comes to wait on is brought into sight, also when the user had gone up the thread.
  useEffect(() => {
    if (!ask) return;
    const frame = requestAnimationFrame(() => {
      const card = stick.scrollRef.current?.querySelector<HTMLElement>(`[data-ask="${CSS.escape(ask.request)}"]`);
      if (card) card.scrollIntoView({ block: "nearest" });
      else stick.scrollToBottom("instant");
    });
    return () => cancelAnimationFrame(frame);
  }, [ask?.request]); // eslint-disable-line react-hooks/exhaustive-deps

  const say = useCallback(
    async (typed: string) => {
      if (!typed.trim() && box.files.length === 0) return;
      // While Claude waits on a permission, what the user writes denies it and tells Claude what to do instead; while it
      // waits on a question, it answers it in the user's words. Files wait in the box for the next message.
      if (ask) {
        const text = typed;
        if (!text.trim()) return;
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
      const { text, files, shown } = toSend(typed, box);
      const kept = { files: box.files, mentions: box.mentions };
      box.clear();
      setPending((p) => [...p, { text, files: shown, after: lastSeq }]);
      stick.scrollToBottom();
      try {
        await api(`/chats/${encodeURIComponent(id)}/messages`, { text, files });
      } catch (e) {
        // What it carried goes back to the box, for the user to send it again.
        box.restore(kept.files, kept.mentions);
        setPending((p) => p.filter((x) => x.text !== text));
        toast(t("chat.notSent"), { sub: (e as Error).message, kind: "error" });
      }
    },
    [id, lastSeq, stick, box, ask],
  );
  const onNew = useCallback(async (m: AppendMessage) => say(m.content.map((p) => (p.type === "text" ? p.text : "")).join("")), [say]);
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
      <BoxProvider box={box} sendFiles={() => say("")} dictation={!!settings?.dictation}>
        <ThreadAsk.Provider value={ask}>
          <ChatFiles.Provider value={c?.state === "closed" || c?.lost ? "" : id}>
            <ThreadView
              stick={stick}
              className={drop.over ? "dropping" : undefined}
              rootProps={drop.props}
              head={<Head chat={c} ask={ask} seconds={seconds} />}
              earlier={all.length > count}
              foot={
                <>
                  {c?.lost ? (
                    <Lost chat={c} />
                  ) : c?.state === "closed" ? (
                    <div className="ch-closed">{t("chat.closed")}</div>
                  ) : (
                    <Composer
                      placeholder={!ask ? t("chat.reply") : ask.tool === askTool ? t("chat.replyAnswer") : t("chat.replyInstead")}
                      now={boxState(c, ask)}
                      onStop={ask ? onCancel : undefined}
                    />
                  )}
                  {c && <p className="ch-note">{t("chat.note", { where: c.machine || t("chat.server") })}</p>}
                </>
              }
              overlay={drop.over && <DropHint />}
            />
          </ChatFiles.Provider>
        </ThreadAsk.Provider>
      </BoxProvider>
    </AssistantRuntimeProvider>
  );
}

function Head({ chat: c, ask, seconds }: { chat?: ClaudeChat; ask?: Ask; seconds: number }) {
  const [menu, setMenu] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!menu) return;
    const away = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setMenu(false);
    document.addEventListener("mousedown", away);
    return () => document.removeEventListener("mousedown", away);
  }, [menu]);
  if (!c)
    return (
      <header className="ch-head">
        <a className="ch-back" {...link("/chat")} aria-label={t("nav.chat")}>
          <ChevronLeft size={20} />
        </a>
      </header>
    );
  const resume = resumeCommand(c);
  const copy = () =>
    navigator.clipboard?.writeText(resume).then(
      () => toast(t("chat.copied"), { sub: t("chat.copiedSub", { where: c.machine || t("chat.server") }) }),
      () => toast(resume),
    );
  const close = () => {
    setMenu(false);
    api(`/chats/${c.id}/close`, {}).catch((e: Error) => toast(e.message, { kind: "error" }));
  };
  const state = boxState(c, ask);
  const now = state ? t(boxStateKeys[state]) : c.state === "closed" ? t("chat.closedShort") : "";
  return (
    <header className="ch-head">
      <a className="ch-back" {...link("/chat")} aria-label={t("nav.chat")}>
        <ChevronLeft size={20} />
      </a>
      <span className="ch-head-titles">
        <h1 title={c.title}>{c.title || t("chat.untitled")}</h1>
        <span className="ch-head-sub">
          {(c.state === "waiting" || c.state === "answering") && <span className={"ch-dot " + c.state} />}
          {[c.machine || t("chat.server"), now].filter(Boolean).join(" · ")}
        </span>
      </span>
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
        <button className="btn ch-resume" disabled={!resume} onClick={copy} title={resume}>
          <SquareTerminal size={13} /> {t("chat.resume")}
        </button>
        <a className="btn quiet icon-only ch-head-new" {...link("/chat?new=1")} aria-label={t("chat.new")}>
          <SquarePen size={17} />
        </a>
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
              {resume && (
                <button role="menuitem" className="ch-resume-item" onClick={() => (setMenu(false), copy())}>
                  {t("chat.resume")}
                </button>
              )}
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
  const apart = !!status?.chat_plans?.length;
  const { data: machines } = useData<Machine[]>(apart ? "/machines" : null);
  const { data: server } = useData<{ chats?: ChatAccount }>(apart && where === "server" ? "/machines/server" : null);
  // The plan this conversation spends: that of the account of the chats where it runs, when they have one there.
  const plan = status && chatPlan(status, where === "server" ? server?.chats : machines?.find((m) => m.name === where)?.chats);
  const [repo, setRepo] = useState("");
  const [model, setModel] = useState("");
  const [mode, setMode] = useState("");
  const [sent, setSent] = useState<Pending | null>(null);
  const box = useBox(settings?.attach_mb || 20);
  const drop = useDrop(box);
  const permission = mode || settings?.permission || "auto";
  const free = room?.machines.find(hasRoom);
  const off = room?.machines.filter((m) => !m.online && !m.updating) || [];
  const updating = room?.machines.filter((m) => m.updating) || [];
  const full = room?.machines.filter((m) => m.online && !m.updating && m.used >= m.slots) || [];
  const on = where === "server" ? !!room && room.server.slots > 0 : where ? !!room?.machines.find((m) => m.name === where)?.online : !!free || (!!room && room.server.slots > 0);
  const goesToServer = !!room && room.machines.length > 0 && (where === "server" || (!where && !free));

  const start = useCallback(
    async (typed: string) => {
      if (!typed.trim() && box.files.length === 0) return;
      const { text, files, shown } = toSend(typed, box);
      setSent({ text, files: shown });
      try {
        const c = await api<ClaudeChat>("/chats", { where, repo, model, permission, text, files });
        box.clear();
        navigate("/chat/" + c.id);
      } catch (e) {
        setSent(null);
        toast(t("chat.notStarted"), { sub: (e as Error).message, kind: "error", ms: 8000 });
      }
    },
    [where, repo, model, permission, box],
  );
  const onNew = useCallback(async (m: AppendMessage) => start(m.content.map((p) => (p.type === "text" ? p.text : "")).join("")), [start]);
  const messages = useMemo<ThreadMessageLike[]>(() => (sent ? toMessages([], { pending: [sent] }) : []), [sent]);
  const runtime = useExternalStoreRuntime<ThreadMessageLike>({ messages, convertMessage: (m) => m, isRunning: !!sent, onNew });

  const whereOptions: Option[] = [
    { value: "", label: t("chat.anywhere"), hint: free ? t("chat.anywhereNow", { where: free.name }) : t("chat.anywhereServer") },
    ...(room?.machines || []).map((m) => ({
      value: m.name,
      label: m.name,
      hint: m.updating
        ? t("chat.updating", { n: m.used })
        : !m.online
          ? m.seen
            ? t("chat.offSince", { when: at(m.seen) })
            : t("chat.off")
          : t("chat.slotsFree", { n: Math.max(0, m.slots - m.used), of: m.slots }),
    })),
    {
      value: "server",
      label: room?.server.name || t("chat.server"),
      hint: room ? t("chat.slotsFree", { n: Math.max(0, room.server.slots - room.server.used), of: room.server.slots }) : "",
    },
  ];
  const repoOptions: Option[] = [
    { value: "", label: "~", hint: t("chat.home") },
    ...(status?.repos || []).map((r) => ({ value: r.source, label: shortRepo(r.repo), hint: r.repo })),
  ];
  const modeOptions: Option[] = (settings?.modes || ["auto"]).map((m) => ({ value: m, label: t("chat.permission", { mode: modeName(m) }) }));
  const name = (me?.name || "").split(" ")[0];
  const sub = [
    waiting > 0 ? tn("chat.hello.waits", waiting) : "",
    status?.running.length ? tn("chat.hello.running", status.running.length) : "",
    plan ? t("chat.hello.plan", { n: Math.round(plan.week_used_percent) }) : "",
  ].filter(Boolean);

  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <BoxProvider box={box} sendFiles={() => start("")} dictation={!!settings?.dictation}>
        <div className={"ch-page ch-new-page" + (drop.over ? " dropping" : "")} {...drop.props}>
          <header className="ch-head ch-new-head">
            <a className="ch-back" {...link("/chat")} aria-label={t("nav.chat")}>
              <ChevronLeft size={20} />
            </a>
            <span className="ch-head-titles">
              <h1>{t("chat.new")}</h1>
            </span>
          </header>
          <div className="ch-new">
            <img className="ch-new-mark" src="/icon.svg" alt="" />
            <h1>{name ? t("chat.hello", { name }) : t("chat.helloNoName")}</h1>
            {sub.length > 0 && <p className="ch-new-sub">{sub.join(" · ")}</p>}
            {goesToServer && (off.length > 0 || updating.length > 0 || full.length > 0) && (
              <div className="ch-warn">
                <Server size={15} />
                <span>
                  <b>
                    {off.length > 0
                      ? off[0].seen
                        ? t("chat.warnOffSince", { machine: off[0].name, when: at(off[0].seen) })
                        : t("chat.warnOff", { machine: off[0].name })
                      : updating.length > 0
                        ? t("chat.warnUpdating", { machine: updating[0].name })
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
          {drop.over && <DropHint />}
        </div>
      </BoxProvider>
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
