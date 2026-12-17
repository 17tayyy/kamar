import { MessageCircle, MessageCircleWarning } from "lucide-react";
import { stateText } from "~/components/ChatList";
import { Skeleton } from "~/components/ui/skeleton";
import { seldom, useLive } from "~/data/api";
import type { Loaded } from "~/data/live";
import type { Chat } from "~/data/types";
import { t } from "~/i18n";
import { Message, NotFound } from "./Message";
import { Soon } from "./Soon";

// ChatPage is the page of the conversation with this id, as the address writes it. The sidebar's list has only the
// latest ones and none that was archived, so kamar is asked for one that is not there.
export function ChatPage({ id, chats }: { id: string; chats: Loaded<Chat[]> }) {
  const listed = chats.data?.find((c) => encodeURIComponent(c.id) === id);
  if (listed) return <Thread chat={listed} id={id} />;
  if (!chats.data && !chats.error) return <Loading />;
  return <Unlisted id={id} key={id} />;
}

function Unlisted({ id }: { id: string }) {
  // No event of the conversation is after this one, and the page shows none yet.
  const { data, error, status } = useLive<{ chat: Chat }>(`/chats/${id}?after=${Number.MAX_SAFE_INTEGER}`, seldom);
  if (status === 404) return <NotFound />;
  if (data) return <Thread chat={data.chat} id={id} />;
  if (error) return <Message icon={MessageCircleWarning} text={error} title={t("chat.failed")} />;
  return <Loading />;
}

function Thread({ chat, id }: { chat: Chat; id: string }) {
  const says = stateText(chat);
  return (
    <Soon icon={MessageCircle} text={t("soon.chat")} title={chat.title || t("chats.untitled")} today={"/chat/" + id}>
      {says && <span className="text-muted-foreground text-xs">{says}</span>}
    </Soon>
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
