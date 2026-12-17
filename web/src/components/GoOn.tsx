import { CornerDownRight, MessageCircleQuestionMark } from "lucide-react";
import { useState } from "react";
import { api, changed, type TaskLine, type TaskView } from "../api";
import { ago, whyText } from "../format";
import { t } from "../i18n";
import { link } from "../router";
import { closesError, Decide } from "./Decision";
import { anyMachine, placeName } from "./MachinePicker";
import { SecretForm } from "./SecretForm";
import { toast } from "./Toast";

// useGoOn sends what the user tells a task's agent: the answer to its question, or how to go on. The same agent goes
// on where it was.
function useGoOn(task: TaskLine) {
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  async function send() {
    const answer = text.trim();
    if (!answer || busy) return;
    setBusy(true);
    try {
      await api(`/tasks/${task.id}/answer`, { answer });
      setText("");
      changed();
      toast(task.state === "waiting" ? t("ask.sent") : t("goOn.sent"), { sub: task.task });
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return { text, setText, busy, send };
}

// Reply is a box to answer a task's agent, or tell it how to go on, with its button.
export function Reply({ task, placeholder, label, focus, onCancel }: { task: TaskLine; placeholder: string; label: string; focus?: boolean; onCancel?: () => void }) {
  const { text, setText, busy, send } = useGoOn(task);
  return (
    <div className="go-on">
      <textarea
        className="textarea"
        rows={2}
        value={text}
        placeholder={placeholder}
        disabled={busy}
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
      <button className="btn primary" disabled={busy || !text.trim()} onClick={send}>
        <CornerDownRight size={13} /> {label}
      </button>
    </div>
  );
}

// AskCard is a task whose agent asks the user something, with its question and a box to answer it.
export function AskCard({ task }: { task: TaskLine }) {
  return (
    <div className="proposal ask-card">
      <div className="proposal-head">
        <MessageCircleQuestionMark size={18} color="var(--accent)" style={{ flex: "none", marginTop: 2 }} />
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="who">
            <span className="mono">{task.id}</span> {t("ask.asks")} · {task.repo} · {ago(task.ended || task.created)}
          </div>
          <a className="why" {...link("/tasks/" + task.id)}>
            {task.task}
          </a>
        </div>
      </div>
      {task.secret ? (
        <div className="proposal-foot">
          <SecretForm name={task.secret} why={task.question !== task.secret ? task.question : undefined} path={`/tasks/${task.id}/secret`} />
        </div>
      ) : (
        <>
          <div className="ask-question">{whyText(task.question)}</div>
          <div className="proposal-foot">
            <Reply task={task} placeholder={t("ask.placeholder")} label={t("ask.send")} />
          </div>
        </>
      )}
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
      <div className="block next">
        <SecretForm name={task.secret} why={task.question !== task.secret ? task.question : undefined} path={`/tasks/${task.id}/secret`} />
      </div>
    );
  if (task.decision && (asks || task.state === "needs_human"))
    return (
      <div className="block next">
        <div className="label">{closesError(task.decision) ? t("ask.kamar") : asks ? t("ask.question") : t("pull.next")}</div>
        {why && <div className="go-on-why">{why}</div>}
        <Decide task={task} decision={task.decision} canGoOn={canGoOn} />
      </div>
    );
  // A done task goes on with what the user wants changed after reading it, until its pull request is merged.
  const done = task.state === "done";
  return (
    <div className={"block next" + (done ? " go-on-done" : "")}>
      <div className="label">{asks ? t("ask.question") : done ? t("goOn.doneLabel") : t("pull.next")}</div>
      {why && <div className="go-on-why">{why}</div>}
      {asks ? <div className="what ask-question">{whyText(task.question)}</div> : <div className="what">{elsewhere(task) || t(done ? "goOn.doneWhat" : "goOn.what")}</div>}
      <Reply
        task={task}
        placeholder={asks ? t("ask.placeholder") : done ? t("goOn.donePlaceholder") : t("goOn.placeholder")}
        label={asks ? t("ask.send") : done ? t("goOn.doneSend") : t("goOn.send")}
      />
    </div>
  );
}
