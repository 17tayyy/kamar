import { MessageCircleQuestionMark, MessageSquareText, ShieldQuestionMark } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api } from "~/data/api";
import { askSubject, askTool, askWhy, questionsOf, toolKind, type Ask } from "~/work/chat";
import { ago } from "~/work/format";
import { t } from "~/i18n";
import { Kbd } from "~/components/work/Kbd";
import { toast } from "~/components/Toast";
import { Button, buttonVariants } from "~/components/ui/button";
import { cn } from "~/lib/utils";

// answerAsk answers what a conversation's Claude asks: a permission with allow, allow_always or deny, with what to
// tell Claude, or its questions with answer and the answer to each.
async function answerAsk(chat: string, request: string, body: { decision: string; message?: string; answers?: Record<string, string> }) {
  try {
    await api(`/chats/${encodeURIComponent(chat)}/permissions/${encodeURIComponent(request)}`, body);
  } catch (e) {
    toast(t("chat.notAnswered"), { sub: (e as Error).message, kind: "error" });
    throw e;
  }
}

// answerEvent carries what the user writes in the chat's box to the question card it answers.
export const answerEvent = "kamar:chat-answer";

// typing says whether a key goes to a box the user writes in; the chat's own box counts only while it has text.
function typing(el: HTMLElement): boolean {
  if (el.classList.contains("ch-input")) return !!(el as HTMLTextAreaElement).value.trim();
  return el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName);
}

// AskCard is what a conversation's Claude waits on the user for, to answer it here: a permission, or the questions it
// asks. With keys, the keyboard answers it too; onWrite, when given, takes the user to the chat's own box to say what
// to do instead, and onAnswered runs once the answer went.
export function AskCard({
  chat,
  ask,
  keys = true,
  lead = true,
  onWrite,
  onAnswered,
}: {
  chat: string;
  ask: Ask;
  keys?: boolean;
  lead?: boolean;
  onWrite?: () => void;
  onAnswered?: () => void;
}) {
  return ask.tool === askTool ? (
    <QuestionCard chat={chat} ask={ask} keys={keys} lead={keys && lead} onAnswered={onAnswered} />
  ) : (
    <PermissionCard chat={chat} ask={ask} keys={keys} lead={keys && lead} onWrite={onWrite} onAnswered={onAnswered} />
  );
}

// askTitle is what Claude waits on the user for, in a line: its first question, or what it asks permission for.
export function askTitle(ask: Ask): string {
  if (ask.tool === askTool) return questionsOf(ask.input)[0]?.question || t("chat.ask.title");
  const subject = askSubject(ask);
  return toolKind(ask.tool) === "command" && subject ? permissionTitle(ask) + ": " + subject : permissionTitle(ask);
}

// useLeadFocus moves the keyboard to the card as it shows, unless the user is writing something.
function useLeadFocus(on: boolean) {
  const ref = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!on) return;
    const el = document.activeElement as HTMLElement | null;
    if (!el || el === document.body || (el.classList.contains("ch-input") && !typing(el))) ref.current?.focus({ preventScroll: true });
  }, [on]);
  return ref;
}

function permissionTitle(ask: Ask): string {
  const subject = askSubject(ask);
  const file = subject.split("/").pop() || subject;
  switch (toolKind(ask.tool)) {
    case "command":
      return t("chat.perm.command");
    case "edit":
      return ask.tool === "Write" ? t("chat.perm.write", { file }) : t("chat.perm.edit", { file });
    case "read":
      return t("chat.perm.read", { file });
    case "web":
      return t("chat.perm.web");
  }
  return t("chat.perm.tool", {
    tool: ask.tool.replace(/^mcp__(.+?)__/, "$1 · "),
  });
}

