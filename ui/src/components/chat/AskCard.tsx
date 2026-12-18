import { ListChecks, MessageCircleQuestionMark, ShieldQuestionMark } from "lucide-react";
import { useState } from "react";
import { Markdown } from "~/components/chat/Markdown";
import { Button } from "~/components/ui/button";
import { askTool, changesOf, questionsOf, subjectOf, toolName, type Ask } from "~/chat/thread";
import { api } from "~/data/api";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";

const field =
  "h-8 min-w-0 flex-1 rounded-lg border border-input bg-popover px-2.5 text-sm outline-none placeholder:text-muted-foreground focus-visible:border-ring dark:bg-input/32";

// AskCard is what Claude waits on the user for: the permission to do something, or its questions.
// agent is the name of the agent that asks, Claude when the conversation's is.
export function AskCard({ chat, ask, more, agent = "Claude" }: { chat: string; ask: Ask; more: number; agent?: string }) {
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState("");
  const answer = async (body: { decision: string; message?: string; answers?: Record<string, string> }) => {
    setBusy(true);
    setFailed("");
    try {
      await api(`/chats/${chat}/permissions/${encodeURIComponent(ask.request)}`, body);
    } catch (e) {
      setFailed((e as Error).message);
      setBusy(false);
    }
  };
  const Card = ask.tool === askTool ? QuestionCard : ask.tool === planTool ? PlanCard : PermissionCard;
  return (
    <section
      aria-label={ask.tool === askTool ? t("ask.title") : t("perm.title", { agent })}
      className="rounded-2xl border border-warning/40 bg-card p-4 shadow-xs/5"
      data-ask={ask.tool === askTool ? "question" : ask.tool === planTool ? "plan" : "permission"}
    >
      <Card agent={agent} answer={answer} ask={ask} busy={busy} />
      {failed && (
        <p className="mt-2 text-destructive-foreground text-xs" role="alert">
          {t("ask.failed", { why: failed })}
        </p>
      )}
      {more > 0 && <p className="mt-2 text-muted-foreground text-xs">{t("ask.more", { n: more })}</p>}
    </section>
  );
}

// planTool is how Claude Code leaves plan mode: its permission is the approval of the plan it carries.
const planTool = "ExitPlanMode";

