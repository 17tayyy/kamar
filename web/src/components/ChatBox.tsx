import { ComposerPrimitive, useAui, useAuiState } from "@assistant-ui/react";
import { ArrowUp, AtSign, BookOpen, FileText, GitPullRequest, Mic, Paperclip, Plus, Rocket, Square, SquareKanban, X } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useRef, useState, type DragEvent, type ReactNode } from "react";
import { api, type PullLine, type Release, type TaskLine } from "../api";
import { fileSize, isImage, readFile, tooMuch, type Picked } from "../attach";
import type { BoxState, ChatFile } from "../chat";
import { locale, t, type Key } from "../i18n";
import { mentionName, mentionQuery, mentionRef, pickMention, type Mention, type MentionKind } from "../mention";
import { link } from "../router";
import { toast } from "./Toast";

// Box is what the user is about to send besides the text: the files attached and what they mention.
export interface Box {
  files: Picked[];
  mentions: Mention[];
  add: (files: File[]) => void;
  drop: (key: string) => void;
  mention: (m: Mention) => void;
  unmention: (m: Mention) => void;
  clear: () => void;
  // restore puts back what a message carried that could not be sent.
  restore: (files: Picked[], mentions: Mention[]) => void;
}

// useBox keeps what the user is about to send, with up to mb megabytes of files.
export function useBox(mb: number): Box {
  const [files, setFiles] = useState<Picked[]>([]);
  const [mentions, setMentions] = useState<Mention[]>([]);
  const add = useCallback(
    (picked: File[]) => {
      if (picked.length === 0) return;
      Promise.all(picked.map(readFile)).then(
        (read) =>
          setFiles((was) => {
            const all = [...was, ...read];
            if (tooMuch(all, mb)) {
              toast(t("chat.attach.tooMuch", { mb }), { kind: "error" });
              return was;
            }
            return all;
          }),
        (e: Error) => toast(t("chat.attach.unread"), { sub: e.message, kind: "error" }),
      );
    },
    [mb],
  );
  return {
    files,
    mentions,
    add,
    drop: useCallback((key: string) => setFiles((f) => f.filter((x) => x.key !== key)), []),
    mention: useCallback((m: Mention) => setMentions((was) => (was.some((x) => x.kind === m.kind && x.id === m.id) ? was : [...was, m])), []),
    unmention: useCallback((m: Mention) => setMentions((was) => was.filter((x) => !(x.kind === m.kind && x.id === m.id))), []),
    clear: useCallback(() => {
      setFiles([]);
      setMentions([]);
    }, []),
    restore: useCallback((f: Picked[], m: Mention[]) => {
      setFiles((was) => [...f, ...was]);
      setMentions((was) => [...m.filter((x) => !was.some((y) => y.kind === x.kind && y.id === x.id)), ...was]);
    }, []),
  };
}

// asSent are the files of the box as a message carries them, and as the thread shows them until kamar has them.
export function asSent(files: Picked[]): {
  send: { name: string; type: string; data: string }[];
  shown: ChatFile[];
} {
  return {
    send: files.map((f) => ({ name: f.name, type: f.type, data: f.data })),
    shown: files.map((f) => ({
      name: f.name,
      type: f.type,
      size: f.size,
      preview: f.preview,
    })),
  };
}

// useDrop lets files dropped anywhere on the page go to the box.
export function useDrop(box: Box) {
  const [over, setOver] = useState(false);
  const has = (e: DragEvent) => Array.from(e.dataTransfer?.types || []).includes("Files");
  return {
    over,
    props: {
      onDragOver: (e: DragEvent) => {
        if (!has(e)) return;
        e.preventDefault();
        setOver(true);
      },
      onDragLeave: (e: DragEvent) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node)) setOver(false);
      },
      onDrop: (e: DragEvent) => {
        if (!has(e)) return;
        e.preventDefault();
        setOver(false);
        box.add(Array.from(e.dataTransfer.files));
      },
    },
  };
}

// SendFiles sends what the box holds when there is no text, which the runtime does not send: files alone.
type SendFiles = () => void;

const BoxContext = createContext<{
  box: Box;
  sendFiles: SendFiles;
  dictation: boolean;
} | null>(null);

