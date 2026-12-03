import {
  ArrowUpRight,
  BookOpen,
  Bot,
  CalendarClock,
  ChevronDown,
  ChevronRight,
  CircleAlert,
  CircleCheck,
  CircleX,
  Clock,
  FileText,
  FolderGit2,
  GitMerge,
  GitPullRequest,
  ListChecks,
  MessageCircleQuestionMark,
  Pause,
  Plus,
  Rocket,
  Scale,
  Search,
  Settings2,
  ShieldAlert,
  ShieldCheck,
  ShieldQuestionMark,
  Sparkle,
  TriangleAlert,
  Undo2,
  X,
  type LucideIcon,
} from "lucide-react";
import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  api,
  changed,
  drafted,
  useData,
  type AutoMerge,
  type NextRelease,
  type Proposal,
  type PullLine,
  type PullQuestions,
  type PullView,
  type Release,
  type Status,
  type TaskLine,
  type TaskView,
} from "../api";
import { askOf, askTool, type ClaudeChat } from "../chat";
import { AskCard, askTitle } from "../components/ChatAsk";
import { Chip, type Tone } from "../components/Chip";
import { Decide } from "../components/Decision";
import { guardNoticeText } from "../components/Guards";
import { librarianWords } from "../components/Librarian";
import { DoneWhen } from "../components/DoneWhen";
import { Reply } from "../components/GoOn";
import { Kbd } from "../components/Kbd";
import { Keys } from "../components/Keys";
import { Markdown } from "../components/Markdown";
import { PlanRings, PlanWeek, planRead } from "../components/Plan";
import { openStart } from "../components/StartPanel";
import { ProposalCard } from "../components/Proposal";
import { PullDecisions } from "../components/PullDecision";
import type { Activity as PullActivity } from "../components/PullActivity";
import { Activity, setPaused } from "../components/Queue";
import { RepoChooser } from "../components/RepoChooser";
import { SecretForm } from "../components/SecretForm";
import { SetupSuggestion, type SuggestionLine } from "../components/SetupSuggestion";
import { Skeleton } from "../components/Skeleton";
import { Tile } from "../components/Tile";
import { toast } from "../components/Toast";
import { Undo } from "../components/Undo";
import { at as clockAt, short, shortRepo, stopText, usd, whyText } from "../format";
import { locale, t, tn, type Key } from "../i18n";
import { runSays } from "../librarian";
import { scoped, useProject } from "../project";
import { link, navigate, usePath } from "../router";
import { nextPath } from "./NextRelease";
import { reviewPath } from "./Review";
import { taskPath, type TaskTab } from "../tasktab";

// The inbox has three views: what only the user can decide (waits), what kamar tells them in the last week (notices)
// and the pull requests kamar merged by itself (alone), each unseen until the user marks it seen. The view and its
// filter go in the address, and whatever is picked opens beside the list with what it takes to decide it.

type View = "waits" | "notices" | "alone";

// A wait is of one of four types: someone else's pull request, a release to ship, a pull request of one of kamar's
// tasks, or something kamar asks.
type WaitType = "others" | "releases" | "kamar" | "questions";

export type Wait =
  | { key: string; type: WaitType; repo?: string; kind: "pull"; at: string; pull: PullLine }
  | { key: string; type: WaitType; repo?: string; kind: "ask" | "task"; at: string; task: TaskLine }
  | { key: string; type: WaitType; repo?: string; kind: "scheduled"; at: string; task: TaskLine }
  | { key: string; type: WaitType; repo?: string; kind: "proposal"; at: string; proposal: Proposal }
  | { key: string; type: WaitType; repo?: string; kind: "setup"; at: string; setup: SuggestionLine }
  | { key: string; type: WaitType; repo?: string; kind: "chat"; at: string; chat: ClaudeChat & { asks: NonNullable<ClaudeChat["asks"]> } }
  | { key: string; type: WaitType; repo?: string; kind: "release"; at: string; pulls: PullLine[]; last: Release; holder?: string; stopped?: string }
  | { key: string; type: WaitType; repo?: string; kind: "decisions"; at: string; decisions: PullQuestions };

type NoticeKind = "tasks" | "releases" | "kamar";

// Notice is something kamar tells the user. Its key starts with notice:, which the server keeps a week; asks, when it
// asks the user for something, says what they can do about it.
interface Notice {
  key: string;
  kind: NoticeKind;
  group: string;
  tone: Tone;
  icon: LucideIcon;
  title: string;
  detail?: string;
  place?: string;
  at: string;
  to?: string;
  task?: TaskLine;
  asks?: { what: string; steps?: string[]; act: { label: string; to?: string; run?: () => Promise<void> } };
}

interface Happened {
  tasks_ended: TaskLine[];
  releases: Release[];
}

interface Marks {
  read: string[];
  gone: string[];
}

export interface InboxData {
  status?: Status;
  error?: string;
  waits: Wait[];
  notices: Notice[];
  alone: PullLine[];
  // unseen are the keys of the pull requests of alone the user has not marked seen; empty until their marks load.
  unseen: Set<string>;
  read: Set<string>;
  gone: number;
  mark: (change: { read?: string[]; unread?: string[]; gone?: string[]; back?: string[] }) => void;
  hiddenWaits: string[];
  // ready says everything the inbox reads has loaded once, or failed to; missing says what failed, by its address.
  ready: boolean;
  missing: string[];
  // chats is how many conversations wait for the user.
  chats: number;
}

const day = 86400000;
const week = 7 * day;

// aloneKey is the key a pull request merged alone is marked seen with, as read.
function aloneKey(p: PullLine): string {
  return "alone:" + p.pull;
}

// useInbox gathers what the inbox shows, only while on is set; the inbox's sidebar and its page share it. What comes
// from a repository no longer in kamar's configuration is left out.
export function useInbox(on: boolean): InboxData {
  const project = useProject();
  const { data: status, error } = useData<Status>(on ? scoped("/status", project) : null);
  const { data: whole, error: wholeError } = useData<Proposal[]>(on ? "/proposals" : null);
  const { data: suggestions, error: suggestionsError } = useData<SuggestionLine[]>(on ? "/suggestions" : null);
  const { data: releases, error: releasesError } = useData<Release[]>(on ? scoped("/releases?limit=200", project) : null);
  const { data: merged, error: mergedError } = useData<PullLine[]>(on ? scoped("/pulls?state=merged&limit=200", project) : null);
  const { data: open, error: openError } = useData<PullLine[]>(on ? scoped("/pulls?state=open&limit=500", project) : null);
  // The inbox shows each task ended whole, as list_tasks has it: what_happened gives a line of each unless asked whole.
  const { data: happened, error: happenedError } = useData<Happened>(on ? scoped("/happened?since=7d&whole=true", project) : null);
  const { data: saved, error: savedError, reload } = useData<Marks>(on ? "/inbox/marks" : null);
  const { data: decided, error: decidedError } = useData<PullQuestions[]>(on ? "/decisions" : null);
  const { data: chats } = useData<ClaudeChat[]>(on ? "/chats?state=waiting" : null);
  // Marks the user made on this device show at once, before the server answers.
  const [pending, setPending] = useState<{ read: Map<string, boolean>; gone: Map<string, boolean> }>({ read: new Map(), gone: new Map() });

  const mark = (change: { read?: string[]; unread?: string[]; gone?: string[]; back?: string[] }) => {
    setPending((p) => {
      const read = new Map(p.read);
      const gone = new Map(p.gone);
      change.read?.forEach((k) => read.set(k, true));
      change.unread?.forEach((k) => read.set(k, false));
      change.gone?.forEach((k) => gone.set(k, true));
      change.back?.forEach((k) => gone.set(k, false));
      return { read, gone };
    });
    api<Marks>("/inbox/marks", change)
      .then(() => reload())
      .catch((e: Error) => toast(e.message, { kind: "error" }));
  };

  return useMemo(() => {
    const loads: [unknown, string | undefined, string][] = [
      [status, error, "/status"],
      [whole, wholeError, "/proposals"],
      [suggestions, suggestionsError, "/suggestions"],
      [releases, releasesError, "/releases"],
      [merged, mergedError, "/pulls?state=merged"],
      [open, openError, "/pulls?state=open"],
      [happened, happenedError, "/happened"],
      [saved, savedError, "/inbox/marks"],
      [decided, decidedError, "/decisions"],
    ];
    const read = new Set(saved?.read || []);
    const gone = new Set(saved?.gone || []);
    for (const [k, v] of pending.read) v ? read.add(k) : read.delete(k);
    for (const [k, v] of pending.gone) v ? gone.add(k) : gone.delete(k);
    const known = new Set((status?.repos || []).map((r) => r.repo.toLowerCase()));
    const kept = (repo?: string) => !repo || known.has(repo.toLowerCase());
    const repoOf = (pull: string) => pull.split("#")[0];

    const all: Wait[] = [];
    if (status) {
      for (const task of status.waiting_for_user.filter((x) => kept(x.repo)))
        all.push({ key: `ask:${task.id}:${task.question || task.secret || ""}`, type: "questions", repo: task.repo, kind: "ask", at: task.ended || task.created, task });
      for (const task of status.ended_last_day.filter((x) => x.state === "needs_human" && kept(x.repo)))
        all.push({ key: `task:${task.id}:${task.ended || ""}`, type: "questions", repo: task.repo, kind: "task", at: task.ended || task.created, task });
      for (const task of (status.asking_ok || []).filter((x) => kept(x.repo)))
        all.push({ key: `scheduled:${task.id}`, type: "questions", repo: task.repo, kind: "scheduled", at: task.created, task });
      for (const p of status.proposals_waiting || []) {
        const proposal = whole?.find((w) => w.id === p.id) || p;
        all.push({ key: `proposal:${p.id}`, type: "questions", kind: "proposal", at: p.created, proposal });
      }
      for (const chat of chats || [])
        if (chat.asks) all.push({ key: `chat:${chat.id}:${chat.asks.request}`, type: "questions", kind: "chat", at: chat.asks.at, chat: { ...chat, asks: chat.asks } });
      // The decisions of a pull request wait together, in one row, as long as one is unanswered, left to talk over, or
      // has a comment that waits for the user's OK; the key changes with a new decision, not with an answer, as the
      // server's summary counts it.
      for (const pq of (decided || []).filter((x) => kept(x.repo)))
        all.push({
          key: `decisions:${pq.pull}:${pq.questions.map((q) => q.id).join(",")}`,
          type: "questions",
          repo: pq.repo,
          kind: "decisions",
          at: pq.updated,
          decisions: pq,
        });
      for (const setup of (suggestions || []).filter((x) => x.state === "ready" && kept(x.repo)))
        all.push({ key: `setup:${setup.source}:${setup.at}`, type: "questions", repo: setup.repo, kind: "setup", at: setup.at, setup });
      for (const pull of (open || status.pending_merge.newest).filter((p) => kept(repoOf(p.pull))))
        all.push({
          key: `pull:${pull.pull}:${pull.additions}:${pull.deletions}:${pull.state}`,
          type: pull.task || pull.reverts ? "kamar" : "others",
          repo: repoOf(pull.pull),
          kind: "pull",
          at: pull.created,
          pull,
        });
      // The next release of a repository waits once a pull request merged after its latest release; one that ships on
      // each merge has none.
      const latest = new Map<string, Release>();
      for (const r of releases || []) if (!latest.has(r.repo) && kept(r.repo) && !onMerge(status, r.repo)) latest.set(r.repo, r);
      for (const [repo, last] of latest) {
        const shipped = new Set((releases || []).filter((r) => r.repo === repo).flatMap((r) => r.pulls.map((p) => p.number)));
        const pulls = (merged || []).filter((p) => p.pull.startsWith(repo + "#") && !shipped.has(Number(p.pull.split("#")[1])) && new Date(p.merged || 0) > new Date(last.at));
        if (!pulls.length) continue;
        const held = status.releases_held?.find((h) => h.repo === repo)?.holder;
        const holder = held ? (held.you ? t("inbox.release.you") : held.by.session || held.by.machine || held.who) : undefined;
        const ci = status.repos.find((r) => r.repo === repo)?.ci;
        const stopped = ci?.state === "failing" ? t("inbox.release.ciFailing", { branch: ci.branch }) : undefined;
        all.push({ key: `release:${repo}:${pulls.length}`, type: "releases", repo, kind: "release", at: pulls[pulls.length - 1].merged || last.at, pulls, last, holder, stopped });
      }
    }
    const hiddenWaits = all.filter((w) => gone.has(w.key)).map((w) => w.key);
    const waits = all.filter((w) => !gone.has(w.key));

    // What merged alone shows for a week, and longer while the user has not seen it.
    const thisWeek = (p: PullLine) => Date.now() - new Date(p.merged || 0).getTime() < week;
    const alone = (merged || []).filter((p) => p.merged_alone && kept(repoOf(p.pull)) && (thisWeek(p) || (saved && !read.has(aloneKey(p)))));
    const unseen = new Set(saved ? alone.filter((p) => !read.has(aloneKey(p))).map(aloneKey) : []);
    const notices = status ? noticesOf(status, happened, alone.filter(thisWeek), suggestions, all, kept) : [];
    const shown = notices.filter((n) => !gone.has(n.key));
    return {
      status,
      error,
      waits,
      notices: shown,
      alone,
      unseen,
      read,
      gone: notices.length - shown.length,
      mark,
      hiddenWaits,
      ready: loads.every(([data, why]) => data !== undefined || !!why),
      missing: loads.flatMap(([data, why, name]) => (data === undefined && why ? [name] : [])),
      chats: (chats || []).filter((c) => c.asks).length,
    };
  }, [
    status,
    error,
    whole,
    suggestions,
    releases,
    merged,
    open,
    happened,
    saved,
    pending,
    decided,
    chats,
    wholeError,
    suggestionsError,
    releasesError,
    mergedError,
    openError,
    happenedError,
    savedError,
    decidedError,
  ]);
}

