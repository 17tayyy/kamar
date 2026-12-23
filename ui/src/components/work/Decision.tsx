import { MessageSquareText, PenLine } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api } from "~/data/api";
import { setDraft, useDraft } from "~/data/drafts";
import type { Decision, TaskLine } from "~/data/work";
import { t } from "~/i18n";
import { Reply } from "~/components/work/GoOn";
import { Kbd } from "~/components/work/Kbd";
import { undoable } from "~/data/act";
import { Button, buttonVariants } from "~/components/ui/button";
import { covered } from "~/lib/shortcuts";
import { cn } from "~/lib/utils";

type Option = Decision["options"][number];

// needsAgent says whether an option reaches the agent.
export const needsAgent = (o: { does?: string }) => !o.does || o.does === "go_on";

const closingDoes: string[] = ["fix", "comment", "resolve", "resolve_next", "silence", "nothing"];

// closesError says whether a decision is the one that closes an error's investigation: kamar does what each of its
// options says, and there is no other answer to give its agent.
export const closesError = (d: Decision) => d.options.some((o) => !!o.does && closingDoes.includes(o.does));

// takesNote says whether a note can go with an option: to the agent, or into the task that fixes an error.
const takesNote = (o: Option) => needsAgent(o) || o.does === "fix";

// Decide is the decision a task waits on, answered with a click or the keys 1 to 4: an optional note goes with the
// option picked, and «Another answer» opens the box to answer in words. onLeave runs as the pick goes, and gives back
// what puts things back when the user takes it back, or when the task still waits after it. Without canGoOn the task's
// agent cannot go on, so only the options that do not reach it are left.
export function Decide({
  task,
  decision: d,
  keys = true,
  canGoOn: can = true,
  onLeave,
}: {
  task: TaskLine;
  decision: Decision;
  keys?: boolean;
  canGoOn?: boolean;
  onLeave?: () => () => void;
}) {
  const asks = task.state === "waiting";
  const canGoOn = can && !d.no_agent;
  const closing = closesError(d);
  const [chosen, setChosen] = useState<number>();
  const noteKey = "note:" + task.id;
  const note = useDraft(noteKey);
  const setNote = (to: string) => setDraft(noteKey, to);
  const [writing, setWriting] = useState(!!note);
  const answer = useDraft(task.id);
  const [free, setFree] = useState(!!answer);
  // An answer in words kamar did not take comes back with its box open.
  useEffect(() => {
    if (answer) setFree(true);
  }, [answer]);
  const noted = writing && !!note.trim();

  function choose(n: number) {
    const o = d.options.find((x) => x.option === n);
    if (!o || chosen || offOf(o)) return;
    const say = takesNote(o) ? note.trim() : "";
    setChosen(n);
    const back = onLeave?.();
    const undo = () => {
      setChosen(undefined);
      back?.();
    };
    undoable(
      t("decision.chose", { label: o.label }),
      async () => {
        await api(`/tasks/${task.id}/answer`, say ? { option: n, note: say } : { option: n });
        setNote("");
        // Looking at it oneself leaves the task waiting as it is, with its decision. Any other option answers it: what
        // was written to answer in words is not for the next question.
        if (o.does === "look") undo();
        else setDraft(task.id, "");
      },
      { sub: task.task, undone: undo },
    );
  }

  // offOf says why an option cannot be picked now, if it cannot.
  function offOf(o: Option): string | undefined {
    if (!canGoOn && needsAgent(o)) return t("decision.cannotGoOn");
    if (noted && !takesNote(o)) return t("decision.noNote");
  }

  const pick = useRef(choose);
  pick.current = choose;
  const noting = useRef(false);
  noting.current = writing;
  useEffect(() => {
    if (!keys) return;
    function onKey(e: KeyboardEvent) {
      const el = e.target as HTMLElement;
      if (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName) || e.metaKey || e.ctrlKey || e.altKey) return;
      if (covered()) return;
      if (e.key === "Escape" && noting.current) {
        closeNote();
      } else if (/^[1-4]$/.test(e.key)) {
        e.preventDefault();
        pick.current(Number(e.key));
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [keys]);

  const closeNote = () => {
    setWriting(false);
    setNote("");
  };

  return (
    <div className="flex flex-col gap-2.5 min-w-0">
      <div className="text-foreground text-sm font-medium leading-[1.4] wrap-anywhere">{d.question}</div>
      {d.context && <div className="mt-[-4px] text-muted-foreground text-sm leading-normal wrap-anywhere">{d.context}</div>}
      <div className="flex flex-col gap-1.5" role="group" aria-label={d.question}>
        {d.options.map((o) => {
          const rec = o.option === d.recommended;
          const off = offOf(o);
          return (
            <button
              key={o.option}
              className={cn(
                buttonVariants({ variant: rec ? "default" : "outline" }) +
                  " h-auto min-h-9 w-full flex-col items-stretch gap-0.5 px-3 py-2 text-left whitespace-normal sm:h-auto" +
                  (rec ? " [&_kbd]:border-primary-foreground/35 [&_kbd]:bg-primary-foreground/16 [&_kbd]:text-primary-foreground/80 max-md:[order:-1]" : "") +
                  (chosen === o.option ? " disabled:opacity-100 disabled:shadow-[0_0_0_1.5px_var(--foreground)] bg-accent text-foreground" : ""),
              )}
              disabled={!!chosen || !!off}
              title={off}
              onClick={() => choose(o.option)}
            >
              <span className="flex w-full items-center gap-2">
                {keys && <Kbd k={String(o.option)} />}
                <span className="font-medium">{o.label}</span>
                {rec && <span className="ms-auto rounded-full bg-current/12 px-2 py-0.5 text-2xs">{t("decision.recommended")}</span>}
              </span>
              {o.effect && <span className="font-normal text-xs opacity-72">{o.effect}</span>}
            </button>
          );
        })}
      </div>
      {writing && (
        <div className="flex flex-col gap-1.5">
          <textarea
            className="w-full min-h-18 resize-y rounded-lg border border-input bg-popover px-3 py-2 text-sm leading-normal outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
            rows={2}
            value={note}
            autoFocus
            disabled={!!chosen}
            placeholder={t("decision.notePlaceholder")}
            onChange={(e) => setNote(e.target.value)}
            onKeyDown={(e) => {
              // Esc keeps a note with text, out of the box, for the keys 1 to 4 to send it with their option.
              if (e.key === "Escape") {
                e.preventDefault();
                e.stopPropagation();
                if (note.trim()) e.currentTarget.blur();
                else closeNote();
              }
            }}
          />
          <span className="self-end max-md:hidden">
            <Kbd k="Esc" label={note.trim() ? t("decision.keys.keep", { n: d.options.length }) : t("decision.keys.close")} />
          </span>
        </div>
      )}
      {free && (
        <Reply
          task={task}
          focus
          placeholder={asks ? t("ask.placeholder") : t("goOn.placeholder")}
          label={asks ? t("ask.send") : t("goOn.send")}
          onCancel={() => setFree(false)}
          onLeave={onLeave}
        />
      )}
      <div className="flex flex-wrap items-center gap-1">
        {!writing && !free && (canGoOn || closing) && (
          <Button variant="ghost-muted" disabled={!!chosen} onClick={() => setWriting(true)}>
            <PenLine size={13} /> {t("decision.addNote")}
          </Button>
        )}
        {!free && canGoOn && !closing && (
          <Button
            variant="ghost-muted"
            disabled={!!chosen}
            onClick={() => {
              closeNote();
              setFree(true);
            }}
          >
            <MessageSquareText size={13} /> {t("decision.other")}
          </Button>
        )}
        {keys && !writing && !free && (
          <span className="ml-auto max-md:hidden">
            <Kbd k={"1–" + d.options.length} label={t("decision.keys.pick")} />
          </span>
        )}
      </div>
    </div>
  );
}