export function BoxProvider({ box, sendFiles, dictation, children }: { box: Box; sendFiles: SendFiles; dictation: boolean; children: ReactNode }) {
  return <BoxContext.Provider value={{ box, sendFiles, dictation }}>{children}</BoxContext.Provider>;
}

// Composer is the box to write to Claude: Enter sends and Shift+Enter goes to a new line; @ looks for something of
// kamar's to mention; files come with the clip, dropped or pasted; the microphone dictates where the browser turns
// speech into text on the device. While Claude answers, a button stops it, and now says what Claude does or waits on.
// While Claude waits on the user, onStop stops the turn beside Send.
export function Composer({
  placeholder,
  now,
  onStop,
  tools,
}: {
  placeholder: string;
  now?: BoxState;
  onStop?: () => void;
  tools?: ReactNode;
}) {
  const ctx = useContext(BoxContext)!;
  const { box, sendFiles } = ctx;
  const aui = useAui();
  const running = useAuiState((s) => s.thread.isRunning);
  const text = useAuiState((s) => s.composer.text);
  const input = useRef<HTMLTextAreaElement>(null);
  const picker = useRef<HTMLInputElement>(null);
  const [q, setQ] = useState<{ start: number; query: string } | null>(null);
  const [plus, setPlus] = useState(false);
  const found = useMentions(q?.query ?? null);
  const [sel, setSel] = useState(0);
  const dictate = useDictation(ctx.dictation, (said) => {
    const now = aui.composer.getState().text;
    aui.composer.setText(now + (now && !/\s$/.test(now) ? " " : "") + said);
  });
  useEffect(() => setSel(0), [q?.query]);
  // The caret goes after a mention picked as soon as the text with it is in the box, before the next key lands.
  const caret = useRef<{ text: string; at: number } | null>(null);
  useLayoutEffect(() => {
    const el = input.current;
    if (!el || !caret.current || el.value !== caret.current.text) return;
    el.focus();
    el.setSelectionRange(caret.current.at, caret.current.at);
    caret.current = null;
  }, [text]);
  const look = () => {
    const el = input.current;
    if (!el) return;
    setQ(mentionQuery(el.value, el.selectionStart ?? el.value.length));
  };
  const pick = (m: Mention) => {
    if (!q) return;
    const next = pickMention(aui.composer.getState().text, q, m);
    aui.composer.setText(next.text);
    box.mention(m);
    setQ(null);
    caret.current = { text: next.text, at: next.caret };
  };
  const startMention = () => {
    setPlus(false);
    const now = aui.composer.getState().text;
    const at = now && !/\s$/.test(now) ? " @" : "@";
    aui.composer.setText(now + at);
    requestAnimationFrame(() => {
      const el = input.current;
      if (!el) return;
      el.focus();
      el.setSelectionRange(el.value.length, el.value.length);
      look();
    });
  };
  const attach = () => {
    setPlus(false);
    picker.current?.click();
  };
  const empty = !text.trim() && box.files.length === 0;
  const onKey = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (!q || found.length === 0) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      setSel((i) => (i + (e.key === "ArrowDown" ? 1 : found.length - 1)) % found.length);
    } else if (e.key === "Enter" || e.key === "Tab") {
      e.preventDefault();
      pick(found[Math.min(sel, found.length - 1)]);
    } else if (e.key === "Escape") {
      e.preventDefault();
      setQ(null);
    }
  };
  const send = running ? (
    <ComposerPrimitive.Cancel className="ch-send stop" aria-label={t("chat.stop")} title={t("chat.stop") + " (Esc)"}>
      <Square size={11} fill="currentColor" />
    </ComposerPrimitive.Cancel>
  ) : (
    <button type="submit" className="ch-send" disabled={empty} aria-label={t("chat.send")} title={t("chat.send") + " (Enter)"}>
      <ArrowUp size={15} />
    </button>
  );
  const stop = onStop && (
    <button type="button" className="ch-send stop held" onClick={onStop} aria-label={t("chat.stopTurn")} title={t("chat.stopTurn")}>
      <Square size={11} fill="currentColor" />
    </button>
  );
  const mic = dictate.can && (
    <button
      type="button"
      className={"ch-tool-btn ch-mic" + (dictate.on ? " on" : "")}
      onClick={dictate.toggle}
      aria-pressed={dictate.on}
      aria-label={dictate.on ? t("chat.dictate.stop") : t("chat.dictate")}
      title={dictate.on ? t("chat.dictate.stop") : t("chat.dictate")}
    >
      <Mic size={15} />
    </button>
  );
  const said = dictate.on ? (
    <span className="ch-state listening">
      <span className="ch-dot" /> {t("chat.dictate.on")}
    </span>
  ) : now ? (
    <span className={"ch-state" + (now === "answering" ? "" : " waiting")}>
      <span className="ch-dot" /> {t(boxStateKeys[now])}
    </span>
  ) : null;
  return (
    <ComposerPrimitive.Root
      className={"ch-box" + (tools ? " with-tools" : "")}
      onSubmit={(e) => {
        if (q && found.length > 0) {
          e.preventDefault();
          return;
        }
        if (!text.trim() && box.files.length > 0 && !running) {
          e.preventDefault();
          sendFiles();
        }
      }}
    >
      {q && <MentionList found={found} sel={sel} query={q.query} onPick={pick} onHover={setSel} />}
      {(box.files.length > 0 || box.mentions.length > 0) && (
        <div className="ch-box-said">
          {box.mentions.map((m) => (
            <MentionChip key={m.kind + m.id} m={m} onDrop={() => box.unmention(m)} />
          ))}
          {box.files.map((f) => (
            <FileChip key={f.key} file={f} onDrop={() => box.drop(f.key)} />
          ))}
        </div>
      )}
      {said && <div className="ch-box-now">{said}</div>}
      <div className="ch-box-row">
        <div className="ch-plus-wrap">
          <button type="button" className="ch-plus" onMouseDown={keepFocus} onClick={() => setPlus(!plus)} aria-label={t("chat.attach.more")} aria-expanded={plus}>
            <Plus size={18} />
          </button>
          {plus && (
            <div className="wong-menu-pop ch-plus-pop" role="menu">
              <button role="menuitem" type="button" onMouseDown={keepFocus} onClick={attach}>
                <Paperclip size={15} /> {t("chat.attach")}
              </button>
              <button role="menuitem" type="button" onMouseDown={keepFocus} onClick={startMention}>
                <AtSign size={15} /> {t("chat.mention")}
              </button>
            </div>
          )}
        </div>
        <ComposerPrimitive.Input
          ref={input}
          className="ch-input"
          placeholder={placeholder}
          submitMode="enter"
          autoFocus
          rows={1}
          maxRows={14}
          cancelOnEscape={!q}
          onKeyDown={onKey}
          onKeyUp={look}
          onClick={look}
          onChange={() => requestAnimationFrame(look)}
          onBlur={() => window.setTimeout(() => setQ(null), 150)}
          onPaste={(e) => {
            const files = Array.from(e.clipboardData?.files || []);
            if (files.length === 0) return;
            e.preventDefault();
            box.add(files);
          }}
        />
        <span className="ch-row-end">
          {stop}
          {running || !empty || !mic ? send : mic}
        </span>
      </div>
      <input
        ref={picker}
        type="file"
        multiple
        hidden
        onChange={(e) => {
          box.add(Array.from(e.target.files || []));
          e.target.value = "";
        }}
      />
      <div className="ch-box-foot">
        <span className="ch-box-tools">
          <button type="button" className="ch-tool-btn" onClick={attach} aria-label={t("chat.attach")} title={t("chat.attach")}>
            <Paperclip size={15} />
          </button>
          <button type="button" className="ch-tool-btn" onClick={startMention} aria-label={t("chat.mention")} title={t("chat.mention") + " (@)"}>
            <AtSign size={15} />
          </button>
          {mic}
        </span>
        {tools}
        <span className="ch-box-end">
          {said}
          <span className="ch-send-desk">
            {stop}
            {send}
          </span>
        </span>
      </div>
    </ComposerPrimitive.Root>
  );
}

