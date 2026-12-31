import {
  Bot,
  Brain,
  Camera,
  ChevronRight,
  Circle,
  CircleCheck,
  CircleMinus,
  CircleX,
  Eye,
  FileText,
  GitBranch,
  GitPullRequest,
  History,
  Layers,
  Repeat,
  ShieldCheck,
  Terminal,
  Undo2,
  User,
  Video,
  X,
  type LucideIcon,
} from "lucide-react";
import { useState, type ComponentProps, type ReactNode } from "react";
import { closeMenu, openMenu } from "~/components/work/ContextMenu";
import { Evidence } from "~/components/work/Evidence";
import { sinceText } from "~/components/work/Findings";
import { PlaceIcon, placeName } from "~/components/work/MachinePicker";
import { Markdown } from "~/components/work/Markdown";
import { PullDecide } from "~/components/work/PullDecision";
import { Viewer } from "~/components/work/Viewer";
import { autoAddress } from "~/data/auto";
import type { BoardIssue, BoardPull, BoardWork } from "~/data/board";
import { useData } from "~/data/api";
import { setDraft, useDraft } from "~/data/drafts";
import { repoName, type FrameData } from "~/data/frame";
import { kindOf, noteWork, openOver } from "~/data/brainPage";
import { workHere } from "~/data/prs";
import { issueWork, pullOf, type Work, type WorkNote, type WorkNotes, type WroteNote } from "~/data/whole";
import { type EvidenceFile, type HarnessRun, type PullQuestion, type PullQuestions, type PullView, type Risk as BriefRisk, type Round, type TaskView } from "~/data/work";
import { t, tn, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useAddress } from "~/router";
import { useAgentParts } from "~/work/agents";
import { plain as unmarked } from "~/work/fold";
import { doneWhen } from "~/work/done";
import { ago, severitySays, took, usd, whyText } from "~/work/format";
import { reasonName } from "~/work/notes";
import { pointed, sequence } from "~/work/viewer";
import { Clock, LastTool, Lines, placeOf, Risk, Steps } from "./BoardBits";
import { publishingSays } from "./boardActions";
import { kindLook } from "./brainView";
import { Whole } from "./KamarNotices";
import { CheckTodo } from "./LeftToDo";
import { ProjectMark } from "./ProjectMark";
import { box, field, focus, item, prose, severityChip } from "./look";
import { adviceOf, askedAfter, doesOf, isAfter, whyShort } from "./short";
import { SourceMark, sourceOf } from "./SourceMark";
import { choicesOf, chosen, drafting, inWords, nextOf, optionsOf, pending, undoneOf, unsettled, whyKey, type Deed } from "./workActions";

const tabNames = ["summary", "proofs", "rounds", "changes", "talk", "session"] as const;
export type Tab = (typeof tabNames)[number];

// tabNamed is the tab an address says. What the reviewer said had one of its own in the page of a task, and is in the rounds.
export const tabNamed = (name: string): Tab | undefined => (name === "reviewer" ? "rounds" : tabNames.find((x) => x === name));

export { box, field, item, prose };

// Unread says that something did not come: first in the words of the app, and then as who did not give it said it. It
// asks for some width, so that in little room the button beside it goes under it.
export function Unread({ why }: { why: string }) {
  return (
    <span className="flex min-w-0 flex-1 basis-60 flex-col gap-0.5">
      <span className="text-app-fg2">{t("detail.unread")}</span>
      <span className="text-app-mut text-app-sm wrap-anywhere">{why}</span>
    </span>
  );
}

export function H3({ children, more }: { children: ReactNode; more?: ReactNode }) {
  return (
    <h3 className="mt-8 mb-2.5 flex items-center gap-2 font-semibold">
      {children}
      {more && <span className="font-normal text-app-md text-app-mut">{more}</span>}
    </h3>
  );
}

export function Point({ icon: Icon, color, children, after }: { icon: LucideIcon; color?: string; children: ReactNode; after?: ReactNode }) {
  return (
    <div className="flex items-start gap-2.5 py-1.5 leading-normal">
      <Icon className={cn("mt-0.75 size-4 shrink-0", color || "text-app-mut")} />
      <div className="min-w-0 flex-1">{children}</div>
      {after}
    </div>
  );
}

const last = (task: TaskView | undefined, has: (r: Round) => unknown) => task?.rounds?.findLast(has);
const evidenceURL = (task: string, round: number) => (name: string) => `/api/tasks/${encodeURIComponent(task)}/evidence/${round}/${encodeURIComponent(name)}`;

const kinds: Record<EvidenceFile["kind"], LucideIcon> = { image: Camera, video: Video, log: Terminal };

// roundsOf are the rounds with something to say: their checks, their review or what their agents worked with.
const roundsOf = (task: TaskView | undefined) => task?.rounds?.filter((r) => r.gates?.length || r.review || r.harness?.length) || [];

// tabsOf are the tabs that have something, with how much.
export function tabsOf({ task, pull, lines }: Work): { tab: Tab; n?: number }[] {
  const gates = last(task, (r) => r.gates?.length)?.gates?.length || 0;
  const proofs = last(task, (r) => r.proofs?.length)?.proofs?.length || 0;
  const left = proofs || last(task, (r) => r.evidence?.length)?.evidence?.length || 0;
  const rounds = roundsOf(task).length;
  const files = pull?.files_touched.length || 0;
  const all: { tab: Tab; n?: number; has: unknown }[] = [
    { tab: "summary", has: true },
    { tab: "proofs", n: gates + left, has: gates + left },
    { tab: "rounds", n: rounds, has: rounds },
    { tab: "changes", n: files || undefined, has: files || task?.changes || task?.commits?.length || lines },
    { tab: "talk", has: pull },
    { tab: "session", has: task?.started && task.state !== "backlog" },
  ];
  return all.filter((x) => x.has).map(({ tab, n }) => ({ tab, n }));
}

interface OptionProps {
  option: number;
  // at is the number that picks it, where a number does.
  at?: number;
  label: string;
  effect?: string;
  recommended?: boolean;
  off?: boolean;
  pick: () => void;
}

function Option({ option, at, label, effect, recommended, off, pick }: OptionProps) {
  return (
    <button
      className={cn(
        "flex w-full cursor-pointer gap-3 border-app-line border-t px-4 py-3 text-start first:border-t-0 hover:bg-app-hov disabled:cursor-default disabled:bg-transparent disabled:opacity-60 phone:min-h-app-touch",
        focus,
        "focus-visible:-outline-offset-2",
      )}
      data-option={option}
      disabled={off}
      onClick={pick}
      type="button"
    >
      {!!at && (
        <kbd
          className={cn(
            "grid size-5 shrink-0 place-items-center rounded-app-mark font-medium font-sans text-app-sm phone:hidden",
            recommended ? "bg-app-primary text-app-primary-fg" : "bg-app-gray-soft text-app-mut",
          )}
        >
          {at}
        </kbd>
      )}
      <span className="min-w-0 flex-1">
        <span className="flex gap-2">
          <span className="min-w-0 flex-1 font-medium wrap-anywhere">{unmarked(label)}</span>
          {recommended && <span className="shrink-0 text-app-mut text-app-sm">{t("board.recommended")}</span>}
        </span>
        {effect && <span className="mt-0.5 block text-app-md text-app-mut wrap-anywhere">{unmarked(effect)}</span>}
      </span>
    </button>
  );
}