// noticesOf is what kamar has to tell from the last week, newest first.
function noticesOf(
  status: Status,
  happened: Happened | undefined,
  alone: PullLine[],
  suggestions: SuggestionLine[] | undefined,
  waits: Wait[],
  kept: (repo?: string) => boolean,
): Notice[] {
  const out: Notice[] = [];
  const since = Date.now() - week;
  const recent = (when?: string) => !!when && new Date(when).getTime() >= since;
  const waiting = new Set(waits.map((w) => (w.kind === "ask" || w.kind === "task" ? w.task.id : "")));
  if (status.queue_paused_since)
    out.push({
      key: "notice:paused:" + status.queue_paused_since,
      kind: "kamar",
      group: "paused",
      tone: "orange",
      icon: Pause,
      title: t("queue.paused"),
      detail: status.queue_paused_why,
      at: status.queue_paused_since,
      asks: { what: t("inbox.ask.paused"), act: { label: t("queue.resume"), run: () => setPaused(false) } },
    });
  // A release waiting to ship whose deploy stops because the CI of its branch fails asks for the user.
  for (const w of waits) {
    if (w.kind !== "release" || !w.stopped) continue;
    const ci = status.repos.find((r) => r.repo === w.repo)?.ci;
    if (!ci) continue;
    out.push({
      key: `notice:stopped:${w.repo}:${ci.branch}:${ci.since}`,
      kind: "releases",
      group: "stopped",
      tone: "red",
      icon: TriangleAlert,
      title: t("inbox.notice.stopped", { repo: shortRepo(w.repo!) }),
      detail: w.stopped,
      place: shortRepo(w.repo!),
      at: recent(ci.since) ? ci.since : ci.read,
      to: nextPath(w.repo!),
      asks: {
        what: t("inbox.ask.stopped", { branch: ci.branch, n: w.pulls.length }),
        steps: ci.url ? [t("inbox.ask.stopped.fix"), t("inbox.ask.stopped.then")] : undefined,
        act: ci.url
          ? { label: t("inbox.act.seeCI"), run: async () => void window.open(ci.url, "_blank", "noopener") }
          : { label: t("inbox.act.seeRelease"), to: nextPath(w.repo!) },
      },
    });
  }
  // A guard that went off tells what it found and what it did, once.
  for (const n of status.guard_notices || []) {
    if (n.repo && !kept(n.repo)) continue;
    const said = guardNoticeText(n);
    out.push({
      key: "notice:guard:" + n.seq,
      kind: "kamar",
      group: "guard",
      tone: said.tone,
      icon: n.kind === "stale_pulls" ? GitPullRequest : ShieldAlert,
      title: said.title,
      detail: said.detail,
      place: [n.repo && shortRepo(n.repo), n.name].filter(Boolean).join(" · "),
      at: n.at,
      to: n.task ? "/tasks/" + n.task : n.kind === "stale_pulls" && n.url ? pullURL(n.url) : "/tasks?tab=schedules&guard=" + n.guard,
    });
  }
  // What the librarian did with the brain, once a run.
  for (const r of status.librarian_runs || []) {
    const said = runSays(r, librarianWords);
    out.push({
      key: "notice:librarian:" + r.at,
      kind: "kamar",
      group: "librarian",
      tone: r.undone ? "gray" : "blue",
      icon: BookOpen,
      title: said.title,
      detail: said.detail,
      place: t("inbox.librarian"),
      at: r.at,
      to: "/memory/corrections",
    });
  }
  // An automatic task whose task before it ended without getting in waits for the user again.
  for (const task of (status.demoted || []).filter((x) => kept(x.repo) && x.demoted))
    out.push({
      key: `notice:demoted:${task.id}:${task.demoted!.at}`,
      kind: "tasks",
      group: "demoted",
      tone: "orange",
      icon: TriangleAlert,
      title: t("inbox.notice.demoted", { task: quoted(task.task) }),
      detail: t("inbox.notice.demotedWhy", { id: task.demoted!.after, state: task.demoted!.state ? t(("state." + task.demoted!.state) as "state.failed") : t("start.removed") }),
      place: shortRepo(task.repo),
      at: task.demoted!.at,
      to: "/tasks/" + task.id,
      task,
      asks: { what: t("inbox.ask.demoted"), act: { label: t("start.open"), run: async () => openStart(task) } },
    });
  const plan = status.plan;
  if (plan?.held_until)
    out.push({
      key: "notice:held:" + plan.held_until,
      kind: "kamar",
      group: "held",
      tone: "orange",
      icon: Clock,
      title: t("plan.heldShort"),
      detail: planRead(plan),
      at: plan.as_of,
      to: "/agents",
    });
  for (const task of status.running.filter((x) => kept(x.repo)))
    out.push({
      key: "notice:run:" + task.id,
      kind: "tasks",
      group: "run",
      tone: "yellow",
      icon: Clock,
      title: t("inbox.notice.running", { task: quoted(task.task) }),
      detail: task.round ? tn("inbox.notice.round", task.round) : undefined,
      place: [shortRepo(task.repo), task.machine].filter(Boolean).join(" · "),
      at: task.started || task.created,
      to: "/tasks/" + task.id,
      task,
    });
  const ended = new Map<string, TaskLine>();
  for (const task of [...(happened?.tasks_ended || []), ...status.ended_last_day]) if (!ended.has(task.id)) ended.set(task.id, task);
  for (const task of ended.values()) {
    if (!recent(task.ended) || !kept(task.repo) || waiting.has(task.id)) continue;
    const base = { kind: "tasks" as const, place: shortRepo(task.repo) + (task.issue ? " · " + task.issue : ""), at: task.ended!, to: taskPath(task.id, partFor(task.why)), task };
    const name = quoted(task.task);
    const unpublished = task.why?.includes("publishing:") ? task.why.slice(task.why.indexOf("publishing:") + "publishing:".length).trim() : undefined;
    if (task.state === "done" && !task.pr && task.wants_pr && !task.publishing && unpublished !== undefined) {
      out.push({
        ...base,
        key: "notice:unpublished:" + task.id,
        group: "unpublished",
        tone: "red",
        icon: CircleAlert,
        title: t("inbox.notice.unpublished", { task: name }),
        detail: unpublished,
        asks: {
          what: t("inbox.ask.unpublished", { why: unpublished }),
          steps: [t("inbox.ask.unpublished.fix"), t("inbox.ask.unpublished.again")],
          act: {
            label: t("inbox.act.publish"),
            run: async () => {
              await api(`/tasks/${task.id}/publish`, {});
              changed();
              toast(t("inbox.published"), { sub: task.task });
            },
          },
        },
      });
    } else if (task.state === "done" && task.report_only) {
      const said = [task.proposed_issues ? tn("inbox.notice.reportIssues", task.proposed_issues) : "", task.left_files ? tn("inbox.notice.reportLeft", task.left_files) : ""];
      out.push({
        ...base,
        to: taskPath(task.id),
        key: "notice:end:" + task.id,
        group: "report",
        tone: task.left_files ? "orange" : "green",
        icon: FileText,
        title: t("inbox.notice.report", { task: name }),
        detail: said.filter(Boolean).join(" · ") || undefined,
      });
    } else if (task.state === "done") {
      const pr = task.pr?.match(/\/pull\/(\d+)/)?.[1];
      out.push({
        ...base,
        key: "notice:end:" + task.id,
        group: "done",
        tone: "green",
        icon: CircleCheck,
        title: t("inbox.notice.done", { task: name }),
        detail: pr ? t(task.pr_state === "merged" ? "inbox.notice.prMerged" : "inbox.notice.pr", { n: pr }) : undefined,
      });
    } else if (task.state === "failed" || task.state === "needs_human") {
      out.push({
        ...base,
        key: "notice:end:" + task.id,
        group: task.state,
        tone: "red",
        icon: task.state === "failed" ? CircleX : TriangleAlert,
        title: t(task.state === "failed" ? "inbox.notice.failed" : "inbox.notice.needsHuman", { task: name }),
        detail: stopText(task) || whyText(task.why),
        asks: { what: t(task.state === "failed" ? "inbox.ask.failed" : "inbox.ask.needsHuman"), act: { label: t("inbox.act.openTask"), to: taskPath(task.id, partFor(task.why)) } },
      });
    } else {
      out.push({
        ...base,
        key: "notice:end:" + task.id,
        group: "ended",
        tone: "gray",
        icon: CircleCheck,
        title: t("inbox.notice.ended", { task: name }),
        detail: stopText(task) || whyText(task.why),
      });
    }
  }
  for (const p of alone)
    out.push({
      key: "notice:alone:" + p.pull,
      kind: "tasks",
      group: "alone",
      tone: "green",
      icon: GitMerge,
      title: t("inbox.notice.alone", { title: quoted(p.title) }),
      detail: "#" + p.pull.split("#")[1],
      place: shortRepo(p.pull.split("#")[0]),
      at: p.merged || p.created,
      to: pullPath(p.pull),
    });
  for (const r of happened?.releases || [])
    if (recent(r.at) && kept(r.repo) && !onMerge(status, r.repo))
      out.push({
        key: "notice:release:" + r.repo + ":" + r.name,
        kind: "releases",
        group: "release",
        tone: "blue",
        icon: Rocket,
        title: t("inbox.notice.release", { name: r.name, repo: shortRepo(r.repo) }),
        detail: tn("releases.pullsN", r.pulls.length),
        place: shortRepo(r.repo),
        at: r.at,
        to: `/releases/${r.repo}/${encodeURIComponent(r.name)}`,
      });
  for (const s of (suggestions || []).filter((x) => x.state === "detecting"))
    out.push({
      key: "notice:detect:" + s.source,
      kind: "kamar",
      group: "detect",
      tone: "gray",
      icon: Settings2,
      title: t("suggest.reading", { repo: s.repo }),
      place: shortRepo(s.repo),
      at: s.at,
    });
  return out.sort((a, b) => b.at.localeCompare(a.at));
}

