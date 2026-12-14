import { AssistantRuntimeProvider, useAuiState, useExternalStoreRuntime, type AppendMessage, type ThreadMessageLike } from "@assistant-ui/react";
import { CircleCheck, CircleMinus, CircleX } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { useStickToBottom } from "use-stick-to-bottom";
import { api, changed, useData, useLive, type Round, type TaskView } from "../api";
import { mergeLog, noteOf, taskMessages, type ChatEvent, type LogStep, type RoundEnd } from "../chat";
import { t, type Key } from "../i18n";
import { Composer, page, ThreadView, useSteady } from "./ChatThread";
import { Markdown } from "./Markdown";
import { toast } from "./Toast";

interface TaskMessage {
  seq: number;
  text: string;
  at: string;
  delivered?: string;
  // sender is "kamar" for what kamar itself told the agent, such as another error of the incident it investigates.
  sender?: string;
}

const Rounds = createContext<Map<number, Round>>(new Map());

// useLog follows what the agents of a task did, as the events of a conversation: what came since it read last, when
// kamar says the agent did something and, while the task runs, every few seconds.
function useLog(id: string, running: boolean): LogStep[] | undefined {
  const [steps, setSteps] = useState<LogStep[]>();
  const read = useRef<LogStep[]>([]);
  const busy = useRef<Promise<void> | null>(null);
  const again = useRef(false);
  const load = useCallback(() => {
    if (busy.current) {
      again.current = true;
      return;
    }
    const after = read.current.map((s) => "&after=" + encodeURIComponent(s.name + ":" + s.size)).join("");
    busy.current = api<{ steps: { name: string; from: number; size: number; events: ChatEvent[] }[] }>(`/tasks/${id}/log?events=1${after}`)
      .then((r) => {
        read.current = mergeLog(read.current, r.steps);
        setSteps(read.current);
      })
      .catch(() => setSteps((s) => s ?? []))
      .finally(() => {
        busy.current = null;
        if (again.current) {
          again.current = false;
          load();
        }
      });
  }, [id]);
  useEffect(load, [load, running]);
  useEffect(() => {
    if (!running) return;
    const timer = window.setInterval(load, 2500);
    return () => window.clearInterval(timer);
  }, [running, load]);
  const soon = useRef(0);
  useLive((e) => {
    if (e.type !== "agent" || e.data?.task !== id) return;
    window.clearTimeout(soon.current);
    soon.current = window.setTimeout(load, 300);
  });
  return steps;
}

// TaskSession is what the agents of a task did and said, as the chat shows a conversation, round by round, and the box
// to talk to its agent: while it runs, what the user says reaches it without stopping it; once it ended, it goes on
// with it.
export default function TaskSession({ task }: { task: TaskView }) {
  const running = task.state === "running" || task.state === "stopping";
  const steps = useLog(task.id, running);
  const { data: said, reload: reloadSaid } = useData<TaskMessage[]>(`/tasks/${task.id}/messages`);
  const [sent, setSent] = useState<{ text: string; rounds: number }[]>([]);
  const [count, setCount] = useState(page);
  const rounds = task.rounds?.length || 0;
  useEffect(() => {
    if (!running) return;
    const timer = window.setInterval(reloadSaid, 2500);
    return () => window.clearInterval(timer);
  }, [running, reloadSaid]);
  // What the user said shows as sent until kamar has it: in the task's messages, or as the round it started.
  useEffect(() => {
    setSent((s) => s.filter((x) => x.rounds === rounds && !(said || []).some((m) => m.text === x.text)));
  }, [said, rounds]);
  const pending = useMemo(
    () => [
      ...(said || []).filter((m) => !m.delivered && m.sender !== "kamar").map((m) => ({ text: m.text, queued: running ? ("way" as const) : ("late" as const) })),
      ...sent.map((x) => ({ text: x.text })),
    ],
    [said, sent, running],
  );
  // What kamar itself tells the agent is no message of the user's: it shows as kamar's, until the agent reads it.
  const told = useMemo(() => (said || []).filter((m) => !m.delivered && m.sender === "kamar").map((m) => m.text), [said]);
  const all = useMemo(() => taskMessages(task, steps || [], { running, pending, told }), [task, steps, running, pending, told]);
  const steady = useSteady(all);
  const messages = useMemo(() => (steady.length > count ? steady.slice(steady.length - count) : steady), [steady, count]);
  const stick = useStickToBottom({ initial: "instant", resize: "smooth" });
  const canTalk = running || !!task.can_go_on;

  const onNew = useCallback(
    async (m: AppendMessage) => {
      const text = m.content.map((p) => (p.type === "text" ? p.text : "")).join("");
      if (!text.trim()) return;
      setSent((s) => [...s, { text, rounds }]);
      stick.scrollToBottom();
      try {
        if (running) await api(`/tasks/${task.id}/say`, { text });
        else await api(`/tasks/${task.id}/answer`, { answer: text });
        changed();
        reloadSaid();
        if (!running) toast(t("tc.goingOn"));
      } catch (e) {
        setSent((s) => s.filter((x) => x.text !== text));
        toast((e as Error).message, { kind: "error" });
      }
    },
    [task.id, running, rounds, reloadSaid, stick],
  );
  const runtime = useExternalStoreRuntime<ThreadMessageLike>({
    messages,
    convertMessage: (m) => m,
    // What the user says reaches a running agent without stopping it, so the box never turns into a stop button.
    isRunning: false,
    isDisabled: !canTalk,
    hasEarlier: all.length > count,
    onLoadEarlier: async () => setCount((n) => n + page),
    onNew,
  });
  const byNumber = useMemo(() => new Map((task.rounds || []).map((r) => [r.number, r])), [task.rounds]);

  return (
    <Rounds.Provider value={byNumber}>
      <AssistantRuntimeProvider runtime={runtime}>
        <ThreadView
          stick={stick}
          className="tk-session"
          earlier={all.length > count}
          system={Note}
          foot={
            <>
              {steps && steps.length === 0 && !running && rounds === 0 && <p className="ch-note tk-session-none">{t("task.noSession")}</p>}
              {canTalk ? (
                <Composer placeholder={running ? t("tc.sayRunning") : t("tc.sayGoOn")} state={running ? "working" : undefined} autoFocus={false} storeKey={"task:" + task.id} />
              ) : (
                <div className="ch-closed">{task.state === "backlog" ? t("tc.notStarted") : task.state === "queued" ? t("tc.queued") : t("tc.ended")}</div>
              )}
            </>
          }
        />
      </AssistantRuntimeProvider>
    </Rounds.Provider>
  );
}

