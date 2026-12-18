import { stateOf } from "./sidebar";
import type { Chat } from "./types";

// Seen is when the user last saw each conversation, by id, and those they marked unread by hand, as "unread".
export type Seen = Record<string, string>;

export const unreadMark = "unread";

// readSeen reads what this device keeps.
export function readSeen(value: string): Seen {
  try {
    const seen: unknown = JSON.parse(value || "{}");
    if (!seen || typeof seen !== "object" || Array.isArray(seen)) return {};
    return Object.fromEntries(Object.entries(seen).filter(([, v]) => typeof v === "string")) as Seen;
  } catch {
    return {};
  }
}

// isUnread is whether a conversation ended a turn or asked the user since they last saw it, or they marked it so. What
// else changes it, as kamar restarting, does not count. One the user never opened on this device counts as seen until
// it settles again, so the first visit does not mark them all.
export function isUnread(chat: Chat, seen: Seen, since: string): boolean {
  const at = seen[chat.id];
  if (at === unreadMark) return true;
  const state = stateOf(chat);
  if (!chat.settled || (state !== "waits" && state !== "quiet")) return false;
  return Date.parse(chat.settled) > Date.parse(at || since);
}

// markSeen is what the device keeps once the user saw a conversation as it is now.
export function markSeen(seen: Seen, chat: Chat): Seen {
  return { ...seen, [chat.id]: chat.settled || chat.updated };
}

// markUnread is what the device keeps once the user marks a conversation unread by hand.
export function markUnread(seen: Seen, id: string): Seen {
  return { ...seen, [id]: unreadMark };
}

// prune drops what the device keeps of conversations the list no longer has, so it does not grow forever.
export function prune(seen: Seen, chats: Chat[]): Seen {
  const ids = new Set(chats.map((c) => c.id));
  return Object.fromEntries(Object.entries(seen).filter(([id]) => ids.has(id)));
}