// onMerge says whether a repository ships on each merge, with no release to wait for nor to tell.
function onMerge(status: Status, repo: string): boolean {
  return status.repos.some((r) => r.on_merge && r.repo.toLowerCase() === repo.toLowerCase());
}

function quoted(text: string): string {
  return "«" + firstLine(text) + "»";
}

function firstLine(text: string): string {
  return text.split("\n")[0].replace(/^#+\s*/, "");
}

function pullPath(pull: string): string {
  return "/pulls/" + pull.replace("#", "/");
}

// pullURL is where the app shows a pull request GitHub's address names.
function pullURL(url: string): string {
  const m = url.match(/github\.com\/([^/]+\/[^/]+)\/pull\/(\d+)/);
  return m ? pullPath(m[1] + "#" + m[2]) : url;
}

// Where the inbox is: its view and its filter, as the address says.

interface Place {
  view: View;
  type: WaitType | "";
  repo: string;
  filter: NoticeFilter;
}

type NoticeFilter = "all" | "unread" | "asks" | NoticeKind;

const views: View[] = ["waits", "notices", "alone"];
const waitTypes: WaitType[] = ["others", "releases", "kamar", "questions"];
const noticeKinds: NoticeKind[] = ["tasks", "releases", "kamar"];

function placeOf(path: string): Place {
  const q = new URLSearchParams(path.split("?")[1] || "");
  const view = views.find((v) => v === q.get("view")) || "waits";
  const type = waitTypes.find((x) => x === q.get("type")) || "";
  const filter = (["unread", "asks", ...noticeKinds] as NoticeFilter[]).find((x) => x === q.get("show")) || "all";
  return { view, type: view === "waits" ? type : "", repo: view === "waits" ? q.get("repo") || "" : "", filter: view === "notices" ? filter : "all" };
}

function pathOf(p: Partial<Place>): string {
  const q = new URLSearchParams();
  if (p.view && p.view !== "waits") q.set("view", p.view);
  if (p.type) q.set("type", p.type);
  if (p.repo) q.set("repo", p.repo);
  if (p.filter && p.filter !== "all") q.set("show", p.filter);
  return "/" + (q.size ? "?" + q : "");
}

function usePlace(): Place {
  return placeOf(usePath());
}

const typeKeys: Record<WaitType, Key> = {
  others: "inbox.type.others",
  releases: "inbox.type.releases",
  kamar: "inbox.type.kamar",
  questions: "inbox.type.questions",
};

const typeIcons: Record<WaitType, LucideIcon> = { others: GitPullRequest, releases: Rocket, kamar: GitPullRequest, questions: MessageCircleQuestionMark };
const typeTones: Record<WaitType, Tone> = { others: "green", releases: "blue", kamar: "purple", questions: "accent" };

const kindKeys: Record<NoticeKind, Key> = { tasks: "inbox.kind.tasks", releases: "inbox.kind.releases", kamar: "inbox.kind.kamar" };
const kindTones: Record<NoticeKind, Tone> = { tasks: "green", releases: "blue", kamar: "gray" };

// waitsIn are the waits the list shows with a type and a repository picked, either one empty for any.
function waitsIn(waits: Wait[], type: WaitType | "", repo: string): Wait[] {
  return waits.filter((w) => (!type || w.type === type) && (!repo || w.repo === repo));
}

function noticesIn(notices: Notice[], filter: NoticeFilter, read: Set<string>): Notice[] {
  switch (filter) {
    case "all":
      return notices;
    case "unread":
      return notices.filter((n) => !read.has(n.key));
    case "asks":
      return notices.filter((n) => n.asks);
    default:
      return notices.filter((n) => n.kind === filter);
  }
}

// InboxNav is the inbox's sidebar: search and a new task, its three views with how many each holds, the filters of
// the view open, each with how many the list would show, what kamar is doing and the plan.
export function InboxNav({ inbox, onSearch, onNewTask }: { inbox: InboxData; onSearch: () => void; onNewTask: () => void }) {
  const place = usePlace();
  const { waits, notices, read, status } = inbox;
  const unread = notices.filter((n) => !read.has(n.key)).length;
  const repos = (status?.repos || []).map((r) => r.repo);
  const go = (p: Partial<Place>) => navigate(pathOf(p), true);
  return (
    <>
      <div className="side-tools">
        <button className="search-btn" onClick={onSearch}>
          <Search size={14} /> {t("palette.search")}
          <Keys k={["Mod", "K"]} />
        </button>
        <button className="square-btn" onClick={onNewTask} title={t("task.new") + " (C)"} aria-label={t("task.new")}>
          <Plus size={15} />
        </button>
      </div>
      <NavItem on={place.view === "waits"} dot="accent" label={t("inbox.waits")} count={waits.length} hot onClick={() => go({ view: "waits" })} />
      <NavItem
        on={place.view === "notices"}
        dot="blue"
        label={t("inbox.notices")}
        count={unread}
        countText={unread ? tn("inbox.unreadN", unread) : "0"}
        hot
        onClick={() => go({ view: "notices" })}
      />
      <NavItem
        on={place.view === "alone"}
        dot="green"
        label={t("inbox.alone")}
        count={inbox.unseen.size}
        countText={inbox.unseen.size ? tn("inbox.unseenN", inbox.unseen.size) : "0"}
        hot
        onClick={() => go({ view: "alone" })}
      />
      {place.view === "waits" && (
        <>
          <div className="side-label">{t("inbox.byType")}</div>
          {waitTypes.map((type) => {
            const Icon = typeIcons[type];
            return (
              <NavItem
                key={type}
                on={place.type === type}
                icon={<Icon size={15} className={"ib-tone-" + typeTones[type]} />}
                label={t(typeKeys[type])}
                count={waitsIn(waits, type, place.repo).length}
                onClick={() => go({ view: "waits", type: place.type === type ? "" : type, repo: place.repo })}
              />
            );
          })}
          {repos.length > 0 && <div className="side-label">{t("inbox.byProject")}</div>}
          {repos.map((repo) => (
            <NavItem
              key={repo}
              on={place.repo === repo}
              icon={<span className="ib-repo-mark">{shortRepo(repo).slice(0, 1)}</span>}
              label={shortRepo(repo)}
              title={repo}
              count={waitsIn(waits, place.type, repo).length}
              onClick={() => go({ view: "waits", type: place.type, repo: place.repo === repo ? "" : repo })}
            />
          ))}
        </>
      )}
      {place.view === "notices" && (
        <>
          <div className="side-label">{t("inbox.notices")}</div>
          {(["unread", "asks", "all"] as NoticeFilter[]).map((f) => (
            <NavItem
              key={f}
              on={place.filter === f}
              label={t(("inbox.show." + f) as Key)}
              count={noticesIn(notices, f, read).length}
              onClick={() => go({ view: "notices", filter: f })}
              sub
            />
          ))}
          <div className="side-label">{t("inbox.byKind")}</div>
          {noticeKinds.map((k) => (
            <NavItem
              key={k}
              on={place.filter === k}
              dot={kindTones[k]}
              square
              label={t(kindKeys[k])}
              count={noticesIn(notices, k, read).length}
              onClick={() => go({ view: "notices", filter: k })}
            />
          ))}
        </>
      )}
      <div className="side-foot">
        {place.view === "notices" && (
          <p className="ib-side-note">
            {t("inbox.noticesLast")} <Kbd k="E" /> {t("inbox.noticesLastE")}
          </p>
        )}
        <Activity status={status} />
        {status?.plan && (
          <div className="ib-plan">
            <div className="ib-plan-title">{t("plan.title")}</div>
            <PlanRings plan={status.plan} />
          </div>
        )}
      </div>
    </>
  );
}

function NavItem({
  on,
  dot,
  square,
  icon,
  label,
  title,
  count,
  countText,
  hot,
  sub,
  onClick,
}: {
  on: boolean;
  dot?: Tone;
  square?: boolean;
  icon?: ReactNode;
  label: string;
  title?: string;
  count: number;
  countText?: string;
  hot?: boolean;
  sub?: boolean;
  onClick: () => void;
}) {
  return (
    <button className={"nav ib-nav" + (on ? " on" : "") + (count ? "" : " ib-zero") + (sub ? " sub" : "")} onClick={onClick} title={title} aria-current={on || undefined}>
      {dot && <span className={"ib-nav-dot " + dot + (square ? " square" : "")} />}
      {icon}
      <span className="ib-nav-label">{label}</span>
      <span className={"count" + (hot && count ? " hot" : "")}>{countText ?? count}</span>
    </button>
  );
}

// A row of the list: a wait, a notice, a bundle of notices of the same day and sort, or a pull request merged alone.
type Item = { key: string; wait: Wait } | { key: string; notice: Notice } | { key: string; bundle: Notice[] } | { key: string; pull: PullLine };

// Inbox is the home page: the list of the view picked, with the one picked open beside it. J and K move, Enter opens
// its page, E takes a notice off, M merges the pull request picked, V marks one that merged alone seen, or not.
export function Inbox({ inbox, onNewTask }: { inbox: InboxData; onNewTask: () => void }) {
  const place = usePlace();
  const { status: s, error, waits, notices, alone, unseen, read } = inbox;
  const [picked, setPicked] = useState<string>();
  const [sheet, setSheet] = useState<"" | "open" | "focus">("");
  const [merging, setMerging] = useState<string[]>([]);
  // answering are the rows of the decisions the user just answered, out of the list until their task moves on.
  const [answering, setAnswering] = useState<string[]>([]);
  useEffect(() => setAnswering((a) => (a.some((k) => !waits.some((w) => w.key === k)) ? a.filter((k) => waits.some((w) => w.key === k)) : a)), [waits]);
  const [open, setOpen] = useState<string[]>([]);
  // What this visit read stays in the list of the unread until the filter changes.
  const [keep, setKeep] = useState<Set<string>>(new Set());
  useEffect(() => setKeep(new Set()), [place.view, place.filter]);

  const noCI = (repo: string) => !s?.repos.find((r) => r.repo === repo)?.ci;
  const listed = waitsIn(waits, place.type, place.repo).filter((w) => !merging.includes(w.key) && !answering.includes(w.key));
  const shownNotices = place.filter === "unread" ? notices.filter((n) => !read.has(n.key) || keep.has(n.key)) : noticesIn(notices, place.filter, read);
  const days = useMemo(() => byDay(shownNotices), [shownNotices]);

  const items: Item[] = [];
  if (place.view === "waits") for (const g of groupsOf(listed, noCI)) for (const w of g.waits) items.push({ key: w.key, wait: w });
  if (place.view === "notices")
    for (const d of days)
      for (const row of d.rows) {
        if (row.length === 1) items.push({ key: row[0].key, notice: row[0] });
        else {
          const key = "bundle:" + d.label + ":" + row[0].group;
          items.push({ key, bundle: row });
          if (open.includes(key)) for (const n of row) items.push({ key: n.key, notice: n });
        }
      }
  if (place.view === "alone") for (const p of alone) items.push({ key: aloneKey(p), pull: p });

  const current = items.find((i) => i.key === picked) || items[0];
  const unreadKeys = (i?: Item) => (!i ? [] : "notice" in i ? [i.notice.key] : "bundle" in i ? i.bundle.map((n) => n.key) : []).filter((k) => !read.has(k));

  const phone = () => window.matchMedia("(max-width: 820px)").matches;

  // What shows after the user takes one off is not read until they move to it.
  const shownAfter = useRef<string>(undefined);
  // Opening a notice reads it; the first one, shown before the user picks anything, stays unread.
  const currentKey = current?.key;
  useEffect(() => {
    if (place.view !== "notices" || !current || picked !== current.key || shownAfter.current === current.key) return;
    const keys = unreadKeys(current);
    if (!keys.length) return;
    const timer = window.setTimeout(() => {
      setKeep((k) => new Set([...k, ...keys]));
      inbox.mark({ read: keys });
    }, 600);
    return () => window.clearTimeout(timer);
  }, [currentKey, place.view]);

  const nextOf = (i: Item) => {
    const at = items.indexOf(i);
    return items.slice(at + 1).find((x) => !("notice" in i && "bundle" in x && x.bundle.includes(i.notice))) || items[at - 1];
  };

  const takeOff = (i: Item) => {
    const next = nextOf(i);
    if ("notice" in i) inbox.mark({ gone: [i.notice.key], read: [i.notice.key] });
    else if ("bundle" in i) inbox.mark({ gone: i.bundle.map((n) => n.key), read: i.bundle.map((n) => n.key) });
    else if ("wait" in i) inbox.mark({ gone: [i.wait.key] });
    else return;
    shownAfter.current = next?.key;
    setPicked(next?.key);
    toast("wait" in i ? t("inbox.hidden") : t("inbox.noticeGone"), { sub: "wait" in i ? titleOf(i.wait) : "notice" in i ? i.notice.title : bundleTitle(i.bundle) });
  };

  // see marks a pull request that merged alone seen and moves to the next, or marks it not seen again.
  const see = (i: Item) => {
    if (!("pull" in i)) return;
    const key = aloneKey(i.pull);
    if (!unseen.has(key)) return inbox.mark({ unread: [key] });
    inbox.mark({ read: [key] });
    const at = items.indexOf(i);
    const next = items.slice(at + 1).find((x) => "pull" in x && unseen.has(aloneKey(x.pull)));
    if (next) setPicked(next.key);
    if (phone()) setSheet("");
  };

  const keys = useRef({ items, current, takeOff, see });
  keys.current = { items, current, takeOff, see };
  const lastG = useRef(0);
  const merge = useRef<() => void>(() => {});

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      const el = e.target as HTMLElement;
      if (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName) || e.metaKey || e.ctrlKey || e.altKey) return;
      if (document.querySelector(".dialog, .overlay, .ctx-menu, .more-sheet")) return;
      const k = e.key.toLowerCase();
      // G and a letter is a jump to a section, which the shell takes.
      if (k === "g") {
        lastG.current = Date.now();
        return;
      }
      if (Date.now() - lastG.current < 900) return;
      const { items, current, takeOff, see } = keys.current;
      const at = current ? items.indexOf(current) : -1;
      if (k === "j" || k === "k") {
        const next = items[Math.min(items.length - 1, Math.max(0, at + (k === "j" ? 1 : -1)))];
        if (!next) return;
        e.preventDefault();
        shownAfter.current = undefined;
        setPicked(next.key);
        document.querySelector(`[data-ib="${CSS.escape(next.key)}"]`)?.scrollIntoView({ block: "nearest" });
      } else if (k === "e" && current && !("pull" in current)) {
        e.preventDefault();
        takeOff(current);
      } else if (k === "v" && current && "pull" in current) {
        e.preventDefault();
        see(current);
      } else if (k === "m" && current && "wait" in current && current.wait.kind === "pull") {
        e.preventDefault();
        merge.current();
      } else if (e.key === "Enter" && current && !el.closest("button, a, .ib-quick")) {
        e.preventDefault();
        if ("bundle" in current) setOpen((o) => (o.includes(current.key) ? o.filter((x) => x !== current.key) : [...o, current.key]));
        else {
          const to = openPath(current);
          if (to) navigate(to);
        }
      } else if (e.key === "Escape" && sheet) {
        setSheet("");
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [sheet]);

  const pick = (key: string, open: "" | "open" | "focus" = phone() ? "open" : "") => {
    shownAfter.current = undefined;
    setPicked(key);
    if (open) setSheet(open);
  };
  // answered takes a task's row off as the user answers its decision, and gives back what puts it back.
  const answered = (i: Item) => () => {
    if (!("wait" in i)) return () => {};
    const key = i.wait.key;
    const next = nextOf(i);
    setAnswering((a) => [...a, key]);
    shownAfter.current = next?.key;
    setPicked(next?.key);
    if (phone()) setSheet("");
    return () => {
      setAnswering((a) => a.filter((k) => k !== key));
      setPicked(key);
    };
  };
  const merged = (key: string) => {
    setMerging((m) => [...m, key]);
    setSheet("");
  };
  const unread = notices.filter((n) => !read.has(n.key));
  const go = (p: Partial<Place>) => navigate(pathOf(p), true);

  return (
    <div className={"ib" + (sheet ? " sheet" : "")} data-view={place.view}>
      <div className="ib-list">
        <div className="ib-head">
          <span className="ib-head-title">{t(("inbox." + place.view) as Key)}</span>
          {place.view === "waits" && <span className="ib-head-n">{listed.length}</span>}
          <span className="ib-head-sub">· {t(("inbox." + place.view + "Sub") as Key)}</span>
          {(place.type || place.repo) && (
            <button className="ib-filter" onClick={() => go({ view: "waits" })} title={t("inbox.clearFilter")}>
              {[place.type && t(typeKeys[place.type]), place.repo && shortRepo(place.repo)].filter(Boolean).join(" · ")}
              <X size={12} />
            </button>
          )}
          <span className="ib-head-keys">
            {place.view === "notices" ? (
              <button className="btn" disabled={!unread.length} onClick={() => inbox.mark({ read: unread.map((n) => n.key) })}>
                {t("inbox.readAll")}
              </button>
            ) : place.view === "alone" ? (
              <button className="btn" disabled={!unseen.size} onClick={() => inbox.mark({ read: [...unseen] })}>
                {t("inbox.seenAll")}
              </button>
            ) : (
              <>
                <Kbd k={["J", "K"]} label={t("inbox.keys.move")} />
                <Kbd k="↵" label={t("inbox.keys.open")} />
                <a className="btn" {...link(reviewPath)} title={t("inboxReview.openTitle")}>
                  <ListChecks size={14} /> {t("inboxReview.open")}
                </a>
              </>
            )}
          </span>
        </div>
        <div className="ib-phone-head">
          <div>
            <h1>{t("nav.now")}</h1>
            <PlanWeek plan={s?.plan} />
          </div>
          <span className="ib-round-pair">
            <a className="ib-round" {...link(reviewPath)} aria-label={t("inboxReview.openTitle")} title={t("inboxReview.openTitle")}>
              <ListChecks size={18} />
            </a>
            <button className="ib-round" onClick={() => window.dispatchEvent(new Event("kamar:palette"))} aria-label={t("common.search")}>
              <Search size={18} />
            </button>
          </span>
        </div>
        <div className="ib-tabs" role="tablist">
          {views.map((v) => {
            const n = v === "waits" ? waits.length : v === "notices" ? unread.length : unseen.size;
            return (
              <button key={v} role="tab" aria-selected={place.view === v} className={place.view === v ? "on" : ""} onClick={() => go({ view: v })}>
                {t(("inbox." + v) as Key)} <span className={n ? "hot" : ""}>{n}</span>
              </button>
            );
          })}
        </div>
        <PhoneFilters inbox={inbox} place={place} go={go} />
        <div className="scroll ib-scroll">
          {s && s.repos.length === 0 && (
            <div className="welcome ib-welcome">
              <div className="welcome-head">
                <FolderGit2 size={20} color="var(--accent)" style={{ flex: "none", marginTop: 1 }} />
                <div>
                  <h2>{t("welcome.title")}</h2>
                  <p>{t("welcome.lead")}</p>
                </div>
              </div>
              <RepoChooser compact />
            </div>
          )}
          {error && (
            <div className="error" style={{ margin: 14 }}>
              {t("common.error", { why: error })}
            </div>
          )}
          {!s && !error && <Skeleton rows={5} />}
          {s && place.view === "waits" && (
            <>
              {listed.length === 0 && (
                <div className="ib-calm">
                  <CircleCheck size={16} color="var(--green)" /> {place.type || place.repo ? t("inbox.noneHere") : t("now.calm")}
                </div>
              )}
              {groupsOf(listed, noCI).map((g) => (
                <section className="ib-group" key={g.type}>
                  <div className="ib-group-head">
                    {t(typeKeys[g.type])} <span className="ib-group-n">{g.waits.length}</span>
                    {g.common && <span className="faint">· {g.common}</span>}
                  </div>
                  {g.waits.map((w) => (
                    <WaitRow key={w.key} w={w} on={current?.key === w.key} common={g.repo} onPick={(o) => pick(w.key, o)} />
                  ))}
                </section>
              ))}
              {inbox.hiddenWaits.length > 0 && (
                <button className="ib-more" onClick={() => inbox.mark({ back: inbox.hiddenWaits })}>
                  {tn("inbox.hiddenN", inbox.hiddenWaits.length)} · {t("inbox.unhide")}
                </button>
              )}
            </>
          )}
          {s && place.view === "notices" && (
            <>
              {days.length === 0 && <div className="ib-calm faint">{place.filter === "unread" ? t("inbox.allRead") : t("inbox.noNotices")}</div>}
              {days.map((d) => (
                <section className="ib-group" key={d.label}>
                  <div className="ib-group-head">{d.label}</div>
                  {d.rows.map((row) => {
                    if (row.length === 1)
                      return <NoticeRow key={row[0].key} x={row[0]} unread={!read.has(row[0].key)} on={current?.key === row[0].key} onPick={() => pick(row[0].key)} />;
                    const key = "bundle:" + d.label + ":" + row[0].group;
                    const expanded = open.includes(key);
                    return (
                      <Fragment key={key}>
                        <BundleRow
                          id={key}
                          rows={row}
                          unread={row.some((n) => !read.has(n.key))}
                          on={current?.key === key}
                          open={expanded}
                          onPick={() => {
                            pick(key, "");
                            setOpen((o) => (o.includes(key) ? o.filter((x) => x !== key) : [...o, key]));
                          }}
                        />
                        {expanded && row.map((n) => <NoticeRow key={n.key} x={n} unread={!read.has(n.key)} on={current?.key === n.key} onPick={() => pick(n.key)} inner />)}
                      </Fragment>
                    );
                  })}
                </section>
              ))}
              {inbox.gone > 0 && <div className="ib-more faint">{tn("inbox.goneN", inbox.gone)}</div>}
            </>
          )}
          {s && place.view === "alone" && (
            <section className="ib-group">
              {alone.length === 0 ? (
                <div className="ib-calm faint">{t("inbox.noneAlone")}</div>
              ) : (
                alone.map((p) => {
                  const key = aloneKey(p);
                  return (
                    <Row
                      key={key}
                      id={key}
                      on={current?.key === key}
                      icon={GitMerge}
                      tone="green"
                      title={p.title}
                      sub={<PullFacts p={p} repo />}
                      at={p.merged || p.created}
                      unseen={unseen.has(key)}
                      onPick={() => pick(key)}
                    />
                  );
                })
              )}
            </section>
          )}
        </div>
      </div>
      <aside className="ib-quick" aria-label={t("inbox.quick")}>
        {current && "wait" in current ? (
          <Quick
            key={current.key}
            w={current.wait}
            focus={sheet === "focus"}
            onClose={() => setSheet("")}
            onMerged={() => merged(current.key)}
            mergeRef={merge}
            onHide={() => takeOff(current)}
            onAnswer={answered(current)}
          />
        ) : current && "pull" in current ? (
          <AloneQuick key={current.key} line={current.pull} seen={!unseen.has(current.key)} onSee={() => see(current)} onClose={() => setSheet("")} />
        ) : current && "notice" in current ? (
          <NoticeQuick key={current.key} x={current.notice} onClose={() => setSheet("")} onGone={() => takeOff(current)} />
        ) : current && "bundle" in current ? (
          <BundleQuick
            key={current.key}
            rows={current.bundle}
            onClose={() => setSheet("")}
            onGone={() => takeOff(current)}
            onPick={(k) => {
              setOpen((o) => (o.includes(current.key) ? o : [...o, current.key]));
              pick(k, "");
            }}
          />
        ) : (
          <div className="ib-quick-empty faint">
            <CircleCheck size={18} /> {place.view === "notices" ? t("inbox.noNotices") : t("now.calm")}
            <button className="btn" onClick={onNewTask}>
              <Plus size={14} /> {t("task.new")}
            </button>
          </div>
        )}
      </aside>
    </div>
  );
}

