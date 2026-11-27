import { Archive, ArchiveRestore, Copy, ExternalLink, FileText, Globe, Link2, Pencil, Pin, PinOff, Search, SquareTerminal, TextSelect, X, type LucideIcon } from "lucide-react";
import { useState } from "react";
import { api, changed } from "../api";
import type { ClaudeChat } from "../chat";
import { chatActions, closeAsks, plainText, resumeCommand, toolCopies, type ChatAction, type ToolCopy } from "../chatmenu";
import { openOutside } from "../desktop";
import { t, type Key } from "../i18n";
import { copyLink } from "./Menu";
import { toast } from "./Toast";

// copyText copies text and says so; where the browser does not let it, the toast shows the text to copy by hand.
export function copyText(text: string, said = t("chat.ctx.copied"), sub?: string) {
  const fallback = () => toast(text, { kind: "info", ms: 8000 });
  if (!navigator.clipboard) return fallback();
  navigator.clipboard.writeText(text).then(() => toast(said, { sub }), fallback);
}

const chatPath = (c: ClaudeChat) => "/chat/" + c.id;

// setArchived takes a conversation out of the list, or puts it back, with a way to undo it.
export function setArchived(c: ClaudeChat, archived: boolean) {
  return api(`/chats/${encodeURIComponent(c.id)}/archive`, { archived }).then(
    () => {
      changed();
      toast(archived ? t("chat.ctx.archivedToast") : t("chat.ctx.unarchivedToast"), {
        sub: c.title || t("chat.untitled"),
        undo: () => void setArchived(c, !archived),
      });
    },
    (e: Error) => toast(e.message, { kind: "error" }),
  );
}

const convIcons: Record<ChatAction, LucideIcon> = {
  "open-tab": ExternalLink,
  rename: Pencil,
  pin: Pin,
  unpin: PinOff,
  "copy-resume": SquareTerminal,
  "copy-link": Link2,
  archive: Archive,
  unarchive: ArchiveRestore,
  close: X,
};

const convLabels: Record<ChatAction, Key> = {
  "open-tab": "chat.ctx.openTab",
  rename: "chat.ctx.rename",
  pin: "chat.ctx.pin",
  unpin: "chat.ctx.unpin",
  "copy-resume": "chat.ctx.copyResume",
  "copy-link": "common.copyLink",
  archive: "chat.ctx.archive",
  unarchive: "chat.ctx.unarchive",
  close: "chat.ctx.close",
};

// ConvItems are what a conversation of the list can do. Closing one while Claude answers or waits asks first, here.
export function ConvItems({ c, close, rename }: { c: ClaudeChat; close: () => void; rename: () => void }) {
  const [asking, setAsking] = useState(false);
  const id = encodeURIComponent(c.id);
  const fail = (e: Error) => toast(e.message, { kind: "error" });
  const stop = () => {
    close();
    api(`/chats/${id}/close`, {}).then(() => changed(), fail);
  };
  if (asking)
    return (
      <div className="ch-ctx-ask">
        <p>{t("chat.ctx.closeRunning")}</p>
        <button role="menuitem" className="danger" onClick={stop} autoFocus>
          <X size={13} /> {t("chat.ctx.closeAnyway")}
        </button>
        <button role="menuitem" onClick={close}>
          {t("common.cancel")}
        </button>
      </div>
    );
  const run: Record<ChatAction, () => void> = {
    "open-tab": () => (close(), openOutside(location.origin + chatPath(c))),
    rename: () => (close(), rename()),
    pin: () => (close(), api(`/chats/${id}/pin`, { pinned: true }).then(() => changed(), fail)),
    unpin: () => (close(), api(`/chats/${id}/pin`, { pinned: false }).then(() => changed(), fail)),
    "copy-resume": () => (close(), copyText(resumeCommand(c), t("chat.copied"), t("chat.copiedSub", { where: c.machine || t("chat.server") }))),
    "copy-link": () => (close(), copyLink(chatPath(c), () => toast(t("common.linkCopied")))),
    archive: () => (close(), setArchived(c, true)),
    unarchive: () => (close(), setArchived(c, false)),
    close: () => (closeAsks(c) ? setAsking(true) : stop()),
  };
  return (
    <>
      {chatActions(c).map((a, i) => {
        if (a === "-") return <div key={i} className="menu-sep" />;
        const Icon = convIcons[a];
        return (
          <button key={a} role="menuitem" className={a === "close" ? "danger" : undefined} data-action={a} onClick={run[a]}>
            <Icon size={13} /> {t(convLabels[a])}
          </button>
        );
      })}
    </>
  );
}

// selectionIn is the text the user selected inside el, if any.
function selectionIn(el: HTMLElement | null): string {
  const sel = window.getSelection();
  if (!el || !sel || sel.isCollapsed || !sel.anchorNode || !el.contains(sel.anchorNode)) return "";
  return sel.toString();
}

// MessageItems copy a message: what the user selected in it, its text as it reads, or, of Claude's, its Markdown.
export function MessageItems({ text, markdown, el, close }: { text: string; markdown?: boolean; el: HTMLElement | null; close: () => void }) {
  const selected = selectionIn(el);
  const copy = (what: string) => () => (close(), copyText(what));
  return (
    <>
      {selected && (
        <button role="menuitem" onClick={copy(selected)}>
          <TextSelect size={13} /> {t("chat.ctx.copySelection")}
        </button>
      )}
      <button role="menuitem" data-action="copy-text" onClick={copy(markdown ? plainText(text) : text)}>
        <Copy size={13} /> {t("chat.ctx.copyText")}
      </button>
      {markdown && (
        <button role="menuitem" data-action="copy-markdown" onClick={copy(text)}>
          <FileText size={13} /> {t("chat.ctx.copyMarkdown")}
        </button>
      )}
    </>
  );
}

const toolIcons: Record<ToolCopy, LucideIcon> = {
  command: SquareTerminal,
  output: Copy,
  path: FileText,
  url: Globe,
  pattern: Search,
  input: Copy,
};

const toolLabels: Record<ToolCopy, Key> = {
  command: "chat.ctx.copyCommand",
  output: "chat.ctx.copyOutput",
  path: "chat.ctx.copyPath",
  url: "chat.ctx.copyUrl",
  pattern: "chat.ctx.copyPattern",
  input: "chat.ctx.copyInput",
};

// toolItems are what can be copied of a tool's card, or null when there is nothing to copy.
export function toolItems(name: string, args: Record<string, unknown>, output: string) {
  const copies = toolCopies(name, args, output);
  if (copies.length === 0) return null;
  return (close: () => void) =>
    copies.map(({ what, text }) => {
      const Icon = toolIcons[what];
      return (
        <button key={what} role="menuitem" data-action={"copy-" + what} onClick={() => (close(), copyText(text))}>
          <Icon size={13} /> {t(toolLabels[what])}
        </button>
      );
    });
}
