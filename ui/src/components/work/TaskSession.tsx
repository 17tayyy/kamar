import {
  Bot,
  Check,
  ChevronRight,
  CircleCheck,
  CircleMinus,
  CircleX,
  CornerDownLeft,
  FileText,
  Globe,
  Pencil,
  Plug,
  Search,
  ShieldCheck,
  SquareTerminal,
  Undo2,
  Wrench,
  X,
  type LucideIcon,
} from "lucide-react";
import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { field, focus, mainButton, prose, severityChip, splitText } from "~/app/look";
import { countText, sinceText, unconfirmed } from "~/components/work/Findings";
import { Markdown } from "~/components/work/Markdown";
import { act, onTasks } from "~/data/act";
import { api, peek, useData, useEvents } from "~/data/api";
import { logPath } from "~/data/whole";
import type { Round, TaskView } from "~/data/work";
import { t, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import {
  askTool,
  diffOf,
  kamarRef,
  mcpName,
  mergeLog,
  noteOf,
  questionsOf,
  taskMessages,
  toolKind,
  toolSubject,
  turnOf,
  unlogged,
  type LogStep,
  type RoundEnd,
  type ToolKind,
} from "~/work/session";
import { at, severitySays, took, whyText } from "~/work/format";
import type { Part, ThreadMessageLike } from "~/work/thread";

interface TaskMessage {
  seq: number;
  text: string;
  at: string;
  delivered?: string;
  // sender is "kamar" for what kamar itself told the agent, such as another error of the incident it investigates.
  sender?: string;
}

// page is how many messages the session shows at first, and how many more each time.
const page = 60;

interface Log {
  steps: (LogStep & { from: number })[];
}

// useLog follows what the agents of a task did: what the app has of it already, then what came since it read last, when kamar says the agent did something
// and, while the task runs, every few seconds.
function useLog(id: string, running: boolean): LogStep[] | undefined {
  const [warm] = useState(() => (peek(logPath(id)).data as Log | undefined)?.steps);
  const [steps, setSteps] = useState<LogStep[] | undefined>(() => warm && mergeLog([], warm));
  const read = useRef<LogStep[]>(steps ?? []);
  const busy = useRef(false);
  const again = useRef(false);
  const load = useCallback(async () => {
    if (busy.current) {
      again.current = true;
      return;
    }
    busy.current = true;
    const after = read.current.map((s) => "&after=" + encodeURIComponent(s.name + ":" + s.size)).join("");
    try {
      const r = await api<Log>(logPath(id) + after);
      read.current = mergeLog(read.current, r.steps);
      setSteps(read.current);
    } catch {
      setSteps((s) => s ?? []);
    }
    busy.current = false;
    if (again.current) {
      again.current = false;
      load();
    }
  }, [id]);
  useEffect(() => void load(), [load, running]);
  useEffect(() => {
    if (!running) return;
    const timer = window.setInterval(load, 2_500);
    return () => window.clearInterval(timer);
  }, [running, load]);
  const soon = useRef<number>(undefined);
  useEvents((e) => {
    if (e.type !== "agent" || (e.data as { task?: string } | undefined)?.task !== id) return;
    window.clearTimeout(soon.current);
    soon.current = window.setTimeout(load, 300);
  });
  return steps;
}

// column has the margins of the panel it is in, for what it says to be in line with the rest.
const column = "mx-auto w-full max-w-app-text px-5 phone:px-4 [[data-wide]_&]:px-8 " + splitText;
const quietButton = "flex min-h-7 cursor-pointer items-center rounded-app-badge text-app-mut text-app-sm hover:bg-app-hov hover:text-app-fg phone:min-h-app-touch";

// TaskSession is what the agents of a task did and said, round by round, and the box to talk to its agent: while it
// runs, what the user says reaches it without stopping it; once it ended, it goes on with it.
// With quiet the box is left to who shows it.
export default function TaskSession({ task, quiet }: { task: TaskView; quiet?: boolean }) {
  const running = task.state === "running" || task.state === "stopping";
  const steps = useLog(task.id, running);
  const { data: said } = useData<TaskMessage[]>(`/tasks/${task.id}/messages`);
  const [sent, setSent] = useState<{ text: string; rounds: number }[]>([]);
  const [count, setCount] = useState(page);
  const rounds = task.rounds?.length || 0;
  // What the user said shows as sent until kamar has it: in the task's messages, or as the round it started.
  useEffect(() => setSent((s) => s.filter((x) => x.rounds === rounds && !(said || []).some((m) => m.text === x.text))), [said, rounds]);
  const all = useMemo(() => {
    // What the agent has read stays until the log has it.
    const waiting = steps ? unlogged(said || [], steps, task.started) : (said || []).filter((m) => !m.delivered);
    const pending = [
      ...waiting.filter((m) => m.sender !== "kamar").map((m) => ({ text: m.text, queued: m.delivered ? undefined : running ? ("way" as const) : ("late" as const) })),
      ...sent.map((x) => ({ text: x.text })),
    ];
    return taskMessages(task, steps || [], { running, pending, told: waiting.filter((m) => m.sender === "kamar").map((m) => m.text) });
  }, [task, steps, running, said, sent]);
  const byNumber = useMemo(() => new Map((task.rounds || []).map((r) => [r.number, r])), [task.rounds]);

  // The thread follows its end while the user is there, and stays where it is while they read above.
  const box = useRef<HTMLDivElement>(null);
  const atEnd = useRef(true);
  // What comes takes nothing off the top while the user reads above: what they read would go up with it.
  const from = useRef(0);
  const first = Math.max(0, all.length - count);
  from.current = atEnd.current ? first : Math.min(from.current, first);
  const messages = all.slice(from.current);
  // under is how much there was from what the user saw to the end, for the older ones to come over it.
  const under = useRef<number>(undefined);
  useLayoutEffect(() => {
    const el = box.current;
    if (el && under.current !== undefined) el.scrollTop = el.scrollHeight - under.current;
    else if (el && atEnd.current) el.scrollTop = el.scrollHeight;
    under.current = undefined;
  }, [all, count]);
  const older = () => {
    if (box.current) under.current = box.current.scrollHeight - box.current.scrollTop;
    atEnd.current = false;
    setCount((n) => n + page);
  };

  async function say(text: string) {
    setSent((s) => [...s, { text, rounds }]);
    atEnd.current = true;
    const took = await act(() => (running ? api(`/tasks/${task.id}/say`, { text }) : api(`/tasks/${task.id}/answer`, { answer: text })), {
      change: running ? undefined : onTasks([task.id], (x) => ({ ...x, state: "queued" })),
      says: running ? undefined : t("tc.goingOn"),
    });
    if (!took) setSent((s) => s.filter((x) => x.text !== text));
    return took;
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col text-app text-app-fg">
      <div
        // In the middle of a page, the bar of the scroll has as much room at both sides: what is said is under its title.
        className="min-h-0 flex-1 overflow-y-auto @min-[1110px]:[scrollbar-gutter:stable_both-edges] [[data-split]_&]:[scrollbar-gutter:auto]"
        onScroll={(e) => {
          const el = e.currentTarget;
          atEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 60;
        }}
        ref={box}
      >
        <div className={cn(column, "flex flex-col gap-3 pt-1 pb-5")} data-session="">
          {from.current > 0 && (
            <button className={cn(quietButton, "self-center px-2", focus)} onClick={older} type="button">
              {t("common.more")}
            </button>
          )}
          {messages.map((m, i) => (
            <Message key={m.id ?? from.current + i} message={m} round={byNumber.get(noteOf(m)?.round ?? -1)} />
          ))}
          {steps?.length === 0 && !running && rounds === 0 && <p className="text-center text-app-mut">{t("task.noSession")}</p>}
        </div>
      </div>
      <div className="shrink-0 border-app-line border-t py-3" hidden={quiet}>
        <div className={column}>
          {running || task.can_go_on ? (
            <SayBox onSay={say} placeholder={running ? t("tc.sayRunning") : t("tc.sayGoOn")} storeKey={"kamar.say." + task.id} />
          ) : (
            <p className="text-center text-app-mut">{task.state === "backlog" ? t("tc.notStarted") : task.state === "queued" ? t("tc.queued") : t("tc.ended")}</p>
          )}
        </div>
      </div>
    </div>
  );
}

// SayBox is where the user writes to the agent. What they have not sent stays on the device, and what kamar did not
// take comes back to the box.
function SayBox({ onSay, placeholder, storeKey }: { onSay: (text: string) => Promise<boolean>; placeholder: string; storeKey: string }) {
  const [text, setText] = useState(() => sessionStorage.getItem(storeKey) || "");
  const write = (to: string) => {
    setText(to);
    sessionStorage.setItem(storeKey, to);
  };
  async function send() {
    const body = text.trim();
    if (!body) return;
    write("");
    if (!(await onSay(body))) write(body);
  }
  return (
    <div className="flex items-end gap-2">
      <textarea
        aria-label={placeholder}
        className={cn(field, "field-sizing-content max-h-48 min-h-8 min-w-0 flex-1 py-1.25 phone:min-h-app-touch phone:py-2.25")}
        onChange={(e) => write(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing) return;
          e.preventDefault();
          send();
        }}
        placeholder={placeholder}
        rows={1}
        value={text}
      />
      <button aria-label={t("ask.send")} className={cn(mainButton, focus)} disabled={!text.trim()} onClick={send} type="button">
        <CornerDownLeft />
      </button>
    </div>
  );
}