// PhoneFilters are the sidebar's filters, on a phone, under the views' tabs.
function PhoneFilters({ inbox, place, go }: { inbox: InboxData; place: Place; go: (p: Partial<Place>) => void }) {
  const { waits, notices, read } = inbox;
  if (place.view === "waits")
    return (
      <div className="ib-chipbar">
        {waitTypes.map((type) => {
          const n = waitsIn(waits, type, place.repo).length;
          return (
            <button key={type} className={place.type === type ? "on" : ""} onClick={() => go({ view: "waits", type: place.type === type ? "" : type, repo: place.repo })}>
              {t(typeKeys[type])} <span>{n}</span>
            </button>
          );
        })}
        {(inbox.status?.repos || []).map((r) => (
          <button key={r.repo} className={place.repo === r.repo ? "on" : ""} onClick={() => go({ view: "waits", type: place.type, repo: place.repo === r.repo ? "" : r.repo })}>
            {shortRepo(r.repo)} <span>{waitsIn(waits, place.type, r.repo).length}</span>
          </button>
        ))}
      </div>
    );
  if (place.view === "notices")
    return (
      <div className="ib-chipbar">
        {(["all", "unread", "asks", ...noticeKinds] as NoticeFilter[]).map((f) => (
          <button key={f} className={place.filter === f ? "on" : ""} onClick={() => go({ view: "notices", filter: f })}>
            {t((noticeKinds.includes(f as NoticeKind) ? kindKeys[f as NoticeKind] : "inbox.show." + f) as Key)} <span>{noticesIn(notices, f, read).length}</span>
          </button>
        ))}
      </div>
    );
  return null;
}

