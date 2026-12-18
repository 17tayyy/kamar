import { Check, Circle, ListTree, LoaderCircle } from "lucide-react";
import { useState } from "react";
import type { Chapter, NextStep, Step } from "~/chat/turn";
import { Button } from "~/components/ui/button";
import { Menu, MenuGroup, MenuGroupLabel, MenuItem, MenuPopup, MenuTrigger } from "~/components/ui/menu";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";

// Steps is the agent's list of steps, pinned under its last message: the one in progress says what it does now.
export function Steps({ steps }: { steps: Step[] }) {
  const done = steps.filter((s) => s.status === "completed").length;
  return (
    <section aria-label={t("turn.steps")} className="flex flex-col gap-1.5 rounded-xl bg-muted/60 px-3.5 py-3 text-sm" data-slot="steps">
      <header className="flex items-center justify-between text-muted-foreground text-xs">
        <span className="font-medium text-foreground/80">{t("turn.steps")}</span>
        <span className="tabular-nums">{t("turn.stepsDone", { done, all: steps.length })}</span>
      </header>
      <ol className="flex flex-col gap-1">
        {steps.map((s) => (
          <li className="flex items-start gap-2" data-status={s.status} key={s.id}>
            {s.status === "completed" ? (
              <Check className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" />
            ) : s.status === "in_progress" ? (
              <LoaderCircle className="mt-0.5 size-3.5 shrink-0 motion-safe:animate-spin" />
            ) : (
              <Circle className="mt-0.5 size-3.5 shrink-0 text-muted-foreground/60" />
            )}
            <span className={cn("min-w-0", s.status === "completed" && "text-muted-foreground line-through", s.status === "in_progress" && "font-medium")}>
              {s.status === "in_progress" ? s.doing : s.text}
            </span>
          </li>
        ))}
      </ol>
    </section>
  );
}

// NextStepBox is the next step the agent proposed at the foot of the thread: a button sends its text as the user's message.
export function NextStepBox({ step, onSend }: { step: NextStep; onSend?: (text: string) => Promise<void> }) {
  const [sending, setSending] = useState("");
  const [failed, setFailed] = useState("");
  const press = (text: string) => {
    if (!onSend || sending) return;
    setSending(text);
    setFailed("");
    onSend(text).catch((e: Error) => {
      setSending("");
      setFailed(e.message);
    });
  };
  return (
    <section aria-label={t("turn.next")} className="flex flex-col gap-2 rounded-xl border bg-card px-3.5 py-3 text-sm" data-slot="next-step">
      <span className="text-muted-foreground text-xs">{t("turn.next")}</span>
      <p className="whitespace-pre-wrap">{step.summary}</p>
      {step.question && <p className="font-medium">{step.question}</p>}
      {step.buttons.length > 0 && onSend && (
        <div className="flex flex-wrap gap-2">
          {step.buttons.map((b, i) => (
            <Button disabled={!!sending} key={b} onClick={() => press(b)} size="sm" variant={i === 0 ? "default" : "outline"}>
              {sending === b && <LoaderCircle className="motion-safe:animate-spin" />}
              {b}
            </Button>
          ))}
        </div>
      )}
      {failed && (
        <p className="text-destructive text-xs" role="alert">
          {failed}
        </p>
      )}
    </section>
  );
}

// Chapters is the index of the phases the agent marked: picking one takes the thread to its heading.
export function Chapters({ chapters, thread }: { chapters: Chapter[]; thread: () => HTMLElement | null }) {
  const go = (call: string) =>
    thread()
      ?.querySelector(`[data-chapter="${CSS.escape(call)}"]`)
      ?.scrollIntoView({ block: "start" });
  return (
    <Menu>
      <MenuTrigger render={<Button size="sm" variant="ghost-muted" />}>
        <ListTree />
        <span className="max-md:sr-only">{t("turn.chapters")}</span>
      </MenuTrigger>
      <MenuPopup align="end">
        <MenuGroup>
          <MenuGroupLabel>{t("turn.chapters")}</MenuGroupLabel>
          {chapters.map((c, i) => (
            <MenuItem key={c.call} onClick={() => go(c.call)}>
              <span className="w-4 shrink-0 text-muted-foreground text-xs tabular-nums">{i + 1}</span>
              <span className="min-w-0 truncate">{c.title}</span>
            </MenuItem>
          ))}
        </MenuGroup>
      </MenuPopup>
    </Menu>
  );
}
