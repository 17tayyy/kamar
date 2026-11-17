import { ArrowUp, Check, ChevronDown, CircleDot, GitBranch, GitPullRequest, ListTodo, Mic, Plus, Rocket, Search, Square, Ticket, X } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { api, useData, type Attached, type Candidate } from "../api";
import { ago } from "../format";
import { t } from "../i18n";
import { currentProject, scoped } from "../project";
import { useRecorder } from "./Voice";

export const kindIcon: Record<string, (size?: number) => ReactNode> = {
  pull: (s = 13) => <GitPullRequest size={s} />,
  task: (s = 13) => <ListTodo size={s} />,
  issue: (s = 13) => <CircleDot size={s} />,
  linear: (s = 13) => <Ticket size={s} />,
  branch: (s = 13) => <GitBranch size={s} />,
  release: (s = 13) => <Rocket size={s} />,
};

// Chip is something attached to a message: its kind and its title.
export function Chip({ a, onRemove }: { a: Attached; onRemove?: () => void }) {
  return (
    <span className="chip" title={a.ref}>
      {kindIcon[a.kind]?.(12)}
      <span className="t">{a.title || a.ref}</span>
      {onRemove && (
        <button onClick={onRemove} aria-label={t("common.remove")}>
          <X size={11} />
        </button>
      )}
    </span>
  );
}

// modelName turns what Claude Code calls a model, or one of kamar's aliases, into a name for people: Opus 5.5.
export function modelName(id?: string): string {
  if (!id) return "";
  const m = /claude-([a-z]+)-(\d+)(?:-(\d+))?/.exec(id);
  const name = m ? m[1] : id;
  const version = m ? m[2] + (m[3] && m[3].length <= 2 ? "." + m[3] : "") : "";
  return name.charAt(0).toUpperCase() + name.slice(1) + (version ? " " + version : "");
}

const models = ["", "fable", "opus", "sonnet", "haiku"];
const efforts = ["", "low", "medium", "high", "xhigh", "max"];

function Picker({ chosen, onToggle, onClose }: { chosen: Attached[]; onToggle: (c: Candidate) => void; onClose: () => void }) {
  const [kind, setKind] = useState("all");
  const [q, setQ] = useState("");
  const [data, setData] = useState<{ kinds: string[]; items: Candidate[]; errors?: Record<string, string> }>();
  const [at, setAt] = useState(0);
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const timer = window.setTimeout(() => {
      api<{ kinds: string[]; items: Candidate[]; errors?: Record<string, string> }>(scoped(`/context?kind=${kind}&q=${encodeURIComponent(q)}`, currentProject()))
        .then((d) => {
          setData(d);
          setAt(0);
        })
        .catch(() => {});
    }, 120);
    return () => window.clearTimeout(timer);
  }, [kind, q]);
  useEffect(() => {
    list.current?.querySelector(".pick.on")?.scrollIntoView({ block: "nearest" });
  }, [at]);
  const items = data?.items || [];
  const has = (c: Candidate) => chosen.some((x) => x.kind === c.kind && x.ref === c.ref);
  let last = "";
  return (
    <div className="popover picker" onMouseDown={(e) => e.stopPropagation()}>
      <div className="picker-search">
        <Search size={15} />
        <input
          autoFocus
          placeholder={t("ctx.search")}
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setAt((a) => Math.min(a + 1, items.length - 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setAt((a) => Math.max(a - 1, 0));
            } else if (e.key === "Enter") {
              e.preventDefault();
              if (items[at]) onToggle(items[at]);
            } else if (e.key === "Escape") {
              e.stopPropagation();
              onClose();
            }
          }}
        />
        <kbd>Esc</kbd>
      </div>
      <div className="picker-kinds">
        {["all", ...(data?.kinds || [])].map((k) => (
          <button key={k} className={k === kind ? "on" : ""} onClick={() => setKind(k)}>
            {k !== "all" && kindIcon[k]?.(12)}
            {t(("ctx.kind." + k) as any)}
          </button>
        ))}
      </div>
      <div className="picker-list" ref={list}>
        {!data && <div className="picker-empty">{t("common.loading")}</div>}
        {data && items.length === 0 && !data.errors?.[kind] && <div className="picker-empty">{q ? t("palette.nothing", { q }) : t("ctx.none")}</div>}
        {items.map((c, i) => {
          const head = kind === "all" && c.kind !== last ? c.kind : "";
          last = c.kind;
          const on = has(c);
          return (
            <div key={c.kind + c.ref}>
              {head && <div className="palette-group">{t(("ctx.kind." + head) as any)}</div>}
              <div className={"pick" + (i === at ? " on" : "")} onMouseMove={() => setAt(i)} onClick={() => onToggle(c)}>
                <span className={"box" + (on ? " checked" : "")}>{on && <Check size={11} strokeWidth={3} />}</span>
                <span className="icon">{kindIcon[c.kind]?.(14)}</span>
                <span className="lines">
                  <span className="t">{c.title}</span>
                  <span className="s">{c.sub}</span>
                </span>
                {c.at && <span className="when">{ago(c.at)}</span>}
              </div>
            </div>
          );
        })}
        {data?.errors &&
          Object.entries(data.errors).map(([k, err]) => (
            <div className="picker-empty" key={k}>
              {t(("ctx.kind." + k) as any)}: {err}
            </div>
          ))}
      </div>
      <div className="palette-foot">
        <span>
          <kbd>↵</kbd> {t("ctx.toggle")}
        </span>
        <span>{t("ctx.chosen", { n: chosen.length })}</span>
        <button className="btn primary" style={{ marginLeft: "auto", height: 24 }} onClick={onClose}>
          {t("ctx.done")}
        </button>
      </div>
    </div>
  );
}