function PermissionCard({
  chat,
  ask,
  keys,
  lead: focus,
  onWrite,
  onAnswered,
}: {
  chat: string;
  ask: Ask;
  keys: boolean;
  lead: boolean;
  onWrite?: () => void;
  onAnswered?: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [writing, setWriting] = useState(false);
  const [text, setText] = useState("");
  const subject = askSubject(ask);
  const why = askWhy(ask);
  const lead = useLeadFocus(focus);

  const send = async (decision: string, message?: string) => {
    if (busy) return;
    setBusy(true);
    try {
      await answerAsk(chat, ask.request, { decision, message });
      onAnswered?.();
    } catch {
      setBusy(false);
    }
  };
  const act = useRef(send);
  act.current = send;
  // Once the user goes to the chat's box to say what to do instead, Enter there no longer allows.
  const instead = useRef(false);
  useEffect(() => {
    if (!keys) return;
    function onKey(e: KeyboardEvent) {
      const el = e.target as HTMLElement;
      if (typing(el) || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return;
      if (document.querySelector("[role=dialog], [role=menu], [role=listbox]")) return;
      if (e.key === "Enter" && !el.closest("button, a") && !(instead.current && el.classList.contains("ch-input"))) {
        e.preventDefault();
        e.stopPropagation();
        act.current("allow");
      } else if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        act.current("deny");
      }
    }
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [keys]);

  return (
    <div
      className="flex flex-col gap-2.5 px-4 py-3.5 rounded-xl bg-[color-mix(in_oklch,_var(--warning-foreground)_3%,_var(--popover))] shadow-[0_0_0_1px_var(--warning)] max-md:p-3.5"
      role="group"
      aria-label={permissionTitle(ask)}
      data-ask={ask.request}
    >
      <div className="flex items-center gap-2 min-w-0 [&_b]:min-w-0 [&_b]:font-medium [&_b]:wrap-anywhere">
        <span className="inline-flex flex-none items-center justify-center rounded-md text-warning-foreground w-auto h-auto bg-transparent">
          <ShieldQuestionMark size={15} />
        </span>
        <b>{permissionTitle(ask)}</b>
        <span className="text-muted-foreground text-xs whitespace-nowrap ml-auto max-md:hidden">{t("chat.perm.since", { when: ago(ask.at) })}</span>
      </div>
      {subject && <pre className="text-foreground">{subject}</pre>}
      {why && <p className="m-0 text-muted-foreground text-sm leading-normal">{why}</p>}
      {writing ? (
        <div className="flex flex-col gap-1.5">
          <textarea
            className="w-full min-h-18 resize-y rounded-lg border border-input bg-popover px-3 py-2 text-sm leading-normal outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
            rows={2}
            value={text}
            autoFocus
            disabled={busy}
            placeholder={t("chat.perm.insteadPlaceholder")}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey && text.trim()) {
                e.preventDefault();
                send("deny", text.trim());
              } else if (e.key === "Escape") {
                e.preventDefault();
                e.stopPropagation();
                setWriting(false);
              }
            }}
          />
          <div className="flex flex-wrap items-center gap-1.5">
            <Button disabled={busy || !text.trim()} onClick={() => send("deny", text.trim())}>
              {t("chat.perm.insteadSend")}
            </Button>
            <Button variant="ghost-muted" disabled={busy} onClick={() => setWriting(false)}>
              {t("common.cancel")}
            </Button>
          </div>
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-1.5">
          <Button ref={lead} disabled={busy} onClick={() => send("allow")}>
            {t("chat.perm.allow")}
            {keys && <Kbd k="↵" />}
          </Button>
          <Button variant="outline" disabled={busy} onClick={() => send("allow_always")}>
            {t("chat.perm.always")}
          </Button>
          <Button variant="ghost-muted" disabled={busy} onClick={() => send("deny")}>
            {t("chat.perm.deny")}
            {keys && <Kbd k="Esc" />}
          </Button>
          <button
            className="ml-auto px-0.5 py-1 border-0 bg-transparent text-muted-foreground text-xs cursor-pointer hover:enabled:text-foreground hover:enabled:underline max-md:w-full max-md:m-0 max-md:px-0 max-md:py-1.5 max-md:text-center"
            disabled={busy}
            onClick={() => {
              instead.current = true;
              if (onWrite) onWrite();
              else setWriting(true);
            }}
          >
            {t("chat.perm.instead")}
          </button>
        </div>
      )}
    </div>
  );
}

