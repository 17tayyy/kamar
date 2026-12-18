import { FileText } from "lucide-react";
import { useState } from "react";
import { Button } from "~/components/ui/button";
import { useData } from "~/data/api";
import { query } from "~/router";
import { PageView, type Page } from "./PageView";

// ChatPages is the panel at the right of a conversation with the page its agent published last, or the one the
// address names, once it has one; closed, a button opens it again.
export function ChatPages({ chat }: { chat: string }) {
  const loaded = useData<{ pages: Page[] }>(`/pages?chat=${encodeURIComponent(chat)}`);
  const pages = loaded.data?.pages || [];
  const [closed, setClosed] = useState("");
  const named = query("page");
  const open = pages.find((p) => p.id === named) || pages[0];
  if (!open) return null;
  const key = `${open.id}/${open.version}`;
  if (closed === key) {
    return (
      <Button aria-label={open.title} className="absolute top-2 right-3 z-10" onClick={() => setClosed("")} size="sm" variant="outline">
        <FileText />
        {open.title}
      </Button>
    );
  }
  return (
    <aside className="flex w-[44%] min-w-80 max-w-3xl shrink-0 flex-col border-l bg-background max-lg:hidden" data-slot="chat-pages">
      <PageView id={open.id} key={open.id} onClose={() => setClosed(key)} />
    </aside>
  );
}