// boxStateKeys are the words for what the box says of the conversation.
export const boxStateKeys: Record<Exclude<BoxState, "">, Key> = {
  asks: "chat.box.asks",
  permission: "chat.waitingYou",
  waiting: "chat.box.yourTurn",
  answering: "chat.answering",
};

// keepFocus leaves the focus in the box when one of its buttons is pressed: on a phone, taking it away would close the
// keyboard, and the page, shorter or taller at once, would move the button from under the finger.
function keepFocus(e: React.MouseEvent) {
  e.preventDefault();
}

const kindIcons: Record<MentionKind, typeof FileText> = {
  task: SquareKanban,
  pull: GitPullRequest,
  release: Rocket,
  note: BookOpen,
};

// Found is something of kamar's the search found to mention, with what to say under its title.
interface Found extends Mention {
  sub: string;
}

// useMentions looks for what the user may mention as they write after @: tasks, pull requests, releases and notes,
// a few of each, the latest when nothing is written yet.
function useMentions(query: string | null): Found[] {
  const [found, setFound] = useState<Found[]>([]);
  useEffect(() => {
    if (query === null) {
      setFound([]);
      return;
    }
    let gone = false;
    const q = encodeURIComponent(query.trim());
    const timer = window.setTimeout(() => {
      const each = query.trim() ? 4 : 3;
      const words = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
      const holds = (s: string) => words.every((w) => s.toLowerCase().includes(w));
      const safe = <T,>(p: Promise<T[]>) => p.catch(() => [] as T[]);
      Promise.all([
        safe(api<TaskLine[]>(`/tasks?limit=${each}${q ? "&q=" + q : ""}`)),
        safe(api<PullLine[]>(`/pulls?state=all&limit=${each}${q ? "&q=" + q : ""}`)),
        safe(api<Release[]>("/releases?limit=40")),
        safe(api<{ path: string; name: string; description: string; shelf: string }[]>(`/memory/notes${q ? "?q=" + q : ""}`)),
      ]).then(([tasks, pulls, releases, notes]) => {
        if (gone) return;
        setFound([
          ...tasks.slice(0, each).map((x) => ({
            kind: "task" as const,
            id: x.id,
            title: firstLine(x.task),
            sub: `${x.repo} · ${x.id}`,
          })),
          ...pulls.slice(0, each).map((x) => ({
            kind: "pull" as const,
            id: x.pull,
            title: x.title,
            sub: x.pull,
          })),
          ...releases
            .filter((x) => holds(x.repo + " " + x.name))
            .slice(0, each)
            .map((x) => ({
              kind: "release" as const,
              id: `${x.repo}@${x.name}`,
              title: x.name,
              sub: x.repo,
            })),
          ...notes.slice(0, each).map((x) => ({
            kind: "note" as const,
            id: x.path,
            title: x.name,
            sub: x.description || x.path,
          })),
        ]);
      });
    }, 120);
    return () => {
      gone = true;
      window.clearTimeout(timer);
    };
  }, [query]);
  return found;
}

