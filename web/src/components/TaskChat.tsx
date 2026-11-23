import { Bot, CircleCheck, CircleX, ScanEye } from "lucide-react";
import { Fragment, useEffect, useRef, useState } from "react";
import { api, changed, useData, type Part, type Round, type Step, type TaskView } from "../api";
import { useAgentParts } from "../agents";
import { t } from "../i18n";
import { Composer } from "./Composer";
import { Markdown } from "./Markdown";
import { Orbit } from "./Orbit";
import { Fold, kindOf, type Kind } from "./Session";
import { toast } from "./Toast";
import { clock } from "../format";

// A task's session as a chat: what the task asks, then each agent's turn with what it said
// and the tools it used folded, what the checks and the reviewer said, what the user told it on the way, and, while
// it runs, what it does now; and a box to talk to it, without stopping it while it works.

// verb says what an agent's tool does, now or done: "Reading a file", "Read a file".
function verb(tool: string | undefined, done: boolean): string {
  const key = ("tool." + tool + (done ? ".done" : ".doing")) as never;
  const said = t(key);
  return said === key ? (tool || "").replace(/_/g, " ") : said;
}

interface TaskMessage {
  seq: number;
  text: string;
  at: string;
  delivered?: string;
}

type Segment = { kind: "say"; text: string } | { kind: "user"; text: string } | { kind: Kind; parts: Part[] };

function segments(parts: Part[]): Segment[] {
  const out: Segment[] = [];
  for (const p of parts) {
    if (p.kind === "text") out.push({ kind: "say", text: p.text || "" });
    else if (p.kind === "user") out.push({ kind: "user", text: p.text || "" });
    else if (p.kind === "tool") {
      const k = kindOf(p.tool);
      const last = out[out.length - 1];
      if (last && last.kind === k && "parts" in last) last.parts.push(p);
      else out.push({ kind: k, parts: [p] });
    }
  }
  return out;
}

function Asked({ text }: { text: string }) {
  const [open, setOpen] = useState(text.length < 700);
  return (
    <div className="msg-user-wrap tc-asked">
      <div className="tc-who faint">{t("tc.asked")}</div>
      <div className={"msg-user" + (open ? "" : " clamped")}>{text}</div>
      {!open && (
        <button className="link tc-more" onClick={() => setOpen(true)}>
          {t("tc.seeAll")}
        </button>
      )}
    </div>
  );
}

function Turn({ step, live }: { step: Step; live: boolean }) {
  const [what, n] = step.name.split("-");
  const reviewer = what === "review" || what === "notes";
  const segs = segments(step.parts);
  return (
    <>
      <div className="tc-who">
        {reviewer ? <ScanEye size={13} /> : <Bot size={13} />}
        {what === "notes" ? t("tc.notes") : reviewer ? t("tc.reviewer", { n: n || "1" }) : what === "learn" ? t("tc.learn") : t("tc.agent", { n: n || "1" })}
      </div>
      {segs.map((sg, i) =>
        sg.kind === "user" ? (
          <div className="msg-user-wrap" key={i}>
            <div className="msg-user">{sg.text}</div>
          </div>
        ) : sg.kind === "say" ? (
          <div className="answer" key={i}>
            <Markdown text={sg.text} />
          </div>
        ) : (
          <div className="tc-tools" key={i}>
            <Fold kind={sg.kind} parts={sg.parts} open={live && i === segs.length - 1} />
          </div>
        ),
      )}
    </>
  );
}

function Checks({ round }: { round: Round }) {
  if (!round.gates?.length) return null;
  return (
    <div className="tc-checks">
      {round.gates.map((g) => (
        <details key={g.name} className={g.passed ? "ok" : "bad"}>
          <summary>
            {g.passed ? <CircleCheck size={13} color="var(--green)" /> : <CircleX size={13} color="var(--red)" />}
            <span className="mono">{g.name}</span>
            <span className="faint">{g.passed ? t("tc.passed") : g.timed_out ? t("tc.timedOut") : t("tc.failed")}</span>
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

export function TaskChat({ task }: { task: TaskView }) {
  const running = task.state === "running" || task.state === "stopping";
  const { data: log, reload } = useData<{ steps: Step[] }>(`/tasks/${task.id}/log`);
  const { data: messages, reload: reloadMessages } = useData<TaskMessage[]>(`/tasks/${task.id}/messages`);
  const live = useAgentParts(task.id);
  const scroll = useRef<HTMLDivElement>(null);
  const [since] = useState(task.started || new Date().toISOString());
  useEffect(() => {
    if (!running) return;
    const timer = window.setInterval(() => {
      reload();
      reloadMessages();
    }, 2500);
    return () => window.clearInterval(timer);
  }, [running, reload, reloadMessages]);
  const steps = log?.steps || [];
  const parts = steps.reduce((n, s) => n + s.parts.length, 0);
  useEffect(() => {
    const el = scroll.current;
    if (el && el.scrollHeight - el.scrollTop - el.clientHeight < 240) el.scrollTop = el.scrollHeight;
  }, [parts, messages?.length]);
  useEffect(() => {
    const el = scroll.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, []);
  const rounds = new Map((task.rounds || []).map((r) => [r.number, r]));
  const pending = (messages || []).filter((m) => !m.delivered);
  const now = live[live.length - 1];

  async function send(text: string) {
    try {
      if (running) await api(`/tasks/${task.id}/say`, { text });
      else await api(`/tasks/${task.id}/answer`, { answer: text });
      changed();
      reloadMessages();
      if (!running) toast(t("tc.goingOn"));
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }

  const canTalk = running || !!task.can_go_on;
  return (
    <div className="chat tc">
      <div className="chat-scroll" ref={scroll}>
        <div className="chat-inner">
          <Asked text={task.asked} />
          {steps.map((s, i) => {
            const [what, n] = s.name.split("-");
            const round = rounds.get(Number(n) || 1);
            const last = i === steps.length - 1;
            return (
              <Fragment key={s.name}>
                {round && what === "implement" && round.user_said && (
                  <div className="msg-user-wrap">
                    <div className="msg-user">{round.user_said}</div>
                  </div>
                )}
                <Turn step={s} live={running && last} />
                {round && what === "implement" && round.agent_asked && (
                  <div className="tc-question">
                    <b>{t("tc.asks")}</b>
                    <Markdown text={round.agent_asked} />
                  </div>
                )}
                {round && what === "implement" && (!last || !running) && <Checks round={round} />}
                {round && what === "review" && <Verdict round={round} />}
              </Fragment>
            );
          })}
          {running && (
            <div className="work-line tc-now">
              <Orbit size={15} state="thinking" />
              <span className="shimmer-text">{now?.kind === "tool" ? verb(now.tool, false) + (now.detail ? " · " + now.detail : "") : t("strange.thinking") + "…"}</span>
              <span className="num">{clock(since)}</span>
            </div>
          )}
          {pending.map((m) => (
            <div className="msg-user-wrap queued" key={m.seq}>
              <div className="msg-user">{m.text}</div>
              <div className="queued-foot faint">{running ? t("tc.onItsWay") : t("tc.late")}</div>
            </div>
          ))}
          {!running && steps.length === 0 && <p className="faint">{t("task.noSession")}</p>}
        </div>
      </div>
      {canTalk ? (
        <Composer
          onSend={(text) => send(text)}
          storeKey={"task:" + task.id}
          autoFocus={false}
          placeholder={running ? t("tc.sayRunning") : t("tc.sayGoOn")}
        />
      ) : (
        <div className="tc-closed faint">{task.state === "backlog" ? t("tc.notStarted") : t("tc.ended")}</div>
      )}
    </div>
  );
}
