import {
  ArrowUpRight,
  Bot,
  CircleAlert,
  CircleCheck,
  Clock,
  FileText,
  FolderGit2,
  GitMerge,
  GitPullRequest,
  MessageCircleQuestionMark,
  Plus,
  Rocket,
  Search,
  Settings2,
  Sparkle,
  TriangleAlert,
  X,
  type LucideIcon,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, changed, useData, type AutoMerge, type NextRelease, type Proposal, type PullLine, type PullView, type Release, type Status, type TaskLine, type TaskView } from "../api";
import { Chip, type Tone } from "../components/Chip";
import { Reply } from "../components/GoOn";
import { Kbd } from "../components/Kbd";
import { Keys } from "../components/Keys";
import { Markdown } from "../components/Markdown";
import { PlanRings, PlanWeek, planRead } from "../components/Plan";
import { ProposalCard } from "../components/Proposal";
import { Activity } from "../components/Queue";
import { RepoChooser } from "../components/RepoChooser";
import { SecretForm } from "../components/SecretForm";
import { SetupSuggestion, type SuggestionLine } from "../components/SetupSuggestion";
import { Skeleton } from "../components/Skeleton";
import { Tile } from "../components/Tile";
import { toast } from "../components/Toast";
import { at as clockAt, short, shortRepo, usd, whyText } from "../format";
import { t, tn, type Key } from "../i18n";
import { scoped, useProject } from "../project";
import { link, navigate } from "../router";
import { nextPath } from "./NextRelease";

// The inbox is what only the user can decide (waits), what kamar tells them and asks nothing (notices), and the pull
// requests kamar merged by itself (alone); each wait or merged pull request opens beside the list with what it takes
// to decide it.

type Group = "waits" | "notices" | "alone";

export type Wait =
  | { key: string; kind: "pull"; at: string; pull: PullLine }
  | { key: string; kind: "ask" | "task"; at: string; task: TaskLine }
  | { key: string; kind: "proposal"; at: string; proposal: Proposal }
  | { key: string; kind: "setup"; at: string; setup: SuggestionLine }
  | { key: string; kind: "release"; at: string; repo: string; pulls: PullLine[]; last: Release; holder?: string };

interface Notice {
  key: string;
  tone: Tone;
  title: string;
  detail?: string;
  at: string;
  to?: string;
}

export interface InboxData {
  status?: Status;
  error?: string;
  waits: Wait[];
  notices: Notice[];
  alone: PullLine[];
  hidden: number;
  hide: (key: string) => void;
  unhide: () => void;
}

const hiddenKey = "kamar:inbox-hidden";

function readHidden(): string[] {
  try {
    return JSON.parse(localStorage.getItem(hiddenKey) || "[]");
  } catch {
    return [];
  }
}

const day = 86400000;

