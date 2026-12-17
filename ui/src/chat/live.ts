import { useEffect, useMemo, useReducer } from "react";
import { addDelta, threadOf, type Thread } from "./thread";
import type { ChatEvent, Draft, OpenChat } from "./types";

export interface Open {
  chat?: OpenChat;
  events: ChatEvent[];
  draft: Draft | null;
  // read says the events kept before the page opened came.
  read: boolean;
  gone?: boolean;
  off?: boolean;
}

export type Told = { type: "chat"; data: OpenChat } | { type: "event"; data: ChatEvent } | { type: "draft"; data: Draft } | { type: "read" | "gone" | "off" | "on" };

export const nothing: Open = { events: [], draft: null, read: false };

// tell adds what the stream of a conversation says to what the page has. A stream that opens again says the latest
// events again, which are taken once.
export function tell(s: Open, e: Told): Open {
  switch (e.type) {
    case "chat":
      // Between turns Claude writes nothing: what is left of a draft was cut.
      return { ...s, chat: e.data, draft: e.data.state === "answering" || e.data.state === "waiting" ? s.draft : null };
    case "draft":
      return { ...s, draft: e.data };
    case "read":
      return s.read ? s : { ...s, read: true };
    case "gone":
      return { ...s, gone: true };
    case "off":
      return s.off ? s : { ...s, off: true };
    case "on":
      return s.off ? { ...s, off: false } : s;
    case "event": {
      const seq = e.data.seq || 0;
      if (e.data.kind === "delta") return { ...s, draft: addDelta(s.draft, e.data) };
      if (!seq) return s;
      if (seq <= (s.events.at(-1)?.seq || 0)) return s;
      return { ...s, events: [...s.events, e.data], draft: null };
    }
  }
}

export interface OpenThread extends Open {
  thread: Thread;
  running: boolean;
}

// useChat is the conversation of an id, live. The events that come together are put on the page together.
export function useChat(id: string): OpenThread {
  const [state, hear] = useReducer((s: Open, all: Told[]) => all.reduce(tell, s), nothing);
  useEffect(() => {
    let source: EventSource | undefined;
    let again: number | undefined;
    let flush: number | undefined;
    let heard: Told[] = [];
    let last = 0;
    const say = (e: Told) => {
      heard.push(e);
      flush ??= window.setTimeout(() => {
        flush = undefined;
        const all = heard;
        heard = [];
        hear(all);
      }, 30);
    };
    const open = () => {
      const now = new EventSource(`/api/chats/${id}/events?after=${last}`);
      source = now;
      now.onopen = () => say({ type: "on" });
      now.onmessage = (m) => {
        let e: Told;
        try {
          e = JSON.parse(m.data);
        } catch {
          return;
        }
        if (e.type === "event") last = Math.max(last, e.data.seq || 0);
        say(e);
        say({ type: "read" });
      };
      now.onerror = () => {
        say({ type: "off" });
        // The browser opens it again from the address it has, which would tell every event since: this one is from the
        // latest heard.
        now.close();
        window.clearTimeout(again);
        again = window.setTimeout(open, 2_000);
      };
    };
    // A page the browser keeps for Back must not keep its connection.
    const hide = () => {
      window.clearTimeout(again);
      source?.close();
    };
    const show = (e: PageTransitionEvent) => e.persisted && open();
    open();
    window.addEventListener("pagehide", hide);
    window.addEventListener("pageshow", show);
    return () => {
      window.removeEventListener("pagehide", hide);
      window.removeEventListener("pageshow", show);
      window.clearTimeout(flush);
      hide();
    };
  }, [id]);
  const running = state.chat?.state === "answering" || state.chat?.state === "waiting";
  const thread = useMemo(() => threadOf(state.events, state.draft, running), [state.events, state.draft, running]);
  return { ...state, thread, running };
}
