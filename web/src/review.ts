import type { Decision } from "./api";
import type { Wait } from "./pages/Inbox";

// The review of the inbox: what an agent prepared from what waits for the user, as kamar keeps it, and what each of
// its options does through the routes the rest of the app uses. Nothing here touches the page, so that it can be
// tested on its own.

export type Does = "merge" | "changes" | "answer" | "reply" | "approve" | "reject" | "apply" | "prepare" | "split" | "look" | "later";

export interface ReviewOption {
  label: string;
  effect: string;
  does: Does;
  answer?: number;
  draft?: string;
}

export interface ReviewDecision {
  items: string[];
  title: string;
  summary: string;
  why: string;
  unasked: string;
  facts: { text: string; tone: "good" | "warn" | "bad" }[];
  question: string;
  options: ReviewOption[];
  recommended: number;
  fallback?: boolean;
}

export interface ReviewAside {
  text: string;
  kind: "alone" | "running" | "shipped" | "error" | "other";
}

export interface InboxReview {
  decisions: ReviewDecision[];
  aside: ReviewAside[];
  written: string;
  error?: string;
}

// ReviewItem and ReviewNotice are what the review reads of the inbox, as kamar's server takes them.
export interface ReviewItem {
  id: string;
  kind: Wait["kind"];
  repo?: string;
  title: string;
  author?: string;
  mine?: boolean;
  task?: string;
  draft?: boolean;
  lines?: number;
  files?: number;
  age?: string;
  summary?: string;
  why?: string;
  high_risks?: string[];
  overlaps?: number[];
  facts?: string[];
  question?: string;
  options?: string[];
  picked?: number;
  secret?: boolean;
}

export interface ReviewNotice {
  key: string;
  kind: string;
  text: string;
  age?: string;
}

// NoticeLine is what the review needs of one of the inbox's notices.
export interface NoticeLine {
  key: string;
  group: string;
  title: string;
  detail?: string;
  at: string;
}

// age says how long ago when was, as 5m, 3h or 2d.
export function age(when: string, now = Date.now()): string {
  const m = Math.max(0, Math.round((now - new Date(when).getTime()) / 60000));
  if (m < 60) return m + "m";
  if (m < 48 * 60) return Math.round(m / 60) + "h";
  return Math.round(m / 1440) + "d";
}

