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
  SquareTerminal,
  Wrench,
  X,
  type LucideIcon,
} from "lucide-react";
import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { countText, unconfirmed } from "~/components/work/Findings";
import { Markdown } from "~/components/work/Markdown";
import { Tag } from "~/components/work/Status";
import { Button } from "~/components/ui/button";
import { act, onTasks } from "~/data/act";
import { api, useData, useEvents } from "~/data/api";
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
} from "~/work/chat";
import { at, took } from "~/work/format";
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

// useLog follows what the agents of a task did: what came since it read last, when kamar says the agent did something
// and, while the task runs, every few seconds.
function useLog(id: string, running: boolean): LogStep[] | undefined {
  const [steps, setSteps] = useState<LogStep[]>();
  const read = useRef<LogStep[]>([]);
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
      const r = await api<{ steps: (LogStep & { from: number })[] }>(`/tasks/${id}/log?events=1${after}`);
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

// TaskSession is what the agents of a task did and said, round by round, and the box to talk to its agent: while it
// runs, what the user says reaches it without stopping it; once it ended, it goes on with it.
export default function TaskSession({ task }: { task: TaskView }) {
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
  const messages = all.slice(-count);
  const byNumber = useMemo(() => new Map((task.rounds || []).map((r) => [r.number, r])), [task.rounds]);

  // The thread follows its end while the user is there, and stays where it is while they read above.
  const box = useRef<HTMLDivElement>(null);
  const atEnd = useRef(true);
  useLayoutEffect(() => {
    if (box.current && atEnd.current) box.current.scrollTop = box.current.scrollHeight;
  }, [all]);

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
    <div className="flex min-h-0 flex-1 flex-col">
      <div
        className="min-h-0 flex-1 overflow-y-auto"
        onScroll={(e) => {
          const el = e.currentTarget;
          atEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 60;
        }}
        ref={box}
      >
        <div className="mx-auto flex max-w-3xl flex-col gap-3 px-4 py-5">
          {all.length > count && (
            <Button className="self-center" onClick={() => setCount((n) => n + page)} size="sm" variant="ghost-muted">
              {t("common.more")}
            </Button>
          )}
          {messages.map((m, i) => (
            <Message key={m.id ?? i} message={m} round={byNumber.get(noteOf(m)?.round ?? -1)} />
          ))}
          {steps?.length === 0 && !running && rounds === 0 && <p className="text-center text-muted-foreground text-sm">{t("task.noSession")}</p>}
        </div>
      </div>
      <div className="shrink-0 border-t px-4 py-3">
        <div className="mx-auto max-w-3xl">
          {running || task.can_go_on ? (
            <SayBox onSay={say} placeholder={running ? t("tc.sayRunning") : t("tc.sayGoOn")} storeKey={"kamar.say." + task.id} />
          ) : (
            <p className="text-center text-muted-foreground text-sm">{task.state === "backlog" ? t("tc.notStarted") : task.state === "queued" ? t("tc.queued") : t("tc.ended")}</p>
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
    <div className="flex items-end gap-2 rounded-xl border border-input bg-popover p-1.5 ps-3 focus-within:border-ring dark:bg-input/32">
      <textarea
        aria-label={placeholder}
        className="field-sizing-content max-h-48 min-h-8 flex-1 resize-none bg-transparent py-1.5 text-sm outline-none placeholder:text-muted-foreground"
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
      <Button aria-label={t("ask.send")} disabled={!text.trim()} onClick={send} size="icon">
        <CornerDownLeft />
      </Button>
    </div>
  );
}

const Message = memo(function Message({ message: m, round }: { message: ThreadMessageLike; round?: Round }) {
  if (m.role === "system") return <Note message={m} round={round} />;
  if (m.role === "user") {
    const queued = m.metadata?.custom?.queued;
    return (
      <div className={cn("flex max-w-[85%] flex-col items-end gap-1 self-end", m.metadata?.isOptimistic && "opacity-64")}>
        <div className="rounded-2xl bg-accent px-3.5 py-2">
          <Markdown text={m.content.map((p) => (p.type === "text" ? p.text : "")).join("\n")} />
        </div>
        {queued ? <span className="text-muted-foreground text-xs">{queued === "way" ? t("tc.onItsWay") : t("tc.late")}</span> : <Time of={m.createdAt} />}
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
      {turn?.error && <p className="text-destructive-foreground text-sm">{turn.error}</p>}
    </div>
  );
});

// Time is when a message was said or a turn started, in the logs that keep it.
function Time({ of }: { of?: Date }) {
  if (!of) return null;
  return (
    <time className="text-muted-foreground text-xs tabular-nums" dateTime={of.toISOString()}>
      {at(of.toISOString())}
    </time>
  );
}

// PartOf is a part of a turn; seconds is how long the agent thought before it, or its tool took.
function PartOf({ part: p, running, seconds }: { part: Part; running: boolean; seconds?: number }) {
  if (p.type === "text") return <Markdown text={p.text} />;
  if (p.type === "reasoning")
    return (
      <Fold head={<span className="text-muted-foreground">{seconds ? t("chat.thought", { time: took(seconds) }) : t("chat.thoughtShort")}</span>}>
        <Markdown className="text-muted-foreground" text={p.text} />
      </Fold>
    );
  return <Tool call={p} running={running} seconds={seconds} />;
}

function Fold({ head, children, open = false }: { head: React.ReactNode; children?: React.ReactNode; open?: boolean }) {
  return (
    <details className="group min-w-0 rounded-lg text-sm" open={open}>
      <summary className="flex cursor-pointer list-none items-center gap-2 rounded-md px-1.5 py-1 hover:bg-accent/60 [&::-webkit-details-marker]:hidden">
        <ChevronRight className="size-3.5 shrink-0 text-muted-foreground transition-transform group-open:rotate-90" />
        {head}
      </summary>
      <div className="mt-1 ms-5 flex min-w-0 flex-col gap-2">{children}</div>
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

const output = "max-h-96 overflow-auto rounded-lg bg-muted px-3 py-2 font-mono text-xs leading-normal whitespace-pre-wrap wrap-anywhere";

// Tool is a call to a tool, folded to its name and what it is about, open to its input and its result.
function Tool({ call, running, seconds = 0 }: { call: Extract<Part, { type: "tool-call" }>; running: boolean; seconds?: number }) {
  const { toolName: name, result, isError } = call;
  const args = call.args || {};
  const done = result !== undefined;
  const text = typeof result === "string" ? result : done ? JSON.stringify(result, null, 2) : "";
  const mcp = mcpName(name);
  if (name === askTool)
    return questionsOf(args).map((q) => (
      <p className="rounded-lg border px-3 py-2 text-sm" key={q.question}>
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
          <Icon className="size-3.5 shrink-0 text-muted-foreground" />
          <span className="shrink-0 font-medium">{mcp ? mcp.server + " · " + mcp.tool : name === "Task" || name === "Agent" ? t("chat.subagent") : name}</span>
          <span className="min-w-0 flex-1 truncate text-muted-foreground">{toolSubject(name, args)}</span>
          {diff && (
            <span className="shrink-0 text-xs tabular-nums">
              <span className="text-success-foreground">+{diff.filter((l) => l.sign === "+").length}</span>{" "}
              <span className="text-destructive-foreground">−{diff.filter((l) => l.sign === "-").length}</span>
            </span>
          )}
          {seconds >= 1 && <span className="shrink-0 text-muted-foreground text-xs tabular-nums">{took(seconds)}</span>}
          {isError ? (
            <X className="size-3.5 shrink-0 text-destructive-foreground" />
          ) : done ? (
            <Check className="size-3.5 shrink-0 text-success-foreground" />
          ) : (
            running && <span className="size-1.5 shrink-0 animate-status-pulse rounded-full bg-warning" />
          )}
        </>
      }
      open={!!isError}
    >
      {to && (
        <a className="text-sm underline underline-offset-3" {...link(to)}>
          {t("chat.open")}
        </a>
      )}
      {diff ? (
        <pre className={output}>
          {diff.slice(0, 400).map((l, i) => (
            <div className={l.sign === "+" ? "text-success-foreground" : "text-destructive-foreground"} key={i}>
              {l.sign} {l.text}
            </div>
          ))}
        </pre>
      ) : (
        Object.keys(args).length > 0 && <pre className={output}>{typeof args.command === "string" ? args.command : JSON.stringify(args, null, 2)}</pre>
      )}
      {text && (!diff || isError) && <pre className={cn(output, isError && "text-destructive-foreground")}>{text}</pre>}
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
          <b className="font-medium text-foreground">{t("task.round", { n: note.round })}</b> · {t(ends[note.end])}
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
      return <Said text={note.text} who={t("tc.kamarTells")} />;
    case "checks":
      return round?.gates?.length ? <Checks gates={round.gates} /> : null;
    case "verdict":
      return round?.review ? <Verdict review={round.review} /> : null;
  }
}

function Divider({ strong, children }: { strong?: boolean; children: React.ReactNode }) {
  return (
    <div
      className={cn("flex items-center gap-3 text-muted-foreground text-xs before:h-px before:flex-1 before:bg-border after:h-px after:flex-1 after:bg-border", strong && "mt-4")}
    >
      <span>{children}</span>
    </div>
  );
}

function Said({ who, text }: { who: string; text: string }) {
  return (
    <div className="rounded-xl bg-muted px-4 py-3">
      <p className="mb-1 font-medium text-sm">{who}</p>
      <Markdown text={text} />
    </div>
  );
}

function Checks({ gates }: { gates: NonNullable<Round["gates"]> }) {
  return (
    <div className="rounded-xl border px-2 py-1.5">
      {gates.map((g) => {
        const head = (
          <>
            {g.skipped ? (
              <CircleMinus className="size-3.5 shrink-0 text-muted-foreground" />
            ) : g.passed ? (
              <CircleCheck className="size-3.5 shrink-0 text-success-foreground" />
            ) : (
              <CircleX className="size-3.5 shrink-0 text-destructive-foreground" />
            )}
            <span className="font-mono text-xs">{g.name}</span>
            <span className="min-w-0 text-muted-foreground text-xs">
              {g.skipped ? t("repo.gateSkipped", { paths: (g.paths || []).join(", ") }) : g.passed ? t("tc.passed") : g.timed_out ? t("tc.timedOut") : t("tc.failed")}
            </span>
          </>
        );
        return g.output ? (
          <Fold head={head} key={g.name}>
            <pre className={output}>{g.output}</pre>
          </Fold>
        ) : (
          <div className="flex items-center gap-2 px-1.5 py-1 ps-7 text-sm" key={g.name}>
            {head}
          </div>
        );
      })}
    </div>
  );
}

function Verdict({ review: r }: { review: NonNullable<Round["review"]> }) {
  return (
    <div className="rounded-xl border px-4 py-3 text-sm">
      <p className="flex items-center gap-2 font-medium">
        {r.approved ? <CircleCheck className="size-4 text-success-foreground" /> : <CircleX className="size-4 text-warning-foreground" />}
        {r.approved ? t("tc.approved") : t("tc.changes")}
      </p>
      {r.summary && <Markdown className="mt-2" text={r.summary} />}
      {!!r.findings?.length && (
        <ul className="mt-2 flex flex-col gap-1.5" aria-label={countText(r.findings)}>
          {r.findings.map((f, i) => (
            <li className="wrap-anywhere" key={i}>
              <Tag color={f.severity === "blocker" ? "red" : f.severity === "major" ? "orange" : undefined}>{t(("severity." + f.severity) as Key)}</Tag> {f.problem}
              {f.file && <span className="font-mono text-muted-foreground text-xs"> · {f.file}</span>}
              {f.unconfirmed && <div className="text-muted-foreground text-xs">{unconfirmed(f)}</div>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
