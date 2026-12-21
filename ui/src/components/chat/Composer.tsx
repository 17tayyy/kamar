// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { EditorContent, useEditor, type JSONContent } from "@tiptap/react";
import { BookText, CircleCheckBig, FileText, GitPullRequest, ListPlusIcon, PaperclipIcon, Slash, X } from "lucide-react";
import { useEffect, useImperativeHandle, useMemo, useRef, useState, type ReactNode, type Ref } from "react";
import { Button } from "~/components/ui/button";
import { Hint } from "~/components/ui/tooltip";
import { searchCommands, type Command } from "~/chat/commands";
import { extensions, menuAt, paragraphs, written, type Menu } from "~/chat/editor";
import { attach, sizeText } from "~/chat/files";
import { step, type Entry, type Position } from "~/chat/history";
import { withMentions, type MentionKind } from "~/chat/mention";
import { boxOf, change, move, send as sendFrom, useBox, write, writtenIn } from "~/chat/outbox";
import type { Sending } from "~/chat/types";
import { useMentions, type Found } from "~/chat/useMentions";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { ComposerSurface, composerMainSurfaceClassName } from "./ComposerSurface";

export interface ComposerHandle {
  attach: (files: File[]) => void;
  focus: () => void;
}

const icons: Record<MentionKind, typeof FileText> = { task: CircleCheckBig, pull: GitPullRequest, note: BookText, release: FileText };

type Option = { key: string; icon: typeof FileText; title: string; sub: string; pick: Found | Command };

