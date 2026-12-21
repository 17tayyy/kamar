import { ArrowDown, FileDiff, FileText, GitBranch, LoaderCircle, MessageCircleWarning } from "lucide-react";
import { openedNow } from "~/components/chat/KamarCard";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { changedTurns, type PanelSource } from "~/chat/changes";
import type { Command } from "~/chat/commands";
import { findMessage, seqOf } from "~/chat/find";
import { historyOf } from "~/chat/history";
import { useChat } from "~/chat/live";
import { splitMentions } from "~/chat/mention";
import { move } from "~/chat/outbox";
import { chaptersOf, nextStepOf, stepsOf } from "~/chat/turn";
import type { OpenChat, Sending } from "~/chat/types";
import { AskCard } from "~/components/chat/AskCard";
import { Composer, type ComposerHandle } from "~/components/chat/Composer";
import { DiffPanel, usePanelOpener } from "~/components/chat/DiffPanel";
import { DropArea } from "~/components/chat/DropArea";
import { FilePanel, useFileOpener, type FileSource } from "~/components/chat/FileCard";
import { FastToggle, ModePicker } from "~/components/chat/ModePicker";
import { ModelPicker, providers } from "~/components/chat/ModelPicker";
import { Queue } from "~/components/chat/Queue";
import { EditorLinkCtx, GitActionsControl, useEditorLink } from "~/components/chat/GitActionsControl";
import { TimelineEntry } from "~/components/chat/MessagesTimeline";
import { Chapters, NextStepBox, Steps } from "~/components/chat/TurnExtras";
import { StateDot, stateText } from "~/components/ChatList";
import { PagePanel, useChatPages, type PageSource } from "~/components/pages/ChatPages";
import { Button } from "~/components/ui/button";
import { Skeleton } from "~/components/ui/skeleton";
import { api, seldom, useData, useLive } from "~/data/api";
import type { Loaded } from "~/data/live";
import { stateOf } from "~/data/sidebar";
import type { Chat } from "~/data/types";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { navigate, useHash } from "~/router";
import { Message, NotFound } from "./Message";

// ChatPage is the page of the conversation with this id, as the address writes it. The sidebar's list has only the
// latest ones and none that was archived, so kamar is asked for one that is not there.
// One open beside the page leaves the address to the page's own, and room in its header for the button that closes it.
export function ChatPage({ id, chats, beside }: { id: string; chats: Loaded<Chat[]>; beside?: boolean }) {
  const listed = chats.data?.find((c) => encodeURIComponent(c.id) === id);
  const ask = !listed && !!(chats.data || chats.error);
  // No event of the conversation is after this one, and the page shows none yet.
  const alone = useData<{ chat: Chat }>(ask ? `/chats/${id}?after=${Number.MAX_SAFE_INTEGER}` : null, seldom);
  // The page of a conversation stays as it is when the list takes it in, as with a new one, or leaves it out.
  const seen = useRef<{ id: string; chat: Chat }>(undefined);
  const chat = listed || alone.data?.chat || (seen.current?.id === id ? seen.current.chat : undefined);
  if (chat) seen.current = { id, chat };
  if (ask && alone.status === 404) return <NotFound />;
  if (chat) return <Conversation beside={beside} chat={chat} id={id} key={id} />;
  if (alone.error) return <Message icon={MessageCircleWarning} text={alone.error} title={t("chat.failed")} />;
  return <Loading />;
}