// useInbox gathers what the inbox shows, only while on is set; the inbox's sidebar and its page share it.
export function useInbox(on: boolean): InboxData {
  const project = useProject();
  const { data: status, error } = useData<Status>(on ? scoped("/status", project) : null);
  const { data: whole } = useData<Proposal[]>(on ? "/proposals" : null);
  const { data: suggestions } = useData<SuggestionLine[]>(on ? "/suggestions" : null);
  const { data: releases } = useData<Release[]>(on ? scoped("/releases?limit=200", project) : null);
  const { data: merged } = useData<PullLine[]>(on ? scoped("/pulls?state=merged&limit=200", project) : null);
  const [hidden, setHidden] = useState(readHidden);
  const keep = (keys: string[]) => {
    setHidden(keys);
    try {
      localStorage.setItem(hiddenKey, JSON.stringify(keys.slice(-200)));
    } catch {
      /* kept for this visit */
    }
  };

  return useMemo(() => {
    const all: Wait[] = [];
    if (status) {
      for (const task of status.waiting_for_user) all.push({ key: `ask:${task.id}:${task.question || task.secret || ""}`, kind: "ask", at: task.ended || task.created, task });
      for (const task of status.ended_last_day.filter((x) => x.state === "needs_human"))
        all.push({ key: `task:${task.id}:${task.ended || ""}`, kind: "task", at: task.ended || task.created, task });
      for (const p of status.proposals_waiting || []) {
        const proposal = whole?.find((w) => w.id === p.id) || p;
        all.push({ key: `proposal:${p.id}`, kind: "proposal", at: p.created, proposal });
      }
      for (const setup of (suggestions || []).filter((x) => x.state === "ready")) all.push({ key: `setup:${setup.source}:${setup.at}`, kind: "setup", at: setup.at, setup });
      for (const pull of status.pending_merge.newest)
        all.push({ key: `pull:${pull.pull}:${pull.additions}:${pull.deletions}:${pull.state}`, kind: "pull", at: pull.created, pull });
      // The next release of a repository waits once a pull request merged after its latest release.
      const latest = new Map<string, Release>();
      for (const r of releases || []) if (!latest.has(r.repo)) latest.set(r.repo, r);
      for (const [repo, last] of latest) {
        const shipped = new Set((releases || []).filter((r) => r.repo === repo).flatMap((r) => r.pulls.map((p) => p.number)));
        const pulls = (merged || []).filter(
          (p) => p.pull.startsWith(repo + "#") && !shipped.has(Number(p.pull.split("#")[1])) && new Date(p.merged || 0) > new Date(last.at),
        );
        if (!pulls.length) continue;
        const held = status.releases_held?.find((h) => h.repo === repo)?.holder;
        const holder = held ? (held.you ? t("inbox.release.you") : held.by.session || held.by.machine || held.who) : undefined;
        all.push({ key: `release:${repo}:${pulls.length}`, kind: "release", at: pulls[pulls.length - 1].merged || last.at, repo, pulls, last, holder });
      }
    }
    const waits = all.filter((w) => !hidden.includes(w.key));

    const notices: Notice[] = [];
    if (status) {
      if (status.queue_paused_since)
        notices.push({ key: "paused", tone: "orange", title: t("queue.paused"), detail: status.queue_paused_why, at: status.queue_paused_since, to: "/tasks" });
      const plan = status.plan;
      if (plan?.held_until)
        notices.push({ key: "held", tone: "orange", title: t("plan.held", { when: clockAt(plan.held_until) }), detail: planRead(plan), at: plan.as_of, to: "/agents" });
      for (const task of status.running)
        notices.push({ key: "run:" + task.id, tone: "blue", title: t("inbox.notice.running", { task: firstLine(task.task) }), detail: task.machine, at: task.started || task.created, to: "/tasks/" + task.id });
      if (status.queued.length)
        notices.push({ key: "queued", tone: "gray", title: tn("now.queuedN", status.queued.length), detail: firstLine(status.queued[0].task), at: status.queued[0].created, to: "/tasks" });
      for (const task of status.ended_last_day.filter((x) => x.state !== "needs_human")) {
        const tone: Tone = task.state === "done" ? "green" : task.state === "failed" ? "red" : "gray";
        notices.push({
          key: "end:" + task.id,
          tone,
          title: t(("inbox.notice." + (task.state === "done" ? "done" : task.state === "failed" ? "failed" : "ended")) as Key, { task: firstLine(task.task) }),
          detail: task.state === "done" ? (task.pr ? t("inbox.notice.withPR") : task.repo) : whyText(task.why),
          at: task.ended || task.created,
          to: "/tasks/" + task.id,
        });
      }
      for (const r of status.latest_releases.filter((r) => Date.now() - new Date(r.at).getTime() < 2 * day))
        notices.push({ key: "rel:" + r.repo + r.name, tone: "purple", title: t("inbox.notice.release", { name: r.name, repo: shortRepo(r.repo) }), detail: tn("releases.pullsN", r.pulls.length), at: r.at });
      for (const s of (suggestions || []).filter((x) => x.state === "detecting"))
        notices.push({ key: "detect:" + s.source, tone: "gray", title: t("suggest.reading", { repo: s.repo }), at: s.at });
    }
    notices.sort((a, b) => b.at.localeCompare(a.at));

    const alone = (merged || []).filter((p) => p.merged_alone && Date.now() - new Date(p.merged || 0).getTime() < 7 * day);
    return {
      status,
      error,
      waits,
      notices,
      alone,
      hidden: all.length - waits.length,
      hide: (key: string) => keep([...hidden, key]),
      unhide: () => keep([]),
    };
  }, [status, error, whole, suggestions, releases, merged, hidden]);
}