// Composer is the box to write to Claude. Enter sends and Shift+Enter starts a line; @ and # point at something of
// kamar's, / calls a command or a skill, the arrows bring back what was said before, and files come pasted, dropped or
// chosen. What did not get to kamar yet stays on this device under draft. onSend fails with what to tell the user when
// the message did not go, and the box has it again. own, when given, makes another draft for each message, which says how
// it goes there and leaves this box free for the next one.
export function Composer({
  draft,
  placeholder,
  commands,
  history,
  running = false,
  tools,
  onSend,
  own,
  onStop,
  ref,
  agent = "Claude",
}: {
  draft: string;
  placeholder: string;
  commands: Command[];
  history: Entry[];
  running?: boolean;
  tools?: ReactNode;
  onSend: (text: string, files: Sending[], draft: string) => Promise<void>;
  own?: (title: string) => string;
  onStop?: () => void;
  ref?: Ref<ComposerHandle>;
  // agent is the name of the agent it writes to.
  agent?: string;
}) {
  const { files, going, failed } = useBox(draft);
  const [left, setLeft] = useState<string[]>([]);
  const [menu, setMenu] = useState<Menu | null>(null);
  const [chosen, setChosen] = useState(0);
  const [empty, setEmpty] = useState(() => !writtenIn(draft).length);
  const [position, setPosition] = useState<Position | null>(null);
  const picker = useRef<HTMLInputElement>(null);
  const hint = useRef(placeholder);
  hint.current = placeholder;
  // Escape closes the menu of this trigger until another one opens.
  const closed = useRef<number | null>(null);

  const found = useMentions(menu && menu.kind !== "slash" ? menu.query : null, menu?.kind === "pull");
  const options = useMemo<Option[]>(() => {
    if (!menu) return [];
    if (menu.kind === "slash") {
      return searchCommands(commands, menu.query)
        .slice(0, 50)
        .map((c) => ({ key: "/" + c.name, icon: Slash, title: c.name, sub: c.description || "", pick: c }));
    }
    return found.map((f) => ({ key: f.kind + f.id, icon: icons[f.kind], title: f.title, sub: f.sub, pick: f }));
  }, [menu, commands, found]);
  useEffect(() => setChosen(0), [menu?.query, menu?.kind]);

  const add = async (list: File[]) => {
    if (!list.length) return;
    const got = await attach(list, files);
    change(draft, { files: [...boxOf(draft).files, ...got.added] });
    setLeft(got.left);
  };

  // The editor is made once: its handlers read what the box has now from here.
  const now = useRef({ key: (_: KeyboardEvent): boolean => false, add });

  const editor = useEditor({
    extensions: extensions(() => hint.current),
    content: docOf(writtenIn(draft)),
    autofocus: window.matchMedia?.("(pointer: fine)").matches ? "end" : false,
    editorProps: {
      attributes: {
        class:
          "composer-tiptap -m-1 block max-h-52 min-h-[round(up,calc(2lh+--spacing(2)),1px)] overflow-y-auto p-1 whitespace-pre-wrap wrap-break-word bg-transparent leading-relaxed text-foreground focus:outline-none",
        role: "textbox",
        "aria-multiline": "true",
        "aria-label": t("chat.box", { agent }),
      },
      handleKeyDown: (_, e) => now.current.key(e),
      clipboardTextParser: (text, _context, _plain, view) => view.state.schema.nodeFromJSON(paragraphs(text.replace(/\r\n?/g, "\n"))).slice(0),
      handlePaste: (view, e) => {
        const pasted = Array.from(e.clipboardData?.files || []);
        if (pasted.length) {
          void now.current.add(pasted);
          return true;
        }
        // What is copied from a page goes as its text, and only what was copied from a box like this one keeps its mentions.
        const text = e.clipboardData?.getData("text/plain");
        if (!text || e.clipboardData?.getData("text/html").includes("data-mention")) return false;
        view.pasteText(text);
        return true;
      },
    },
    onTransaction: ({ editor }) => {
      const next = menuAt(editor);
      if (!next || next.from !== closed.current) closed.current = null;
      setMenu(closed.current === null && editor.isFocused ? next : null);
    },
    onBlur: () => setMenu(null),
    onUpdate: ({ editor }) => {
      const none = editor.isEmpty;
      setEmpty(none);
      write(draft, none ? [] : editor.getJSON().content || []);
    },
  });

  useImperativeHandle(ref, () => ({ attach: (list) => void now.current.add(list), focus: () => editor?.commands.focus("end") }), [editor]);

  const pick = (o: Option) => {
    if (!menu) return;
    const content =
      "kind" in o.pick
        ? [
            { type: "mention", attrs: { kind: o.pick.kind, id: o.pick.id, title: o.pick.title } },
            { type: "text", text: " " },
          ]
        : [{ type: "text", text: `/${o.pick.name} ` }];
    // A space after the trigger is not left twice.
    const after = editor.state.doc.textBetween(menu.to, Math.min(menu.to + 1, editor.state.doc.content.size), "\n");
    editor
      .chain()
      .focus()
      .insertContentAt({ from: menu.from, to: menu.to + (after === " " ? 1 : 0) }, content)
      .run();
  };

  const send = () => {
    const said = written(editor.state.doc);
    const text = said.text.trim();
    if (going || (!text && !files.length)) return;
    const content = editor.isEmpty ? [] : editor.getJSON().content || [];
    const sent = files.map(({ name, type, data }) => ({ name, type, data }));
    const to = own ? own(text.split("\n")[0].slice(0, 120) || files[0].name) : draft;
    if (to !== draft) move(draft, to);
    void sendFrom(to, { text, files, content }, () => onSend(withMentions(text, said.mentions), sent, to));
    editor.commands.clearContent(true);
    setLeft([]);
    setPosition(null);
  };

  // The message that did not go is back in the box.
  const was = useRef(going);
  useEffect(() => {
    if (was.current && !going && failed) editor.commands.setContent(docOf(writtenIn(draft)), { emitUpdate: true });
    was.current = going;
  }, [going, failed, editor, draft]);

  const recall = (direction: "back" | "forward"): boolean => {
    const to = step(direction, history, position, written(editor.state.doc).text);
    if (!to) return false;
    editor.commands.setContent(paragraphs(to.prompt, history.find((e) => e.id === to.position?.id)?.mentions), { emitUpdate: true });
    editor.commands.focus("end");
    setPosition(to.position);
    return true;
  };

  now.current = {
    add,
    key: (e) => {
      if (e.isComposing || e.keyCode === 229) return false;
      if (menu && options.length) {
        if (e.key === "ArrowDown" || e.key === "ArrowUp") {
          setChosen((c) => (c + (e.key === "ArrowDown" ? 1 : options.length - 1)) % options.length);
          return true;
        }
        if ((e.key === "Enter" && !e.shiftKey) || e.key === "Tab") {
          pick(options[Math.min(chosen, options.length - 1)]);
          return true;
        }
      }
      if (e.key === "Escape") {
        if (menu) {
          closed.current = menu.from;
          setMenu(null);
          e.stopPropagation();
          return true;
        }
        if (running && onStop) {
          onStop();
          return true;
        }
        return false;
      }
      // A soft keyboard's Enter starts a line: there is a button to send.
      if (e.key === "Enter" && !e.shiftKey && !e.altKey && (e.metaKey || e.ctrlKey || !window.matchMedia?.("(pointer: coarse)").matches)) {
        send();
        return true;
      }
      if (e.key === "ArrowUp" && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey) return recall("back");
      if (e.key === "ArrowDown" && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey) return recall("forward");
      return false;
    },
  };

  const nothing = empty && !files.length;
  return (
    <div className="relative">
      {failed && (
        <p className="pb-2 text-destructive-foreground text-xs" role="alert">
          {failed}
        </p>
      )}
      {menu && options.length > 0 && <ComposerMenu chosen={Math.min(chosen, options.length - 1)} onPick={pick} options={options} />}
      <ComposerSurface.Shell>
        <ComposerSurface.Host>
          <div className={composerMainSurfaceClassName()} data-chat-composer-main-surface="true">
            <div className="rounded-2xl transition-[background-color] duration-200" data-chat-composer-surface="true" data-slot="composer">
              {(files.length > 0 || left.length > 0) && (
                <div className="flex flex-wrap items-center gap-2 px-3 pt-3">
                  {files.map((f) => (
                    <span className="flex h-9 max-w-60 items-center gap-2 rounded-lg border bg-muted ps-1.5 pe-1 text-xs" data-file={f.name} key={f.id}>
                      {f.preview ? <img alt="" className="size-6 rounded object-cover" src={f.preview} /> : <FileText className="ms-1 size-4 shrink-0 text-muted-foreground" />}
                      <span className="min-w-0 truncate">{f.name}</span>
                      <span className="shrink-0 text-muted-foreground">{sizeText(f.size)}</span>
                      <Button
                        aria-label={t("chat.detach", { name: f.name })}
                        onClick={() => change(draft, { files: files.filter((x) => x.id !== f.id) })}
                        size="icon-xs"
                        variant="ghost-muted"
                      >
                        <X />
                      </Button>
                    </span>
                  ))}
                  {left.length > 0 && (
                    <p className="text-warning-foreground text-xs" role="alert">
                      {t("chat.leftOut", { names: left.join(", ") })}
                    </p>
                  )}
                </div>
              )}
              <div className="relative px-4 pt-3.5 pb-2 sm:pt-4" data-chat-composer-body="true">
                <EditorContent editor={editor} />
              </div>
              <div className="flex min-w-0 flex-nowrap items-center overflow-visible px-2 pb-2" data-chat-composer-footer="true">
                <div className="me-2">
                  <Hint label={t("chat.attach")}>
                    <Button
                      aria-label={t("chat.attach")}
                      onClick={() => picker.current?.click()}
                      onPointerDown={(e) => e.preventDefault()}
                      size="icon-sm"
                      type="button"
                      variant="ghost"
                    >
                      <PaperclipIcon className="translate-y-px" />
                    </Button>
                  </Hint>
                </div>
                <input
                  className="hidden"
                  multiple
                  onChange={(e) => {
                    void add(Array.from(e.target.files || []));
                    e.target.value = "";
                  }}
                  ref={picker}
                  type="file"
                />
                <div className="relative flex min-w-0 flex-1 flex-nowrap items-center justify-end gap-2" data-chat-composer-actions="right">
                  <div className="relative flex min-w-0 flex-1 items-center justify-start gap-0.5" data-chat-composer-controls="footer">
                    {tools}
                  </div>
                  <div className="flex shrink-0 items-center justify-end gap-2">
                    {running && onStop && (
                      <Hint keys={["Esc"]} label={t("chat.stop")}>
                        <button
                          aria-label={t("chat.stop")}
                          className="flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-full bg-destructive/90 text-white shadow-destructive/24 shadow-xs inset-shadow-control-highlight transition-colors duration-150 hover:bg-destructive active:shadow-none active:inset-shadow-control-pressed disabled:cursor-default disabled:opacity-64 disabled:hover:bg-destructive/90 sm:h-8 sm:w-8 [&_svg]:pointer-events-none"
                          onClick={onStop}
                          type="button"
                        >
                          <svg aria-hidden="true" fill="currentColor" height="12" viewBox="0 0 12 12" width="12">
                            <rect height="8" rx="1.5" width="8" x="2" y="2" />
                          </svg>
                        </button>
                      </Hint>
                    )}
                    {(!running || !nothing) && (
                      <Hint label={running ? t("chat.queueIt") : t("chat.send")}>
                        <button
                          aria-label={running ? t("chat.queueIt") : t("chat.send")}
                          className="relative isolate flex h-9 w-9 items-center justify-center overflow-hidden rounded-full bg-message-action text-message-action-foreground shadow-xs transition-all duration-150 hover:scale-105 hover:bg-message-action-hover enabled:cursor-pointer enabled:shadow-message-action/24 enabled:inset-shadow-control-highlight active:shadow-none active:inset-shadow-control-pressed disabled:pointer-events-none disabled:bg-foreground/12 disabled:text-muted-foreground disabled:shadow-none disabled:hover:scale-100 sm:h-8 sm:w-8 [&_svg]:pointer-events-none"
                          disabled={nothing || !!going}
                          onClick={send}
                          type="button"
                        >
                          {running ? (
                            <ListPlusIcon aria-hidden="true" className="size-4" />
                          ) : (
                            <svg aria-hidden="true" fill="none" height="14" viewBox="0 0 14 14" width="14">
                              <path d="M7 11.5V2.5M7 2.5L3 6.5M7 2.5L11 6.5" stroke="currentColor" strokeLinecap="round" strokeLinejoin="round" strokeWidth="1.8" />
                            </svg>
                          )}
                        </button>
                      </Hint>
                    )}
                  </div>
                </div>
              </div>
            </div>
          </div>
        </ComposerSurface.Host>
      </ComposerSurface.Shell>
    </div>
  );
}