// groupsOf puts the waits by their type, in the order of the sidebar, each with what all of them share, if anything.
function groupsOf(waits: Wait[], noCI: (repo: string) => boolean): { type: WaitType; waits: Wait[]; common?: string; repo?: string }[] {
  const out = [];
  for (const type of waitTypes) {
    const these = waits.filter((w) => w.type === type);
    if (!these.length) continue;
    const repos = new Set(these.map((w) => w.repo || ""));
    const repo = repos.size === 1 && these[0].repo ? these[0].repo : undefined;
    const pulls = these.flatMap((w) => (w.kind === "pull" ? [w.pull] : []));
    const authors = new Set(pulls.map((p) => p.author));
    const parts: string[] = [];
    if (these.length > 1 && pulls.length === these.length && authors.size === 1 && type === "others") parts.push(t("inbox.common.author", { who: pulls[0].author }));
    if (these.length > 1 && repo) parts.push(t("inbox.common.repo", { repo: shortRepo(repo) }));
    if (these.length > 1 && these.every((w) => w.repo && noCI(w.repo))) parts.push(t("inbox.common.noCI"));
    out.push({ type, waits: these.sort((a, b) => b.at.localeCompare(a.at)), common: parts.join(", ") || undefined, repo: these.length > 1 ? repo : undefined });
  }
  return out;
}

const dayName = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "long" });
const hourMinute = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit" });

function hm(when: string): string {
  return hourMinute.format(new Date(when));
}

// byDay puts the notices by the day they happened, newest first; on each day, what repeats, of the same sort, goes
// in one row.
function byDay(notices: Notice[]): { label: string; rows: Notice[][] }[] {
  const out: { label: string; rows: Notice[][] }[] = [];
  const today = new Date();
  const yesterday = new Date(Date.now() - day);
  for (const n of notices) {
    const d = new Date(n.at);
    const label = d.toDateString() === today.toDateString() ? t("inbox.today") : d.toDateString() === yesterday.toDateString() ? t("inbox.yesterday") : capital(dayName.format(d));
    let g = out.find((x) => x.label === label);
    if (!g) out.push((g = { label, rows: [] }));
    const same = !n.asks && bundled.has(n.group) ? g.rows.find((r) => r[0].group === n.group && !r[0].asks) : undefined;
    if (same) same.push(n);
    else g.rows.push([n]);
  }
  return out;
}

const bundled = new Set(["done", "alone", "release", "ended", "detect"]);

function capital(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1);
}

function bundleTitle(rows: Notice[]): string {
  return tn(("inbox.bundle." + rows[0].group) as Key, rows.length);
}

function openPath(i: Item): string | undefined {
  if ("pull" in i) return pullPath(i.pull.pull);
  if ("notice" in i) return i.notice.to;
  if ("bundle" in i) return undefined;
  const w = i.wait;
  switch (w.kind) {
    case "pull":
      return pullPath(w.pull.pull);
    case "ask":
    case "scheduled":
      return "/tasks/" + w.task.id;
    case "chat":
      return "/chat/" + w.chat.id;
    case "task":
      return taskPath(w.task.id, partFor(w.task.why));
    case "release":
      return nextPath(w.repo!);
    case "setup":
      return "/settings/repos";
    case "decisions":
      return pullPath(w.decisions.pull);
    default:
      return undefined;
  }
}

function titleOf(w: Wait): string {
  switch (w.kind) {
    case "pull":
      return w.pull.title;
    case "ask":
      return w.task.secret && !w.task.question ? t("inbox.ask.secret", { name: w.task.secret }) : w.task.decision?.question || w.task.question || firstLine(w.task.task);
    case "task":
      return firstLine(w.task.task);
    case "scheduled":
      return t("inbox.scheduled.title", { task: firstLine(w.task.task) });
    case "proposal":
      return w.proposal.why;
    case "chat":
      return askTitle(askOf(w.chat.asks));
    case "setup":
      return t("suggest.title", { repo: w.setup.repo });
    case "release":
      return tn("inbox.release.title", w.pulls.length, { repo: shortRepo(w.repo!) });
    case "decisions":
      return w.decisions.title;
  }
}

function Row({
  id,
  on,
  icon: Icon,
  tone,
  title,
  sub,
  tags,
  at,
  unseen,
  onPick,
}: {
  id: string;
  on: boolean;
  icon: LucideIcon;
  tone: Tone;
  title: string;
  sub: ReactNode;
  tags?: ReactNode;
  at: string;
  unseen?: boolean;
  onPick: () => void;
}) {
  return (
    <div
      className={"ib-row" + (on ? " on" : "")}
      data-ib={id}
      role="button"
      tabIndex={-1}
      aria-current={on || undefined}
      onClick={(e) => {
        if ((e.target as HTMLElement).closest("a, button")) return;
        onPick();
      }}
    >
      <Icon size={15} className={"ib-row-icon ib-tone-" + tone} />
      <div className="ib-main">
        <div className="ib-title">{title}</div>
        <div className="ib-sub">{sub}</div>
      </div>
      <div className="ib-end">
        <span className="ib-end-at">
          {unseen && <span className="ib-unread on" role="img" aria-label={t("inbox.unseen")} />}
          {short(at)}
        </span>
        {tags && <span className="ib-tags">{tags}</span>}
      </div>
    </div>
  );
}

// PullFacts are a pull request's number, files and lines, in a line; with repo, its repository before them.
function PullFacts({ p, repo, task }: { p: PullLine; repo?: boolean; task?: boolean }) {
  return (
    <>
      {repo && <>{shortRepo(p.pull.split("#")[0])} </>}#{p.pull.split("#")[1]}
      {task && p.task && <> · {t("inbox.ref.task", { id: p.task })}</>}
      {!!p.reverts && <> · {t("undo.reverts", { n: p.reverts })}</>}
      {!!p.reverted_by && <> · {t("undo.by", { n: p.reverted_by })}</>}
      {p.state === "draft" && <> · {t("pull.draft").toLowerCase()}</>}
      {" · "}
      {tn("inbox.files", p.files)} · <span className="ib-add">+{p.additions}</span> <span className="ib-del">−{p.deletions}</span>
    </>
  );
}

function overlapTag(p: PullLine): string | undefined {
  const n = p.overlaps_with?.length || 0;
  if (!n) return undefined;
  return n === 1 ? t("inbox.tag.overlapsOne", { n: "#" + p.overlaps_with![0] }) : t("inbox.tag.overlaps", { n });
}

function WaitRow({ w, on, common, onPick }: { w: Wait; on: boolean; common?: string; onPick: (open?: "" | "open" | "focus") => void }) {
  const pick = () => onPick();
  switch (w.kind) {
    case "pull": {
      const p = w.pull;
      const overlap = overlapTag(p);
      const high = p.brief?.high_risks?.length || 0;
      return (
        <Row
          id={w.key}
          on={on}
          icon={GitPullRequest}
          tone={typeTones[w.type]}
          title={p.title}
          sub={<PullFacts p={p} repo={!common} task />}
          tags={
            (overlap || high > 0) && (
              <>
                {high > 0 && <Chip tone="red">{t("inbox.tag.highRisk")}</Chip>}
                {overlap && <Chip tone="orange">{overlap}</Chip>}
              </>
            )
          }
          at={w.at}
          onPick={pick}
        />
      );
    }
    case "ask":
      return (
        <Row
          id={w.key}
          on={on}
          icon={MessageCircleQuestionMark}
          tone="accent"
          title={titleOf(w)}
          sub={
            <>
              {shortRepo(w.task.repo)} · {t("inbox.ref.task", { id: w.task.id })} · {w.task.secret ? t("inbox.chip.secret") : t("inbox.chip.answer")}
            </>
          }
          at={w.at}
          onPick={() => onPick("focus")}
        />
      );
    case "task":
      return (
        <Row
          id={w.key}
          on={on}
          icon={TriangleAlert}
          tone="red"
          title={titleOf(w)}
          sub={
            <>
              {shortRepo(w.task.repo)} · {t("inbox.ref.task", { id: w.task.id })} · {stopText(w.task) || whyText(w.task.why) || t("inbox.why.task")}
            </>
          }
          at={w.at}
          onPick={() => onPick("focus")}
        />
      );
    case "chat": {
      const question = w.chat.asks.tool === askTool;
      return (
        <Row
          id={w.key}
          on={on}
          icon={question ? MessageCircleQuestionMark : ShieldQuestionMark}
          tone="accent"
          title={titleOf(w)}
          sub={
            <>
              {t("inbox.chat.in", { title: w.chat.title || t("chat.untitled") })} · {question ? t("inbox.chat.question") : t("inbox.chat.permission")}
            </>
          }
          at={w.at}
          onPick={() => onPick("focus")}
        />
      );
    }
    case "scheduled":
      return (
        <Row
          id={w.key}
          on={on}
          icon={CalendarClock}
          tone="accent"
          title={titleOf(w)}
          sub={
            <>
              {shortRepo(w.task.repo)} · {madeBy(w.task)}
            </>
          }
          at={w.at}
          onPick={pick}
        />
      );
    case "proposal":
      return <Row id={w.key} on={on} icon={Sparkle} tone="accent" title={w.proposal.why} sub={tn("inbox.why.proposal", w.proposal.items.length)} at={w.at} onPick={pick} />;
    case "setup":
      return <Row id={w.key} on={on} icon={Settings2} tone="blue" title={titleOf(w)} sub={tn("inbox.why.setup", w.setup.gates?.length || 0)} at={w.at} onPick={pick} />;
    case "decisions": {
      const pq = w.decisions;
      const open = pq.questions.filter((q) => !q.answer || q.answer.choice === "talk").length;
      const waiting = pq.questions.some((q) => drafted(q.answer));
      return (
        <Row
          id={w.key}
          on={on}
          icon={Scale}
          tone="accent"
          title={titleOf(w)}
          sub={
            <>
              {shortRepo(pq.repo)} · #{pq.number} · {[open > 0 ? tn("pd.rows", open) : "", waiting ? t("pd.rowsDraft") : ""].filter(Boolean).join(" · ")}
            </>
          }
          at={w.at}
          onPick={() => onPick("focus")}
        />
      );
    }
    case "release":
      return (
        <Row
          id={w.key}
          on={on}
          icon={Rocket}
          tone="blue"
          title={titleOf(w)}
          sub={
            <>
              {t("inbox.release.after", { name: w.last.name })}
              {w.stopped && <> · {w.stopped}</>}
              {w.holder && <> · {t("inbox.release.held", { who: w.holder })}</>}
            </>
          }
          tags={w.stopped && <Chip tone="red">{t("inbox.tag.stopped")}</Chip>}
          at={w.at}
          onPick={pick}
        />
      );
  }
}