export type Choose = (q: PullQuestion, i: number) => void;

// Decisions are those a pull request took without asking: each one waits with its options, as a question does, or says
// what the user answered.
function Decisions({ pq, choose, settled }: { pq: PullQuestions; choose: Choose; settled: (taken: boolean) => void }) {
  const next = nextOf(pq);
  const open = unsettled(pq);
  // What kamar decided or drafted is settled once none of them waits: the other choice may leave a comment to check, and
  // can be undone, while what is made of a comment kamar has already.
  const after = (q: PullQuestion) => (choice?: Parameters<typeof chosen>[2]) =>
    (choice ? pending(chosen(pq, q.id, choice)) : pending(pq).filter((x) => x !== q)).length || settled(!choice);
  return (
    <div className="flex flex-col gap-3">
      {pq.questions.map((q) =>
        open.includes(q) ? (
          <Decision choose={choose} key={q.id} keys={q === next} pq={pq} q={q} />
        ) : (
          <div className={cn(box, "px-4 py-3.5")} key={q.id}>
            <PullDecide pq={pq} q={q} settled={after(q)} />
            {drafting(pq, q) && (
              <p className="mt-1.5 text-app-mut text-app-sm" role="status">
                {t("detail.drafting")}
              </p>
            )}
          </div>
        ),
      )}
    </div>
  );
}

function Decision({ pq, q, keys, choose }: { pq: PullQuestions; q: PullQuestion; keys: boolean; choose: Choose }) {
  const why = useDraft(whyKey(pq, q));
  const notes = [q.decision.kind && t(("pd.kind." + q.decision.kind) as Key), q.answer && t("pd.talking")].filter(Boolean).join(" · ");
  return (
    <div className={box} data-decision={q.id}>
      <div className="px-4 py-3.5">
        <p className="font-medium wrap-anywhere">{unmarked(q.decision.what)}</p>
        {notes && <p className="mt-0.5 text-app-md text-app-mut">{notes}</p>}
        {q.cites && <p className={cn(prose, "mt-1 text-app-mut")}>{t(q.against ? "pd.against" : "pd.follows", { name: q.cites.name, description: q.cites.description })}</p>}
        {q.stuck && <p className={cn(prose, "mt-1 text-app-mut")}>{t(`pd.stuck.${q.stuck}`)}</p>}
      </div>
      <div aria-label={unmarked(q.decision.what)} className="border-app-line border-t" role="group">
        {choicesOf(pq, q).map((o, i) => (
          <Option {...o} at={keys ? i + 1 : undefined} key={o.option} pick={() => choose(q, i)} />
        ))}
      </div>
      <textarea
        aria-label={t("pd.addWhy")}
        className="field-sizing-content block w-full resize-none border-app-line border-t bg-transparent px-4 py-3 leading-normal outline-none placeholder:text-app-mut focus:bg-app-hov phone:text-base"
        onChange={(e) => setDraft(whyKey(pq, q), e.target.value)}
        placeholder={t("pd.whyPlaceholder")}
        rows={1}
        value={why}
      />
    </div>
  );
}

// Ask is a question: what the work is, what has happened and what each option does, the recommended one first.
export function Ask({ task, pick }: { task: TaskView; pick: (n: number) => void }) {
  const text = useDraft(task.id);
  const options = optionsOf(task);
  const said = task.report ? undefined : last(task, (r) => r.agent_said)?.agent_said;
  return (
    <>
      {task.decision?.context && <Markdown className={prose} text={task.decision.context} />}
      <H3>{t("detail.about")}</H3>
      <About task={task} />
      {said && (
        <>
          <H3>{t("detail.happened")}</H3>
          <Markdown className={cn(prose, "line-clamp-5")} text={said} />
        </>
      )}
      {options.length > 0 && (
        <>
          <H3>{t("detail.pick")}</H3>
          <div className={box}>
            {options.map((o, i) => (
              <Option {...o} at={i + 1} key={o.option} pick={() => pick(i)} />
            ))}
          </div>
        </>
      )}
      {inWords(task) ? (
        <textarea
          aria-label={t(options.length ? "detail.answerHint" : "detail.answerOnly")}
          className={cn(field, "mt-3")}
          onChange={(e) => setDraft(task.id, e.target.value)}
          placeholder={t(options.length ? "detail.answerHint" : "detail.answerOnly")}
          rows={2}
          value={text}
        />
      ) : (
        !task.can_go_on && <p className="mt-2 text-app-mut">{t("decision.cannotGoOn")}</p>
      )}
      {task.report && (
        <>
          <H3>{t("detail.report")}</H3>
          <Markdown className={prose} text={task.report} />
        </>
      )}
    </>
  );
}

// beyond is what was asked, without the first line when it is the title, which is there already.
export function beyond(task: TaskView) {
  const asked = task.asked.trim();
  const first = asked.split("\n", 1)[0];
  return first.startsWith("#") || first === task.task ? asked.slice(first.length).trim() : asked;
}

function About({ task }: { task: TaskView }) {
  const more = beyond(task);
  return (
    <>
      <p className="font-medium wrap-anywhere">{unmarked(task.task)}</p>
      {more && <Markdown className={cn(prose, "mt-1 line-clamp-3")} text={more} />}
    </>
  );
}

// Secret is the field of the key a task lacks. What is written in it is kept nowhere but there until it is saved.
export function Secret({ task, value, set }: { task: TaskView; value: string; set: (value: string) => void }) {
  return (
    <>
      {task.question && task.question !== task.secret && <Markdown className={cn(prose, "first-letter:uppercase")} text={whyText(task.question)} />}
      <h3 className="mt-8 mb-2.5 font-mono font-semibold wrap-anywhere">{task.secret}</h3>
      <input
        aria-label={t("detail.secretHint")}
        autoComplete="off"
        className={cn(field, "font-mono phone:h-app-touch")}
        name="secret"
        onChange={(e) => set(e.target.value)}
        placeholder={t("detail.secretHint")}
        spellCheck={false}
        type="password"
        value={value}
      />
      <p className="mt-1.75 text-app-mut text-app-sm">{t("detail.secretKept", { repo: task.repo })}</p>
      <H3>{t("detail.about")}</H3>
      <About task={task} />
    </>
  );
}

function Now({ work, card, toSession }: { work: Work; card: BoardWork; toSession: () => void }) {
  const task = work.task!;
  const parts = useAgentParts(task.id)
    .filter((p) => p.kind === "tool")
    .slice(-4, -1);
  const phase = task.phase || "setup";
  return (
    <div className={cn(box, "mb-6")} data-now="">
      <div className="flex items-center gap-2.5 px-4 pt-3.5 pb-1.5">
        <Steps phase={phase} />
        <span className="font-medium">{t(`board.now.${phase}`)}</span>
        {!!task.round && <span className="text-app-mut">{t("board.round", { n: task.round })}</span>}
        <span className="flex-1" />
        <span className="text-app-md text-app-mut">
          <Clock since={task.started} />
        </span>
      </div>
      {parts.map((p, i) => (
        <p className="truncate px-4 py-0.5 text-app-md text-app-mut" key={i}>
          {p.tool} {p.detail}
        </p>
      ))}
      <LastTool className="px-4 py-0.5 text-app-fg2 text-app-md" work={{ ...card, doing: work.doing ?? card.doing }} />
      <button
        className={cn(item, "mt-2 cursor-pointer text-app-md text-app-mut hover:bg-app-hov hover:text-app-fg", focus, "focus-visible:-outline-offset-2")}
        onClick={toSession}
        type="button"
      >
        <span className="flex-1 text-start">{t("detail.whole")}</span>
        <ChevronRight className="size-3.5 shrink-0" />
      </button>
    </div>
  );
}