const ends: Record<RoundEnd, Key> = {
  running: "tc.end.running",
  cut: "task.roundCut",
  stopped: "tc.end.stopped",
  asked: "tc.end.asked",
  approved: "tc.end.approved",
  changes: "tc.end.changes",
  failed: "tc.end.failed",
  ended: "tc.end.ended",
};

// Note is what kamar puts between the agents' messages: the line that starts a round with how it ended, the one that
// starts a reviewer's run, what the agent asked, the checks and the reviewer's verdict.
function Note() {
  const note = useAuiState((s) => noteOf(s.message));
  const rounds = useContext(Rounds);
  if (!note) return null;
  const round = rounds.get(note.round);
  switch (note.kind) {
    case "round":
      return (
        <div className={"ch-divider" + (note.end === "running" ? " live" : "")}>
          <span>
            <b>{t("task.round", { n: note.round })}</b> · {t(ends[note.end])}
          </span>
        </div>
      );
    case "step":
      return (
        <div className="ch-divider minor">
          <span>{note.step === "review" ? t("tc.reviewer", { n: note.round }) : note.step === "notes" ? t("tc.notes") : note.step === "learn" ? t("tc.learn") : note.step}</span>
        </div>
      );
    case "asked":
      return round?.agent_asked ? (
        <div className="tc-question">
          <b>{t("tc.asks")}</b>
          <Markdown text={round.agent_asked} />
        </div>
      ) : null;
    case "kamar":
      return (
        <div className="tc-question">
          <b>{t("tc.kamarTells")}</b>
          <Markdown text={note.text} />
        </div>
      );
    case "checks":
      return round ? <Checks round={round} /> : null;
    case "verdict":
      return round ? <Verdict round={round} /> : null;
  }
}

function Checks({ round }: { round: Round }) {
  if (!round.gates?.length) return null;
  return (
    <div className="tc-checks">
      {round.gates.map((g) => (
        <details key={g.name} className={g.passed ? "ok" : "bad"}>
          <summary>
            {g.skipped ? <CircleMinus size={13} color="var(--text-3)" /> : g.passed ? <CircleCheck size={13} color="var(--green)" /> : <CircleX size={13} color="var(--red)" />}
            <span className="mono">{g.name}</span>
            <span className="faint">
              {g.skipped ? t("repo.gateSkipped", { paths: (g.paths || []).join(", ") }) : g.passed ? t("tc.passed") : g.timed_out ? t("tc.timedOut") : t("tc.failed")}
            </span>
          </summary>
          {g.output && <pre>{g.output}</pre>}
        </details>
      ))}
    </div>
  );
}

function Verdict({ round }: { round: Round }) {
  const r = round.review;
  if (!r) return null;
  return (
    <div className={"tc-verdict " + (r.approved ? "ok" : "bad")}>
      <div className="tc-verdict-head">
        {r.approved ? <CircleCheck size={14} color="var(--green)" /> : <CircleX size={14} color="var(--orange)" />}
        <b>{r.approved ? t("tc.approved") : t("tc.changes")}</b>
      </div>
      {r.summary && <Markdown text={r.summary} />}
      {r.findings && r.findings.length > 0 && (
        <ul>
          {r.findings.map((f, i) => (
            <li key={i}>
              <span className={"tag tint " + (f.severity === "blocker" ? "red" : f.severity === "major" ? "orange" : "")}>{f.severity}</span> {f.problem}
              {f.file && <span className="faint mono"> · {f.file}</span>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