function NoticeRow({ x, unread, on, inner, onPick }: { x: Notice; unread: boolean; on: boolean; inner?: boolean; onPick: () => void }) {
  return (
    <div
      className={"ib-notice" + (on ? " on" : "") + (x.asks ? " asks" : "") + (inner ? " inner" : "")}
      data-ib={x.key}
      role="button"
      tabIndex={-1}
      aria-current={on || undefined}
      onClick={onPick}
    >
      <span className={"ib-unread" + (unread ? " on" : "")} aria-label={unread ? t("inbox.unread") : undefined} />
      <x.icon size={15} className={"ib-notice-icon ib-tone-" + x.tone} />
      <span className="ib-notice-text">
        <b>{x.title}</b>
        {x.detail && <span className="faint"> {x.detail}</span>}
      </span>
      {x.place && <span className="ib-notice-place">{x.place}</span>}
      <span className="ib-notice-at">{hm(x.at)}</span>
    </div>
  );
}

function BundleRow({ id, rows, unread, on, open, onPick }: { id: string; rows: Notice[]; unread: boolean; on: boolean; open: boolean; onPick: () => void }) {
  const places = [...new Set(rows.map((r) => r.place?.split(" · ")[0]).filter(Boolean))];
  const times = rows.map((r) => r.at).sort();
  return (
    <div
      className={"ib-notice bundle" + (on ? " on" : "")}
      data-ib={id}
      data-n={rows.length}
      role="button"
      tabIndex={-1}
      aria-expanded={open}
      aria-current={on || undefined}
      onClick={onPick}
    >
      <span className={"ib-unread" + (unread ? " on" : "")} />
      {open ? <ChevronDown size={15} className="ib-notice-icon faint" /> : <ChevronRight size={15} className="ib-notice-icon faint" />}
      <span className="ib-notice-text">
        <b>{bundleTitle(rows)}</b>
        <span className="faint"> {rows.map((r) => r.title.match(/«([^»]+)»/)?.[1] || r.title).join(", ")}</span>
      </span>
      {places.length === 1 && <span className="ib-notice-place">{places[0]}</span>}
      <span className="ib-notice-at">
        {hm(times[0])}–{hm(times[times.length - 1])}
      </span>
    </div>
  );
}

// mergeMethod is how the user last chose to merge, on the pull request's page.
function mergeMethod(): string {
  try {
    return localStorage.getItem("kamar:merge-method") || "squash";
  } catch {
    return "squash";
  }
}

// useMerge merges a pull request at the commit kamar knows, after a second press within four seconds.
function useMerge(pull: string, sha: string | undefined, onMerged: () => void) {
  const [sure, setSure] = useState(false);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!sure) return;
    const timer = window.setTimeout(() => setSure(false), 4000);
    return () => window.clearTimeout(timer);
  }, [sure]);
  const run = async () => {
    if (busy || !sha) return;
    if (!sure) {
      setSure(true);
      return;
    }
    setSure(false);
    setBusy(true);
    try {
      await api(pullPath(pull) + "/act", { action: "merge", method: mergeMethod(), sha });
      changed();
      toast(t("pull.done.merge"), { sub: pull });
      onMerged();
    } catch (e) {
      toast((e as Error).message, { kind: "error", sub: pull });
    } finally {
      setBusy(false);
    }
  };
  return { sure, busy, run };
}

function QuickHead({
  icon: Icon,
  tone,
  crumb,
  strong,
  to,
  toLabel,
  onClose,
}: {
  icon: LucideIcon;
  tone?: Tone;
  crumb: string;
  strong: string;
  to?: string;
  toLabel?: string;
  onClose: () => void;
}) {
  return (
    <div className="ib-quick-head">
      <Icon size={15} className={tone ? "ib-tone-" + tone : "faint"} />
      <span className="faint">{crumb}</span>
      <span className="faint">/</span>
      <b>{strong}</b>
      <span className="grow" />
      {to &&
        (toLabel ? (
          <a className="ib-quick-link" {...link(to)}>
            {toLabel} <ArrowUpRight size={14} />
          </a>
        ) : (
          <a className="icon-btn" {...link(to)} title={t("inbox.act.open")} aria-label={t("inbox.act.open")}>
            <ArrowUpRight size={16} />
          </a>
        ))}
      <button className="icon-btn ib-close" onClick={onClose} aria-label={t("common.close")}>
        <X size={16} />
      </button>
    </div>
  );
}

function Quick({
  w,
  focus,
  onClose,
  onMerged,
  mergeRef,
  onHide,
  onAnswer,
}: {
  w: Wait;
  focus: boolean;
  onClose: () => void;
  onMerged: () => void;
  mergeRef: React.RefObject<() => void>;
  onHide: () => void;
  onAnswer: () => () => void;
}) {
  switch (w.kind) {
    case "pull":
      return <PullQuick line={w.pull} onClose={onClose} onMerged={onMerged} mergeRef={mergeRef} />;
    case "ask":
    case "task":
      return <TaskQuick task={w.task} focus={focus} onClose={onClose} onAnswer={onAnswer} />;
    case "chat":
      return <ChatQuick chat={w.chat} onClose={onClose} onAnswer={onAnswer} />;
    case "proposal":
      return (
        <>
          <QuickHead icon={Sparkle} crumb={t("nav.now")} strong={t("proposal.title")} onClose={onClose} />
          <div className="ib-quick-body">
            <ProposalCard proposal={w.proposal} />
          </div>
          <div className="ib-quick-foot">
            <button className="btn ib-foot-btn" onClick={onHide}>
              {t("inbox.keys.hide")}
            </button>
          </div>
        </>
      );
    case "setup":
      return (
        <>
          <QuickHead icon={Settings2} crumb={shortRepo(w.setup.repo)} strong={t("suggest.tag")} to="/settings/repos" onClose={onClose} />
          <div className="ib-quick-body">
            <SetupSuggestion s={w.setup} />
          </div>
        </>
      );
    case "scheduled":
      return <ScheduledQuick task={w.task} onClose={onClose} />;
    case "release":
      return <ReleaseQuick w={w} onClose={onClose} />;
    case "decisions":
      return (
        <>
          <QuickHead icon={Scale} crumb={shortRepo(w.decisions.repo) + " #" + w.decisions.number} strong={t("pd.title")} to={pullPath(w.decisions.pull)} onClose={onClose} />
          <div className="ib-quick-body">
            <h2>{w.decisions.title}</h2>
            <div className="ib-quick-meta">
              <span>{w.decisions.author}</span>
            </div>
            <PullDecisions pq={w.decisions} keys />
          </div>
        </>
      );
  }
}

// madeBy says which scheduled task or guard made a task that waits for the user's OK.
function madeBy(task: TaskLine): string {
  if (task.guard && !task.scheduled) return t("inbox.guarded.sub", { name: task.guard.name || task.guard.id });
  return t("inbox.scheduled.sub", { name: task.scheduled?.name || task.scheduled?.id || "" });
}

// ScheduledQuick is a task a scheduled task made that waits for the user's OK: start it, or leave it cancelled.
function ScheduledQuick({ task, onClose }: { task: TaskLine; onClose: () => void }) {
  const [busy, setBusy] = useState(false);
  const name = task.scheduled?.name || task.scheduled?.id || task.guard?.name || task.guard?.id || "";
  async function decide(start: boolean) {
    if (busy) return;
    setBusy(true);
    try {
      if (start) await api(`/tasks/${task.id}/start`, {});
      else await api(`/tasks/${task.id}/cancel`, { reason: t("inbox.scheduled.reason") });
      changed();
      toast(start ? t("inbox.scheduled.started") : t("inbox.scheduled.skipped"), { sub: firstLine(task.task) });
      onClose();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
      setBusy(false);
    }
  }
  return (
    <>
      <QuickHead icon={CalendarClock} tone="accent" crumb={shortRepo(task.repo)} strong={name} to={"/tasks/" + task.id} onClose={onClose} />
      <div className="ib-quick-body">
        <h2>{firstLine(task.task)}</h2>
        <div className="ib-quick-meta">
          <span>{t("inbox.ref.task", { id: task.id })}</span>
          <span>{madeBy(task)}</span>
        </div>
        <p className="ib-sched-ask">{t("inbox.scheduled.ask", { name })}</p>
        <Markdown text={task.task} />
      </div>
      <div className="ib-quick-foot">
        <button className="btn ib-foot-btn" disabled={busy} onClick={() => decide(false)}>
          {t("inbox.scheduled.skip")}
        </button>
        <button className="btn primary ib-foot-btn" disabled={busy} onClick={() => decide(true)}>
          {t("inbox.scheduled.start")}
        </button>
      </div>
    </>
  );
}

// Conditions are what a pull request of one of kamar's tasks must meet to merge by itself, in the order kamar checks
// them.
const conditions = ["task", "review", "gates", "proofs", "head", "checks", "protected", "size", "brief"];

// missed is how far a pull request is from merging by itself: the codes it misses.
function missed(v: AutoMerge | undefined, code: string): AutoMerge["missing"][number] | undefined {
  return v?.missing.find((m) => m.code === code);
}

// condition says a condition in words: as missed, with what kamar found, or as met.
function condition(m: { code: string; detail?: string }, met: boolean): string {
  if (met) return t(("inbox.am.ok." + m.code) as Key);
  if (m.code === "checks" || m.code === "brief") return t(`inbox.am.no.${m.code}.${m.detail}` as Key);
  if (m.code === "size") {
    const [lines, max] = (m.detail || "").split("/");
    return t("inbox.am.no.size", { lines, max });
  }
  return t(`inbox.am.no.${m.code}` as Key, { path: m.detail || "", state: m.detail || "" });
}

function Alone({ v }: { v: AutoMerge }) {
  const met = conditions.length - v.missing.length;
  return (
    <div className="ib-alone">
      <div className="ib-alone-head">
        <b>{t("inbox.am.title")}</b>
        <span className="faint">{t("inbox.am.count", { n: met, of: conditions.length })}</span>
      </div>
      <ul>
        {conditions.map((code) => {
          const miss = missed(v, code);
          return (
            <li key={code} className={miss ? "miss" : ""}>
              {miss ? <CircleAlert size={15} className="ib-miss" /> : <CircleCheck size={15} className="ib-met" />}
              {condition(miss || { code }, !miss)}
            </li>
          );
        })}
      </ul>
      {(v.mode !== "safe" || v.declined || v.ready) && <p className="faint">{v.mode !== "safe" ? t("pull.am.off") : v.declined ? t("pull.am.declined") : t("pull.am.ready")}</p>}
    </div>
  );
}

// ciOf says how a pull request's CI goes, as GitHub says now, or as kamar last read it; and when it does not run,
// why.
function ciOf(a: PullActivity | undefined, failed: string | undefined, v: AutoMerge | undefined): { tone: Tone; text: string; why?: string } {
  if (a?.checks_forbidden) return { tone: "gray", text: t("inbox.ci.forbidden") };
  if (a) {
    const done = a.checks.filter((c) => c.status === "completed");
    const bad = done.filter((c) => c.conclusion && !["success", "neutral", "skipped"].includes(c.conclusion));
    if (!a.checks.length) return { tone: "gray", text: t("inbox.ci.none") };
    if (bad.length) return { tone: "red", text: t("inbox.ci.failed", { names: bad.map((c) => c.name).join(", ") }) };
    if (done.length < a.checks.length) return { tone: "yellow", text: t("inbox.ci.pending", { n: done.length, of: a.checks.length }) };
    return { tone: "green", text: tn("inbox.ci.passed", a.checks.length) };
  }
  const miss = missed(v, "checks");
  if (v && !miss) return { tone: "green", text: t("inbox.am.ok.checks") };
  if (miss) return { tone: miss.detail === "failed" ? "red" : miss.detail === "pending" ? "yellow" : "gray", text: condition(miss, false) };
  if (failed) return { tone: "gray", text: t("inbox.ci.unread"), why: failed };
  return { tone: "gray", text: t("common.loading") };
}