// Short is a work that did not work out, or whose pull request kamar could not open: what happened in plain words, with the
// error of a program folded, what kamar would do and what each button of the foot does.
function Short({ work, deeds }: { work: Work; deeds: Deed[] }) {
  const task = work.task!;
  const text = useDraft(task.id);
  const why = whyShort(work);
  const after = isAfter(work) && why.code !== "baseBroken" ? askedAfter(task) : "";
  const does = task.publishing ? [] : doesOf(work, deeds);
  const advice = task.publishing ? "" : adviceOf(work, deeds);
  return (
    <>
      <div className="mb-3 rounded-app-main bg-app-soft px-4 py-3.5" data-why={why.code ?? ""}>
        <div className="font-medium text-app-red">{why.title}</div>
        <Markdown className={cn(prose, "mt-1")} text={why.says} />
        {why.seen && <Markdown className={cn(prose, "mt-1.5 text-app-fg2")} text={why.seen} />}
        {after && (
          <div className="mt-2.5" data-asked="">
            <div className="text-app-mut text-app-sm">{t("short.after.asked")}</div>
            <Markdown className={cn(prose, "mt-0.5 border-app-line2 border-s-2 ps-2.5")} text={after} />
          </div>
        )}
        {why.error && <Whole says={t("short.error")} text={why.error} />}
      </div>
      {advice && (
        <>
          <H3>{t("short.advice")}</H3>
          <p className="mb-3.5 wrap-anywhere" data-advice="">
            {advice}
          </p>
        </>
      )}
      {does.length > 0 && (
        <>
          <H3>{t("short.does")}</H3>
          <dl className="mb-3.5" data-does="">
            {does.map((d) => (
              <div className="mb-1.5" key={d.deed}>
                <dt className="inline font-medium">{d.label}. </dt>
                <dd className="inline text-app-fg2">{d.does}</dd>
              </div>
            ))}
          </dl>
        </>
      )}
      {deeds.includes("resume") && (
        <>
          <H3>{t("detail.resumeTitle")}</H3>
          <textarea
            aria-label={t("detail.resumeHint")}
            className={cn(field, "mb-3.5")}
            onChange={(e) => setDraft(task.id, e.target.value)}
            placeholder={t("detail.resumeHint")}
            rows={3}
            value={text}
          />
        </>
      )}
    </>
  );
}

function Fact({ label, to, children }: { label: string; to?: () => void; children: ReactNode }) {
  const inside = (
    <>
      <span className="flex h-5 items-center gap-1.5 whitespace-nowrap font-medium [&_svg]:size-4">{children}</span>
      <span className="block text-app-mut text-app-sm">{label}</span>
    </>
  );
  const look = "min-w-0 text-start";
  return to ? (
    <button className={cn(look, "-mx-2 -my-1.5 cursor-pointer rounded-app-row px-2 py-1.5 hover:bg-app-hov", focus)} onClick={to} type="button">
      {inside}
    </button>
  ) : (
    <div className={look}>{inside}</div>
  );
}

const levels = ["high", "medium", "low"] as const;
const levelOf = (risks?: BriefRisk[]): BoardPull["risk"] => levels.find((l) => risks?.some((r) => r.level === l));

function Facts({ work: { task, pull, own }, go }: { work: Work; go: (tab: Tab) => void }) {
  const gates = last(task, (r) => r.gates?.length)?.gates;
  const passed = gates?.filter((g) => g.passed || g.skipped).length || 0;
  const reviewed = last(task, (r) => r.review);
  const risk = levelOf(pull?.brief?.risks);
  const files = pull?.files_touched || [];
  return (
    <div className="mt-6 flex flex-wrap gap-x-10 gap-y-3.5 border-app-line border-y py-4 phone:grid phone:grid-cols-2" data-facts="">
      <Fact label={t("detail.checks")} to={gates && (() => go("proofs"))}>
        {gates ? (
          <>
            {passed === gates.length ? <CircleCheck className="text-app-green" /> : <CircleX className="text-app-red" />}
            {t("detail.checksOf", { n: passed, of: gates.length })}
          </>
        ) : (
          <span className="text-app-mut">{t("detail.noChecks")}</span>
        )}
      </Fact>
      <Fact label={t("detail.reviewer")} to={reviewed && (() => go("rounds"))}>
        {!task && !own && !pull?.reverts ? (
          <>
            <User className="text-app-mut" />
            {t("detail.reviewer.person")}
          </>
        ) : !reviewed ? (
          <span className="text-app-mut">{t("detail.reviewer.none")}</span>
        ) : reviewed.review!.approved ? (
          <>
            <ShieldCheck className="text-app-green" />
            {reviewed.number === 1 ? t("detail.reviewer.first") : t("detail.reviewer.round", { n: reviewed.number })}
          </>
        ) : (
          <>
            <Undo2 className="text-app-amber" />
            {t(reviewed.review!.problem ? "detail.reviewer.noVerdict" : "detail.reviewer.not")}
          </>
        )}
      </Fact>
      {!pull?.no_risks && (
        <Fact label={t("detail.risk")}>
          {risk && <Risk level={risk} />}
          {t(`detail.risk.${risk || (pull?.brief && !pull.brief.error && !pull.brief.approved ? "none" : "unread")}`)}
        </Fact>
      )}
      {pull && (
        <Fact label={tn("detail.files", files.length)} to={files.length ? () => go("changes") : undefined}>
          <Lines added={files.reduce((n, f) => n + f.additions, 0)} taken={files.reduce((n, f) => n + f.deletions, 0)} tinted />
        </Fact>
      )}
    </div>
  );
}

function Looks({ task, round }: { task: string; round: Round }) {
  const [open, setOpen] = useState<number>();
  const media = sequence(round.evidence);
  const url = evidenceURL(task, round.number);
  if (!media.length) return null;
  return (
    <>
      <H3>{t("detail.looks")}</H3>
      <div className="grid grid-cols-2 gap-3 phone:gap-2">
        {media.slice(0, 4).map((f, i) => (
          <button
            aria-label={f.name}
            className={cn("aspect-16/10 overflow-hidden rounded-app-main border border-app-line bg-app-soft shadow-app hover:border-app-line2", focus)}
            key={f.name}
            onClick={() => setOpen(i)}
            title={f.name}
            type="button"
          >
            {f.kind === "video" ? (
              <video aria-hidden="true" className="size-full object-cover object-top" muted playsInline preload="metadata" src={url(f.name) + "#t=0.1"} tabIndex={-1} />
            ) : (
              <img alt="" className="size-full object-cover object-top" loading="lazy" src={url(f.name)} />
            )}
          </button>
        ))}
      </div>
      {open !== undefined && <Viewer items={media} onClose={() => setOpen(undefined)} start={open} url={url} />}
    </>
  );
}