function firstLine(text: string): string {
  return text.split("\n")[0].replace(/^#+\s*/, "");
}

function pullPath(pull: string): string {
  return "/pulls/" + pull.replace("#", "/");
}

const groups: { id: Group; key: Key; icon: LucideIcon; tone: Tone }[] = [
  { id: "waits", key: "inbox.waits", icon: CircleAlert, tone: "accent" },
  { id: "notices", key: "inbox.notices", icon: Clock, tone: "gray" },
  { id: "alone", key: "inbox.alone", icon: GitMerge, tone: "green" },
];

function counts(d: InboxData): Record<Group, number> {
  return { waits: d.waits.length, notices: d.notices.length, alone: d.alone.length };
}

// InboxNav is the inbox's sidebar: search and a new task, its three groups with how many each holds, what kamar is
// doing and the plan.
export function InboxNav({ inbox, onSearch, onNewTask }: { inbox: InboxData; onSearch: () => void; onNewTask: () => void }) {
  const n = counts(inbox);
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
      {groups.map((g) => (
        <button key={g.id} className="nav ib-nav" onClick={() => document.getElementById("ib-" + g.id)?.scrollIntoView({ behavior: "smooth", block: "start" })}>
          <span className={"ib-nav-icon " + g.tone}>
            <g.icon size={15} strokeWidth={1.9} />
          </span>
          {t(g.key)}
          <span className={"count" + (g.id === "waits" && n.waits ? " hot" : "")}>{n[g.id]}</span>
        </button>
      ))}
      <div className="side-foot">
        <Activity status={inbox.status} />
        {inbox.status?.plan && (
          <div className="ib-plan">
            <div className="ib-plan-title">{t("plan.title")}</div>
            <PlanRings plan={inbox.status.plan} />
          </div>
        )}
      </div>
    </>
  );
}