function PlanCard({ ask, busy, answer, agent }: { ask: Ask; busy: boolean; answer: Answer; agent: string }) {
  const [changing, setChanging] = useState(false);
  const [changes, setChanges] = useState("");
  const plan = typeof ask.input.plan === "string" ? ask.input.plan : "";
  const requestChanges = () => changes.trim() && answer({ decision: "deny", message: changes.trim() });
  return (
    <>
      <p className="flex items-center gap-2 font-medium text-sm">
        <ListChecks className="size-4 shrink-0 text-muted-foreground" />
        {t("planCard.title", { agent })}
      </p>
      {plan && (
        <div className="mt-3 max-h-96 overflow-auto rounded-lg bg-muted px-3 py-2 text-sm">
          <Markdown text={plan} />
        </div>
      )}
      <div className="mt-3 flex flex-wrap items-center gap-2">
        <Button disabled={busy} onClick={() => answer({ decision: "allow" })}>
          {t("planCard.approve")}
        </Button>
        {!changing && (
          <Button disabled={busy} onClick={() => setChanging(true)} variant="outline">
            {t("planCard.change")}
          </Button>
        )}
        {changing && (
          <>
            <input
              aria-label={t("planCard.changes")}
              autoFocus
              className={cn(field, "min-w-48")}
              onChange={(e) => setChanges(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && !e.nativeEvent.isComposing && !busy && requestChanges()}
              placeholder={t("planCard.changes")}
              value={changes}
            />
            <Button disabled={busy || !changes.trim()} onClick={requestChanges} variant="outline">
              {t("planCard.change")}
            </Button>
          </>
        )}
      </div>
    </>
  );
}

type Answer = (body: { decision: string; message?: string; answers?: Record<string, string> }) => void;

function PermissionCard({ ask, busy, answer, agent }: { ask: Ask; busy: boolean; answer: Answer; agent: string }) {
  const [instead, setInstead] = useState("");
  const command = typeof ask.input.command === "string" ? ask.input.command : "";
  const why = typeof ask.input.description === "string" ? ask.input.description : ask.description;
  const changes = ask.kind === "edit" ? changesOf(ask.input) : [];
  const deny = () => answer({ decision: "deny", message: instead.trim() || undefined });
  return (
    <>
      <p className="flex items-center gap-2 font-medium text-sm">
        <ShieldQuestionMark className="size-4 shrink-0 text-warning-foreground" />
        {t("perm.asks", { agent, tool: toolName(ask.tool) })}
      </p>
      {why && <p className="mt-1 ms-6 text-muted-foreground text-xs">{why}</p>}
      <pre className="mt-3 max-h-48 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-muted px-3 py-2 font-mono text-xs">
        {command || subjectOf(ask.input) || JSON.stringify(ask.input, null, 2)}
      </pre>
      {changes.length > 0 && (
        <div className="mt-2 max-h-64 overflow-auto rounded-lg border py-1 font-mono text-2xs leading-4.5">
          {changes.map((c, i) => (
            <div className={cn("whitespace-pre-wrap break-words px-3", c.sign === "+" ? "bg-success/10" : "bg-destructive/10")} key={i}>
              {c.sign} {c.text}
            </div>
          ))}
        </div>
      )}
      <div className="mt-3 flex flex-wrap items-center gap-2">
        <Button disabled={busy} onClick={() => answer({ decision: "allow" })}>
          {t("perm.allow")}
        </Button>
        {ask.always && (
          <Button disabled={busy} onClick={() => answer({ decision: "allow_always" })} variant="outline">
            {t("perm.always")}
          </Button>
        )}
        <Button disabled={busy} onClick={deny} variant="outline">
          {t("perm.deny")}
        </Button>
        <input
          aria-label={t("perm.instead")}
          className={cn(field, "min-w-48")}
          onChange={(e) => setInstead(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && !e.nativeEvent.isComposing && instead.trim() && !busy && deny()}
          placeholder={t("perm.instead")}
          value={instead}
        />
      </div>
    </>
  );
}

function QuestionCard({ ask, busy, answer }: { ask: Ask; busy: boolean; answer: Answer }) {
  const questions = questionsOf(ask.input);
  const [picked, setPicked] = useState<Record<string, string[]>>({});
  const [own, setOwn] = useState<Record<string, string>>({});
  // One question with one answer is answered by picking it.
  const quick = questions.length === 1 && !questions[0].multi;
  const said = (q: string) => own[q]?.trim() || (picked[q] || []).join(", ");
  const ready = questions.every((q) => said(q.question));
  const send = () => answer({ decision: "answer", answers: Object.fromEntries(questions.map((q) => [q.question, said(q.question)])) });
  return (
    <div className="flex flex-col gap-4">
      {questions.map((q) => (
        <fieldset className="min-w-0" disabled={busy} key={q.question}>
          <legend className="flex items-start gap-2 font-medium text-sm">
            <MessageCircleQuestionMark className="mt-0.5 size-4 shrink-0 text-warning-foreground" />
            {q.question}
          </legend>
          <div className="mt-3 flex flex-col gap-1.5">
            {q.options.map((o) => {
              const on = (picked[q.question] || []).includes(o.label);
              return (
                <button
                  aria-pressed={on}
                  className={cn(
                    "flex cursor-pointer flex-col rounded-lg border px-3 py-2 text-start text-sm outline-none hover:bg-accent/60 focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-64",
                    on && "border-ring bg-accent",
                  )}
                  key={o.label}
                  onClick={() => {
                    if (quick) return answer({ decision: "answer", answers: { [q.question]: o.label } });
                    setOwn((all) => ({ ...all, [q.question]: "" }));
                    setPicked((all) => {
                      const was = all[q.question] || [];
                      return { ...all, [q.question]: !q.multi ? [o.label] : on ? was.filter((l) => l !== o.label) : [...was, o.label] };
                    });
                  }}
                  type="button"
                >
                  <span className="font-medium">
                    {o.name}
                    {o.recommended && <span className="ms-2 font-normal text-muted-foreground text-xs">{t("ask.recommended")}</span>}
                  </span>
                  {o.description && <span className="text-muted-foreground text-xs">{o.description}</span>}
                </button>
              );
            })}
            <input
              aria-label={t("ask.own")}
              className={cn(field, "flex-none")}
              onChange={(e) => setOwn((all) => ({ ...all, [q.question]: e.target.value }))}
              onKeyDown={(e) => e.key === "Enter" && !e.nativeEvent.isComposing && ready && !busy && send()}
              placeholder={t("ask.own")}
              value={own[q.question] || ""}
            />
          </div>
        </fieldset>
      ))}
      <div className="flex gap-2">
        <Button disabled={busy || !ready} onClick={send}>
          {t("ask.answer")}
        </Button>
        <Button disabled={busy} onClick={() => answer({ decision: "deny" })} variant="outline">
          {t("ask.skip")}
        </Button>
      </div>
    </div>
  );
}