// ProofFiles are the files that show a point, by sort and with how many there are, since a point may have dozens: the
// pictures open in the viewer, which goes through them, and a text in its own tab, chosen from a list when there are more.
function ProofFiles({ task, round, files }: { task: string; round: Round; files?: string[] }) {
  const [open, setOpen] = useState(false);
  const url = evidenceURL(task, round.number);
  const media = pointed(sequence(round.evidence), files);
  const logs = (round.evidence || []).filter((f) => f.kind === "log" && files?.includes(f.name));
  if (!media.length && !logs.length) return null;
  const look = cn(
    "flex h-6 min-w-6 cursor-pointer items-center justify-center gap-1 rounded-app-badge px-1 text-app-mut text-app-sm tabular-nums hover:bg-app-hov hover:text-app-fg phone:h-app-touch phone:min-w-app-touch [&>svg]:size-3.5",
    focus,
  );
  const names = (n: number, one: string, more: "detail.seePictures" | "detail.seeTexts") => (n === 1 ? one : t(more, { n }));
  const seen = media.length > 0 && names(media.length, media[0].name, "detail.seePictures");
  const read = logs.length > 0 && names(logs.length, logs[0].name, "detail.seeTexts");
  const Seen = kinds[media.every((f) => f.kind === "video") ? "video" : "image"];
  const list = () =>
    logs.map((f) => (
      <a href={url(f.name)} key={f.name} onClick={closeMenu} rel="noreferrer" role="menuitem" target="_blank">
        <Terminal />
        <span className="min-w-0 max-w-90 truncate">{f.name}</span>
      </a>
    ));
  return (
    <span className="flex shrink-0 gap-0.5" data-proof-files="">
      {seen && (
        <button aria-label={seen} className={look} onClick={() => setOpen(true)} title={seen} type="button">
          <Seen />
          {media.length > 1 && media.length}
        </button>
      )}
      {read && logs.length === 1 && (
        <a aria-label={read} className={look} href={url(logs[0].name)} rel="noreferrer" target="_blank" title={read}>
          <Terminal />
        </a>
      )}
      {read && logs.length > 1 && (
        <button aria-haspopup="menu" aria-label={read} className={look} onClick={(e) => openMenu(e.currentTarget, list)} title={read} type="button">
          <Terminal />
          {logs.length}
        </button>
      )}
      {open && <Viewer items={media} onClose={() => setOpen(false)} start={0} url={url} />}
    </span>
  );
}

function Done({ task, round }: { task: TaskView; round: Round }) {
  const proofs = round.proofs!;
  return (
    <>
      <H3 more={t("detail.doneOf", { n: proofs.filter((p) => p.files?.length).length, of: proofs.length })}>{t("detail.done")}</H3>
      {proofs.map((p) => (
        <Point
          after={<ProofFiles files={p.files} round={round} task={task.id} />}
          color={p.files?.length ? "text-app-green" : undefined}
          icon={p.files?.length ? CircleCheck : CircleMinus}
          key={p.point}
        >
          <Markdown className={words} text={p.point} />
          {p.not_done && <p className="text-app-md text-app-mut">{p.not_done}</p>}
        </Point>
      ))}
    </>
  );
}

// ToDo are the points of when a task will be done, while nothing proves them yet.
function ToDo({ points }: { points: string[] }) {
  if (!points.length) return null;
  return (
    <>
      <H3 more={tn("detail.points", points.length)}>{t("detail.done")}</H3>
      {points.map((point) => (
        <Point icon={Circle} key={point}>
          <Markdown className={words} text={point} />
        </Point>
      ))}
    </>
  );
}

// Parts are what a change does, part by part of the project, with how many files it touches in each.
function Parts({ changes }: { changes: NonNullable<NonNullable<PullView["brief"]>["changes"]> }) {
  if (!changes.length) return null;
  return (
    <>
      <H3>{t("detail.parts")}</H3>
      {changes.map((c, i) => (
        <div className="flex flex-wrap items-baseline gap-x-4 gap-y-0.5 border-app-line border-t py-2.75 last:border-b [[data-wide]_&]:flex-nowrap" data-part={c.area} key={i}>
          <span className="min-w-0 flex-1 font-medium wrap-anywhere [[data-wide]_&]:w-42 [[data-wide]_&]:flex-none">{c.area}</span>
          <span className="shrink-0 text-app-mut text-app-sm tabular-nums [[data-wide]_&]:order-1">{!!c.files?.length && tn("detail.files", c.files.length)}</span>
          <Markdown className={cn(words, "w-full [[data-wide]_&]:w-auto [[data-wide]_&]:min-w-0 [[data-wide]_&]:flex-1")} text={c.what} />
        </div>
      ))}
    </>
  );
}

function Before({ pull }: { pull: NonNullable<Work["pull"]> }) {
  const { check = [], risks = [] } = pull.brief || {};
  const overlaps = pull.overlaps_with || [];
  if (!check.length && !risks.length && !overlaps.length) return null;
  const repo = pull.pull.split("#")[0];
  return (
    <>
      <H3>{t(pull.no_risks ? "detail.beside" : "detail.before")}</H3>
      {check.map((c, i) => (
        <Point icon={Eye} key={i}>
          <Markdown className={prose} text={c} />
        </Point>
      ))}
      {[...risks]
        .sort((x, y) => levels.indexOf(x.level as "high") - levels.indexOf(y.level as "high"))
        .map((r, i) => (
          <div className="flex items-start gap-2.25 py-1.25 leading-normal" key={i}>
            <span className="mt-0.75 grid w-3.5 shrink-0 justify-center">{levelOf([r]) && <Risk level={levelOf([r])!} />}</span>
            <Markdown className={cn(prose, "min-w-0 flex-1")} text={r.what} />
          </div>
        ))}
      {overlaps.map((n) => (
        <Point color="text-app-amber" icon={Layers} key={n}>
          <a className={cn("underline decoration-app-line2 underline-offset-3", focus)} {...link(workHere(`${repo}/${n}`))}>
            {t("detail.overlaps", { n })}
          </a>
        </Point>
      ))}
    </>
  );
}

// AfterDeploy is what is left to do once it is deployed: what nothing before could show. It is marked as done from when it
// went in.
function AfterDeploy({ left }: { left: NonNullable<TaskView["after_deploy"]> }) {
  return (
    <>
      <H3 more={left.length > 1 && left.length}>{t("detail.afterDeploy")}</H3>
      <ul data-after-deploy="">
        {left.map(({ what, why, repo, item }) => (
          <li className="flex items-start gap-2.5 py-1.5 leading-normal" key={item ?? what}>
            {repo && item ? <CheckTodo className="mt-0.75" repo={repo} todo={{ item, what }} /> : <Circle aria-hidden="true" className="mt-0.75 size-4 shrink-0 text-app-mut" />}
            <div className="min-w-0 flex-1 wrap-anywhere">
              {what}
              {why && <span className="block text-app-mut text-app-sm">{why}</span>}
            </div>
          </li>
        ))}
      </ul>
    </>
  );
}

interface SummaryProps {
  work: Work;
  // deeds are what its foot can do with it.
  deeds: Deed[];
  card: BoardWork;
  behind?: BoardIssue["after"];
  // todo is what it has to do, where it can be changed.
  todo?: ReactNode;
  go: (tab: Tab) => void;
  choose: Choose;
  settled: (taken: boolean) => void;
}

