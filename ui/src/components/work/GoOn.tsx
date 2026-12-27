import { CornerDownRight } from "lucide-react";
import { act, answered } from "~/data/act";
import { api } from "~/data/api";
import { send as sendDraft, setDraft, useDraft } from "~/data/drafts";
import type { TaskLine, TaskView } from "~/data/work";
import { anyMachine, placeName } from "~/components/work/MachinePicker";
import { whyText } from "~/work/format";
import { t } from "~/i18n";
import { closesError, Decide } from "~/components/work/Decision";
import { SecretForm } from "~/components/work/SecretForm";
import { Button } from "~/components/ui/button";
import { cn } from "~/lib/utils";

// useGoOn sends what the user tells a task's agent: the answer to its question, or how to go on. The same agent goes
// on where it was. onLeave runs as it goes, and gives back what puts things back when kamar does not take it.
function useGoOn(task: TaskLine, onLeave?: () => () => void) {
  const text = useDraft(task.id);
  const setText = (to: string) => setDraft(task.id, to);
  async function send() {
    const answer = text.trim();
    if (!answer) return;
    const settle = sendDraft(task.id, answer);
    const back = onLeave?.();
    const took = await act(() => api(`/tasks/${task.id}/answer`, { answer }), {
      change: answered(task.id),
      says: task.state === "waiting" ? t("ask.sent") : t("goOn.sent"),
      sub: task.task,
    });
    settle(took);
    if (!took) back?.();
  }
  return { text, setText, send };
}

// Reply is a box to answer a task's agent, or tell it how to go on, with its button.
export function Reply({
  task,
  placeholder,
  label,
  focus,
  onCancel,
  onLeave,
}: {
  task: TaskLine;
  placeholder: string;
  label: string;
  focus?: boolean;
  onCancel?: () => void;
  onLeave?: () => () => void;
}) {
  const { text, setText, send } = useGoOn(task, onLeave);
  return (
    <div className="flex flex-1 flex-col gap-2 min-w-0">
      <textarea
        className="w-full min-h-18 resize-y rounded-lg border border-input bg-popover px-3 py-2 text-sm leading-normal outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
        rows={2}
        value={text}
        placeholder={placeholder}
        autoFocus={focus}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
            e.preventDefault();
            send();
          } else if (e.key === "Escape" && onCancel) {
            e.preventDefault();
            e.stopPropagation();
            onCancel();
          }
        }}
      />
      <Button disabled={!text.trim()} onClick={send}>
        <CornerDownRight size={13} /> {label}
      </Button>
    </div>
  );
}

// elsewhere says how a task goes on on the computer the user moved it to, if they did: with a new agent, from its
// published branch or from the beginning, but for one that goes back to where its agent left its work.
function elsewhere(task: TaskLine & Pick<TaskView, "rounds" | "resume">): string | undefined {
  const next = task.next_machine;
  // With rounds but no session to go on in, its agent never started where the task was moved.
  if (!next) return task.rounds?.length && !task.resume ? t("goOn.newAgent") : undefined;
  if (next === task.worked_on) return undefined;
  if (next === anyMachine) return t(task.pr ? "goOn.anyPublished" : "goOn.anyAnew");
  return t(task.pr ? "goOn.movedPublished" : "goOn.movedAnew", { name: placeName(next === "server" ? "" : next) });
}

// GoOn is the next step of a task that ended short: answer its agent's question, or tell it how to go on, after why
// it stopped when there is one.
export function GoOn({ task, why, canGoOn = true }: { task: TaskLine & Pick<TaskView, "rounds" | "resume">; why?: string; canGoOn?: boolean }) {
  const asks = task.state === "waiting";
  if (asks && task.secret)
    return (
      <div className="">
        <SecretForm name={task.secret} why={task.question !== task.secret ? task.question : undefined} path={`/tasks/${task.id}/secret`} stored={answered(task.id)} />
      </div>
    );
  if (task.decision && (asks || task.state === "needs_human"))
    return (
      <div className="">
        <div className="text-xs text-muted-foreground flex-1">{closesError(task.decision) ? t("ask.kamar") : asks ? t("ask.question") : t("pull.next")}</div>
        {why && <div className="mx-0 mt-0.5 mb-2 text-muted-foreground">{why}</div>}
        <Decide task={task} decision={task.decision} canGoOn={canGoOn} />
      </div>
    );
  // A done task goes on with what the user wants changed after reading it, until its pull request is merged.
  const done = task.state === "done";
  return (
    <div className={cn("px-3.5 py-3 rounded-lg bg-popover ")}>
      <div className="text-xs text-muted-foreground flex-1">{asks ? t("ask.question") : done ? t("goOn.doneLabel") : t("pull.next")}</div>
      {why && <div className="mx-0 mt-0.5 mb-2 text-muted-foreground">{why}</div>}
      {asks ? (
        <div className="mx-0 mt-0.5 mb-2.5 flex flex-wrap items-center gap-[7px] font-normal text-xs text-foreground leading-normal whitespace-pre-wrap wrap-anywhere p-0">
          {whyText(task.question)}
        </div>
      ) : (
        <div className="mx-0 mt-0.5 mb-2.5 flex flex-wrap items-center gap-[7px] text-muted-foreground font-normal text-xs">
          {elsewhere(task) || t(done ? "goOn.doneWhat" : "goOn.what")}
        </div>
      )}
      <Reply
        task={task}
        placeholder={asks ? t("ask.placeholder") : done ? t("goOn.donePlaceholder") : t("goOn.placeholder")}
        label={asks ? t("ask.send") : done ? t("goOn.doneSend") : t("goOn.send")}
      />
    </div>
  );
}