function ModelMenu({ model, effort, fallback, onChange, onClose }: { model: string; effort: string; fallback?: string; onChange: (model: string, effort: string) => void; onClose: () => void }) {
  return (
    <div className="popover model-menu" onMouseDown={(e) => e.stopPropagation()} onKeyDown={(e) => e.key === "Escape" && onClose()}>
      <div className="menu-label">{t("model.title")}</div>
      {models.map((m) => (
        <button key={m} className={"menu-item" + (m === model ? " on" : "")} onClick={() => onChange(m, effort)}>
          <span className="lines">
            <span className="t">{m ? modelName(m) : t("model.default")}</span>
            <span className="s">{m ? t(("model." + m) as any) : fallback ? t("model.defaultIs", { name: modelName(fallback) }) : t("model.defaultCode")}</span>
          </span>
          {m === model && <Check size={14} />}
        </button>
      ))}
      <div className="menu-label">{t("model.effort")}</div>
      <div className="seg" style={{ margin: "0 8px 10px", display: "flex" }}>
        {efforts.map((e) => (
          <button key={e} className={e === effort ? "on" : ""} style={{ flex: 1, justifyContent: "center", padding: 0 }} onClick={() => onChange(model, e)}>
            {t(("effort." + (e || "default")) as any)}
          </button>
        ))}
      </div>
    </div>
  );
}

// Command is something the composer does when the user writes / and its name; takes says it uses what follows.
export interface Command {
  name: string;
  desc: string;
  takes?: boolean;
  run: (rest: string) => void;
}

