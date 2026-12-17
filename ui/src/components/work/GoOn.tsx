import { CornerDownRight } from "lucide-react";
import { useState } from "react";
import { act, answered } from "~/data/act";
import { api } from "~/data/api";
import type { TaskLine } from "~/data/work";
import { whyText } from "~/work/format";
import { t } from "~/i18n";
import { closesError, Decide } from "~/components/work/Decision";
import { SecretForm } from "~/components/work/SecretForm";
import { Button } from "~/components/ui/button";
import { cn } from "~/lib/utils";

// useGoOn sends what the user tells a task's agent: the answer to its question, or how to go on. The same agent goes
// on where it was.
function useGoOn(task: TaskLine) {
  const [text, setText] = useState("");
  async function send() {
    const answer = text.trim();
    if (!answer) return;
    setText("");
    const took = await act(() => api(`/tasks/${task.id}/answer`, { answer }), {
      change: answered(task.id),
      says: task.state === "waiting" ? t("ask.sent") : t("goOn.sent"),
      sub: task.task,
    });
    if (!took) setText(answer);
  }
  return { text, setText, send };
}

// Reply is a box to answer a task's agent, or tell it how to go on, with its button.
export function Reply({ task, placeholder, label, focus, onCancel }: { task: TaskLine; placeholder: string; label: string; focus?: boolean; onCancel?: () => void }) {
  const { text, setText, send } = useGoOn(task);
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

// GoOn is the next step of a task that ended short: answer its agent's question, or tell it how to go on, after why
// it stopped when there is one.
export function GoOn({ task, why, canGoOn = true }: { task: TaskLine; why?: string; canGoOn?: boolean }) {
  const asks = task.state === "waiting";
  if (asks && task.secret)
    return (
      <div className="border p-0 rounded-none bg-transparent shadow-none">
        <SecretForm name={task.secret} why={task.question !== task.secret ? task.question : undefined} path={`/tasks/${task.id}/secret`} />
      </div>
    );
  if (task.decision && (asks || task.state === "needs_human"))
    return (
      <div className="border p-0 rounded-none bg-transparent shadow-none">
        <div className="text-xs text-muted-foreground flex-1">{closesError(task.decision) ? t("ask.kamar") : asks ? t("ask.question") : t("pull.next")}</div>
        {why && <div className="mx-0 mt-0.5 mb-2 text-muted-foreground">{why}</div>}
        <Decide task={task} decision={task.decision} canGoOn={canGoOn} />
      </div>
    );
  // A done task goes on with what the user wants changed after reading it, until its pull request is merged.
  const done = task.state === "done";
  return (
    <div className={cn("px-3.5 py-3 rounded-lg bg-popover border p-0 rounded-none bg-transparent shadow-none" + (done ? " " : ""))}>
      <div className="text-xs text-muted-foreground flex-1">{asks ? t("ask.question") : done ? t("goOn.doneLabel") : t("pull.next")}</div>
      {why && <div className="mx-0 mt-0.5 mb-2 text-muted-foreground">{why}</div>}
      {asks ? (
        <div className="mx-0 mt-0.5 mb-2.5 flex flex-wrap items-center gap-[7px] font-normal text-xs text-foreground leading-normal whitespace-pre-wrap wrap-anywhere p-0">
          {whyText(task.question)}
        </div>
      ) : (
        <div className="mx-0 mt-0.5 mb-2.5 flex flex-wrap items-center gap-[7px] text-muted-foreground font-normal text-xs">{done ? t("goOn.doneWhat") : t("goOn.what")}</div>
      )}
      <Reply
        task={task}
        placeholder={asks ? t("ask.placeholder") : done ? t("goOn.donePlaceholder") : t("goOn.placeholder")}
        label={asks ? t("ask.send") : done ? t("goOn.doneSend") : t("goOn.send")}
      />
    </div>
  );
}