const Message = memo(function Message({ message: m, round }: { message: ThreadMessageLike; round?: Round }) {
  if (m.role === "system") return <Note message={m} round={round} />;
  if (m.role === "user") {
    const queued = m.metadata?.custom?.queued;
    return (
      <div className={cn("flex max-w-[85%] flex-col items-end gap-1 self-end", m.metadata?.isOptimistic && "opacity-64")}>
        <div className="rounded-app-main bg-app-gray-soft px-3.25 py-2">
          <Markdown className={cn(prose, "text-app-fg")} text={m.content.map((p) => (p.type === "text" ? p.text : "")).join("\n")} />
        </div>
        {queued ? <span className="text-app-mut text-app-sm">{queued === "way" ? t("tc.onItsWay") : t("tc.late")}</span> : <Time of={m.createdAt} />}
      </div>
    );
  }
  const turn = turnOf(m);
  // A turn with nothing to show, as a reviewer's that only hands its verdict in, has no time either.
  if (!turn?.error && !m.content.some((p) => p.type !== "text" || p.text.trim())) return null;
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      {m.content.map((p, i) => (
        <PartOf key={i} part={p} running={m.status?.type === "running"} seconds={p.type === "tool-call" ? turn?.took[p.toolCallId] : turn?.thought[i]} />
      ))}
      <Time of={m.createdAt} />
      {turn?.error && <p className="wrap-anywhere text-app-red">{turn.error}</p>}
    </div>
  );
});