// useBottom keeps a scrolled box at its end while what it holds grows, unless the user scrolled up to read.
function useBottom() {
  const box = useRef<HTMLDivElement>(null);
  const inside = useRef<HTMLDivElement>(null);
  const stuck = useRef(true);
  const top = useRef(0);
  const [away, setAway] = useState(false);
  const go = () => {
    stuck.current = true;
    setAway(false);
    if (box.current) box.current.scrollTop = box.current.scrollHeight;
  };
  useLayoutEffect(() => {
    const keep = () => stuck.current && box.current && (box.current.scrollTop = box.current.scrollHeight);
    keep();
    if (!inside.current || typeof ResizeObserver === "undefined") return;
    const sizes = new ResizeObserver(keep);
    sizes.observe(inside.current);
    if (box.current) sizes.observe(box.current);
    return () => sizes.disconnect();
  }, []);
  const onScroll = () => {
    const el = box.current!;
    const end = el.scrollHeight - el.scrollTop - el.clientHeight < 48;
    // Only going up lets go: what grows below does not.
    if (end) stuck.current = true;
    else if (el.scrollTop < top.current) stuck.current = false;
    top.current = el.scrollTop;
    setAway(!stuck.current);
  };
  return { box, inside, away, go, onScroll };
}

function Conversation({ chat: listed, id, beside }: { chat: Chat; id: string; beside?: boolean }) {
  // What the agent shows from now on opens; what it showed before, while the user was elsewhere, waits in the thread.
  useState(openedNow);
  const { chat: live, thread, running, read, off, events } = useChat(id);
  const turns = useMemo(() => changedTurns(events), [events]);
  const steps = useMemo(() => stepsOf(events), [events]);
  const next = useMemo(() => nextStepOf(events), [events]);
  const chapters = useMemo(() => chaptersOf(events), [events]);
  const [panel, setPanel] = useState<PanelSource | PageSource | FileSource | null>(null);
  usePanelOpener(setPanel);
  useFileOpener(setPanel);
  // A page the agent publishes takes the panel, unless the user reads a diff there.
  const box = useRef<HTMLDivElement>(null);
  const pages = useChatPages(id, box, (page) => setPanel((now) => (now && now.kind !== "page" ? now : page)));
  const chat: OpenChat = live || listed;
  const openIn = useEditorLink(chat);
  const agent = providers[chat.provider || ""] || "";
  const composer = useRef<ComposerHandle>(null);
  const bottom = useBottom();
  const address = useHash();
  const hash = beside ? "" : address;
  const shown = thread.rows.length > 0;
  // A search takes the user to a message: the page goes to it once it has it, and marks it a moment.
  useEffect(() => {
    const seq = seqOf(hash);
    if (!read || !seq) return;
    const timer = window.setTimeout(() => {
      const found = findMessage(bottom.inside.current, seq);
      if (!found) return;
      found.scrollIntoView({ block: "center" });
      found.dataset.found = "";
      window.setTimeout(() => delete found.dataset.found, 1600);
    }, 120);
    return () => window.clearTimeout(timer);
  }, [hash, read, shown, bottom.inside]);
  const [failed, setFailed] = useState("");
  const [goingOn, setGoingOn] = useState(false);
  const here = useRef(true);
  useEffect(() => {
    here.current = true;
    return () => {
      here.current = false;
    };
  }, []);
  const { data: commands } = useLive<Command[]>("/chats/commands?chat=" + encodeURIComponent(id), seldom);
  const history = useMemo(
    () =>
      historyOf(
        thread.rows.flatMap((r) => {
          if (r.type !== "user") return [];
          const { text, mentions } = splitMentions(r.text);
          return [{ id: r.key, prompt: text, mentions }];
        }),
      ),
    [thread.rows],
  );

  const ask = async (path: string, body: unknown = {}) => {
    setFailed("");
    try {
      await api(`/chats/${id}/${path}`, body);
    } catch (e) {
      setFailed(t("chat.notDone", { why: (e as Error).message }));
    }
  };
  const send = async (text: string, files: Sending[]) => {
    bottom.go();
    setFailed("");
    await api(`/chats/${id}/messages`, { text, files }).catch((e: Error) => {
      throw new Error(t("chat.notSent", { why: e.message }));
    });
  };
  const goOnHere = () => {
    setFailed("");
    setGoingOn(true);
    return api<Chat>(`/chats/${id}/continue`, {}).then(
      (next) => {
        move(chat.id, next.id);
        // The user may have gone elsewhere while it started, and finds it in the sidebar.
        if (here.current) navigate("/chat/" + encodeURIComponent(next.id));
      },
      (e: Error) => {
        setGoingOn(false);
        setFailed(t("chat.notDone", { why: e.message }));
      },
    );
  };

  const state = stateOf(chat);
  const closed = chat.state === "closed";
  const waits = thread.asks.length > 0;
  const diffing = !!panel && panel.kind !== "page" && panel.kind !== "file";
  const togglePanel = () => setPanel(diffing ? null : { kind: "turn", chat: id, seq: 0 });
  const togglePage = () => setPanel(panel?.kind === "page" || !pages.shown ? null : { kind: "page", id: pages.shown.id });
  return (
    <div className="@container relative flex min-h-0 min-w-0 flex-1" ref={box}>
      <DropArea className="flex min-h-0 min-w-0 flex-1 flex-col" onFiles={(files) => composer.current?.attach(files)}>
        <header className={cn("flex h-12 shrink-0 items-center gap-3 border-b px-5 max-md:px-3", beside && "pe-12")}>
          <h1 className="min-w-0 truncate font-medium text-sm">{chat.title || t("chats.untitled")}</h1>
          {state && (
            <span className="flex shrink-0 items-center gap-1.5 text-muted-foreground text-xs" data-slot="chat-state">
              <StateDot state={state} />
              {closed ? t("chat.closedShort") : stateText({ ...chat, tool: chat.tool || listed.tool })}
            </span>
          )}
          {chat.branch && (
            <span className="ms-auto flex min-w-0 items-center gap-1.5 text-muted-foreground text-xs max-md:hidden" title={chat.branch}>
              <GitBranch className="size-3.5 shrink-0" />
              <span className="truncate font-mono text-2xs">{chat.branch}</span>
            </span>
          )}
          {chapters.length > 0 && (
            <span className={cn(!chat.branch && "ms-auto")}>
              <Chapters chapters={chapters} thread={() => bottom.inside.current} />
            </span>
          )}
          {pages.shown && (
            <Button aria-pressed={panel?.kind === "page"} className={cn(!chat.branch && !chapters.length && "ms-auto")} onClick={togglePage} size="sm" variant="ghost-muted">
              <FileText />
              {t("pages.title")}
            </Button>
          )}
          {chat.worktree && <GitActionsControl chat={chat} />}
          {chat.branch && (
            <Button aria-pressed={diffing} onClick={togglePanel} size="sm" variant="ghost-muted">
              <FileDiff />
              {t("chat.changes")}
            </Button>
          )}
        </header>
        <div className="relative min-h-0 flex-1">
          <div className="h-full overflow-y-auto overscroll-contain [scrollbar-gutter:stable_both-edges]" data-slot="thread" onScroll={bottom.onScroll} ref={bottom.box}>
            <div aria-busy={!read} className="px-3 sm:px-5" ref={bottom.inside}>
              <div className="h-3 sm:h-4" />
              <EditorLinkCtx.Provider value={openIn}>
                {thread.rows.map((row, i) => (
                  <TimelineEntry agent={agent || undefined} chat={id} key={row.key} row={row} waits={waits && i === thread.rows.length - 1} />
                ))}
              </EditorLinkCtx.Provider>
              <div className="chat-content-lane flex flex-col gap-2 pb-4 empty:hidden">
                {read && !thread.rows.length && <p className="py-10 text-center text-muted-foreground text-sm">{t("chat.empty")}</p>}
                {steps.length > 0 && (running || steps.some((s) => s.status !== "completed")) && <Steps steps={steps} />}
                {next && !running && <NextStepBox key={next.key} onSend={closed || chat.lost ? undefined : (text) => send(text, [])} step={next} />}
                {waits && <AskCard agent={agent || "Claude"} ask={thread.asks[0]} chat={id} key={thread.asks[0].request} more={thread.asks.length - 1} />}
              </div>
            </div>
          </div>
          {bottom.away && (
            <Button
              aria-label={t("chat.latest")}
              className="absolute bottom-3 left-1/2 -translate-x-1/2 rounded-full shadow-md"
              onClick={bottom.go}
              size="icon-sm"
              variant="outline"
            >
              <ArrowDown />
            </Button>
          )}
        </div>
        <div className="mx-auto w-full max-w-[calc(var(--chat-content-max-width)+2.5rem)] shrink-0 px-3 pb-3 sm:px-5 sm:pb-4">
          {off && (
            <p className="pb-2 text-warning-foreground text-xs" role="status">
              {t("chat.off")}
            </p>
          )}
          {failed && (
            <p className="pb-2 text-destructive-foreground text-xs" role="alert">
              {failed}
            </p>
          )}
          {chat.lost && (
            <div className="mb-2 flex items-center gap-3 rounded-lg bg-muted px-3 py-2 text-xs">
              <span className="flex-1">{t("chat.lost")}</span>
              <Button disabled={goingOn} onClick={goOnHere} size="sm" variant="outline">
                {goingOn && <LoaderCircle className="motion-safe:animate-spin" />}
                {t(goingOn ? "new.starting" : "chat.goOnHere")}
              </Button>
            </div>
          )}
          <Queue
            agent={agent || undefined}
            held={!!chat.queue_held}
            onNow={(item) => void ask(`queue/${item}/send`)}
            onRemove={(item) => void ask(`queue/${item}/remove`)}
            queue={chat.queue || []}
          />
          {closed && !chat.lost && (
            <p className="rounded-lg bg-muted px-3 py-2 text-center text-muted-foreground text-xs" data-slot="closed">
              {t("chat.closed")}
            </p>
          )}
          {!closed && !chat.lost && (
            <Composer
              agent={agent || undefined}
              commands={commands || []}
              draft={chat.id}
              history={history}
              onSend={send}
              onStop={() => void ask("interrupt")}
              placeholder={running ? t("chat.placeholderRunning") : agent ? t("chat.placeholderAgent", { agent }) : t("chat.placeholder")}
              ref={composer}
              running={running}
              tools={
                agent ? (
                  // Another agent goes on with the model its session started with: kamar cannot change it yet.
                  <span className="px-2 text-muted-foreground text-xs">{chat.model || agent}</span>
                ) : (
                  <>
                    <ModePicker mode={chat.permission || ""} onPick={(mode) => void ask("mode", { mode })} />
                    <ModelPicker effort={chat.effort || ""} model={chat.model || ""} onPick={(picked) => void ask("model", picked)} />
                    {chat.fast && <FastToggle fast={chat.fast} onChange={(on) => void ask("fast", { on })} />}
                  </>
                )
              }
            />
          )}
        </div>
      </DropArea>
      {panel?.kind === "file" ? (
        <FilePanel key={panel.file} onClose={() => setPanel(null)} source={panel} />
      ) : panel?.kind === "page" ? (
        <PagePanel beside={beside} id={panel.id} key={panel.id} onClose={() => setPanel(null)} />
      ) : (
        panel && (
          <DiffPanel
            beside={beside}
            onClose={() => setPanel(null)}
            onComment={closed || chat.lost ? undefined : (text) => send(text, [])}
            onSource={setPanel}
            openIn={openIn}
            source={panel}
            turns={turns}
          />
        )
      )}
    </div>
  );
}

function Loading() {
  return (
    <div aria-label={t("chat.loading")} className="flex flex-1 flex-col items-center justify-center gap-3" role="status">
      <Skeleton className="size-9" />
      <Skeleton className="mt-3 h-5 w-52" />
      <Skeleton className="h-3.5 w-72 max-w-4/5" />
    </div>
  );
}