// Inbox is the home page: what waits for the user, the notices and what merged by itself, with the one picked open
// beside them. J and K move, E takes one off, M merges the pull request picked, Enter opens its page.
export function Inbox({ inbox, onNewTask }: { inbox: InboxData; onNewTask: () => void }) {
  const { status: s, error, waits, notices, alone } = inbox;
  const [tab, setTab] = useState<Group>("waits");
  const [picked, setPicked] = useState<string>();
  const [sheet, setSheet] = useState<"" | "open" | "focus">("");
  const [merging, setMerging] = useState<string[]>([]);
  const n = counts(inbox);
  const items: { key: string; wait?: Wait; pull?: PullLine }[] = [
    ...waits.filter((w) => !merging.includes(w.key)).map((w) => ({ key: w.key, wait: w })),
    ...alone.map((p) => ({ key: "alone:" + p.pull, pull: p })),
  ];
  const current = items.find((i) => i.key === picked) || items[0];
  const keys = useRef({ items, current });
  keys.current = { items, current };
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
      const { items, current } = keys.current;
      const at = current ? items.indexOf(current) : -1;
      if (k === "j" || k === "k") {
        const next = items[Math.min(items.length - 1, Math.max(0, at + (k === "j" ? 1 : -1)))];
        if (!next) return;
        e.preventDefault();
        setPicked(next.key);
        document.querySelector(`[data-ib="${CSS.escape(next.key)}"]`)?.scrollIntoView({ block: "nearest" });
      } else if (k === "e" && current?.wait) {
        e.preventDefault();
        const next = items[at + 1] || items[at - 1];
        inbox.hide(current.wait.key);
        setPicked(next?.key);
        toast(t("inbox.hidden"), { sub: titleOf(current.wait) });
      } else if (k === "m" && current?.wait?.kind === "pull") {
        e.preventDefault();
        merge.current();
      } else if (e.key === "Enter" && current && !el.closest("button, a, .ib-quick")) {
        e.preventDefault();
        navigate(openPath(current.wait, current.pull));
      } else if (e.key === "Escape" && sheet) {
        setSheet("");
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [inbox, sheet]);

  const pick = (key: string, open: "" | "open" | "focus" = "") => {
    setPicked(key);
    if (open) setSheet(open);
  };
  const merged = (key: string) => {
    setMerging((m) => [...m, key]);
    setSheet("");
  };

  return (
    <div className={"ib" + (sheet ? " sheet" : "")} data-tab={tab}>
      <div className="ib-list">
        <div className="ib-head">
          <span className="ib-head-title">{t("inbox.waits")}</span>
          <span className="ib-head-sub">{t("inbox.waitsSub")}</span>
          <span className="ib-head-keys">
            <Kbd k={["J", "K"]} label={t("inbox.keys.move")} />
            <Kbd k="E" label={t("inbox.keys.hide")} />
            <Kbd k="M" label={t("inbox.keys.merge")} />
          </span>
        </div>
        <div className="ib-phone-head">
          <div>
            <h1>{t("nav.now")}</h1>
            <PlanWeek plan={s?.plan} />
          </div>
          <button className="ib-round" onClick={() => window.dispatchEvent(new Event("kamar:palette"))} aria-label={t("common.search")}>
            <Search size={18} />
          </button>
        </div>
        <div className="ib-tabs" role="tablist">
          {groups.map((g) => (
            <button key={g.id} role="tab" aria-selected={tab === g.id} className={tab === g.id ? "on" : ""} onClick={() => setTab(g.id)}>
              {t(g.key)} <span className={g.id === "waits" && n.waits ? "hot" : ""}>{n[g.id]}</span>
            </button>
          ))}
        </div>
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
          {error && <div className="error" style={{ margin: 14 }}>{t("common.error", { why: error })}</div>}
          {!s && !error && <Skeleton rows={5} />}
          {s && (
            <>
              <section className="ib-group waits" id="ib-waits">
                {waits.length === 0 ? (
                  <div className="ib-calm">
                    <CircleCheck size={16} color="var(--green)" /> {t("now.calm")}
                  </div>
                ) : (
                  waits
                    .filter((w) => !merging.includes(w.key))
                    .map((w) => (
                      <WaitRow key={w.key} w={w} on={current?.key === w.key} onPick={(open) => pick(w.key, open)} onMerged={() => merged(w.key)} onHide={() => inbox.hide(w.key)} />
                    ))
                )}
                {s.pending_merge.open > s.pending_merge.newest.length && (
                  <a className="ib-more" {...link("/pulls")}>
                    {t("common.seeAllN", { n: s.pending_merge.open })}
                  </a>
                )}
                {inbox.hidden > 0 && (
                  <button className="ib-more" onClick={inbox.unhide}>
                    {tn("inbox.hiddenN", inbox.hidden)} · {t("inbox.unhide")}
                  </button>
                )}
              </section>

              <section className="ib-group notices" id="ib-notices">
                <div className="ib-group-head">
                  {t("inbox.notices")} <span className="faint">{t("inbox.noticesSub")}</span>
                </div>
                {notices.length === 0 ? (
                  <div className="ib-calm faint">{t("inbox.noNotices")}</div>
                ) : (
                  notices.map((x) => <NoticeRow key={x.key} x={x} />)
                )}
              </section>

              <section className="ib-group alone" id="ib-alone">
                <div className="ib-group-head">
                  {t("inbox.alone")} <span className="faint">{t("inbox.aloneSub")}</span>
                </div>
                {alone.length === 0 ? (
                  <div className="ib-calm faint">{t("inbox.noneAlone")}</div>
                ) : (
                  alone.map((p) => {
                    const key = "alone:" + p.pull;
                    return (
                      <Row
                        key={key}
                        id={key}
                        on={current?.key === key}
                        icon={GitMerge}
                        tone="green"
                        title={p.title}
                        why={p.brief?.summary || t("inbox.alone.why")}
                        chips={<Chip tone="gray">{tn("inbox.chip.lines", p.additions + p.deletions)}</Chip>}
                        at={p.merged || p.created}
                        refText={shortRepo(p.pull)}
                        onPick={(open) => pick(key, open)}
                        actions={
                          <>
                            <button className="btn ib-act" onClick={() => pick(key, "open")}>
                              {t("inbox.act.see")}
                            </button>
                            <a className="btn ib-act" {...link(pullPath(p.pull))}>
                              {t("inbox.act.open")}
                            </a>
                          </>
                        }
                      />
                    );
                  })
                )}
              </section>
            </>
          )}
        </div>
      </div>
      <aside className="ib-quick" aria-label={t("inbox.quick")}>
        {current?.wait ? (
          <Quick key={current.key} w={current.wait} focus={sheet === "focus"} onClose={() => setSheet("")} onMerged={() => merged(current.key)} mergeRef={merge} />
        ) : current?.pull ? (
          <PullQuick key={current.key} line={current.pull} onClose={() => setSheet("")} onMerged={() => {}} mergeRef={merge} />
        ) : (
          <div className="ib-quick-empty faint">
            <CircleCheck size={18} /> {t("now.calm")}
            <button className="btn" onClick={onNewTask}>
              <Plus size={14} /> {t("task.new")}
            </button>
          </div>
        )}
      </aside>
    </div>
  );
}