function firstLine(text: string): string {
  return text.split("\n")[0].replace(/^#+\s*/, "").trim();
}

function optionsOf(d?: Decision): string[] | undefined {
  return d?.options.map((o) => (o.effect ? `${o.label}: ${o.effect}` : o.label));
}

// itemOf is a wait of the inbox as the review reads it.
export function itemOf(w: Wait, now = Date.now()): ReviewItem {
  const base = { id: w.key, kind: w.kind, repo: w.repo, age: age(w.at, now) };
  switch (w.kind) {
    case "pull": {
      const p = w.pull;
      return {
        ...base,
        title: p.title,
        author: p.author,
        mine: !!p.task,
        task: p.task,
        draft: p.state === "draft",
        lines: p.additions + p.deletions,
        files: p.files,
        summary: p.brief?.summary,
        why: p.brief?.why,
        high_risks: p.brief?.high_risks,
        overlaps: p.overlaps_with,
        facts: [
          ...(p.automerge?.missing || []).map((m) => "does not merge by itself: " + m.code + (m.detail ? ` (${m.detail})` : "")),
          ...(p.brief?.beyond ? ["goes beyond what was asked: " + p.brief.beyond] : []),
          ...(p.reverts ? [`undoes #${p.reverts}`] : []),
        ],
      };
    }
    case "ask":
    case "task": {
      const task = w.task;
      return {
        ...base,
        title: firstLine(task.task),
        task: task.id,
        why: w.kind === "task" ? task.why : undefined,
        question: task.decision?.question || task.question,
        options: task.secret && !task.decision ? undefined : optionsOf(task.decision),
        picked: task.decision?.recommended,
        secret: !!task.secret && !task.decision,
      };
    }
    case "proposal":
      return {
        ...base,
        title: w.proposal.why,
        summary: w.proposal.items.map((i) => `${i.kind}: ${firstLine(i.task || i.note || i.path || "")}`).join("; "),
      };
    case "setup":
      return { ...base, title: "setup of " + w.setup.repo, facts: (w.setup.gates || []).map((g) => "check: " + g.name) };
    case "decisions":
      return {
        ...base,
        title: w.decisions.title,
        author: w.decisions.author,
        why: "its brief found decisions of this pull request that wait for the user's answer, on its page",
        summary: w.decisions.questions.map((q) => q.decision.what).join(" · "),
      };
    case "release":
      return {
        ...base,
        title: `next release of ${w.repo}`,
        summary: w.pulls.map((p) => `#${p.pull.split("#")[1]} ${p.title}`).join("; "),
        facts: [`${w.pulls.length} merged since ${w.last.name}`, ...(w.stopped ? ["its deploy stops: " + w.stopped] : []), ...(w.holder ? ["held by " + w.holder] : [])],
      };
  }
}

// noticeOf is a notice of the inbox as the review reads it.
export function noticeOf(n: NoticeLine, now = Date.now()): ReviewNotice {
  return { key: n.key, kind: n.group, text: n.detail ? `${n.title} (${n.detail})` : n.title, age: age(n.at, now) };
}

// Step is one thing an option does: a call to kamar, a draft kept on this device, or a page to open.
export type Step =
  | { call: string; body: Record<string, unknown>; item: string }
  | { draft: string; text: string; item: string }
  | { open: string; item: string };

// Target is what an option acts on: the wait it decides.
export type Target = Wait;

export function pullPath(pull: string): string {
  return "/pulls/" + pull.replace("#", "/");
}

// needsText says whether an option takes words from the user before it can do anything: asking for changes and
// answering a question in words.
export function needsText(o: ReviewOption): boolean {
  return o.does === "changes" || o.does === "reply";
}

// draftOnly says whether asking for changes on a pull request leaves a draft only: someone else's, which kamar does
// not publish on GitHub until the user says so.
export function draftOnly(w: Target): boolean {
  return w.kind === "pull" && !w.pull.task;
}

// stepsOf are what an option does on its waits, with what the user wrote when it takes words. Leaving for later and
// taking a batch apart do nothing; asking for changes on someone else's pull request only keeps a draft. It throws
// when the option cannot be done on a wait, such as merging a pull request whose head kamar does not know.
export function stepsOf(o: ReviewOption, targets: Target[], text = "", method = "squash"): Step[] {
  const out: Step[] = [];
  const words = text.trim();
  if (needsText(o) && !words) throw new Error("text");
  for (const w of targets) {
    switch (o.does) {
      case "merge":
        if (w.kind !== "pull" || !w.pull.head_sha || w.pull.state !== "open") throw new Error("merge:" + w.key);
        out.push({ call: pullPath(w.pull.pull) + "/act", body: { action: "merge", method, sha: w.pull.head_sha }, item: w.key });
        break;
      case "changes":
        if (w.kind !== "pull") throw new Error("changes:" + w.key);
        // A task's own agent makes the changes asked of its pull request; anyone else's gets a draft comment.
        if (w.pull.task) out.push({ call: `/tasks/${w.pull.task}/answer`, body: { answer: words }, item: w.key });
        else out.push({ draft: w.pull.pull, text: words, item: w.key });
        break;
      case "answer":
        if ((w.kind !== "ask" && w.kind !== "task") || !w.task.decision?.options.some((x) => x.option === o.answer)) throw new Error("answer:" + w.key);
        out.push({ call: `/tasks/${w.task.id}/answer`, body: { option: o.answer }, item: w.key });
        break;
      case "reply":
        if (w.kind !== "ask" && w.kind !== "task") throw new Error("reply:" + w.key);
        out.push({ call: `/tasks/${w.task.id}/answer`, body: { answer: words }, item: w.key });
        break;
      case "approve":
      case "reject":
        if (w.kind !== "proposal") throw new Error(o.does + ":" + w.key);
        out.push({
          call: `/proposals/${w.proposal.id}/decide`,
          body: o.does === "approve" ? { keep: w.proposal.items.map((_, i) => i + 1), start: true } : { keep: [] },
          item: w.key,
        });
        break;
      case "apply":
        if (w.kind !== "setup") throw new Error("apply:" + w.key);
        out.push({ call: "/settings/repos/suggestion", body: { source: w.setup.source, action: "accept" }, item: w.key });
        break;
      case "prepare":
        if (w.kind !== "release" || !w.repo) throw new Error("prepare:" + w.key);
        out.push({ call: `/next/${w.repo}/take`, body: {}, item: w.key });
        break;
      case "look":
        out.push({ open: pathOf(w), item: w.key });
        break;
      case "split":
      case "later":
        break;
    }
  }
  return out;
}

// pathOf is the page of a wait.
export function pathOf(w: Target): string {
  switch (w.kind) {
    case "pull":
      return pullPath(w.pull.pull);
    case "ask":
    case "task":
      return "/tasks/" + w.task.id;
    case "proposal":
      return "/?type=questions";
    case "setup":
      return "/settings/repos";
    case "release":
      return "/releases/next/" + w.repo;
    case "decisions":
      return pullPath(w.decisions.pull);
  }
}

// StepFailed is how run says a step failed: the wait it was on, and the waits whose steps it had done before.
export class StepFailed extends Error {
  item: string;
  done: string[];
  constructor(cause: Error, item: string, done: string[]) {
    super(cause.message);
    this.item = item;
    this.done = done;
  }
}

// run does an option's steps in order, the calls through call and the drafts through keep, and says the pages to
// open. A step that fails stops it with a StepFailed.
export async function run(
  steps: Step[],
  call: (path: string, body: unknown) => Promise<unknown>,
  keep: (pull: string, text: string) => unknown,
): Promise<string[]> {
  const open: string[] = [];
  const done: string[] = [];
  for (const s of steps) {
    try {
      if ("call" in s) await call(s.call, s.body);
      else if ("draft" in s) await keep(s.draft, s.text);
      else open.push(s.open);
    } catch (e) {
      throw new StepFailed(e as Error, s.item, done);
    }
    if (!done.includes(s.item)) done.push(s.item);
  }
  return open;
}

// stillWaiting are the waits of a decision the inbox still has, by its keys now: those done since, as a pull request
// of a batch that merged before another failed, are not done twice.
export function stillWaiting(targets: Target[], now: Set<string>): Target[] {
  return targets.filter((w) => now.has(w.key));
}

// splitOf takes a batch apart: a decision for each of its waits, with the options each has on its own, and the
// recommended one first.
export function splitOf(d: ReviewDecision, waits: Map<string, Target>): ReviewDecision[] {
  return d.items.map((id) => {
    const w = waits.get(id);
    const options: ReviewOption[] =
      w?.kind === "proposal"
        ? [opt("approve"), opt("reject"), opt("later")]
        : w?.kind === "pull" && w.pull.state === "open"
          ? [opt("merge"), opt("changes"), opt("later")]
          : [opt("look"), opt("later")];
    return {
      items: [id],
      title: w ? titleOf(w) : id,
      summary: w?.kind === "pull" ? w.pull.brief?.summary || "" : "",
      why: "",
      unasked: "",
      facts: [],
      question: "",
      options,
      recommended: 1,
      fallback: true,
    };
  });
}

function opt(does: Does): ReviewOption {
  return { label: "", effect: "", does };
}

export function titleOf(w: Target): string {
  switch (w.kind) {
    case "pull":
      return w.pull.title;
    case "ask":
    case "task":
      return w.task.decision?.question || w.task.question || firstLine(w.task.task);
    case "proposal":
      return w.proposal.why;
    case "setup":
      return w.setup.repo;
    case "release":
      return w.repo || "";
    case "decisions":
      return w.decisions.title;
  }
}

// Outcome is what the user decided on a decision of the review: the option, or later; draft says changes were left in
// a draft.
export interface Outcome {
  does: Does;
  label: string;
  draft?: boolean;
}

// Tally counts what a review came to: what merged, what was answered, approved or rejected, prepared, left in a draft,
// and left for later.
export function tally(outcomes: Outcome[], sizes: number[]): Record<"merged" | "answered" | "decided" | "drafts" | "asked" | "later" | "prepared", number> {
  const out = { merged: 0, answered: 0, decided: 0, drafts: 0, asked: 0, later: 0, prepared: 0 };
  outcomes.forEach((o, i) => {
    const n = sizes[i] || 1;
    if (o.does === "merge") out.merged += n;
    else if (o.does === "answer" || o.does === "reply") out.answered += n;
    else if (o.does === "approve" || o.does === "reject" || o.does === "apply") out.decided += n;
    else if (o.does === "changes" && o.draft) out.drafts += n;
    else if (o.does === "changes") out.asked += n;
    else if (o.does === "prepare") out.prepared += n;
    else if (o.does === "later") out.later += n;
  });
  return out;
}

// waitsOf are the waits of a review's decision, the ones the inbox still has.
export function waitsOf(d: ReviewDecision, waits: Map<string, Target>): Target[] {
  return d.items.flatMap((id) => (waits.has(id) ? [waits.get(id)!] : []));
}
