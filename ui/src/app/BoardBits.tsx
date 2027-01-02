import {
  BookOpen,
  Bot,
  CalendarDays,
  CircleCheck,
  CircleX,
  Clock as ClockIcon,
  Cog,
  Eye,
  FilePenLine,
  FlaskConical,
  GitPullRequestDraft,
  Globe,
  Hourglass,
  Image as ImageIcon,
  ListChecks,
  ListTree,
  LoaderCircle,
  Pencil,
  Search,
  ShieldCheck,
  Terminal,
  UserRound,
  Zap,
  type LucideIcon,
} from "lucide-react";
import type { ReactNode } from "react";
import { PlaceIcon, placeName } from "~/components/work/MachinePicker";
import { useTick } from "~/lib/useTick";
import {
  asks,
  goesIn,
  type After,
  type BoardCard,
  type BoardEnded,
  type BoardIdea,
  type BoardIssue,
  type BoardPull,
  type BoardWait,
  type BoardWork,
  type Placed,
} from "~/data/board";
import { locale, t, tn, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import type { Part } from "~/data/work";
import { useAgentParts } from "~/work/agents";
import { plain as unmarked } from "~/work/fold";
import { ago as agoText, at, clock, took } from "~/work/format";
import { behind } from "./boardActions";
import { rowOf } from "./short";
import { SourceMark, sourceOf } from "./SourceMark";
import { StateIcon, type Standing } from "./StateIcon";
import { goesInOf } from "./workActions";

// The small things a card says, the same in the columns and in the list.

const bit = "inline-flex shrink-0 items-center gap-1 whitespace-nowrap [&_svg]:size-3 [&_svg]:shrink-0";

export const phases = ["setup", "work", "gates", "try", "review"] as const;
export type Phase = (typeof phases)[number];

// standingOf is the icon of a card.
export function standingOf(p: Placed): Standing {
  switch (p.column) {
    case "ideas":
      return { state: "idea", place: "ideas" };
    case "issues":
      return { state: "issue", place: "issues" };
    case "working":
      return p.card.state === "queued" ? { state: "queued", place: "running" } : { state: "running", place: "running", phase: p.card.phase || "setup" };
    case "waiting":
      if (p.card.kind === "pull") return { state: p.card.task ? "review" : "other", place: "waiting" };
      if (p.card.missing?.failed) return { state: "failed", place: "waiting" };
      return { state: p.card.kind === "secret" ? "key" : "asks", place: "waiting" };
    case "ended":
      return { state: p.card.kind === "closed" ? "failed" : p.card.kind, place: "done" };
  }
}

// titleOf is what a card says: a question, or a key that is missing, before the task it is of.
export function titleOf(p: Placed): string {
  if (p.column !== "waiting") return unmarked(p.card.title);
  if (p.card.kind === "question") return unmarked(p.card.question || p.card.title);
  return p.card.kind === "secret" ? t("board.secret", { name: p.card.secret || "" }) : unmarked(p.card.title);
}

// Ref is the reference of an issue, never cut, with the mark of where it lives. On the board one of kamar's own goes bare:
// it is already in kamar. In a row they all go plain, one under the other.
export function Ref({ card, bare, plain }: { card: Pick<BoardCard, "issue" | "issue_kind">; bare?: boolean; plain?: boolean }) {
  if (!card.issue) return null;
  const [, github] = /#(\d+)$/.exec(card.issue) || [];
  const source = sourceOf(card.issue, card.issue_kind);
  return (
    <span className={cn(bit, "gap-1.5 tabular-nums")} data-ref={source}>
      {!plain && !(bare && source === "kamar") && <SourceMark kind={source} />}
      {github ? "#" + github : card.issue}
    </span>
  );
}

// pullOf is the number of the pull request of a card.
export function pullOf({ column, card }: Placed): string {
  if (column === "ended") return card.pull?.split("#")[1] ?? "";
  return column === "waiting" && card.pull ? String(card.pull.number) : "";
}

// Gist is what a card is about, in the lines it has room for.
export function Gist({ children, className }: { children?: string; className?: string }) {
  if (!children) return null;
  return (
    <p className={cn("line-clamp-2 wrap-anywhere text-app-md text-app-mut", className)} data-gist="">
      {children}
    </p>
  );
}

// gistOf is what a card says under its title: of one that did not work out, why, in the words of the inbox.
export const gistOf = (p: Placed): string | undefined => failedFor(p) || p.card.gist;

const failedFor = ({ column, card }: Placed) => (column === "ended" && card.kind === "failed" && rowOf(card)) || undefined;

// goesOf is why a pull request waits for nobody: it goes in on its own, or after another.
export function goesOf(placed: Placed): string {
  if (placed.column !== "waiting" || placed.card.kind !== "pull" || !placed.card.pull) return "";
  const { pull } = placed.card;
  return pull.waits_turn ? goesInOf(pull) : pull.auto ? t("prs.waits") : "";
}

export const placeOf = (machine?: string) => (machine === "server" ? "" : machine || "");

// whole is where an icon stays and the words after it are there whole or out of sight, in a second line, but never cut.
export const whole = "flex h-4.5 flex-1 flex-wrap overflow-hidden whitespace-nowrap *:flex *:h-full *:items-center phone:h-5";

// MachineOf is a computer: with its name in a row, and in a card if all of it fits.
export function MachineOf({ machine, always }: { machine?: string; always?: boolean }) {
  if (!machine) return null;
  const name = placeName(placeOf(machine));
  const icon = <PlaceIcon machine={placeOf(machine)} size={12} />;
  return always ? (
    <span className={cn(bit, "min-w-0 shrink")} title={t("board.runsOn", { name })}>
      {icon}
      <span className="min-w-0 truncate">{name}</span>
    </span>
  ) : (
    <span className={cn(whole, "min-w-3 gap-x-1")} title={t("board.runsOn", { name })}>
      <span>{icon}</span>
      <span>{name}</span>
    </span>
  );
}

const many = new Intl.NumberFormat(locale, { useGrouping: "always" });

// Lines are those of a change, and tinted where the change itself is what is read.
export function Lines({ added, taken, tinted }: { added: number; taken: number; tinted?: boolean }) {
  if (!added && !taken) return null;
  return (
    <span className={cn(bit, "tabular-nums")} title={t("board.lines")}>
      <span className={tinted ? "text-app-green" : undefined}>+{many.format(added)}</span>
      <span className={tinted ? "text-app-red" : undefined}>−{many.format(taken)}</span>
    </span>
  );
}

// Clock is how long something runs, second by second, and only it is drawn again.
export function Clock({ since }: { since?: string }) {
  useTick(!!since);
  return since ? <span className="shrink-0 tabular-nums">{clock(since)}</span> : null;
}

const heights = ["h-1", "h-1.75", "h-2.5"];
const ranks: Record<number, Key> = { 1: "own.priority.1", 2: "own.priority.2", 3: "own.priority.3", 4: "own.priority.4" };

export const rankOf = ({ priority = 0, priority_label }: Pick<BoardIssue, "priority" | "priority_label">) =>
  priority in ranks ? t(ranks[priority]) : priority_label || (priority ? String(priority) : "");

export function Risk({ level }: { level: NonNullable<BoardPull["risk"]> }) {
  const n = { low: 1, medium: 2, high: 3 }[level];
  const color = level === "high" ? "bg-app-red" : "bg-app-fg2";
  return (
    <span aria-label={t(`board.risk.${level}`)} className="inline-flex h-2.75 shrink-0 items-end gap-0.5" data-risk={level} role="img" title={t(`board.risk.${level}`)}>
      {heights.map((h, i) => (
        <i className={cn("w-0.75 rounded-[1px]", h, i < n ? color : "bg-app-track")} key={h} />
      ))}
    </span>
  );
}

// Label is a label by its name.
export function Label({ name, children }: { name: string; children?: ReactNode }) {
  return (
    <span className="inline-flex min-w-0 max-w-full items-center gap-1 rounded-app-badge border border-app-line px-1.5 text-app-mut text-app-sm" data-label={name}>
      <span className="min-w-0 truncate">{name}</span>
      {children}
    </span>
  );
}

const origins = { app: Pencil, session: Terminal };

// From is where an idea came from.
export function From({ idea }: { idea: BoardIdea }) {
  const Icon = origins[idea.from] ?? Pencil;
  return (
    <span className={cn(bit, "min-w-0 shrink")}>
      <Icon />
      <span className="min-w-0 truncate">{t(`own.from.${idea.from}`)}</span>
    </span>
  );
}

export function Files({ n }: { n?: number }) {
  if (!n) return null;
  return (
    <span aria-label={tn("own.filesOn", n)} className={cn(bit, "tabular-nums")} role="img" title={tn("own.filesOn", n)}>
      <ImageIcon />
      {n}
    </span>
  );
}

// Undefined says that nobody has defined an issue of kamar's own yet.
export const isUndefined = (issue: BoardIssue) => issue.kind === "kamar" && !issue.task && !issue.defined;

export function Undefined({ issue }: { issue: BoardIssue }) {
  return isUndefined(issue) ? <span className={bit}>{t("own.undefined")}</span> : null;
}

// Priorities are Linear's: from 1, urgent, to 4, low.
export function Priority({ issue }: { issue: Pick<BoardIssue, "priority" | "priority_label"> }) {
  if (!issue.priority) return null;
  const n = issue.priority <= 2 ? 3 : issue.priority === 3 ? 2 : 1;
  const says = t("board.priority", { name: rankOf(issue) });
  return (
    <span aria-label={says} className="inline-flex h-2.75 shrink-0 items-end gap-0.5" role="img" title={says}>
      {heights.map((h, i) => (
        <i className={cn("w-0.75 rounded-[1px] bg-current", h, i >= n && "opacity-30")} key={h} />
      ))}
    </span>
  );
}

export function Rounds({ n }: { n?: number }) {
  if (!n) return null;
  return (
    <span className={bit} title={t("board.roundsHint")}>
      <ShieldCheck />
      {n === 1 ? t("board.firstTime") : t("board.rounds", { n })}
    </span>
  );
}

export function Alone({ issue }: { issue: BoardIssue }) {
  if (issue.starts !== "alone") return null;
  return (
    <span aria-label={t("board.alone")} className={bit} role="img" title={t("board.alone")}>
      <Zap />
    </span>
  );
}

// PullFacts are what a card says of a pull request to review: its risk, its rounds and who opened it, unless a work did.
export function PullFacts({ pull, task }: { pull: BoardPull; task?: string }) {
  return (
    <>
      {pull.risk && (
        <span className={cn(bit, "gap-1.5")} data-fact="risk">
          <Risk level={pull.risk} />
          <span aria-hidden="true" className="@max-[290px]:hidden">
            {t(`board.risk.${pull.risk}`)}
          </span>
        </span>
      )}
      {!!pull.rounds && <span>{tn("board.rounds", pull.rounds)}</span>}
      {!task && pull.author && (
        <Fact icon={UserRound} is="by">
          {t("board.by", { who: pull.author.split("@")[0] })}
        </Fact>
      )}
    </>
  );
}

// Fact is one thing a card says of itself, which is cut only when it has a line of its own.
function Fact({ icon: Icon, children, is }: { icon: LucideIcon; children: ReactNode; is: string }) {
  return (
    <span className={cn(bit, "min-w-0 max-w-full shrink")} data-fact={is}>
      <Icon />
      <span className="min-w-0 truncate">{children}</span>
    </span>
  );
}

// nameOf is what the user knows one of those by: never the id of a task.
const nameOf = ({ title, issue }: After) => (title && unmarked(title)) || issue || "";

// Behind is what an issue goes after.
export function Behind({ issue: { after, starts } }: { issue: BoardIssue }) {
  if (!after?.length && starts !== "after") return null;
  const [first] = after ?? [];
  const title = first && nameOf(first);
  return (
    <Fact icon={ClockIcon} is="after">
      {!title ? t("board.after") : after!.length > 1 ? t("board.behindMany", { n: after!.length, title }) : t("board.behindOne", { title })}
    </Fact>
  );
}

// FactsOf is what else there is to know of an issue, each only if it is so.
export function FactsOf({ issue }: { issue: BoardIssue }) {
  const { points, parts, part_of, behind: later, files, by, opened, starts } = issue;
  return (
    <>
      <Undefined issue={issue} />
      {!!points && (
        <Fact icon={ListChecks} is="points">
          {tn("board.points", points)}
        </Fact>
      )}
      {!!parts && (
        <Fact icon={ListTree} is="parts">
          {tn("board.parts", parts)}
        </Fact>
      )}
      {part_of && (
        <Fact icon={ListTree} is="part-of">
          {t("board.partOf", { title: nameOf(part_of) })}
        </Fact>
      )}
      {!!later && (
        <Fact icon={Hourglass} is="behind">
          {tn("board.waitFor", later)}
        </Fact>
      )}
      {!!files && (
        <Fact icon={ImageIcon} is="files">
          {tn("own.filesOn", files)}
        </Fact>
      )}
      {by && (
        <Fact icon={UserRound} is="by">
          {t("board.by", { who: by.split("@")[0] })}
        </Fact>
      )}
      {opened && (
        <Fact icon={CalendarDays} is="opened">
          {t("board.opened", { ago: agoText(opened) })}
        </Fact>
      )}
      {starts === "alone" && (
        <Fact icon={Zap} is="alone">
          {t("board.alone")}
        </Fact>
      )}
    </>
  );
}

// workedOf are what it took: its rounds, how long and how many files it changed. A round that did not work out was not the
// first time it did.
export const workedOf = ({ rounds, worked, files, kind }: BoardEnded) =>
  [
    rounds && (rounds === 1 && kind !== "failed" && kind !== "closed" ? t("board.firstTime") : tn("board.rounds", rounds)),
    worked && worked >= 30 && took(worked),
    files && tn("board.files", files),
  ].filter((x): x is string => !!x);

// hintOf is why a card is as it is. It goes on the whole card, since its link covers what is in it.
export function hintOf(p: Placed): string | undefined {
  if (p.column === "issues" && p.card.starts === "after") return t("board.afterTitle", { title: behind(p.card) });
  if (p.column === "waiting") return pullStands(p.card)?.more;
  return failedFor(p);
}

// Asks says that a work halfway waits for the user, who answers it in the inbox.
export function Asks({ wait }: { wait: BoardWait }) {
  if (!asks(wait)) return null;
  return (
    <span className="shrink-0 rounded-app-badge bg-app-blue-soft px-1.5 py-px font-medium text-app-blue text-app-sm" data-asks={wait.kind}>
      {t(wait.kind === "secret" ? "frame.state.key" : "frame.state.asks")}
    </span>
  );
}

// noneTakes is why no computer takes a task that any may run.
const noneTakes = (work: BoardWork) => (work.machine === "any" && anyWaits.find((w) => w === work.waits)) || undefined;

export function QueuedFor({ work, className }: { work: BoardWork; className?: string }) {
  const none = noneTakes(work);
  const waits = none ? (`board.queued.any.${none}` as const) : work.waits && waitsKnown.has(work.waits) ? (`board.queued.${work.waits}` as Key) : "board.queued.start";
  return <span className={cn("min-w-0", className)}>{t(waits, { name: placeName(placeOf(work.machine)) })}</span>;
}
const anyWaits = ["machine_off", "machine_updating", "machine_paused", "machine_no_room", "machine_repo"] as const;
const waitsKnown = new Set(["slot", "plan", "paused", "machine_off", "machine_updating", "machine_paused", "machine_no_room", "machine_repo"]);

const tools: Record<string, [LucideIcon, Key]> = {
  Read: [Eye, "board.tool.read"],
  NotebookRead: [Eye, "board.tool.read"],
  Edit: [FilePenLine, "board.tool.edit"],
  MultiEdit: [FilePenLine, "board.tool.edit"],
  NotebookEdit: [FilePenLine, "board.tool.edit"],
  Write: [FilePenLine, "board.tool.write"],
  Bash: [Terminal, "board.tool.run"],
  Grep: [Search, "board.tool.search"],
  Glob: [Search, "board.tool.search"],
  WebFetch: [Globe, "board.tool.web"],
  WebSearch: [Globe, "board.tool.web"],
  Skill: [BookOpen, "board.tool.read"],
  Task: [Bot, "board.tool.agent"],
  Agent: [Bot, "board.tool.agent"],
};
const phaseIcons: Record<Phase, LucideIcon> = { setup: LoaderCircle, work: Cog, gates: FlaskConical, try: Terminal, review: ShieldCheck };

const idleOf = (work: BoardWork) => (work.state === "stopping" ? t("board.stopping") : work.until ? t("board.planWait", { at: at(work.until) }) : "");

// phaseText is where a task is, in words.
export const phaseText = (work: BoardWork) => idleOf(work) || t(`board.doing.${work.phase || "setup"}`);

// useLast is the last tool the agent of a task used, from the events, or from the board until one comes; none while no agent
// works, as with the checks.
function useLast(work: BoardWork): Part | undefined {
  const parts = useAgentParts(work.task || "");
  return work.phase === "gates" ? undefined : (parts.findLast((p) => p.kind === "tool") ?? work.doing);
}

// LastTool is what its agent does, or why it does nothing, and else what the task is about where that is given.
export function LastTool({ work, className, children }: { work: BoardWork; className?: string; children?: ReactNode }) {
  return useLast(work) || idleOf(work) ? <Doing className={className} work={work} /> : children;
}

// Doing is what a task does now: the last tool its agent used, or else where it is.
export function Doing({ work, className }: { work: BoardWork; className?: string }) {
  const last = useLast(work);
  const phase = work.phase || "setup";
  const [Icon, verb] = (last?.tool && tools[last.tool]) || [last ? Cog : phaseIcons[phase], undefined];
  const says = verb ? t(verb) : (last?.tool ?? t(`board.doing.${phase}`));
  const idle = idleOf(work);
  return (
    <span className={cn("flex min-w-0 items-center overflow-hidden", className)} data-doing="">
      <span className="flex min-w-0 animate-app-up items-center gap-1.5 motion-reduce:animate-none" key={idle || says + (last?.detail || "")}>
        <Icon className="size-3 shrink-0" />
        <span className="shrink-0">{idle || says}</span>
        {!idle && last?.detail && <span className="min-w-0 truncate font-mono text-app-sm">{last.detail}</span>}
      </span>
    </span>
  );
}

// pullStands is how an open pull request stands, in the fewest words, with its icon: what it goes behind, or else what holds
// it, or that it can be merged. The words of the inbox say it whole under the pointer.
export function pullStands(wait: BoardWait): { icon: ReactNode; says: string; more?: string; red?: boolean } | undefined {
  const { pull, decisions, task, kind } = wait;
  if (kind !== "pull" || !pull) return undefined;
  const more = (as: "red" | "pending" | "ready") => t(`inbox.pull.${as}`, { n: pull.number });
  if (goesIn(wait))
    return { icon: <StateIcon standing={{ state: task ? "review" : "other", place: "running" }} />, says: t(pull.waits_turn ? "board.pull.turn" : "board.pull.alone") };
  if (decisions?.questions.length) return { icon: <StateIcon standing={{ state: "asks", place: "waiting" }} />, says: tn("board.pull.decisions", decisions.questions.length) };
  if (pull.red) return { icon: <CircleX className="size-3.5 shrink-0 text-app-red" />, says: t("board.pull.red"), more: more("red"), red: true };
  if (pull.pending) return { icon: <Spins />, says: t("board.pull.pending"), more: more("pending") };
  // kamar opens those of its works as drafts: only that of a person says that it is not finished.
  if (pull.state === "draft" && !task) return { icon: <GitPullRequestDraft className="size-3.5 shrink-0" />, says: t("prs.draft") };
  return { icon: <CircleCheck className="size-3.5 shrink-0 text-app-green" />, says: t("board.pull.ready"), more: more("ready") };
}

// StateWords says how a work goes, in the few words of a row or of the top of a card.
export function StateWords({ placed }: { placed: Placed }) {
  if (placed.column === "waiting") {
    const pull = pullStands(placed.card);
    return pull ? <span className={pull.red ? "text-app-red" : undefined}>{pull.says}</span> : <Asks wait={placed.card} />;
  }
  if (placed.column !== "working") return null;
  return t(placed.card.state === "queued" ? "frame.state.queued" : `board.now.${placed.card.phase || "setup"}`);
}

// Spins is what turns beside what runs.
export const Spins = () => (
  <svg aria-hidden="true" className="size-3 shrink-0 animate-app-load motion-reduce:animate-none" fill="none" viewBox="0 0 12 12">
    <circle className="stroke-app-track" cx="6" cy="6" r="4.8" strokeWidth="1.8" />
    <path className="stroke-app-on" d="M6 1.2A4.8 4.8 0 0 1 10.8 6" strokeLinecap="round" strokeWidth="1.8" />
  </svg>
);

export function Steps({ phase = "setup" }: { phase?: Phase }) {
  const now = phases.indexOf(phase);
  const says = t("board.phaseOf", { n: now + 1, phase: t(`frame.phase.${phase}`) });
  return (
    <span aria-label={says} className="grid w-18 shrink-0 grid-cols-5 gap-0.75 @max-[250px]:w-10" data-steps={now + 1} role="img" title={says}>
      {phases.map((p, i) => (
        <i className={cn("block h-0.75 overflow-hidden rounded-full", i <= now ? "bg-app-on-dim" : "bg-app-track")} key={p}>
          {i === now && <i className="block h-full w-[45%] animate-app-run rounded-full bg-app-on motion-reduce:w-full motion-reduce:animate-none" />}
        </i>
      ))}
    </span>
  );
}

// EndedAs is how a work ended, in fewer words in a narrow card, or with doing what is being done about it.
export function EndedAs({ kind, doing }: { kind: BoardEnded["kind"]; doing?: string }) {
  if (doing) return <span className="min-w-0 wrap-anywhere">{doing}</span>;
  const says: Key = kind === "closed" || kind === "merged" ? `board.${kind}` : `frame.state.${kind}`;
  return (
    <span className={cn("min-w-0 truncate", (kind === "failed" || kind === "closed") && "text-app-red")} data-ended={kind}>
      {t(says)}
    </span>
  );
}

const time = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" });
const unit = (of: string, unitDisplay: "short" | "long") => new Intl.NumberFormat(locale, { style: "unit", unit: of, unitDisplay });
const units = { minute: unit("minute", "short"), hour: unit("hour", "short"), day: unit("day", "long") };

const now = new Intl.RelativeTimeFormat(locale, { numeric: "auto" }).format(0, "second");

// Ago is how long since then, as "now", "24 min", "3 h" and "2 days".
export function Ago({ when }: { when?: string }) {
  if (!when) return null;
  return (
    <time className="shrink-0 whitespace-nowrap tabular-nums" dateTime={when} title={at(when)}>
      {ago(when)}
    </time>
  );
}

function ago(when: string): string {
  const minutes = Math.max(0, (Date.now() - new Date(when).getTime()) / 60_000);
  if (minutes < 0.5) return now;
  if (minutes < 59.5) return units.minute.format(Math.round(minutes));
  return minutes < 1_410 ? units.hour.format(Math.round(minutes / 60)) : units.day.format(Math.round(minutes / 1_440));
}

// EndedAt is the hour of what ended today, and how long ago for the rest.
export function EndedAt({ when }: { when?: string }) {
  if (!when) return null;
  const d = new Date(when);
  return (
    <time className="shrink-0 tabular-nums" dateTime={when} title={at(when)}>
      {d.toDateString() === new Date().toDateString() ? time.format(d) : ago(when)}
    </time>
  );
}

// Lasts is how long something has been running, to the minute.
export function Lasts({ since }: { since?: string }) {
  useTick(!!since);
  return <Ago when={since} />;
}