function openPath(w?: Wait, pull?: PullLine): string {
  if (pull) return pullPath(pull.pull);
  if (!w) return "/";
  switch (w.kind) {
    case "pull":
      return pullPath(w.pull.pull);
    case "ask":
    case "task":
      return "/tasks/" + w.task.id;
    case "release":
      return nextPath(w.repo);
    case "setup":
      return "/settings/repos";
    default:
      return "/";
  }
}

function titleOf(w: Wait): string {
  switch (w.kind) {
    case "pull":
      return w.pull.title;
    case "ask":
      return w.task.secret && !w.task.question ? t("inbox.ask.secret", { name: w.task.secret }) : w.task.question || firstLine(w.task.task);
    case "task":
      return firstLine(w.task.task);
    case "proposal":
      return w.proposal.why;
    case "setup":
      return t("suggest.title", { repo: w.setup.repo });
    case "release":
      return tn("inbox.release.title", w.pulls.length, { repo: shortRepo(w.repo) });
  }
}

function Row({
  id,
  on,
  icon,
  tone,
  title,
  why,
  chips,
  at,
  refText,
  onPick,
  actions,
}: {
  id: string;
  on: boolean;
  icon: LucideIcon;
  tone: Tone;
  title: string;
  why: string;
  chips?: ReactNode;
  at: string;
  refText: string;
  onPick: (open: "" | "open") => void;
  actions: ReactNode;
}) {
  const phone = () => window.matchMedia("(max-width: 820px)").matches;
  return (
    <div
      className={"ib-row" + (on ? " on" : "")}
      data-ib={id}
      role="button"
      tabIndex={-1}
      aria-current={on || undefined}
      onClick={(e) => {
        if ((e.target as HTMLElement).closest(".ib-actions, a, button")) return;
        onPick(phone() ? "open" : "");
      }}
    >
      <Tile icon={icon} tone={tone} size={30} />
      <div className="ib-main">
        <div className="ib-top">
          <span>{refText}</span>
          <span>{short(at)}</span>
        </div>
        <div className="ib-title">{title}</div>
        <div className="ib-why">{why}</div>
        {chips && <div className="ib-chips">{chips}</div>}
        <div className="ib-actions">{actions}</div>
      </div>
      <div className="ib-end">
        <span>{short(at)}</span>
        <span className="ib-ref">{refText}</span>
      </div>
    </div>
  );
}

// missed is how far a pull request is from merging by itself: the codes it misses.
function missed(v: AutoMerge | undefined, code: string): AutoMerge["missing"][number] | undefined {
  return v?.missing.find((m) => m.code === code);
}