// Time is when a message was said or a turn started, in the logs that keep it.
function Time({ of }: { of?: Date }) {
  if (!of) return null;
  return (
    <time className="text-app-mut text-app-sm tabular-nums" dateTime={of.toISOString()}>
      {at(of.toISOString())}
    </time>
  );
}

// PartOf is a part of a turn; seconds is how long the agent thought before it, or its tool took.
function PartOf({ part: p, running, seconds }: { part: Part; running: boolean; seconds?: number }) {
  if (p.type === "text") return <Markdown className={prose} text={p.text} />;
  if (p.type === "reasoning")
    return (
      <Fold head={<span className="text-app-mut">{seconds ? t("session.thought", { n: seconds }) : t("session.thoughtShort")}</span>}>
        <Markdown className={cn(prose, "text-app-mut")} text={p.text} />
      </Fold>
    );
  return <Tool call={p} running={running} seconds={seconds} />;
}

function Fold({ head, children, open = false }: { head: React.ReactNode; children?: React.ReactNode; open?: boolean }) {
  return (
    <details className="group min-w-0" open={open}>
      <summary
        className={cn(
          "-mx-1.5 flex min-h-7 cursor-pointer list-none items-center gap-2 rounded-app-badge px-1.5 py-0.75 hover:bg-app-hov phone:min-h-app-touch [&::-webkit-details-marker]:hidden",
          focus,
        )}
      >
        <ChevronRight className="size-3.5 shrink-0 text-app-mut transition-transform group-open:rotate-90 motion-reduce:transition-none" />
        {head}
      </summary>
      <div className="mt-1 mb-1.5 ms-5.5 flex min-w-0 flex-col gap-2">{children}</div>
    </details>
  );
}