// areasOf are the parts of the repository a pull request touches: as its brief names them, else its top folders.
function areasOf(p: PullView | undefined): string[] {
  if (!p) return [];
  const named = [...new Set((p.brief?.changes || []).map((c) => c.area).filter(Boolean))];
  if (named.length) return named;
  return [...new Set(p.files_touched.map((f) => (f.path.includes("/") ? f.path.split("/")[0] : f.path)))].slice(0, 6);
}

function PullQuick({ line, onClose, onMerged, mergeRef }: { line: PullLine; onClose: () => void; onMerged: () => void; mergeRef: React.RefObject<() => void> }) {
  const [owner, name, number] = [...line.pull.split("#")[0].split("/"), line.pull.split("#")[1]];
  const here = `/pulls/${owner}/${name}/${number}`;
  const { data: p } = useData<PullView>(here);
  const { data: task } = useData<TaskView>(line.task ? "/tasks/" + line.task : null);
  const waiting = line.state === "open";
  const { data: activity, error: activityError } = useData<PullActivity>(waiting || line.state === "draft" ? here + "/activity" : null);
  const head = p?.head_sha || line.head_sha;
  const { sure, busy, run } = useMerge(line.pull, head, onMerged);
  const [asking, setAsking] = useState(false);
  const [text, setText] = useState("");
  const [sending, setSending] = useState(false);
  mergeRef.current = waiting && head ? run : () => {};
  const v = p?.automerge || line.automerge;
  const b = p?.brief?.summary ? p.brief : undefined;
  const risks = [...(b?.risks || [])].sort((x, y) => rank(y.level) - rank(x.level));
  const top = risks[0];
  const last = task?.rounds?.[task.rounds.length - 1];
  const files = new Set(last?.evidence?.map((f) => f.name));
  const ci = ciOf(activity, activityError, v);
  const areas = areasOf(p);
  const repo = line.pull.split("#")[0];
  const ask = async () => {
    const body = text.trim();
    if (!body || sending) return;
    setSending(true);
    try {
      // A task's own agent makes the changes asked of its pull request; anyone else's is asked on GitHub.
      if (line.task) await api(`/tasks/${line.task}/answer`, { answer: body });
      else await api(pullPath(line.pull) + "/act", { action: "request_changes", body });
      changed();
      toast(line.task ? t("goOn.sent") : t("pull.done.changes"), { sub: line.title });
      setText("");
      setAsking(false);
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setSending(false);
    }
  };
  return (
    <>
      <QuickHead
        icon={line.state === "merged" ? GitMerge : GitPullRequest}
        tone={line.state === "merged" ? "purple" : "green"}
        crumb={shortRepo(repo)}
        strong={"#" + number}
        to={here + "?tab=changes"}
        toLabel={t("inbox.seeChanges")}
        onClose={onClose}
      />
      <div className="ib-quick-body">
        <h2>{line.title}</h2>
        <div className="ib-quick-meta">
          {line.task ? (
            <>
              <Tile icon={Bot} tone="purple" size={20} />
              <span>
                {t("inbox.byTask")}{" "}
                <a className="mono strong" {...link("/tasks/" + line.task)}>
                  {line.task}
                </a>
                {task?.rounds && <> · {tn("metrics.roundsN", task.rounds.length)}</>}
                {task?.cost && <> · {usd(task.cost.usd)}</>}
              </span>
            </>
          ) : line.reverts ? (
            <>
              <Tile icon={Undo2} tone="purple" size={20} />
              <span>
                <a className="strong" {...link(`/pulls/${owner}/${name}/${line.reverts}`)}>
                  {t("undo.reverts", { n: line.reverts })}
                </a>{" "}
                · {t("inbox.ago", { when: short(line.created) })}
              </span>
            </>
          ) : (
            <>
              <span className="ib-avatar">{line.author.slice(0, 2)}</span>
              <span>
                {line.author} · {t("inbox.ago", { when: short(line.created) })}
              </span>
            </>
          )}
          <span>
            · {tn("inbox.files", line.files)} · <span className="ib-add">+{line.additions}</span> <span className="ib-del">−{line.deletions}</span>
          </span>
        </div>
        <dl className="ib-props">
          {(waiting || line.state === "draft") && (
            <>
              <dt>CI</dt>
              <dd title={ci.why}>
                <span className={"ib-ci-dot ib-bg-" + ci.tone} /> {ci.text}
              </dd>
            </>
          )}
          {!!line.overlaps_with?.length && (
            <>
              <dt>{t("inbox.overlapsWith")}</dt>
              <dd>
                <span className="ib-links">
                  {line.overlaps_with.map((n) => (
                    <a key={n} {...link(`/pulls/${owner}/${name}/${n}`)}>
                      #{n}
                    </a>
                  ))}
                </span>
                <span className="faint ib-props-note">{t("inbox.overlapsWhy")}</span>
              </dd>
            </>
          )}
          {areas.length > 0 && (
            <>
              <dt>{t("inbox.touches")}</dt>
              <dd className="ib-areas">
                {areas.map((a) => (
                  <span key={a} className="ib-area">
                    {a}
                  </span>
                ))}
              </dd>
            </>
          )}
        </dl>
        {b?.beyond && (
          <div className="ib-beyond">
            <TriangleAlert size={15} />
            <span>
              <b>{t("inbox.beyond")}</b> {b.beyond}
            </span>
          </div>
        )}
        {(waiting || line.state === "draft") && v && <Alone v={v} />}
        {!!line.reverts && (waiting || line.state === "draft") && <p className="faint undo-why">{t("undo.revertsWhy", { n: line.reverts })}</p>}
        <h3>{t("inbox.what")}</h3>
        {b ? <Markdown text={b.summary} /> : <p className="faint">{p ? p.brief?.error || t("pull.noBrief") : t("common.loading")}</p>}
        {b?.why && (
          <>
            <h3>{t("inbox.whyTitle")}</h3>
            <Markdown text={b.why} />
          </>
        )}
        {line.task && (
          <>
            <PartHead title={t("inbox.proofs")} task={line.task} part="proofs" />
            {last?.proofs?.length ? (
              <div className="ib-proofs">
                {last.proofs.map((pr, i) => (
                  <div className="ib-proof" key={i}>
                    <FileText size={14} className="faint" />
                    <span className="ib-proof-point">{pr.point}</span>
                    <span className="ib-proof-files mono">
                      {pr.not_done
                        ? t("proofs.notDone", { why: pr.not_done })
                        : (pr.files || []).map((f) =>
                            files.has(f) ? (
                              <a key={f} href={`/api/tasks/${encodeURIComponent(line.task!)}/evidence/${last.number}/${encodeURIComponent(f)}`} target="_blank" rel="noreferrer">
                                {f}
                              </a>
                            ) : (
                              <span key={f}>{f}</span>
                            ),
                          )}
                    </span>
                  </div>
                ))}
              </div>
            ) : (
              <p className="faint">{task ? t("inbox.noProofs") : t("common.loading")}</p>
            )}
          </>
        )}
        {b && top && (
          <>
            <h3>{t("inbox.risk")}</h3>
            <div className="ib-risk">
              <Chip tone={top.level === "high" ? "red" : top.level === "medium" ? "orange" : "green"}>{t(("risk." + top.level) as Key)}</Chip>
              <Markdown text={top.what} />
            </div>
          </>
        )}
      </div>
      {waiting && line.task && (
        <div className="ib-quick-foot">
          {asking ? (
            <div className="ib-ask">
              <textarea
                className="textarea"
                rows={3}
                autoFocus
                value={text}
                disabled={sending}
                placeholder={t("goOn.donePlaceholder")}
                onChange={(e) => setText(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                    e.preventDefault();
                    ask();
                  } else if (e.key === "Escape") setAsking(false);
                }}
              />
              <div className="ib-ask-buttons">
                <button className="btn quiet" onClick={() => setAsking(false)}>
                  {t("common.cancel")}
                </button>
                <button className="btn primary" disabled={sending || !text.trim()} onClick={ask}>
                  {t("inbox.changes")}
                </button>
              </div>
            </div>
          ) : (
            <>
              <button className="btn primary ib-foot-btn" disabled={busy || !head} onClick={run}>
                <GitMerge size={14} /> {sure ? t("inbox.sure") : t("inbox.merge")}
              </button>
              <button className="btn ib-foot-btn" onClick={() => setAsking(true)}>
                {t("inbox.changes")}
              </button>
              <span className="grow" />
              <span className="desktop-only">
                <Kbd k="M" label={t("inbox.keys.merge")} />
              </span>
            </>
          )}
        </div>
      )}
      {waiting && !line.task && !!line.reverts && (
        <div className="ib-quick-foot">
          <button className="btn primary ib-foot-btn" disabled={busy || !head} onClick={run}>
            <GitMerge size={14} /> {sure ? t("inbox.sure") : t("inbox.merge")}
          </button>
          <a className="btn ib-foot-btn" href={line.url} target="_blank" rel="noreferrer">
            {t("inbox.reviewOnGitHub")}
          </a>
          <span className="grow" />
          <span className="faint desktop-only">{t("undo.waits")}</span>
        </div>
      )}
      {waiting && !line.task && !line.reverts && (
        <div className="ib-quick-foot">
          <a className="btn primary ib-foot-btn" href={line.url} target="_blank" rel="noreferrer">
            {t("inbox.reviewOnGitHub")}
          </a>
          <button className="btn ib-foot-btn" disabled={busy || !head} onClick={run}>
            <GitMerge size={14} /> {sure ? t("inbox.sure") : t("inbox.merge")}
          </button>
          <span className="grow" />
          <span className="faint desktop-only">{t("inbox.someoneElse")}</span>
        </div>
      )}
      {line.state === "draft" && (
        <div className="ib-quick-foot">
          <a className="btn primary ib-foot-btn" {...link(pullPath(line.pull))}>
            {t("inbox.act.open")}
          </a>
        </div>
      )}
    </>
  );
}