// QuestionCard is the questions Claude asks, one after another, each as a decision: up to four options with what each
// does, the one Claude recommends as the main button, the keys 1 to 4, and another answer in the user's words.
function QuestionCard({ chat, ask, keys, lead: focus, onAnswered }: { chat: string; ask: Ask; keys: boolean; lead: boolean; onAnswered?: () => void }) {
  const qs = questionsOf(ask.input);
  const [step, setStep] = useState(0);
  const [answers, setAnswers] = useState<Record<string, string>>({});
  const [picked, setPicked] = useState<string[]>([]);
  const [free, setFree] = useState(false);
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const q = qs[step];
  const lead = useLeadFocus(focus);

  const give = async (answer: string) => {
    if (busy || !q) return;
    const all = { ...answers, [q.question]: answer };
    if (step + 1 < qs.length) {
      setAnswers(all);
      setStep(step + 1);
      setPicked([]);
      setFree(false);
      setText("");
      return;
    }
    setBusy(true);
    try {
      await answerAsk(chat, ask.request, { decision: "answer", answers: all });
      onAnswered?.();
    } catch {
      setBusy(false);
    }
  };
  const decline = async () => {
    if (busy) return;
    setBusy(true);
    try {
      await answerAsk(chat, ask.request, { decision: "deny" });
      onAnswered?.();
    } catch {
      setBusy(false);
    }
  };
  const choose = (i: number) => {
    const o = q?.options[i];
    if (!o || busy) return;
    if (q.multi) setPicked((p) => (p.includes(o.label) ? p.filter((x) => x !== o.label) : [...p, o.label]));
    else give(o.label);
  };

  const pick = useRef(choose);
  pick.current = choose;
  const say = useRef(give);
  say.current = give;
  // What the user writes in the chat's box while the card waits answers the question it is on.
  useEffect(() => {
    const own = (e: Event) => say.current((e as CustomEvent<string>).detail);
    window.addEventListener(answerEvent, own);
    return () => window.removeEventListener(answerEvent, own);
  }, []);
  const n = Math.min(4, q?.options.length || 0);
  useEffect(() => {
    if (!keys || free) return;
    function onKey(e: KeyboardEvent) {
      if (typing(e.target as HTMLElement) || e.metaKey || e.ctrlKey || e.altKey) return;
      if (document.querySelector("[role=dialog], [role=menu], [role=listbox]")) return;
      const k = Number(e.key);
      if (Number.isInteger(k) && k >= 1 && k <= n) {
        e.preventDefault();
        e.stopPropagation();
        pick.current(k - 1);
      }
    }
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [keys, free, n]);

  const recommended = q?.options.findIndex((o) => o.recommended) ?? -1;
  return (
    <div
      className="flex flex-col gap-2.5 px-4 py-3.5 rounded-xl bg-[color-mix(in_oklch,_var(--warning-foreground)_3%,_var(--popover))] shadow-[0_0_0_1px_var(--warning)] max-md:p-3.5"
      role="group"
      aria-label={q?.question || t("chat.ask.title")}
    >
      <div className="flex items-center gap-2 min-w-0 [&_b]:min-w-0 [&_b]:font-medium [&_b]:wrap-anywhere">
        <span className="inline-flex flex-none items-center justify-center rounded-md text-warning-foreground w-auto h-auto bg-transparent">
          <MessageCircleQuestionMark size={15} />
        </span>
        <b className="text-warning-foreground text-xs">{t("chat.ask.title")}</b>
        {qs.length > 1 && <span className="text-muted-foreground text-xs whitespace-nowrap">{t("chat.ask.step", { n: step + 1, of: qs.length })}</span>}
        <span className="text-muted-foreground text-xs whitespace-nowrap ml-auto max-md:hidden">{t("chat.perm.since", { when: ago(ask.at) })}</span>
      </div>
      {q ? (
        <div className="flex flex-col gap-2.5 min-w-0">
          <div className="text-foreground text-sm font-medium leading-[1.4] wrap-anywhere flex-[1_1_16em] min-w-0">{q.question}</div>
          {q.multi && <div className="mt-[-4px] text-muted-foreground text-sm leading-normal wrap-anywhere">{t("chat.ask.many")}</div>}
          <div className="flex flex-col gap-1.5" role="group" aria-label={q.question}>
            {q.options.map((o, i) => {
              const rec = i === recommended;
              return (
                <button
                  key={o.label}
                  ref={rec || (recommended < 0 && i === 0) ? lead : undefined}
                  className={cn(
                    buttonVariants({ variant: "outline" }) +
                      (rec
                        ? " bg-foreground border text-card [&_svg]:text-inherit [&_kbd]:border-card/35 [&_kbd]:bg-card/16 [&_kbd]:shadow-none [&_kbd]:text-card/80 hover:enabled:bg-[color-mix(in_oklch,_var(--foreground)_86%,_var(--card))] max-md:[order:-1]"
                        : "") +
                      (picked.includes(o.label) ? " disabled:opacity-100 disabled:shadow-[0_0_0_1.5px_var(--foreground)] bg-accent text-foreground" : ""),
                  )}
                  aria-pressed={q.multi ? picked.includes(o.label) : undefined}
                  disabled={busy}
                  onClick={() => choose(i)}
                >
                  <span className="flex w-full items-center gap-2">
                    {keys && i < 4 && <Kbd k={String(i + 1)} />}
                    <span className="font-medium">{o.name}</span>
                    {rec && <span className="ms-auto rounded-full bg-current/12 px-2 py-0.5 text-2xs">{t("decision.recommended")}</span>}
                  </span>
                  {o.description && <span className="font-normal text-xs opacity-72">{o.description}</span>}
                </button>
              );
            })}
          </div>
          {free && (
            <div className="flex flex-col gap-1.5">
              <textarea
                className="w-full min-h-18 resize-y rounded-lg border border-input bg-popover px-3 py-2 text-sm leading-normal outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
                rows={2}
                value={text}
                autoFocus
                disabled={busy}
                placeholder={t("chat.ask.otherPlaceholder")}
                onChange={(e) => setText(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && !e.shiftKey && text.trim()) {
                    e.preventDefault();
                    give(text.trim());
                  } else if (e.key === "Escape") {
                    e.preventDefault();
                    e.stopPropagation();
                    setFree(false);
                  }
                }}
              />
            </div>
          )}
          <div className="flex flex-wrap items-center gap-1">
            {q.multi && !free && (
              <Button disabled={busy || !picked.length} onClick={() => give(picked.join(", "))}>
                {t("chat.ask.send")}
              </Button>
            )}
            {free ? (
              <>
                <Button disabled={busy || !text.trim()} onClick={() => give(text.trim())}>
                  {t("chat.ask.send")}
                </Button>
                <Button variant="ghost-muted" disabled={busy} onClick={() => setFree(false)}>
                  {t("common.cancel")}
                </Button>
              </>
            ) : (
              <Button variant="ghost-muted" disabled={busy} onClick={() => setFree(true)}>
                <MessageSquareText size={13} /> {t("decision.other")}
              </Button>
            )}
            <Button variant="ghost-muted" disabled={busy} onClick={decline}>
              {t("chat.ask.decline")}
            </Button>
            {keys && !free && n > 0 && (
              <span className="ml-auto max-md:hidden">
                <Kbd k={n > 1 ? "1–" + n : "1"} label={t("decision.keys.pick")} />
              </span>
            )}
          </div>
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-1">
          <span className="m-0 text-muted-foreground text-sm leading-normal">{t("chat.ask.unreadable")}</span>
          <Button variant="ghost-muted" disabled={busy} onClick={decline}>
            {t("chat.ask.decline")}
          </Button>
        </div>
      )}
    </div>
  );
}