const icons: Record<ToolKind, LucideIcon> = {
  command: SquareTerminal,
  read: FileText,
  edit: Pencil,
  search: Search,
  web: Globe,
  agent: Bot,
  kamar: Plug,
  mcp: Plug,
  other: Wrench,
};

const output = "max-h-96 overflow-auto rounded-app-row bg-app-soft px-3 py-2 font-mono text-app-fg2 text-app-sm leading-normal whitespace-pre-wrap wrap-anywhere";

// Tool is a call to a tool, folded to its name and what it is about, open to its input and its result.
function Tool({ call, running, seconds = 0 }: { call: Extract<Part, { type: "tool-call" }>; running: boolean; seconds?: number }) {
  const { toolName: name, result, isError } = call;
  const args = call.args || {};
  const done = result !== undefined;
  const text = typeof result === "string" ? result : done ? JSON.stringify(result, null, 2) : "";
  const mcp = mcpName(name);
  if (name === askTool)
    return questionsOf(args).map((q) => (
      <p className="rounded-app-card border border-app-line px-3 py-2 wrap-anywhere" key={q.question}>
        {q.question}
      </p>
    ));
  const ref = mcp?.kamar ? kamarRef(mcp.tool, args, result) : {};
  const to = ref.task ? "/tasks/" + ref.task : ref.pull;
  const Icon = icons[toolKind(name)];
  const diff = diffOf(name, args);
  return (
    <Fold
      head={
        <>
          <Icon className="size-3.5 shrink-0 text-app-mut" />
          <span className="max-w-[60%] shrink-0 truncate font-medium">
            {mcp ? mcp.server + " · " + mcp.tool : name === "Task" || name === "Agent" ? t("session.subagent") : name}
          </span>
          <span className="min-w-0 flex-1 truncate text-app-mut">{toolSubject(name, args)}</span>
          {diff && (
            <span className="shrink-0 text-app-sm tabular-nums">
              <span className="text-app-green">+{diff.filter((l) => l.sign === "+").length}</span>{" "}
              <span className="text-app-red">−{diff.filter((l) => l.sign === "-").length}</span>
            </span>
          )}
          {seconds >= 1 && <span className="shrink-0 text-app-mut text-app-sm tabular-nums">{took(seconds)}</span>}
          {isError ? (
            <X className="size-3.5 shrink-0 text-app-red" />
          ) : done ? (
            <Check className="size-3.5 shrink-0 text-app-mut" />
          ) : (
            running && <span className="size-1.5 shrink-0 animate-status-pulse rounded-full bg-app-on motion-reduce:animate-none" />
          )}
        </>
      }
      open={!!isError}
    >
      {to && (
        <a className={cn("self-start underline decoration-app-line2 underline-offset-3", focus)} {...link(to)}>
          {t("session.open")}
        </a>
      )}
      {diff ? (
        <pre className={output}>
          {diff.slice(0, 400).map((l, i) => (
            <div className={l.sign === "+" ? "text-app-green" : "text-app-red"} key={i}>
              {l.sign} {l.text}
            </div>
          ))}
        </pre>
      ) : (
        Object.keys(args).length > 0 && <pre className={output}>{typeof args.command === "string" ? args.command : JSON.stringify(args, null, 2)}</pre>
      )}
      {text && (!diff || isError) && <pre className={cn(output, isError && "text-app-red")}>{text}</pre>}
    </Fold>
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
function Note({ message, round }: { message: ThreadMessageLike; round?: Round }) {
  const note = noteOf(message);
  if (!note) return null;
  switch (note.kind) {
    case "round":
      return (
        <Divider strong>
          <b className="font-medium text-app-fg">{t("task.round", { n: note.round })}</b> · {t(ends[note.end])}
        </Divider>
      );
    case "step":
      return (
        <Divider>
          {note.step === "review"
            ? t("tc.reviewer", { n: note.round })
            : note.step === "confirm"
              ? t("tc.confirm", { n: note.round })
              : note.step === "notes"
                ? t("tc.notes")
                : note.step === "learn"
                  ? t("tc.learn")
                  : note.step}
        </Divider>
      );
    case "asked":
      return round?.agent_asked ? <Said text={round.agent_asked} who={t("tc.asks")} /> : null;
    case "kamar":
      return <Said text={note.text} who={t(note.start ? "tc.kamarGoesOn" : "tc.kamarTells")} />;
    case "checks":
      return round?.gates?.length ? <Checks gates={round.gates} /> : null;
    case "verdict":
      return round?.review ? <Verdict review={round.review} /> : null;
  }
}

function Divider({ strong, children }: { strong?: boolean; children: React.ReactNode }) {
  return (
    <div
      className={cn(
        "flex items-center gap-3 text-app-mut text-app-sm before:h-px before:flex-1 before:bg-app-line after:h-px after:flex-1 after:bg-app-line",
        strong && "mt-4 first:mt-0",
      )}
    >
      <span className="min-w-0 text-center wrap-anywhere">{children}</span>
    </div>
  );
}

function Said({ who, text }: { who: string; text: string }) {
  return (
    <div className="rounded-app-card bg-app-soft px-3.5 py-3">
      <p className="mb-1 font-medium">{who}</p>
      <Markdown className={prose} text={text} />
    </div>
  );
}

const box = "rounded-app-main border border-app-line bg-app-card shadow-app";

function Checks({ gates }: { gates: NonNullable<Round["gates"]> }) {
  return (
    <div className={cn(box, "px-3 py-1")} data-session-checks="">
      {gates.map((g) => {
        const head = (
          <>
            {g.skipped ? (
              <CircleMinus className="size-3.5 shrink-0 text-app-mut" />
            ) : g.passed ? (
              <CircleCheck className="size-3.5 shrink-0 text-app-green" />
            ) : (
              <CircleX className="size-3.5 shrink-0 text-app-red" />
            )}
            <span className="min-w-0 flex-1 wrap-anywhere">
              <span className="font-medium">{g.name}</span>
              {g.skipped && <span className="block text-app-mut text-app-sm">{t("repo.gateSkipped", { paths: (g.paths || []).join(", ") })}</span>}
            </span>
            {!g.skipped && <span className="shrink-0 text-app-mut text-app-sm">{g.passed ? t("tc.passed") : g.timed_out ? t("tc.timedOut") : t("tc.failed")}</span>}
          </>
        );
        return g.output ? (
          <Fold head={head} key={g.name}>
            <pre className={output}>{g.output}</pre>
          </Fold>
        ) : (
          <div className="flex min-h-7 items-center gap-2 py-0.75 ps-5.5" key={g.name}>
            {head}
          </div>
        );
      })}
    </div>
  );
}

function Verdict({ review: r }: { review: NonNullable<Round["review"]> }) {
  return (
    <div className={cn(box, "px-3.5 py-3")} data-session-verdict="">
      <p className="flex items-center gap-2 font-medium">
        {r.problem ? (
          <X className="size-4 shrink-0 text-app-red" />
        ) : r.approved ? (
          <ShieldCheck className="size-4 shrink-0 text-app-green" />
        ) : (
          <Undo2 className="size-4 shrink-0 text-app-amber" />
        )}
        {t(r.problem ? "tc.noVerdict" : r.approved ? "tc.approved" : "tc.changes")}
      </p>
      {r.problem && <p className="mt-1.5 text-app-fg2">{whyText(r.problem)}</p>}
      {r.since && <p className="mt-0.5 text-app-mut text-app-sm">{sinceText(r)}</p>}
      {r.summary && <Markdown className={cn(prose, "mt-1.5")} text={r.summary} />}
      {!!r.findings?.length && (
        <ul aria-label={countText(r.findings)} className="mt-2.5 flex flex-col gap-2">
          {r.findings.map((f, i) => (
            <li className="flex items-start gap-2.25" key={i}>
              <span className={severityChip(f.severity)}>{severitySays(f.severity)}</span>
              <div className="min-w-0 flex-1 wrap-anywhere text-app-fg2">
                {f.problem}
                {f.file && <p className="mt-0.5 break-all font-mono text-app-mut text-app-sm">{f.file + (f.line ? ":" + f.line : "")}</p>}
                {f.unconfirmed && <p className="text-app-mut text-app-sm">{unconfirmed(f)}</p>}
              </div>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