// AloneQuick is what it takes to look back at a pull request kamar merged by itself: what it does, what the reviewer
// said, the evidence of when its task is done and whether it reached production.
function AloneQuick({ line, seen, onSee, onClose }: { line: PullLine; seen: boolean; onSee: () => void; onClose: () => void }) {
  const [owner, name, number] = [...line.pull.split("#")[0].split("/"), line.pull.split("#")[1]];
  const here = `/pulls/${owner}/${name}/${number}`;
  const { data: p } = useData<PullView>(here);
  const { data: task } = useData<TaskView>(line.task ? "/tasks/" + line.task : null);
  const b = p?.brief?.summary ? p.brief : undefined;
  const rounds = task?.rounds || [];
  const reviewed = [...rounds].reverse().find((r) => r.review);
  const proved = [...rounds].reverse().find((r) => r.proofs?.length);
  const review = reviewed?.review;
  const minors = review?.findings?.length || 0;
  return (
    <>
      <QuickHead
        icon={GitMerge}
        tone="purple"
        crumb={shortRepo(line.pull.split("#")[0])}
        strong={"#" + number}
        to={here + "?tab=changes"}
        toLabel={t("inbox.seeChanges")}
        onClose={onClose}
      />
      <div className="ib-quick-body">
        <h2>{line.title}</h2>
        <div className="ib-quick-meta">
          {line.task && (
            <>
              <Tile icon={Bot} tone="purple" size={20} />
              <span>
                {t("inbox.byTask")}{" "}
                <a className="mono strong" {...link("/tasks/" + line.task)}>
                  {line.task}
                </a>
                {task?.rounds && <> · {tn("metrics.roundsN", task.rounds.length)}</>}
              </span>
            </>
          )}
          <span>
            · {tn("inbox.files", line.files)} · <span className="ib-add">+{line.additions}</span> <span className="ib-del">−{line.deletions}</span>
          </span>
        </div>
        <dl className="ib-props">
          <dt>{t("prop.merged")}</dt>
          <dd>{line.merged ? clockAt(line.merged) : "—"}</dd>
          <dt>{t("prop.production")}</dt>
          <dd className="ib-alone-prod">
            {!p ? (
              <span className="faint">{t("common.loading")}</span>
            ) : p.released_in ? (
              <>
                <Rocket size={13} className="ib-tone-purple" /> {t("pull.releasedIn", { name: p.released_in, when: short(p.released_at || "") })}
              </>
            ) : (
              <span className="faint">{t("inbox.onlyMain", { branch: p.base || "main" })}</span>
            )}
          </dd>
        </dl>
        <h3>{t("inbox.what")}</h3>
        {b ? <Markdown text={b.summary} /> : <p className="faint">{p ? p.brief?.error || t("pull.noBrief") : t("common.loading")}</p>}
        {b?.why && (
          <>
            <h3>{t("inbox.whyTitle")}</h3>
            <Markdown text={b.why} />
          </>
        )}
        {line.task && (
          <>
            <PartHead title={t("inbox.reviewer")} task={line.task} part="reviewer" />
            {review ? (
              <div className="tk-verdict">
                <Tile icon={ShieldCheck} tone={review.approved ? "green" : "orange"} size={24} />
                <div className="tk-verdict-body">
                  <div className="tk-verdict-who">
                    <b>{t("review.reviewer")}</b> {review.approved ? (minors ? tn("review.minors", minors) : t("review.clean")) : t("activity.changesAsked")}
                  </div>
                  {review.summary && (
                    <div className="tk-verdict-text">
                      <Markdown text={review.summary} />
                    </div>
                  )}
                </div>
              </div>
            ) : (
              <p className="faint">{task ? t("inbox.noReview") : t("common.loading")}</p>
            )}
            {proved ? <DoneWhen task={line.task} round={proved} /> : task && <p className="faint">{t("inbox.noProofs")}</p>}
          </>
        )}
      </div>
      <div className="ib-quick-foot">
        <Undo path={here} revertedBy={line.reverted_by} wide />
      </div>
      <div className="ib-quick-foot">
        <button className={"btn ib-foot-btn" + (seen ? "" : " primary")} onClick={onSee}>
          {seen ? t("inbox.unsee") : t("inbox.seen")}
        </button>
        <span className="grow" />
        <span className="desktop-only">
          <Kbd k="V" label={t("inbox.keys.seen")} />
        </span>
      </div>
    </>
  );
}

// PartHead is the heading of what the panel shows of a task's review, with the way to its part on the task's page.
function PartHead({ title, task, part }: { title: string; task: string; part: TaskTab }) {
  return (
    <h3 className="ib-part-head">
      {title}
      <a className="ib-link" {...link(taskPath(task, part))}>
        {t("inbox.seeInTask")}
      </a>
    </h3>
  );
}

// partFor is the tab of a task's page that says why it stopped: its reviewer and its gates, or its summary.
function partFor(why?: string): TaskTab {
  return why && /^the (reviewer|gates) /.test(why) ? "reviewer" : "summary";
}

function rank(level: string): number {
  return level === "high" ? 3 : level === "medium" ? 2 : level === "low" ? 1 : 0;
}

function TaskQuick({ task, focus, onClose, onAnswer }: { task: TaskLine; focus: boolean; onClose: () => void; onAnswer: () => () => void }) {
  const asks = task.state === "waiting";
  return (
    <>
      <QuickHead
        icon={asks ? MessageCircleQuestionMark : TriangleAlert}
        crumb={shortRepo(task.repo)}
        strong={t("inbox.ref.task", { id: task.id })}
        to={asks ? "/tasks/" + task.id : taskPath(task.id, partFor(task.why))}
        onClose={onClose}
      />
      <div className="ib-quick-body">
        <h2>{firstLine(task.task)}</h2>
        <div className="ib-quick-meta">
          <span>{asks ? t("inbox.why.ask") : stopText(task) || whyText(task.why) || t("inbox.why.task")}</span>
        </div>
        {asks && task.secret ? (
          <SecretForm name={task.secret} why={task.question !== task.secret ? task.question : undefined} path={`/tasks/${task.id}/secret`} />
        ) : task.decision ? (
          <>
            <h3>{asks ? t("ask.question") : t("pull.next")}</h3>
            <Decide task={task} decision={task.decision} onLeave={onAnswer} />
          </>
        ) : (
          <>
            <h3>{asks ? t("ask.question") : t("pull.next")}</h3>
            {asks ? (
              <div className="ib-question">
                <Markdown text={task.question || ""} />
              </div>
            ) : (
              <p>{t("goOn.what")}</p>
            )}
            <Reply task={task} focus={focus} placeholder={asks ? t("ask.placeholder") : t("goOn.placeholder")} label={asks ? t("ask.send") : t("goOn.send")} />
          </>
        )}
      </div>
    </>
  );
}

// ChatQuick is a conversation that waits for the user, with what it asks, to answer here.
function ChatQuick({ chat, onClose, onAnswer }: { chat: Extract<Wait, { kind: "chat" }>["chat"]; onClose: () => void; onAnswer: () => () => void }) {
  const ask = askOf(chat.asks);
  const question = ask.tool === askTool;
  return (
    <>
      <QuickHead
        icon={question ? MessageCircleQuestionMark : ShieldQuestionMark}
        crumb={t("nav.chat")}
        strong={chat.title || t("chat.untitled")}
        to={"/chat/" + chat.id}
        toLabel={t("inbox.chat.open")}
        onClose={onClose}
      />
      <div className="ib-quick-body">
        <h2>{chat.title || t("chat.untitled")}</h2>
        <div className="ib-quick-meta">
          <span>{t("inbox.why.chat")}</span>
          <span>{chat.machine || t("chat.server")}</span>
        </div>
        <AskCard key={ask.request} chat={chat.id} ask={ask} keys={question} lead={false} onAnswered={() => onAnswer()} />
      </div>
    </>
  );
}

function ReleaseQuick({ w, onClose }: { w: Extract<Wait, { kind: "release" }>; onClose: () => void }) {
  const repo = w.repo!;
  const { data } = useData<NextRelease>("/next/" + repo);
  const risks = (data?.pulls || []).flatMap((p) => p.risks || []);
  const high = risks.filter((r) => r.level === "high").length;
  const medium = risks.filter((r) => r.level === "medium").length;
  return (
    <>
      <QuickHead icon={Rocket} tone="blue" crumb={shortRepo(repo)} strong={t("releases.next")} to={nextPath(repo)} onClose={onClose} />
      <div className="ib-quick-body">
        <h2>{titleOf(w)}</h2>
        <div className="ib-quick-meta">
          <span>{t("inbox.release.since", { name: w.last.name, when: short(w.last.at) })}</span>
        </div>
        {w.stopped && (
          <div className="ib-beyond">
            <TriangleAlert size={15} />
            <span>
              <b>{t("inbox.tag.stopped")}:</b> {w.stopped}
            </span>
          </div>
        )}
        {data && (
          <div className="ib-chips">
            {data.left_to_do > 0 && <Chip tone="orange">{tn("inbox.release.toDo", data.left_to_do)}</Chip>}
            {high > 0 && <Chip tone="red">{tn("inbox.chip.highRisks", high)}</Chip>}
            {medium > 0 && <Chip tone="orange">{tn("inbox.chip.mediumRisks", medium)}</Chip>}
            {w.holder && <Chip tone="blue">{t("inbox.release.held", { who: w.holder })}</Chip>}
          </div>
        )}
        <h3>{t("inbox.release.carries")}</h3>
        <div className="ib-proofs">
          {w.pulls.map((p) => (
            <a className="ib-proof" key={p.pull} {...link(pullPath(p.pull))}>
              <GitMerge size={14} className="faint" />
              <span className="ib-proof-point">{p.title}</span>
              <span className="ib-proof-files mono">#{p.pull.split("#")[1]}</span>
            </a>
          ))}
        </div>
      </div>
      <div className="ib-quick-foot">
        <a className="btn primary ib-foot-btn" {...link(nextPath(repo))}>
          <Rocket size={14} /> {t("inbox.act.prepare")}
        </a>
      </div>
    </>
  );
}

function NoticeQuick({ x, onClose, onGone }: { x: Notice; onClose: () => void; onGone: () => void }) {
  const [busy, setBusy] = useState(false);
  const act = x.asks?.act;
  const run = async () => {
    if (!act) return;
    if (act.to) return navigate(act.to);
    setBusy(true);
    try {
      await act.run?.();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <QuickHead
        icon={x.icon}
        tone={x.tone}
        crumb={x.place?.split(" · ")[0] || t("inbox.notices")}
        strong={x.task ? t("inbox.ref.task", { id: x.task.id }) : t(kindKeys[x.kind])}
        onClose={onClose}
      />
      <div className="ib-quick-body">
        <h2>{x.title}</h2>
        {x.detail && <p className="ib-notice-detail">{x.detail}</p>}
        {x.asks && (
          <div className="ib-can">
            <b>{t("inbox.canDo")}</b>
            <p>{x.asks.what}</p>
            {x.asks.steps && (
              <ol>
                {x.asks.steps.map((s) => (
                  <li key={s}>{s}</li>
                ))}
              </ol>
            )}
          </div>
        )}
        <dl className="ib-props">
          <dt>{t("inbox.when")}</dt>
          <dd>{clockAt(x.at)}</dd>
          {x.task && (
            <>
              <dt>{t("inbox.task")}</dt>
              <dd>
                <a className="ib-link" {...link("/tasks/" + x.task.id)}>
                  {firstLine(x.task.task)}
                </a>
              </dd>
            </>
          )}
          {x.place && (
            <>
              <dt>{t("inbox.where")}</dt>
              <dd>{x.place}</dd>
            </>
          )}
        </dl>
      </div>
      <div className="ib-quick-foot">
        {act ? (
          <button className="btn primary ib-foot-btn" disabled={busy} onClick={run}>
            {act.label}
          </button>
        ) : (
          x.to && (
            <a className="btn primary ib-foot-btn" {...link(x.to)}>
              {t("inbox.act.open")}
            </a>
          )
        )}
        <button className="btn ib-foot-btn" onClick={onGone}>
          {t("inbox.removeNotice")}
        </button>
        <span className="grow" />
        <span className="desktop-only">
          <Kbd k="E" label={t("inbox.keys.hide")} />
        </span>
      </div>
    </>
  );
}

function BundleQuick({ rows, onClose, onGone, onPick }: { rows: Notice[]; onClose: () => void; onGone: () => void; onPick: (key: string) => void }) {
  return (
    <>
      <QuickHead icon={rows[0].icon} tone={rows[0].tone} crumb={t("inbox.notices")} strong={t(kindKeys[rows[0].kind])} onClose={onClose} />
      <div className="ib-quick-body">
        <h2>{bundleTitle(rows)}</h2>
        <div className="ib-proofs">
          {rows.map((n) => (
            <button className="ib-proof" key={n.key} onClick={() => onPick(n.key)}>
              <n.icon size={14} className={"ib-tone-" + n.tone} />
              <span className="ib-proof-point">
                {n.title}
                {n.detail && <span className="faint"> {n.detail}</span>}
              </span>
              <span className="ib-proof-files">{hm(n.at)}</span>
            </button>
          ))}
        </div>
      </div>
      <div className="ib-quick-foot">
        <button className="btn ib-foot-btn" onClick={onGone}>
          {t("inbox.removeNotices")}
        </button>
        <span className="grow" />
        <span className="desktop-only">
          <Kbd k="E" label={t("inbox.keys.hide")} />
        </span>
      </div>
    </>
  );
}