// Composer is where the user writes to Strange: what they attach as chips, the model it answers with, and send, or
// stop while it answers.
export function Composer({
  busy,
  onSend,
  onStop,
  draft,
  model = "",
  effort = "",
  fallback,
  onModel,
  initial = [],
  autoFocus = true,
  below = false,
  className = "",
  placeholder,
  busyHint,
  queue = false,
  storeKey,
  commands,
}: {
  busy: boolean;
  onSend: (text: string, attached: Attached[]) => void;
  onStop?: () => void;
  draft?: string;
  model?: string;
  effort?: string;
  fallback?: string;
  onModel?: (model: string, effort: string) => void;
  initial?: Attached[];
  autoFocus?: boolean;
  below?: boolean;
  className?: string;
  placeholder?: string;
  // busyHint replaces what the box says while the answer is under way.
  busyHint?: string;
  // queue lets the user send while Strange answers: the message waits for the turn to end.
  queue?: boolean;
  // storeKey keeps what the user was writing, under this key, until they send it.
  storeKey?: string;
  // commands are what the user can do by writing / and their name, with what follows it.
  commands?: Command[];
}) {
  const [pick, setPick] = useState(0);
  const [text, setText] = useState(() => {
    if (!storeKey) return "";
    try {
      return localStorage.getItem("kamar:draft:" + storeKey) || "";
    } catch {
      return "";
    }
  });
  useEffect(() => {
    if (!storeKey) return;
    try {
      if (text) localStorage.setItem("kamar:draft:" + storeKey, text);
      else localStorage.removeItem("kamar:draft:" + storeKey);
    } catch {
      /* the draft just does not stay */
    }
  }, [text, storeKey]);
  const [chosen, setChosen] = useState<Attached[]>(initial);
  const [open, setOpen] = useState<"" | "picker" | "model">("");
  const ref = useRef<HTMLTextAreaElement>(null);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (draft) {
      setText(draft);
      ref.current?.focus();
    }
  }, [draft]);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = Math.min(el.scrollHeight, 220) + "px";
  }, [text]);
  useEffect(() => {
    if (autoFocus) ref.current?.focus();
  }, [autoFocus]);
  useEffect(() => setPick(0), [text]);
  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (!box.current?.contains(e.target as Node)) setOpen("");
    };
    window.addEventListener("mousedown", close);
    return () => window.removeEventListener("mousedown", close);
  }, [open]);

  // The commands that fit what the user is writing, while it is a / and a word.
  const slash = commands && /^\/\S*$/.test(text) ? commands.filter((c) => c.name.startsWith(text.slice(1).toLowerCase())) : [];
  function runCommand(c: Command, rest: string) {
    setText("");
    c.run(rest.trim());
  }
  function send() {
    if (!text.trim() || (busy && !queue) || rec.busy) return;
    const called = /^\/(\S+)\s*([\s\S]*)$/.exec(text.trim());
    const cmd = called && commands?.find((c) => c.name === called[1].toLowerCase());
    if (cmd) {
      runCommand(cmd, called![2]);
      return;
    }
    onSend(text.trim(), chosen);
    setText("");
    setChosen([]);
  }

  // Voice: holding Space, which the keyboard repeats while held and never while typing, or the microphone button,
  // records what the user says; kamar writes it where the caret was, and sends it when the settings say so.
  const { data: me } = useData<{ voice?: { ready: boolean; send: boolean } }>("/me");
  const voiceOn = !!me?.voice?.ready;
  const textNow = useRef(text);
  textNow.current = text;
  const chosenNow = useRef(chosen);
  chosenNow.current = chosen;
  const held = useRef(false);
  const spaceAt = useRef<number | null>(null);
  const insertAt = useRef<number | null>(null);
  // What was said goes where the caret was, into the text as it was when the user started talking: while they talk,
  // what was said so far, which changes as kamar hears more, and in the end what was said.
  const before = useRef<string | null>(null);
  function place(heard: string) {
    if (before.current === null) before.current = textNow.current;
    const prev = before.current;
    const at = Math.min(insertAt.current ?? prev.length, prev.length);
    const head = prev.slice(0, at);
    const tail = prev.slice(at);
    const lead = head + (head && !/\s$/.test(head) ? " " : "") + heard;
    return { next: lead + (tail && !/^\s/.test(tail) ? " " : "") + tail, caret: lead.length };
  }
  const rec = useRecorder(
    (heard) => {
      const { next, caret } = place(heard);
      before.current = null;
      if (me?.voice?.send && !busy && next.trim().split(/\s+/).length >= 3) {
        onSend(next.trim(), chosenNow.current);
        setText("");
        setChosen([]);
        return;
      }
      setText(next);
      requestAnimationFrame(() => {
        ref.current?.focus();
        ref.current?.setSelectionRange(caret, caret);
      });
    },
    (heard) => {
      if (heard === null) {
        if (before.current !== null) setText(before.current);
        before.current = null;
        return;
      }
      const { next, caret } = place(heard);
      setText(next);
      requestAnimationFrame(() => ref.current?.setSelectionRange(caret, caret));
    },
  );
  function listen() {
    if (rec.state === "recording" || rec.state === "starting") {
      rec.stop();
      return;
    }
    insertAt.current = ref.current?.selectionStart ?? textNow.current.length;
    held.current = false;
    rec.start();
  }
  useEffect(() => {
    if (!rec.busy) return;
    const onBlur = () => held.current && rec.stop();
    window.addEventListener("blur", onBlur);
    return () => window.removeEventListener("blur", onBlur);
  }, [rec.busy, rec]);
  function toggle(c: Candidate) {
    setChosen((list) => (list.some((x) => x.kind === c.kind && x.ref === c.ref) ? list.filter((x) => !(x.kind === c.kind && x.ref === c.ref)) : [...list, { kind: c.kind, ref: c.ref, title: c.title }]));
  }
  const modelLabel = (model ? modelName(model) : t("model.default")) + (effort ? " · " + t(("effort." + effort) as any) : "");
  return (
    <div className={"composer" + (below ? " below" : "") + (className ? " " + className : "")}>
      <div className="composer-box" ref={box}>
        {chosen.length > 0 && (
          <div className="chips">
            {chosen.map((a) => (
              <Chip key={a.kind + a.ref} a={a} onRemove={() => setChosen(chosen.filter((x) => x !== a))} />
            ))}
          </div>
        )}
        {slash.length > 0 && (
          <div className="slash-menu" role="listbox">
            {slash.map((c, i) => (
              <button
                key={c.name}
                role="option"
                aria-selected={i === Math.min(pick, slash.length - 1)}
                className={i === Math.min(pick, slash.length - 1) ? "on" : ""}
                onMouseDown={(e) => {
                  e.preventDefault();
                  if (c.takes) {
                    setText("/" + c.name + " ");
                    ref.current?.focus();
                  } else runCommand(c, "");
                }}
              >
                <span className="mono">/{c.name}</span>
                <span className="faint">{c.desc}</span>
              </button>
            ))}
          </div>
        )}
        <textarea
          ref={ref}
          rows={1}
          value={text}
          enterKeyHint="send"
          placeholder={busy ? busyHint || (queue ? t("strange.placeholderQueue") : t("strange.placeholderBusy")) : placeholder || t("strange.placeholder")}
          onChange={(e) => {
            const v = e.target.value;
            if (v.endsWith("@") && (v.length === 1 || /\s@$/.test(v)) && v.length > text.length) {
              setText(v.slice(0, -1));
              setOpen("picker");
              return;
            }
            setText(v);
          }}
          onKeyUp={(e) => {
            if (e.key === " " && held.current) {
              held.current = false;
              rec.stop();
            }
          }}
          onKeyDown={(e) => {
            if (voiceOn && e.key === " " && !e.metaKey && !e.ctrlKey && !e.altKey) {
              if (e.repeat) {
                e.preventDefault();
                if (!held.current && rec.state === "idle") {
                  held.current = true;
                  const at = spaceAt.current;
                  if (at !== null && textNow.current[at] === " ") {
                    setText(textNow.current.slice(0, at) + textNow.current.slice(at + 1));
                    insertAt.current = at;
                  } else insertAt.current = e.currentTarget.selectionStart;
                  rec.start();
                }
                return;
              }
              spaceAt.current = e.currentTarget.selectionStart;
            }
            if (e.key === "Escape" && rec.busy) {
              e.preventDefault();
              held.current = false;
              rec.cancel();
              return;
            }
            if (slash.length > 0 && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
              e.preventDefault();
              setPick((p) => (p + (e.key === "ArrowDown" ? 1 : slash.length - 1)) % slash.length);
              return;
            }
            if (slash.length > 0 && (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey))) {
              e.preventDefault();
              const c = slash[Math.min(pick, slash.length - 1)];
              if (c.takes) setText("/" + c.name + " ");
              else runCommand(c, "");
              return;
            }
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              send();
            } else if (e.key === "Escape" && busy && onStop) {
              onStop();
            } else if (e.key === "Backspace" && text === "" && chosen.length > 0) {
              setChosen(chosen.slice(0, -1));
            }
          }}
        />
        <div className="composer-foot">
          <button className={"tool-btn" + (open === "picker" ? " on" : "")} onClick={() => setOpen(open === "picker" ? "" : "picker")} title={t("ctx.add") + " (@)"} aria-label={t("ctx.add")}>
            <Plus size={15} />
          </button>
          {onModel && (
            <button className={"tool-btn model" + (open === "model" ? " on" : "")} onClick={() => setOpen(open === "model" ? "" : "model")}>
              {modelLabel} <ChevronDown size={12} />
            </button>
          )}
          <span className="desktop-only hint">{busy ? t("strange.keysBusy") : t("strange.keysCtx") + (voiceOn ? " · " + t("voice.hint") : "")}</span>
          {voiceOn && (
            <button
              className={"tool-btn mic" + (rec.state === "recording" || rec.state === "starting" ? " on" : "") + (rec.state === "transcribing" ? " writing" : "")}
              onClick={listen}
              disabled={rec.state === "transcribing"}
              title={rec.state === "recording" ? t("voice.tapToEnd") : rec.state === "transcribing" ? t("voice.writing") : t("voice.start")}
              aria-label={t("voice.start")}
            >
              {rec.state === "transcribing" ? <span className="mic-spin" /> : <Mic size={15} />}
            </button>
          )}
          {busy && queue && text.trim() ? (
            <button className="send" onClick={send} aria-label={t("strange.queue")} title={t("strange.queue")}>
              <ArrowUp size={15} />
            </button>
          ) : busy && onStop ? (
            <button className="send stop" onClick={onStop} aria-label={t("strange.stop")}>
              <Square size={11} fill="currentColor" />
            </button>
          ) : (
            <button className="send" disabled={!text.trim()} onClick={send} aria-label={t("strange.send")}>
              <ArrowUp size={15} />
            </button>
          )}
        </div>
        {open === "picker" && (
          <Picker
            chosen={chosen}
            onToggle={toggle}
            onClose={() => {
              setOpen("");
              ref.current?.focus();
            }}
          />
        )}
        {open === "model" && onModel && (
          <ModelMenu
            model={model}
            effort={effort}
            fallback={fallback}
            onChange={(m, e) => onModel(m, e)}
            onClose={() => setOpen("")}
          />
        )}
      </div>
    </div>
  );
}