// docOf is a document with these paragraphs, or an empty one, which has one of its own.
const docOf = (content: JSONContent[]) => (content.length ? { type: "doc", content } : "");

// ComposerMenu is what the trigger offers, over the box. The keyboard stays in the box.
function ComposerMenu({ options, chosen, onPick }: { options: Option[]; chosen: number; onPick: (o: Option) => void }) {
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    // A newer browser gives a promise back, which is nothing for the effect to return.
    void list.current?.children[chosen]?.scrollIntoView?.({ block: "nearest" });
  }, [chosen]);
  return (
    <div className="dropdown-glass absolute inset-x-0 bottom-full z-20 mb-2 overflow-hidden rounded-xl shadow-lg">
      <div aria-label={t("chat.menu")} className="max-h-72 overflow-y-auto p-1" ref={list} role="listbox">
        {options.map((o, i) => (
          <div
            aria-selected={i === chosen}
            className={cn("flex h-8 cursor-pointer items-center gap-2 rounded-md px-2 text-sm hover:bg-accent/60", i === chosen && "bg-accent")}
            key={o.key}
            onMouseDown={(e) => {
              e.preventDefault();
              onPick(o);
            }}
            role="option"
          >
            <o.icon className="size-4 shrink-0 text-muted-foreground" />
            <span className="max-w-3/5 shrink-0 truncate">{o.title}</span>
            <span className="min-w-0 flex-1 truncate text-muted-foreground text-xs">{o.sub}</span>
          </div>
        ))}
      </div>
    </div>
  );
}
