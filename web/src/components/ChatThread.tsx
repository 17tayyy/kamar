import { ComposerPrimitive, MessagePrimitive, ThreadPrimitive, useAui, useAuiState, type ThreadMessageLike } from "@assistant-ui/react";
import { ArrowDown, ArrowUp, Square } from "lucide-react";
import { createContext, useContext, useEffect, useMemo, useRef, useState, type ComponentType, type HTMLAttributes, type ReactNode } from "react";
import type { StickToBottomInstance } from "use-stick-to-bottom";
import { askTool, saidOf, turnOf, type Ask } from "../chat";
import { splitMentions } from "../mention";
import { AskCard } from "./ChatAsk";
import { MessageItems } from "./ChatMenu";
import { contextMenu } from "./ContextMenu";
import { FileChip, MentionChip } from "./ChatBox";
import { t } from "../i18n";
import { ReasoningGroup, ReasoningPart, TextPart, ToolCard, ToolGroup, Notices } from "./ChatParts";
import { Orbit, type OrbitState } from "./Orbit";

// The thread of a conversation with Claude Code, as the chat and a task's session show it.

// ThreadChat is the id of the conversation a thread shows, for what Claude asks in it to be answered there; a task's
// session has none, as kamar answers what its agents ask.
export const ThreadChat = createContext("");

function focusComposer() {
  document.querySelector<HTMLTextAreaElement>(".ch-input")?.focus();
}

// ThreadAsk is what the conversation waits on, for its last turn to show it even when the events left it to another.
export const ThreadAsk = createContext<Ask | undefined>(undefined);

// ChatFiles is the conversation whose thread this is, for its messages to fetch the files attached to them; empty
// where there are none to fetch, as once the conversation is closed.
export const ChatFiles = createContext("");

// page is how many messages a thread shows at first, and how many more each time it shows earlier ones.
export const page = 60;

// useSteady keeps the messages that did not change as they were, so that only the ones that did render again.
export function useSteady(messages: ThreadMessageLike[]): ThreadMessageLike[] {
  const kept = useRef(new Map<string, { sig: string; m: ThreadMessageLike }>());
  return useMemo(() => {
    const next = new Map<string, { sig: string; m: ThreadMessageLike }>();
    const out = messages.map((m) => {
      const sig = turnOf(m as never)?.sig ?? m.role + ":" + JSON.stringify(m.content) + JSON.stringify(m.metadata?.custom || {});
      const was = kept.current.get(m.id || "");
      const use = was && was.sig === sig ? was.m : m;
      next.set(m.id || "", { sig, m: use });
      return use;
    });
    kept.current = next;
    return out;
  }, [messages]);
}

// ThreadView is a thread that fills its page: what was said, which stays at the end while more comes unless the user
// went up, and the box to write below. On a phone it fits the part of the screen the keyboard leaves.
export function ThreadView({
  stick,
  head,
  foot,
  earlier,
  system,
  className,
  rootProps,
  overlay,
}: {
  stick: StickToBottomInstance;
  head?: ReactNode;
  foot: ReactNode;
  earlier?: boolean;
  system?: ComponentType;
  className?: string;
  // rootProps go on the thread's page, such as what takes files dropped on it, and overlay above it all.
  rootProps?: HTMLAttributes<HTMLDivElement>;
  overlay?: ReactNode;
}) {
  useViewportFit();
  // The keyboard, or anything else, that makes the thread shorter keeps its end in sight when it was there.
  useEffect(() => {
    const el = stick.scrollRef.current;
    if (!el) return;
    let h = el.clientHeight;
    const watch = new ResizeObserver(() => {
      const was = h;
      h = el.clientHeight;
      if (h < was && !stick.state.escapedFromLock) stick.scrollToBottom("instant");
    });
    watch.observe(el);
    return () => watch.disconnect();
  }, [stick.scrollRef, stick.state, stick.scrollToBottom]);
  return (
    <ThreadPrimitive.Root className={"ch-page" + (className ? " " + className : "")} {...rootProps}>
      {head}
      <div className="ch-scroll" ref={stick.scrollRef}>
        <div className="ch-thread" ref={stick.contentRef}>
          {earlier && <ThreadPrimitive.LoadEarlier className="btn quiet ch-earlier">{t("chat.earlier.load")}</ThreadPrimitive.LoadEarlier>}
          <ThreadPrimitive.Messages components={{ UserMessage, AssistantMessage, SystemMessage: system }} />
        </div>
      </div>
      {!stick.isAtBottom && (
        <button className="ch-down" onClick={() => stick.scrollToBottom()} aria-label={t("chat.toBottom")}>
          <ArrowDown size={15} />
        </button>
      )}
      <div className="ch-foot">{foot}</div>
      {overlay}
    </ThreadPrimitive.Root>
  );
}

