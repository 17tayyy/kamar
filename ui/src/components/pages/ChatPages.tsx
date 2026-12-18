import { useEffect, useRef, type RefObject } from "react";
import { besideThread, rightPanel } from "~/components/chat/DiffPanel";
import { useData } from "~/data/api";
import { t } from "~/i18n";
import { query } from "~/router";
import { PageView, type Page } from "./PageView";

// PageSource is a page its agent published, in the right panel of a conversation in the place of a diff.
export type PageSource = { kind: "page"; id: string };

// useChatPages are the pages a conversation's agent published, and the one to show: the one the address names, or else
// the latest. It is opened when the conversation is, if the address names it or the conversation's box has room for it
// beside the thread, and each time the agent publishes a version of it.
export function useChatPages(chat: string, box: RefObject<HTMLElement | null>, open: (s: PageSource) => void): { pages: Page[]; shown?: Page } {
  const pages = useData<{ pages: Page[] }>(`/pages?chat=${encodeURIComponent(chat)}`).data?.pages;
  const named = query("page");
  const shown = pages?.find((p) => p.id === named) || pages?.[0];
  const key = shown ? `${shown.id}/${shown.version}` : "";
  const seen = useRef<string | null>(null);
  useEffect(() => {
    if (!pages || seen.current === key) return;
    const first = seen.current === null;
    seen.current = key;
    if (shown && (!first || shown.id === named || besideThread(box.current))) open({ kind: "page", id: shown.id });
  }, [pages, key]);
  return { pages: pages || [], shown };
}

// PagePanel is a page in the right panel of a conversation, beside another one when beside says so.
export function PagePanel({ id, onClose, beside }: { id: string; onClose: () => void; beside?: boolean }) {
  return (
    <aside aria-label={t("pages.title")} className={rightPanel} data-slot="chat-pages">
      <PageView beside={beside} id={id} key={id} onClose={onClose} />
    </aside>
  );
}