function PullChips({ p }: { p: PullLine }) {
  const v = p.automerge;
  const lines = p.additions + p.deletions;
  if (!v)
    return (
      <>
        {p.state === "draft" && <Chip tone="gray">{t("pull.draft")}</Chip>}
        {!!p.brief?.high_risks?.length && <Chip tone="red">{tn("inbox.chip.highRisks", p.brief.high_risks.length)}</Chip>}
        {!!p.overlaps_with?.length && <Chip tone="orange">{t("inbox.chip.overlaps", { with: p.overlaps_with.map((n) => "#" + n).join(", ") })}</Chip>}
        {(p.brief_status === "stale" || p.brief_status === "failed") && <Chip tone="yellow">{t("inbox.chip.staleBrief")}</Chip>}
        <Chip tone="gray">{tn("inbox.chip.lines", lines)}</Chip>
      </>
    );
  const ci = missed(v, "checks");
  const ciTone: Tone = !ci ? "green" : ci.detail === "failed" ? "red" : ci.detail === "pending" ? "yellow" : "gray";
  return (
    <>
      {p.state === "draft" && <Chip tone="gray">{t("pull.draft")}</Chip>}
      <Chip tone={ciTone}>{t(("inbox.chip.ci." + (ci?.detail || "ok")) as Key)}</Chip>
      <Chip tone={missed(v, "review") ? "orange" : "green"}>{t(missed(v, "review") ? "inbox.chip.reviewFindings" : "inbox.chip.reviewOk")}</Chip>
      <Chip tone={missed(v, "proofs") ? "orange" : "green"}>{t(missed(v, "proofs") ? "inbox.chip.proofsMissing" : "inbox.chip.proofsOk")}</Chip>
      <Chip tone={missed(v, "size") ? "orange" : "gray"}>{tn("inbox.chip.lines", lines)}</Chip>
    </>
  );
}

// pullWhy is why a pull request waits for the user, in a line.
function pullWhy(p: PullLine): string {
  const v = p.automerge;
  if (p.state === "draft") return t("inbox.why.draft");
  if (v?.mode === "safe" && !v.declined) {
    if (v.ready) return t("inbox.why.ready");
    if (v.missing.length === 1) return t("inbox.why.onlyYou", { what: condition(v.missing[0], false) });
    return tn("inbox.why.missing", v.missing.length);
  }
  return p.brief?.summary || (p.brief_status === "none" ? t("pulls.brief.none") : t("inbox.why.merge"));
}