// NoteLine is a note of the brain in a work, which opens over it. One that is no longer there leads nowhere.
function NoteLine({
  note: n,
  says,
  tag,
  ...data
}: {
  note: Pick<WorkNote, "path" | "title" | "kind">;
  says?: string;
  tag?: ReactNode;
  "data-knew"?: string;
  "data-learned"?: string;
}) {
  const address = useAddress();
  const { icon: Icon, color } = n.kind ? kindLook[kindOf(n.kind)] : { icon: Brain, color: "text-app-mut" };
  const opens = n.path && openOver(noteWork(n.path), address);
  const inside = (
    <>
      <span className="shrink-0" title={n.kind && t(`knows.${kindOf(n.kind)}`)}>
        <Icon aria-hidden="true" className={cn("size-3.5", color)} />
        {n.kind && <span className="sr-only">{t(`knows.${kindOf(n.kind)}`)}</span>}
      </span>
      <span className="min-w-0 flex-1">
        <span className="line-clamp-2 wrap-anywhere" title={n.title}>
          {n.title}
        </span>
        {says && <span className="block wrap-anywhere text-app-mut text-app-sm">{says}</span>}
      </span>
      {tag && <span className="shrink-0 text-app-mut text-app-sm">{tag}</span>}
      {opens && <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-app-mut" />}
    </>
  );
  return opens ? (
    <a className={cn(item, "hover:bg-app-hov", focus, "focus-visible:-outline-offset-2")} {...data} {...link(opens)}>
      {inside}
    </a>
  ) : (
    <div className={item} {...data}>
      {inside}
    </div>
  );
}

// said is a text of the work itself, which is what is read.
const words = cn(prose, "text-app-fg leading-[1.6]");

const quiet = cn("mt-2 flex cursor-pointer items-center gap-1.5 text-app-mut text-app-sm hover:text-app-fg phone:min-h-app-touch", focus);

// whyNot is why a note was not kept, never blank.
const whyNot = (n: WroteNote) =>
  n.outcome === "rejected" || !(n.reason || n.why)
    ? t(n.outcome === "rejected" ? "learned.rejected" : "learned.dropped")
    : t("learned.reason", { reason: reasonName(n.reason ?? "", n.why) });

// Learned are the notes it wrote: those the brain has by it and those that wait, and folded, those that were not kept.
function Learned({ notes }: { notes: WroteNote[] }) {
  const [unfolded, setUnfolded] = useState(false);
  const isOut = (n: WroteNote) => n.outcome === "dropped" || n.outcome === "rejected";
  const [kept, out] = [notes.filter((n) => !isOut(n)), notes.filter(isOut)];
  if (!notes.length) return null;
  const tagOf = (n: WroteNote) => {
    if (n.outcome === "waiting")
      return n.for_user ? <span className="text-app-blue">{t("knows.work.waits")}</span> : t(n.reason === "defecto" ? "learned.withIssue" : "learned.waiting");
    if (n.outcome === "approved" || n.outcome === "proposed") return t(`learned.${n.outcome}`);
    return n.changed ? t("knows.work.changed") : undefined;
  };
  return (
    <div data-learned-all="">
      <H3>{t("knows.work.learned")}</H3>
      {kept.length > 0 && (
        <div className={box}>
          {kept.map((n, i) => (
            // No page decides one that waits for the user: they say it in a Claude Code session.
            <NoteLine data-learned={n.path ?? ""} key={i} note={n} says={n.for_user ? t("knows.work.decide") : undefined} tag={tagOf(n)} />
          ))}
        </div>
      )}
      {out.length > 0 && (
        <>
          <button aria-expanded={unfolded} className={quiet} data-not-kept={out.length} onClick={() => setUnfolded(!unfolded)} type="button">
            <ChevronRight aria-hidden="true" className={cn("size-3.5", unfolded && "rotate-90")} />
            {tn("knows.work.notKept", out.length)}
          </button>
          {unfolded && (
            <div className={cn(box, "mt-1.5")}>
              {out.map((n, i) => (
                <NoteLine data-learned="" key={i} note={{ title: n.title }} says={whyNot(n)} />
              ))}
            </div>
          )}
        </>
      )}
    </div>
  );
}

const firstNotes = 5;

// Knew are the notes its agent was given. While it goes on, those are only the ones it began with.
function Knew({ notes, soFar }: { notes: WorkNote[]; soFar?: boolean }) {
  const [all, setAll] = useState(false);
  if (!notes.length) return null;
  const marks = { helped: "text-app-green", confused: "text-app-amber" };
  return (
    <div data-knew-all="">
      <H3 more={soFar && t("knows.work.soFar")}>{t("knows.work.knew")}</H3>
      <div className={box}>
        {(all ? notes : notes.slice(0, firstNotes)).map((n, i) => (
          <NoteLine
            data-knew={n.path ?? ""}
            key={i}
            note={n}
            says={n.said === "confused" ? n.why : undefined}
            tag={
              n.said && (
                <span className={marks[n.said]} data-said={n.said}>
                  {t(`knows.said.${n.said}`)}
                </span>
              )
            }
          />
        ))}
      </div>
      {!all && notes.length > firstNotes && (
        <button className={quiet} data-knew-more="" onClick={() => setAll(true)} type="button">
          {t("knows.work.more")}
        </button>
      )}
    </div>
  );
}

// Notes are those of the brain in a work.
export const Notes = ({ notes: { learned = [], knew = [], so_far } }: { notes: WorkNotes }) => (
  <>
    <Learned notes={learned} />
    <Knew notes={knew} soFar={so_far} />
  </>
);

// Publishing says when the pull request of a work that lacks it opens.
function Publishing({ machine }: { machine?: string }) {
  const { data } = useData<FrameData>("/frame");
  const says = publishingSays(machine, data?.computers);
  if (!says) return null;
  return (
    <p className="mb-5 rounded-app-main bg-app-soft px-4 py-3 text-app-fg2" data-publishing="">
      {says}
    </p>
  );
}

// noRoom says whether a work in the queue waits for room on the disk of a computer.
const noRoom = (task: { why_code?: string }) => ["computerNoRoom", "serverNoRoom", "anyNoRoom"].includes(task.why_code || "");
const sentence = (text: string) => text.charAt(0).toUpperCase() + text.slice(1) + ".";

// unsaid is how a brief says that nobody explains its change, from when it could not leave the reason out.
const unsaid =
  /^(?:la descripción no (?:lo (?:dice|explica|aclara)|(?:da|dice|explica|aclara|indica) .*(?:motivo|razón|por ?qué))|(?:nada|nadie|no se) (?:dice|explica|aclara|indica) .*(?:motivo|razón|por ?qué)|(?:the (?:description|pull request)|nothing|nobody) (?:(?:does not|doesn't) (?:say|give|explain)|says|gives|explains) .*(?:why|reason))/i;

// reasonOf is why a change was made, as its brief says it: nothing when all it says is that nobody explains it.
function reasonOf(why = "") {
  const said = why.split(/(?<=[.!?…])\s+(?=[\p{Lu}«"¿¡`])/u);
  if (unsaid.test(said[0])) return "";
  return said.filter((x) => !unsaid.test(x)).join(" ");
}

// sameTitle says whether the title over a work, which may come cut, is that of its issue.
function sameTitle(over: string, issue: string) {
  const [a, b] = [over, issue].map((x) => unmarked(x).toLowerCase().trim());
  return a.includes(b) || (a.endsWith("…") && b.startsWith(a.slice(0, -1).trim()));
}

// Folded is a text the user may want, under a line that says what it is and unfolds it.
function Folded({ text, children, className, ...rest }: { text: string } & ComponentProps<"button">) {
  const [unfolded, setUnfolded] = useState(false);
  return (
    <>
      <button {...rest} aria-expanded={unfolded} className={cn(quiet, "max-w-full", className)} onClick={() => setUnfolded(!unfolded)} type="button">
        {children}
        <ChevronRight aria-hidden="true" className={cn("size-3.5 shrink-0", unfolded && "rotate-90")} />
      </button>
      {unfolded && <Markdown className={cn(prose, "mt-1.5 border-app-line2 border-s-2 ps-3")} text={text} />}
    </>
  );
}

// Tells is what a pull request is about: what happened that made it needed and what was done of it, each under its name, or
// beside it with all of the page.
function Tells({ why, does }: { why?: string; does?: string }) {
  const rows = [
    [t("detail.was"), why],
    [t("detail.did"), does],
  ];
  return (
    <dl className="flex flex-col gap-3.5" data-tells="">
      {rows.map(
        ([name, text]) =>
          text && (
            <div className="[[data-wide]_&]:grid [[data-wide]_&]:grid-cols-[120px_minmax(0,1fr)]" key={name}>
              <dt className="mb-0.5 text-app-mut leading-[1.6]">{name}</dt>
              <dd className="min-w-0">
                <Markdown className={words} text={text} />
              </dd>
            </div>
          ),
      )}
    </dl>
  );
}

const fromLine = "mt-3.5 text-app-md";

// CameFrom is the line of where a pull request comes from: its issue, which opens where it is, or else what was asked for, which
// unfolds under it.
function CameFrom({ work: { task, pull, from } }: { work: Work }) {
  const asked = task && beyond(task);
  if (!from && !asked) return null;
  const title = from?.title && !sameTitle(task?.task ?? pull!.title, from.title) ? unmarked(from.title) : undefined;
  const says = from ? (
    <>
      <span className="shrink-0 [[data-wide]_&]:w-28.5">{t("detail.from")}</span>
      <span className="flex shrink-0 [&_svg]:size-3.5">
        <SourceMark kind={from.kind} />
      </span>
      <span className={cn("min-w-0 truncate text-app-fg", from.url && "underline decoration-app-line2 underline-offset-3")}>
        {from.ref}
        {title && ` · ${title}`}
      </span>
    </>
  ) : (
    t("detail.asked")
  );
  const at = from?.url ? { href: from.url, rel: "noreferrer", target: "_blank" } : from?.kind === "kamar" && !task ? link(workHere(issueWork("kamar", from.ref))) : undefined;
  if (at)
    return (
      <a className={cn(quiet, fromLine)} data-from={from!.ref} title={from!.title} {...at}>
        {says}
      </a>
    );
  if (!asked)
    return (
      <p className={cn("flex items-center gap-1.5 text-app-mut", fromLine)} data-from={from!.ref}>
        {says}
      </p>
    );
  return (
    <Folded className={fromLine} data-from={from?.ref ?? ""} text={asked}>
      {says}
    </Folded>
  );
}

// Summary is what matters of a work where it stands.
export function Summary({ work, deeds, card, behind, todo, go, choose, settled }: SummaryProps) {
  const { task, pull, decisions } = work;
  const proved = last(task, (r) => r.proofs?.length);
  const seen = last(task, (r) => sequence(r.evidence).length);
  const asked = task && beyond(task);
  const short = !work.went_in && !!task && (["needs_human", "not_done", "failed", "cancelled"].includes(task.state) || (task.state === "done" && !!task.unopened));
  const ran = task && ["done", "needs_human", "not_done", "failed", "cancelled"].includes(task.state);
  const runs = task?.state === "running" || task?.state === "stopping";
  const brief = pull?.brief?.summary;
  const does = brief || (pull && work.does);
  // What its agent said last is of its last round alone, so it is folded where something says what it does.
  const said = (!brief && ran && !task.report && last(task, (r) => r.agent_said)?.agent_said) || "";
  const folds = !!said && !!does && !short;
  const says = folds ? "" : said || (!brief && !task && pull?.body);
  const why = pull && (reasonOf(pull.brief?.why) || work.why);
  return (
    <>
      {runs && <Now card={card} toSession={() => go("session")} work={work} />}
      {task?.state === "queued" && (
        <p className="mb-5 rounded-app-main bg-app-soft px-4 py-3 text-app-fg2" data-queued-why={noRoom(task) ? "room" : undefined}>
          {noRoom(task) ? sentence(whyText(task.why)) : t("detail.queued")}
        </p>
      )}
      {(task?.unopened || task?.unpushed) && task.publishing && <Publishing machine={task.machine} />}
      {short && <Short deeds={deeds} work={work} />}
      {task && work.went_in && (
        <p className="mb-5 rounded-app-main bg-app-soft px-4 py-3 text-app-fg2" data-went-in="">
          {t("short.tried")}
        </p>
      )}
      {(why || does) && <Tells does={does || undefined} why={why || undefined} />}
      {pull && <CameFrom work={work} />}
      {short && says && <H3>{t("short.said")}</H3>}
      {says && <Markdown className={cn(words, "[[data-from]~&]:mt-3 [[data-tells]~&]:mt-3")} text={says} />}
      {pull && <Facts go={go} work={work} />}
      {task?.report && (
        <>
          <H3>{t("detail.report")}</H3>
          <Markdown className={prose} text={task.report} />
        </>
      )}
      {task && proved && <Done round={proved} task={task} />}
      {runs && !proved && pull && !todo && <ToDo points={doneWhen(task.asked)} />}
      {task && seen && <Looks round={seen} task={task.id} />}
      {!!decisions?.questions.length && (
        <>
          <H3 more={decisions.questions.length > 1 && decisions.questions.length}>{t("detail.decided")}</H3>
          <Decisions choose={choose} pq={decisions} settled={settled} />
        </>
      )}
      {!!pull?.brief?.changes?.length && <Parts changes={pull.brief.changes} />}
      {work.notes && <Notes notes={work.notes} />}
      {pull && (pull.state === "open" || pull.state === "draft") && <Before pull={pull} />}
      {!!task?.after_deploy?.length && <AfterDeploy left={task.after_deploy} />}
      {folds && (
        <div className="mt-4" data-said="">
          <Folded text={said}>{t("short.said")}</Folded>
        </div>
      )}
      {!!behind?.length && (
        <>
          <H3>{t("detail.after")}</H3>
          {behind.map((a) => (
            <a
              className={cn("block py-1 underline decoration-app-line2 underline-offset-3 wrap-anywhere", focus)}
              key={a.issue ?? a.task}
              {...link(workHere(a.issue ? issueWork("kamar", a.issue) : a.task!))}
            >
              {(a.title && unmarked(a.title)) || a.issue || a.task}
            </a>
          ))}
        </>
      )}
      {todo}
      {!todo && !pull && asked && (
        <>
          <H3>{t("detail.todo")}</H3>
          <Markdown className={prose} text={asked} />
        </>
      )}
    </>
  );
}

export function Proofs({ task }: { task: TaskView }) {
  const checked = last(task, (r) => r.gates?.length);
  const proved = last(task, (r) => r.proofs?.length);
  const left = last(task, (r) => r.evidence?.length);
  return (
    <div className="[&>h3:first-child]:mt-0">
      {checked && (
        <>
          <H3>{t("detail.checks")}</H3>
          <div className={box}>
            {checked.gates!.map((g) => {
              const says = g.skipped ? "skipped" : !g.passed ? "failed" : g.flaky ? "flaky" : "ok";
              const Icon = { skipped: CircleMinus, failed: CircleX, flaky: CircleCheck, ok: CircleCheck }[says];
              return (
                <details className="border-app-line border-t first:border-t-0" key={g.name}>
                  <summary
                    className={cn(
                      "flex min-h-9.5 items-center gap-2.25 px-3 py-1.75 phone:min-h-app-touch",
                      g.output ? "cursor-pointer hover:bg-app-hov" : "pointer-events-none",
                      focus,
                    )}
                  >
                    <Icon className={cn("size-4 shrink-0", { skipped: "text-app-mut", failed: "text-app-red", flaky: "text-app-green", ok: "text-app-green" }[says])} />
                    <span className="min-w-0 flex-1 truncate font-medium">{g.name}</span>
                    <span className="shrink-0 text-app-mut text-app-sm">{t(`detail.gate.${says}`)}</span>
                  </summary>
                  {g.output && <pre className="max-h-80 overflow-auto whitespace-pre-wrap wrap-anywhere bg-app-soft px-3 py-2 font-mono text-app-sm">{g.output}</pre>}
                </details>
              );
            })}
          </div>
        </>
      )}
      {proved && (
        <>
          <H3>{t("detail.proofs")}</H3>
          <div className={box}>
            {proved.proofs!.map((p) => (
              <div className={item} key={p.point}>
                <Markdown className={cn(prose, "min-w-0 flex-1")} text={p.point} />
                <ProofFiles files={p.files} round={proved} task={task.id} />
              </div>
            ))}
          </div>
        </>
      )}
      {left && (
        <>
          <H3>{t("detail.evidence")}</H3>
          <Evidence files={left.evidence} round={left.number} task={task.id} />
        </>
      )}
    </div>
  );
}

const ranAs = (agent: string) => (agent === "task" || agent === "trial" || agent === "reviewer" || agent === "confirm" ? t(`detail.harness.${agent}`) : agent);

// Harness is what each agent of a round ran with: its model, effort, tools, what was denied it and its MCP servers, with
// those of the user's chosen for it that its computer does not have, and whose Claude Code settings it loaded.
function Harness({ runs }: { runs: HarnessRun[] }) {
  const list = (v?: string[]) => (v?.length ? v.join(", ") : t("detail.harness.none"));
  return (
    <details className="group border-app-line border-t first:border-t-0" data-harness="">
      <summary className={cn(item, "cursor-pointer list-none hover:bg-app-hov", focus)}>
        <Bot className="size-4 shrink-0 text-app-mut" />
        <span className="min-w-0 flex-1 wrap-anywhere">
          {t("detail.harness")}
          <span className="text-app-mut"> · {runs.map((h) => [ranAs(h.agent), h.model, h.effort].filter(Boolean).join(" ")).join(", ")}</span>
          {runs.some((h) => h.missing_mcp?.length) && <Missing names={[...new Set(runs.flatMap((h) => h.missing_mcp || []))]} />}
          {runs.some((h) => h.other_settings) && <Warned says={t("detail.harness.otherSettings")} />}
        </span>
        <ChevronRight className="size-3.5 shrink-0 text-app-mut group-open:rotate-90" />
      </summary>
      <ul className="flex flex-col gap-2 px-4 pt-0.5 pb-3">
        {runs.map((h, i) => (
          <li key={h.agent + i}>
            {ranAs(h.agent)}
            <span className="text-app-mut"> · {[h.model, h.effort].filter(Boolean).join(" · ")}</span>
            <p className="mt-0.5 text-app-mut text-app-sm wrap-anywhere">
              {t("detail.harness.tools")}: {list(h.tools?.map((tool) => (tool === "default" ? t("detail.harness.default") : tool)))} · {t("detail.harness.denied")}:{" "}
              {list(h.denied)} · {t("detail.harness.mcp")}: {list(h.mcp)}
              {!!h.missing_mcp?.length && <Missing names={h.missing_mcp} />}
              {h.user_settings && ` · ${t("detail.harness.settings")}: ${h.user_settings}`}
              {h.other_settings && <Warned says={t("detail.harness.otherSettings")} />}
            </p>
          </li>
        ))}
      </ul>
    </details>
  );
}

const Missing = ({ names }: { names: string[] }) => <Warned says={`${t("detail.harness.missing")}: ${names.join(", ")}`} />;

const Warned = ({ says }: { says: string }) => <span className="text-app-amber"> · {says}</span>;

// lasted is how long a round took, in seconds; none while it goes on.
const lasted = ({ started, ended }: Round) => (started && ended ? Math.max(0, (Date.parse(ended) - Date.parse(started)) / 1000) : 0);

const ends = {
  under: [Circle, "text-app-on"],
  approved: [CircleCheck, "text-app-green"],
  back: [CircleMinus, "text-app-mut"],
  red: [CircleX, "text-app-red"],
  none: [X, "text-app-red"],
  short: [CircleMinus, "text-app-mut"],
} as const;

// endOf is how a round ended, and what of it is worth a word.
function endOf(r: Round, under: boolean): [keyof typeof ends, string] {
  const red = (r.gates || []).filter((g) => !g.passed && !g.skipped);
  const found = r.review?.findings?.length ?? 0;
  if (r.review?.problem) return ["none", t("detail.round.noVerdict")];
  if (r.review?.approved) return ["approved", found ? tn("detail.round.minor", found) : t("detail.round.approved")];
  if (r.review) return ["back", found ? tn("detail.round.found", found) : t("detail.round.back")];
  if (red.length) return ["red", red.length > 1 ? t("detail.round.fails", { n: red.length }) : t("detail.round.failsOne", { name: red[0].name })];
  return under ? ["under", t("detail.round.under")] : ["short", t("detail.round.short")];
}

// RoundsRail are the rounds of a work in a line each, beside it: how each ended and how long it took. A press opens them,
// once there is something of them to open.
export function RoundsRail({ task, go }: { task: TaskView; go?: () => void }) {
  const rounds = task.rounds ?? [];
  if (!rounds.length) return null;
  const runs = task.state === "running" || task.state === "stopping";
  const line = "-mx-2 flex h-8 w-[calc(100%+16px)] items-center gap-2 rounded-app-row px-2 text-start";
  return (
    <div data-rounds="">
      <H3 more={rounds.length}>{t("detail.tab.rounds")}</H3>
      {rounds.toReversed().map((r) => {
        const [how, says] = endOf(r, runs && r === rounds.at(-1));
        const [Icon, color] = ends[how];
        const shown = (
          <>
            <Icon className={cn("size-3.5 shrink-0", color)} />
            <span className="shrink-0">{t("detail.round", { n: r.number })}</span>
            <span className="min-w-0 flex-1 truncate text-app-mut first-letter:uppercase" title={says}>
              {says}
            </span>
            {lasted(r) >= 60 && <span className="shrink-0 text-app-mut text-app-sm tabular-nums">{took(lasted(r))}</span>}
          </>
        );
        return go ? (
          <button className={cn(line, "cursor-pointer hover:bg-app-hov phone:h-app-touch", focus)} key={r.number} onClick={go} type="button">
            {shown}
          </button>
        ) : (
          <div className={line} key={r.number}>
            {shown}
          </div>
        );
      })}
    </div>
  );
}

export function Rounds({ task }: { task: TaskView }) {
  const rounds = roundsOf(task);
  return (
    <div className="[&>section:first-child>h3]:mt-0">
      {rounds.toReversed().map((r) => {
        const green = (r.gates || []).every((g) => g.passed || g.skipped);
        const under = !r.review && task.state === "running" && r === rounds.at(-1);
        const noVerdict = r.review?.problem;
        const how = noVerdict ? "noVerdict" : r.review ? (r.review.approved ? "approved" : "back") : under ? "under" : "short";
        return (
          <section key={r.number}>
            <H3 more={t(`detail.round.${how}`)}>{t("detail.round", { n: r.number })}</H3>
            <div className={box}>
              {!!r.gates?.length && (
                <div className={item}>
                  {green ? <CircleCheck className="size-4 shrink-0 text-app-green" /> : <X className="size-4 shrink-0 text-app-red" />}
                  <span className="min-w-0 flex-1">{t(green ? "detail.round.built" : "detail.round.broken")}</span>
                  <span className="shrink-0 text-app-mut text-app-sm">{tn("detail.round.checks", r.gates.length)}</span>
                </div>
              )}
              {r.trial_stands && r.review?.since && (
                <div className={item}>
                  <History className="size-4 shrink-0 text-app-mut" />
                  <span className="min-w-0 flex-1">{t("detail.round.stands", { sha: r.review.since.slice(0, 7) })}</span>
                </div>
              )}
              {r.review?.findings?.map((f, i) => (
                <div className={cn(item, "items-start")} key={i}>
                  <span className={severityChip(f.severity)}>{severitySays(f.severity)}</span>
                  <div className="min-w-0 flex-1">
                    <Markdown className={prose} text={f.problem} />
                    <p className="mt-0.5 break-all font-mono text-app-mut text-app-sm">{f.file + (f.line ? ":" + f.line : "")}</p>
                  </div>
                </div>
              ))}
              {r.review && (
                <div className={cn(item, "items-start")}>
                  {noVerdict ? (
                    <X className="mt-0.5 size-4 shrink-0 text-app-red" />
                  ) : r.review.approved ? (
                    <ShieldCheck className="mt-0.5 size-4 shrink-0 text-app-green" />
                  ) : (
                    <Undo2 className="mt-0.5 size-4 shrink-0 text-app-amber" />
                  )}
                  <div className="min-w-0 flex-1">
                    {noVerdict && <p>{whyText(noVerdict)}</p>}
                    {(r.review.summary || !noVerdict) && (
                      <Markdown className={prose} text={r.review.summary || t(r.review.approved ? "detail.round.fine" : "detail.round.returned")} />
                    )}
                    {r.review.since && <p className="mt-0.5 text-app-mut text-app-sm">{sinceText(r.review)}</p>}
                  </div>
                </div>
              )}
              {!!r.harness?.length && <Harness runs={r.harness} />}
            </div>
          </section>
        );
      })}
    </div>
  );
}

export function Datum({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid min-h-8 grid-cols-[96px_minmax(0,1fr)] items-center gap-2">
      <dt className="text-app-mut">{label}</dt>
      <dd className="flex min-w-0 items-center gap-1.75 [&_svg]:size-3.5 [&_svg]:shrink-0">{children}</dd>
    </div>
  );
}

// From is the scheduled task or the guard that made a work, and leads to it while it is there.
function From({ is, of }: { is: "schedule" | "watch"; of: { id: string; name?: string } }) {
  return (
    <Datum label={t("auto.from")}>
      <Repeat />
      {of.name ? (
        <a className={cn("min-w-0 truncate underline decoration-app-line2 underline-offset-3", focus)} data-from={is} {...link(autoAddress({ work: `${is}:${of.id}` }))}>
          {of.name}
        </a>
      ) : (
        <span className="text-app-mut" data-from={is}>
          {t(`auto.from.${is}`)}
        </span>
      )}
    </Datum>
  );
}

// Rail is what a work is: under the rest, or at its right on the whole screen.
// waits is what is changed of one that waits to start, in the place of where it runs.
export function Rail({ work, projects, project, state, waits }: { work: Work; projects: FrameData["projects"]; project: string; state: ReactNode; waits?: ReactNode }) {
  const { task, pull } = work;
  const on = pullOf(work);
  const repo = task?.repo || on?.repo;
  const branch = pull?.head || task?.branch;
  const issue = task?.issue;
  const runs = task?.state === "running" || task?.state === "stopping";
  const when = task?.ended;
  const worked = (task?.rounds ?? []).reduce((n, r) => n + lasted(r), 0);
  return (
    <dl data-rail="">
      <Datum label={t("detail.state")}>
        {state}
        {pull && undoneOf(pull) && (
          <span className="min-w-0 truncate text-app-mut" data-undone="">
            {undoneOf(pull)}
          </span>
        )}
      </Datum>
      <Datum label={t("detail.project")}>
        {project && <ProjectMark name={project} />}
        <span className="truncate">{project}</span>
      </Datum>
      {repo && (
        <Datum label={t("prs.repo")}>
          <span className="min-w-0 py-1 wrap-anywhere" data-repo="" title={repo}>
            {repoName(projects, repo)}
          </span>
        </Datum>
      )}
      {issue && (
        <Datum label={t("detail.issue")}>
          <SourceMark kind={sourceOf(issue, task.issue_kind)} />
          <span className="truncate">{issue}</span>
        </Datum>
      )}
      {on && (
        <Datum label="PR">
          <GitPullRequest />
          <a className={cn("underline decoration-app-line2 underline-offset-3", focus)} href={on.url} rel="noreferrer" target="_blank">
            {on.number}
          </a>
        </Datum>
      )}
      {task?.report_only && (
        <Datum label={t("auto.f.ends")}>
          <FileText />
          <span className="truncate">{t("auto.ends.report")}</span>
        </Datum>
      )}
      {!task && pull && <Datum label={t("detail.author")}>{pull.author}</Datum>}
      {task?.scheduled && <From is="schedule" of={task.scheduled} />}
      {task?.guard && <From is="watch" of={task.guard} />}
      {branch && (
        <Datum label={t("detail.branch")}>
          <GitBranch />
          <span className="truncate font-mono text-app-sm">{branch}</span>
        </Datum>
      )}
      {waits}
      {task && !waits && (
        <Datum label={t("detail.where")}>
          <PlaceIcon machine={placeOf(task.machine || "server")} size={14} />
          <span className="truncate">{placeName(placeOf(task.machine || "server"))}</span>
        </Datum>
      )}
      {(when || pull) && <Datum label={t("detail.when")}>{ago((when ?? pull?.created)!)}</Datum>}
      {runs ? (
        <Datum label={t("detail.lasts")}>
          <Clock since={task.started} />
        </Datum>
      ) : (
        worked >= 60 && <Datum label={t("detail.time")}>{took(worked)}</Datum>
      )}
      {!!task?.cost?.usd && <Datum label={t("detail.cost")}>{usd(task.cost.usd)}</Datum>}
    </dl>
  );
}