let fitting = 0;

// useViewportFit makes the page, on a phone, as tall as what the keyboard leaves of the screen, where it is, so that
// opening the keyboard moves nothing but the box, which stays right above it.
function useViewportFit() {
  useEffect(() => {
    const vv = window.visualViewport;
    if (!vv) return;
    const root = document.documentElement;
    const fit = () => {
      // Zoomed in, the page stays as it is.
      if (vv.scale > 1.01) {
        root.style.removeProperty("--vv-height");
        root.style.removeProperty("--vv-top");
        root.classList.remove("kb-open");
        return;
      }
      root.style.setProperty("--vv-height", vv.height + "px");
      root.style.setProperty("--vv-top", vv.offsetTop + "px");
      root.classList.toggle("kb-open", window.innerHeight - vv.height > 120);
    };
    fitting++;
    root.classList.add("vv-fit");
    fit();
    vv.addEventListener("resize", fit);
    vv.addEventListener("scroll", fit);
    return () => {
      vv.removeEventListener("resize", fit);
      vv.removeEventListener("scroll", fit);
      if (--fitting > 0) return;
      root.classList.remove("vv-fit", "kb-open");
      root.style.removeProperty("--vv-height");
      root.style.removeProperty("--vv-top");
    };
  }, []);
}

// UserMessage is what the user said, in a bubble, with the files attached and what it mentions above it; what a task
// asks says so, and a long one shows its start until opened.
function UserMessage() {
  const pending = useAuiState((s) => !!s.message.metadata?.isOptimistic);
  const custom = useAuiState((s) => s.message.metadata?.custom) as { asked?: boolean; queued?: "way" | "late" } | undefined;
  const text = useAuiState((s) => s.message.content.map((p) => (p.type === "text" ? p.text : "")).join(""));
  const files = useAuiState((s) => saidOf(s.message)?.files);
  const id = useContext(ChatFiles);
  const split = useMemo(() => splitMentions(text), [text]);
  const [open, setOpen] = useState(false);
  const clamped = !!custom?.asked && split.text.length > 700 && !open;
  const file = (fid?: string) => (fid && id ? `/api/chats/${encodeURIComponent(id)}/files/${encodeURIComponent(fid)}` : undefined);
  const root = useRef<HTMLDivElement>(null);
  const said = split.text.trim();
  return (
    <MessagePrimitive.Root
      ref={root}
      className={"ch-msg ch-user" + (pending ? " pending" : "") + (custom?.asked ? " ch-asked" : "")}
      {...contextMenu(said ? (close) => <MessageItems text={said} el={root.current} close={close} /> : null, { touch: false })}
    >
      {custom?.asked && <div className="ch-who">{t("tc.asked")}</div>}
      {(files?.length || split.mentions.length) > 0 && (
        <div className="ch-said">
          {split.mentions.map((m) => (
            <MentionChip key={m.kind + m.id} m={m} />
          ))}
          {files?.map((f, i) => (
            <FileChip key={f.id || i} file={f} href={file(f.id)} />
          ))}
        </div>
      )}
      {split.text.trim() && <div className={"ch-bubble" + (clamped ? " clamped" : "")}>{split.text}</div>}
      {clamped && (
        <button className="link ch-more" onClick={() => setOpen(true)}>
          {t("tc.seeAll")}
        </button>
      )}
      {custom?.queued && <div className="ch-queued">{custom.queued === "late" ? t("tc.late") : t("tc.onItsWay")}</div>}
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
  const text = useAuiState((s) =>
    s.message.parts
      .map((p) => (p.type === "text" ? p.text : ""))
      .filter((x) => x.trim())
      .join("\n\n"),
  );
  const root = useRef<HTMLDivElement>(null);
  return (
    <MessagePrimitive.Root
      ref={root}
      className="ch-msg ch-ai"
      {...contextMenu(text ? (close) => <MessageItems text={text} markdown el={root.current} close={close} /> : null, { touch: false })}
    >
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
  const isLast = useAuiState((s) => s.message.isLast);
  const pending = useContext(ThreadAsk);
  const waiting = turn?.waiting ?? (isLast ? pending : undefined);
  const out: ReactNode[] = [];
  if (chat && waiting && status?.type === "running") out.push(<AskCard key={waiting.request} chat={chat} ask={waiting} onWrite={focusComposer} />);
  if (turn) out.push(<Notices key="n" turn={turn} />);
  if (status?.type === "running") {
    const state: OrbitState = waiting ? "waiting" : last ? "tool" : "thinking";
    const say = waiting
      ? waiting.tool === askTool
        ? t("chat.waitingAnswer")
        : t("chat.waitingYou")
      : last
        ? t("chat.using", { tool: last.replace(/^mcp__(.+?)__/, "$1 · ") })
        : t("chat.answering");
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

// Composer is the box to write to Claude: Enter sends and Shift+Enter goes to a new line; while the thread runs, a
// button stops it, and it says what Claude does. With storeKey, what the user was writing stays until they send it,
// also on leaving the page. While Claude waits on the user, question says it asks rather than wants a permission, and
// onStop stops the turn beside Send.
export function Composer({
  placeholder,
  state,
  question,
  onStop,
  tools,
  autoFocus = true,
  storeKey,
}: {
  placeholder: string;
  state?: string;
  question?: boolean;
  onStop?: () => void;
  tools?: ReactNode;
  autoFocus?: boolean;
  storeKey?: string;
}) {
  const running = useAuiState((s) => s.thread.isRunning);
  useDraft(storeKey);
  return (
    <ComposerPrimitive.Root className="ch-box">
      <ComposerPrimitive.Input className="ch-input" placeholder={placeholder} submitMode="enter" autoFocus={autoFocus} rows={1} maxRows={14} />
      <div className="ch-box-foot">
        {tools}
        <span className="ch-box-end">
          {state === "waiting" ? (
            <span className="ch-state waiting">
              <span className="ch-dot" /> {question ? t("chat.waitingAnswer") : t("chat.waitingYou")}
            </span>
          ) : state === "answering" || state === "working" ? (
            <span className="ch-state">
              <span className="ch-dot" /> {state === "working" ? t("tc.working") : t("chat.answering")}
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

// useDraft keeps what the box holds under key, the same place the app's other boxes keep theirs, and puts it back.
function useDraft(key?: string) {
  const aui = useAui();
  const text = useAuiState((s) => s.composer.text);
  const was = useRef("");
  useEffect(() => {
    if (!key) return;
    try {
      const saved = localStorage.getItem("kamar:draft:" + key);
      if (saved && !aui.composer().getState().text) aui.composer().setText(saved);
    } catch {
      // Without storage there is no draft to keep.
    }
  }, [key, aui]);
  useEffect(() => {
    // An empty box forgets the draft only once it held something: sent or cleared, not before it was put back.
    const before = was.current;
    was.current = text;
    if (!key || (!text && !before)) return;
    try {
      if (text) localStorage.setItem("kamar:draft:" + key, text);
      else localStorage.removeItem("kamar:draft:" + key);
    } catch {
      // As above.
    }
  }, [key, text]);
}