function WaitRow({ w, on, onPick, onMerged, onHide }: { w: Wait; on: boolean; onPick: (open: "" | "open" | "focus") => void; onMerged: () => void; onHide: () => void }) {
  const open = (
    <a className="btn ib-act" {...link(openPath(w))}>
      {t("inbox.act.open")}
    </a>
  );
  const look = (label: Key, focus = false) => (
    <button className="btn ib-act ib-go" onClick={() => onPick(focus ? "focus" : "open")}>
      {t(label)}
    </button>
  );
  switch (w.kind) {
    case "pull": {
      const p = w.pull;
      return (
        <Row
          id={w.key}
          on={on}
          icon={GitPullRequest}
          tone="purple"
          title={p.title}
          why={pullWhy(p)}
          chips={<PullChips p={p} />}
          at={w.at}
          refText={shortRepo(p.pull)}
          onPick={onPick}
          actions={
            <>
              {p.state === "draft" ? open : <MergeButton pull={p.pull} sha={p.head_sha} className="btn ib-act ib-go" onMerged={onMerged} />}
              <button className="btn ib-act" onClick={() => onPick("open")}>
                {t("inbox.act.proofs")}
              </button>
            </>
          }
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
          why={t("inbox.why.ask")}
          chips={<Chip tone="orange">{w.task.secret ? t("inbox.chip.secret") : t("inbox.chip.answer")}</Chip>}
          at={w.at}
          refText={t("inbox.ref.task", { id: w.task.id })}
          onPick={onPick}
          actions={
            <>
              {look("inbox.act.answer", true)}
              {open}
            </>
          }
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
          why={whyText(w.task.why) || t("inbox.why.task")}
          chips={<Chip tone="red">{t("state.needs_human")}</Chip>}
          at={w.at}
          refText={t("inbox.ref.task", { id: w.task.id })}
          onPick={onPick}
          actions={
            <>
              {look("inbox.act.goOn", true)}
              {open}
            </>
          }
        />
      );
    case "proposal":
      return (
        <Row
          id={w.key}
          on={on}
          icon={Sparkle}
          tone="accent"
          title={w.proposal.why}
          why={tn("inbox.why.proposal", w.proposal.items.length)}
          at={w.at}
          refText={t("proposal.title")}
          onPick={onPick}
          actions={
            <>
              {look("inbox.act.review")}
              <button className="btn ib-act" onClick={onHide}>
                {t("inbox.keys.hide")}
              </button>
            </>
          }
        />
      );
    case "setup":
      return (
        <Row
          id={w.key}
          on={on}
          icon={Settings2}
          tone="blue"
          title={titleOf(w)}
          why={tn("inbox.why.setup", w.setup.gates?.length || 0)}
          at={w.at}
          refText={shortRepo(w.setup.repo)}
          onPick={onPick}
          actions={
            <>
              {look("inbox.act.review")}
              {open}
            </>
          }
        />
      );
    case "release":
      return (
        <Row
          id={w.key}
          on={on}
          icon={Rocket}
          tone="blue"
          title={titleOf(w)}
          why={t("inbox.release.since", { name: w.last.name, when: short(w.last.at) })}
          chips={w.holder ? <Chip tone="blue">{t("inbox.release.held", { who: w.holder })}</Chip> : undefined}
          at={w.at}
          refText={shortRepo(w.repo)}
          onPick={onPick}
          actions={
            <>
              <a className="btn ib-act ib-go" {...link(nextPath(w.repo))}>
                {t("inbox.act.prepare")}
              </a>
              <button className="btn ib-act" onClick={() => onPick("open")}>
                {t("inbox.act.see")}
              </button>
            </>
          }
        />
      );
  }
}

function NoticeRow({ x }: { x: Notice }) {
  const body = (
    <>
      <span className={"ib-dot " + x.tone} />
      <span className="ib-notice-text">
        <b>{x.title}</b>
        {x.detail && <span className="faint"> {x.detail}</span>}
      </span>
      <span className="ib-notice-at">{Date.now() - new Date(x.at).getTime() < day ? clockAt(x.at) : short(x.at)}</span>
    </>
  );
  return x.to ? (
    <a className="ib-notice" {...link(x.to)}>
      {body}
    </a>
  ) : (
    <div className="ib-notice">{body}</div>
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

function MergeButton({ pull, sha, className, onMerged }: { pull: string; sha: string; className: string; onMerged: () => void }) {
  const { sure, busy, run } = useMerge(pull, sha, onMerged);
  return (
    <button className={className} disabled={busy || !sha} onClick={run}>
      <GitMerge size={14} /> {sure ? t("inbox.sure") : t("inbox.merge")}
    </button>
  );
}

function QuickHead({ icon: Icon, crumb, strong, to, onClose }: { icon: LucideIcon; crumb: string; strong: string; to: string; onClose: () => void }) {
  return (
    <div className="ib-quick-head">
      <Icon size={15} className="faint" />
      <span className="faint">{crumb}</span>
      <span className="faint">/</span>
      <b>{strong}</b>
      <span className="grow" />
      <a className="icon-btn" {...link(to)} title={t("inbox.act.open")} aria-label={t("inbox.act.open")}>
        <ArrowUpRight size={16} />
      </a>
      <button className="icon-btn ib-close" onClick={onClose} aria-label={t("common.close")}>
        <X size={16} />
      </button>
    </div>
  );
}

function Quick({ w, focus, onClose, onMerged, mergeRef }: { w: Wait; focus: boolean; onClose: () => void; onMerged: () => void; mergeRef: React.RefObject<() => void> }) {
  switch (w.kind) {
    case "pull":
      return <PullQuick line={w.pull} onClose={onClose} onMerged={onMerged} mergeRef={mergeRef} />;
    case "ask":
    case "task":
      return <TaskQuick task={w.task} focus={focus} onClose={onClose} />;
    case "proposal":
      return (
        <>
          <QuickHead icon={Sparkle} crumb={t("nav.now")} strong={t("proposal.title")} to="/" onClose={onClose} />
          <div className="ib-quick-body">
            <ProposalCard proposal={w.proposal} />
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
    case "release":
      return <ReleaseQuick w={w} onClose={onClose} />;
  }
}

// Conditions are what a pull request of one of kamar's tasks must meet to merge by itself, in the order kamar checks
// them.
const conditions = ["task", "review", "gates", "proofs", "head", "checks", "protected", "size", "brief"];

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

function PullQuick({ line, onClose, onMerged, mergeRef }: { line: PullLine; onClose: () => void; onMerged: () => void; mergeRef: React.RefObject<() => void> }) {
  const [owner, name, number] = [...line.pull.split("#")[0].split("/"), line.pull.split("#")[1]];
  const { data: p } = useData<PullView>(`/pulls/${owner}/${name}/${number}`);
  const { data: task } = useData<TaskView>(line.task ? "/tasks/" + line.task : null);
  const waiting = line.state === "open";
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
      <QuickHead icon={line.state === "merged" ? GitMerge : GitPullRequest} crumb={shortRepo(line.pull.split("#")[0])} strong={"#" + number} to={pullPath(line.pull)} onClose={onClose} />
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
          ) : (
            <span>
              {t("inbox.byAuthor")} <b>{line.author}</b> · {tn("inbox.chip.lines", line.additions + line.deletions)}
            </span>
          )}
        </div>
        {(waiting || line.state === "draft") && v && <Alone v={v} />}
        <h3>{t("inbox.what")}</h3>
        {b ? <Markdown text={b.summary} /> : <p className="faint">{p ? p.brief?.error || t("pull.noBrief") : t("common.loading")}</p>}
        {line.task && (
          <>
            <h3>{t("inbox.proofs")}</h3>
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
        {b && (
          <>
            <h3>{t("inbox.risk")}</h3>
            {top ? (
              <div className="ib-risk">
                <Chip tone={top.level === "high" ? "red" : top.level === "medium" ? "orange" : "green"}>{t(("risk." + top.level) as Key)}</Chip>
                <Markdown text={top.what} />
              </div>
            ) : (
              <p className="faint">{t("inbox.noRisk")}</p>
            )}
          </>
        )}
      </div>
      {waiting && (
        <div className="ib-quick-foot">
          {asking ? (
            <div className="ib-ask">
              <textarea
                className="textarea"
                rows={3}
                autoFocus
                value={text}
                disabled={sending}
                placeholder={line.task ? t("goOn.donePlaceholder") : t("inbox.changesPlaceholder")}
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
                <button className="btn ib-go" disabled={sending || !text.trim()} onClick={ask}>
                  {t("inbox.changes")}
                </button>
              </div>
            </div>
          ) : (
            <>
              <button className="btn ib-go ib-foot-btn" disabled={busy || !head} onClick={run}>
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
      {line.state === "draft" && (
        <div className="ib-quick-foot">
          <a className="btn ib-go ib-foot-btn" {...link(pullPath(line.pull))}>
            {t("inbox.act.open")}
          </a>
        </div>
      )}
    </>
  );
}

function rank(level: string): number {
  return level === "high" ? 3 : level === "medium" ? 2 : level === "low" ? 1 : 0;
}

function TaskQuick({ task, focus, onClose }: { task: TaskLine; focus: boolean; onClose: () => void }) {
  const asks = task.state === "waiting";
  return (
    <>
      <QuickHead icon={asks ? MessageCircleQuestionMark : TriangleAlert} crumb={shortRepo(task.repo)} strong={t("inbox.ref.task", { id: task.id })} to={"/tasks/" + task.id} onClose={onClose} />
      <div className="ib-quick-body">
        <h2>{firstLine(task.task)}</h2>
        <div className="ib-quick-meta">
          <span>{asks ? t("inbox.why.ask") : whyText(task.why) || t("inbox.why.task")}</span>
        </div>
        {asks && task.secret ? (
          <SecretForm name={task.secret} why={task.question !== task.secret ? task.question : undefined} path={`/tasks/${task.id}/secret`} />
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

function ReleaseQuick({ w, onClose }: { w: Extract<Wait, { kind: "release" }>; onClose: () => void }) {
  const { data } = useData<NextRelease>("/next/" + w.repo);
  const risks = (data?.pulls || []).flatMap((p) => p.risks || []);
  const high = risks.filter((r) => r.level === "high").length;
  const medium = risks.filter((r) => r.level === "medium").length;
  return (
    <>
      <QuickHead icon={Rocket} crumb={shortRepo(w.repo)} strong={t("releases.next")} to={nextPath(w.repo)} onClose={onClose} />
      <div className="ib-quick-body">
        <h2>{titleOf(w)}</h2>
        <div className="ib-quick-meta">
          <span>{t("inbox.release.since", { name: w.last.name, when: short(w.last.at) })}</span>
        </div>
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
        <a className="btn ib-go ib-foot-btn" {...link(nextPath(w.repo))}>
          <Rocket size={14} /> {t("inbox.act.prepare")}
        </a>
      </div>
    </>
  );
}
