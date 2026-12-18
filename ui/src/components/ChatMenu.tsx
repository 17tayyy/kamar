import { Archive, ArchiveRestore, Circle, CircleCheck, Columns2, Download, ExternalLink, GitFork, Pin, PinOff } from "lucide-react";
import { useEffect, useRef } from "react";
import { download, fileName, toMarkdown } from "~/chat/export";
import type { ChatEvent } from "~/chat/types";
import { act } from "~/data/act";
import { api } from "~/data/api";
import type { Chat } from "~/data/types";
import { isUnread, markSeen, markUnread, prune, readSeen, type Seen } from "~/data/unread";
import { t } from "~/i18n";
import { chatsSeenKey, chatsSinceKey, store, stored, useStored } from "~/lib/stored";
import { navigate } from "~/router";
import { usePhone } from "~/work/phone";
import { openBeside } from "./Beside";
import { dismiss, toast } from "./Toast";

const keep = (seen: Seen) => store(chatsSeenKey, JSON.stringify(seen));

// useUnread tells which conversations the user has not seen as they are now, and marks those open, in the page or
// beside it, seen each time they settle, which leaves one they mark unread by hand marked until it settles again.
export function useUnread(chats: Chat[] | undefined, open: string[]): (chat: Chat) => boolean {
  const seen = readSeen(useStored(chatsSeenKey));
  const since = useStored(chatsSinceKey);
  const marked = useRef(new Map<string, string>());
  useEffect(() => {
    if (!stored(chatsSinceKey)) store(chatsSinceKey, new Date().toISOString());
  }, []);
  const shown = chats?.filter((c) => open.includes(c.id)) || [];
  const now = shown.map((c) => c.id + "@" + (c.settled || c.updated)).join(" ");
  useEffect(() => {
    let kept = readSeen(stored(chatsSeenKey));
    const was = kept;
    for (const c of shown) {
      const at = c.settled || c.updated;
      if (marked.current.get(c.id) === at) continue;
      marked.current.set(c.id, at);
      if (kept[c.id] !== at) kept = markSeen(kept, c);
    }
    if (kept !== was) keep(kept);
  }, [now]);
  useEffect(() => {
    if (!chats?.length) return;
    const kept = readSeen(stored(chatsSeenKey));
    const left = prune(kept, chats);
    if (Object.keys(left).length !== Object.keys(kept).length) keep(left);
  }, [chats]);
  return (chat) => !!since && !open.includes(chat.id) && isUnread(chat, seen, since);
}

const listPath = "/chats?limit=100";
export const archivedPath = "/chats?archived=1&limit=100";

// exportChat downloads a conversation in Markdown.
export async function exportChat(chat: Chat) {
  try {
    const got = await api<{ chat: Chat; events: ChatEvent[] }>(`/chats/${encodeURIComponent(chat.id)}`);
    const title = got.chat.title || chat.title || t("chats.untitled");
    download(fileName(title), toMarkdown(title, got.events || []));
  } catch (e) {
    toast(t("chats.exportFailed", { why: (e as Error).message }), { kind: "error" });
  }
}

// archiveChat takes a conversation out of the list, or puts it back; kamar decides what happens to its worktree.
export function archiveChat(chat: Chat, archived: boolean) {
  return act(() => api(`/chats/${encodeURIComponent(chat.id)}/archive`, { archived }), {
    says: archived ? t("chats.archived") : t("chats.unarchived"),
    change: (path, data) => (path === (archived ? listPath : archivedPath) && Array.isArray(data) ? data.filter((c: Chat) => c.id !== chat.id) : data),
  });
}

// forkChat starts a conversation that goes on from this one as it stood after the event seq, or as it stands with 0,
// and opens it.
export async function forkChat(id: string, seq = 0) {
  const said = toast(t("chats.forking"));
  try {
    const fork = await api<Chat>(`/chats/${encodeURIComponent(id)}/fork`, { seq });
    dismiss(said);
    navigate("/chat/" + encodeURIComponent(fork.id));
  } catch (e) {
    dismiss(said);
    toast(t("chats.forkFailed", { why: (e as Error).message }), { kind: "error" });
  }
}

function pinChat(chat: Chat) {
  const pinned = !chat.pinned;
  return act(() => api(`/chats/${encodeURIComponent(chat.id)}/pin`, { pinned }), {
    change: (path, data) => (path === listPath && Array.isArray(data) ? data.map((c: Chat) => (c.id === chat.id ? { ...c, pinned } : c)) : data),
  });
}

// ChatItems is what a conversation of the sidebar can do, in its right-click menu.
export function ChatItems({ chat, unread, archived, close }: { chat: Chat; unread: boolean; archived?: boolean; close: () => void }) {
  const phone = usePhone();
  const run = (f: () => unknown) => () => {
    close();
    f();
  };
  return (
    <>
      <button onClick={run(() => navigate("/chat/" + encodeURIComponent(chat.id)))} role="menuitem">
        <ExternalLink size={13} /> {t("ctx.open")}
      </button>
      {!phone && (
        <button onClick={run(() => openBeside(chat.id))} role="menuitem">
          <Columns2 size={13} /> {t("chats.openBeside")}
        </button>
      )}
      {!archived && (
        <button onClick={run(() => keep(unread ? markSeen(readSeen(stored(chatsSeenKey)), chat) : markUnread(readSeen(stored(chatsSeenKey)), chat.id)))} role="menuitem">
          {unread ? <CircleCheck size={13} /> : <Circle size={13} />} {unread ? t("chats.markRead") : t("chats.markUnread")}
        </button>
      )}
      {!archived && (
        <button onClick={run(() => pinChat(chat))} role="menuitem">
          {chat.pinned ? <PinOff size={13} /> : <Pin size={13} />} {chat.pinned ? t("chats.unpin") : t("chats.pin")}
        </button>
      )}
      <button onClick={run(() => forkChat(chat.id))} role="menuitem">
        <GitFork size={13} /> {t("chats.fork")}
      </button>
      <button onClick={run(() => exportChat(chat))} role="menuitem">
        <Download size={13} /> {t("chats.export")}
      </button>
      <div className="mx-2 my-1 h-px bg-border" />
      <button onClick={run(() => archiveChat(chat, !archived))} role="menuitem">
        {archived ? <ArchiveRestore size={13} /> : <Archive size={13} />} {archived ? t("chats.unarchive") : t("chats.archive")}
      </button>
    </>
  );
}