function firstLine(s: string): string {
  const l = s
    .trim()
    .split("\n")[0]
    .replace(/^#+\s*/, "");
  return l.length > 90 ? l.slice(0, 89) + "…" : l;
}

const kindKeys = {
  task: "chat.mention.task",
  pull: "chat.mention.pull",
  release: "chat.mention.release",
  note: "chat.mention.note",
} as const;

function MentionList({ found, sel, query, onPick, onHover }: { found: Found[]; sel: number; query: string; onPick: (m: Mention) => void; onHover: (i: number) => void }) {
  return (
    <div className="ch-mentions" role="listbox" aria-label={t("chat.mention")}>
      {found.length === 0 && <div className="ch-mentions-none">{query ? t("chat.mention.none", { q: query }) : t("chat.mention.looking")}</div>}
      {found.map((f, i) => {
        const Icon = kindIcons[f.kind];
        const head = i === 0 || found[i - 1].kind !== f.kind;
        return (
          <div key={f.kind + f.id}>
            {head && <div className="ch-mentions-head">{t(kindKeys[f.kind])}</div>}
            <button
              type="button"
              role="option"
              aria-selected={i === sel}
              className={"ch-mention-opt" + (i === sel ? " on" : "")}
              onMouseDown={(e) => {
                e.preventDefault();
                onPick(f);
              }}
              onMouseEnter={() => onHover(i)}
            >
              <Icon size={14} />
              <span className="ch-mention-title">{f.title}</span>
              <span className="ch-mention-sub">{f.sub}</span>
            </button>
          </div>
        );
      })}
    </div>
  );
}

// MentionChip is a mention as a chip: in the box, with a cross to take it out, and in the thread, a link to it.
export function MentionChip({ m, onDrop }: { m: Mention; onDrop?: () => void }) {
  const Icon = kindIcons[m.kind];
  const body = (
    <>
      <Icon size={12} />
      <span className="ch-said-name">{m.kind === "task" || m.kind === "note" ? m.title || mentionName(m) : mentionName(m) + " · " + m.title}</span>
    </>
  );
  if (onDrop)
    return (
      <span className="ch-said-chip" title={m.id}>
        {body}
        <button type="button" onClick={onDrop} aria-label={t("chat.attach.drop")}>
          <X size={11} />
        </button>
      </span>
    );
  return (
    <a className="ch-said-chip" title={m.id} {...link(mentionRef(m).link)}>
      {body}
    </a>
  );
}

// FileChip is a file attached: a thumbnail when it is an image, or else a chip with its name and size; in the thread,
// a link that opens or downloads it.
export function FileChip({ file, href, onDrop }: { file: ChatFile | Picked; href?: string; onDrop?: () => void }) {
  const img = isImage(file.type) ? file.preview || href : undefined;
  const drop = onDrop && (
    <button type="button" className="ch-said-x" onClick={onDrop} aria-label={t("chat.attach.drop")}>
      <X size={11} />
    </button>
  );
  if (img)
    return (
      <span className="ch-thumb" title={file.name}>
        {href ? (
          <a href={href} target="_blank" rel="noreferrer">
            <img src={img} alt={file.name} />
          </a>
        ) : (
          <img src={img} alt={file.name} />
        )}
        {drop}
      </span>
    );
  const body = (
    <>
      <FileText size={13} />
      <span className="ch-said-name">{file.name}</span>
      <span className="ch-said-size">{fileSize(file.size)}</span>
    </>
  );
  return href ? (
    <a className="ch-said-chip file" href={href} download={file.name} title={file.name}>
      {body}
    </a>
  ) : (
    <span className="ch-said-chip file" title={file.name}>
      {body}
      {onDrop && (
        <button type="button" onClick={onDrop} aria-label={t("chat.attach.drop")}>
          <X size={11} />
        </button>
      )}
    </span>
  );
}

// useDictation turns what the user says into text with the browser's own speech recognition, only where it runs on
// the device itself: no audio leaves it. It is not offered elsewhere, nor when the settings turn it off.
function useDictation(allowed: boolean, onText: (s: string) => void) {
  const [can, setCan] = useState(false);
  const [on, setOn] = useState(false);
  const rec = useRef<any>(null);
  const said = useRef(onText);
  said.current = onText;
  const lang = locale;
  useEffect(() => {
    const SR = (window as any).SpeechRecognition || (window as any).webkitSpeechRecognition;
    setCan(false);
    if (!allowed || !SR || typeof SR.available !== "function" || !("processLocally" in SR.prototype)) return;
    let gone = false;
    SR.available({ langs: [lang], processLocally: true }).then(
      (a: string) => !gone && setCan(a === "available" || a === "downloadable"),
      () => {},
    );
    return () => {
      gone = true;
      rec.current?.abort?.();
    };
  }, [allowed, lang]);
  const toggle = useCallback(async () => {
    if (rec.current) {
      rec.current.stop();
      return;
    }
    const SR = (window as any).SpeechRecognition || (window as any).webkitSpeechRecognition;
    try {
      if ((await SR.available({ langs: [lang], processLocally: true })) !== "available") {
        toast(t("chat.dictate.installing"));
        if (!(await SR.install({ langs: [lang], processLocally: true }))) throw new Error(t("chat.dictate.noModel"));
      }
    } catch (e) {
      toast(t("chat.dictate.failed"), {
        sub: (e as Error).message,
        kind: "error",
      });
      return;
    }
    const r = new SR();
    r.lang = lang;
    r.processLocally = true;
    r.continuous = true;
    r.interimResults = false;
    r.onresult = (e: any) => {
      for (let i = e.resultIndex; i < e.results.length; i++) if (e.results[i].isFinal) said.current(e.results[i][0].transcript.trim());
    };
    r.onerror = (e: any) => e.error !== "aborted" && e.error !== "no-speech" && toast(t("chat.dictate.failed"), { sub: e.error, kind: "error" });
    r.onend = () => {
      rec.current = null;
      setOn(false);
    };
    rec.current = r;
    r.start();
    setOn(true);
  }, [lang]);
  return { can, on, toggle };
}
