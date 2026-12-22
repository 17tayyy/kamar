import { drafted, type Decision, type PullQuestion, type PullQuestions } from "~/data/work";
import type { Wait } from "~/pages/NowPage";

// The review of the inbox: what an agent prepared from what waits for the user, as kamar keeps it, and what each of
// its options does through the routes the rest of the app uses.

// reviewPath is the page of the review, which Now opens, and anything else that wants the user to go over what waits.
export const reviewPath = "/review";

// decide, publish and drop are the options of a question about a decision of a pull request, and of the review comment
// that waits for the user's OK, which the page makes of the inbox's own rows.
export type Does = "merge" | "changes" | "answer" | "reply" | "approve" | "reject" | "apply" | "prepare" | "split" | "look" | "later" | "decide" | "publish" | "drop";

export interface ReviewOption {
  label: string;
  effect: string;
  does: Does;
  answer?: number;
  draft?: string;
  // question and pd are, on a question about a decision of a pull request, its id and what the option does.
  question?: string;
  pd?: "keep" | "change" | "talk";
  instead?: string;
  // ours says the pull request is one of kamar's tasks, whose agent changes what the user wants changed.
  ours?: boolean;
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
  // part is the question of a pull request's decisions this decision is about, when it is about one of them.
  part?: string;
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
  return text
    .split("\n")[0]
    .replace(/^#+\s*/, "")
    .trim();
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
    case "scheduled":
      return { ...base, title: firstLine(w.task.task), task: w.task.id, why: "a scheduled task made it, and it waits for the user's OK to start, in the Inbox" };
    case "proposal":
      return {
        ...base,
        title: w.proposal.why,
        summary: w.proposal.items.map((i) => `${i.kind}: ${firstLine(i.task || i.note || i.path || "")}`).join("; "),
      };
    case "setup":
      if (w.setup.state === "failed")
        return { ...base, title: "setup of " + w.setup.repo, why: "Claude Code could not read the repository to propose its setup: " + (w.setup.error || "") };
      return { ...base, title: "setup of " + w.setup.repo, facts: (w.setup.gates || []).map((g) => "check: " + g.name) };
    case "chat":
      return { ...base, title: w.chat.title, why: "a conversation with Claude Code waits for the user's answer, in the chat" };
    case "decisions":
      return {
        ...base,
        title: w.decisions.title,
        author: w.decisions.author,
        why: "its brief found decisions of this pull request that wait for the user's answer, on its page",
        summary: w.decisions.questions.map((q) => q.decision.what).join(" · "),
      };
  }
}

// noticeOf is a notice of the inbox as the review reads it.
export function noticeOf(n: NoticeLine, now = Date.now()): ReviewNotice {
  return { key: n.key, kind: n.group, text: n.detail ? `${n.title} (${n.detail})` : n.title, age: age(n.at, now) };
}

// Step is one thing an option does: a call to kamar, or a page to open.
export type Step = { call: string; body: Record<string, unknown>; item: string } | { open: string; item: string };

// Target is what an option acts on: the wait it decides.
export type Target = Wait;

export function pullPath(pull: string): string {
  return "/pulls/" + pull.replace("#", "/");
}

// needsText says whether an option takes words from the user before it can do anything: asking for changes and
// answering a question in words.
export function needsText(o: ReviewOption): boolean {
  return o.does === "changes" || o.does === "reply" || o.does === "publish";
}

// draftOnly says whether asking for changes on a pull request leaves a draft only: someone else's, which kamar does
// not publish on GitHub until the user says so.
export function draftOnly(w: Target): boolean {
  return w.kind === "pull" && !w.pull.task;
}

// stepsOf are what an option does on its waits, with what the user wrote when it takes words. Leaving for later and
// taking a batch apart do nothing; asking for changes on someone else's pull request only drafts a review comment,
// which waits with those of its decisions until the user publishes it. It throws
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
        else out.push({ call: pullPath(w.pull.pull) + "/changes", body: { body: words }, item: w.key });
        break;
      case "decide":
        if (w.kind !== "decisions" || !o.question || !o.answer) throw new Error("decide:" + w.key);
        out.push({ call: `${pullPath(w.decisions.pull)}/decisions/${o.question}`, body: { option: o.answer }, item: w.key });
        break;
      case "publish":
      case "drop":
        if (w.kind !== "decisions" || !o.question) throw new Error(o.does + ":" + w.key);
        out.push({
          call: `${pullPath(w.decisions.pull)}/decisions/${o.question}/draft`,
          body: o.does === "publish" ? { action: "publish", body: words } : { action: "drop" },
          item: w.key,
        });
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
          body: o.does === "approve" ? { keep: w.proposal.items.map((_, i) => i + 1), start: false } : { keep: [] },
          item: w.key,
        });
        break;
      case "apply":
        if (w.kind !== "setup") throw new Error("apply:" + w.key);
        out.push({ call: "/settings/repos/suggestion", body: { source: w.setup.source, action: "accept" }, item: w.key });
        break;
      case "prepare":
        throw new Error("prepare:" + w.key);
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
    case "scheduled":
      return "/tasks/" + w.task.id;
    case "proposal":
      return "/?type=questions";
    case "setup":
      return "/settings/repos";
    case "decisions":
      return pullPath(w.decisions.pull);
    case "chat":
      return "/chat/" + w.chat.id;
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

// run does an option's steps in order, the calls through call, and says the pages to open. A step that fails stops
// it with a StepFailed.
export async function run(steps: Step[], call: (path: string, body: unknown) => Promise<unknown>): Promise<string[]> {
  const open: string[] = [];
  const done: string[] = [];
  for (const s of steps) {
    try {
      if ("call" in s) await call(s.call, s.body);
      else open.push(s.open);
    } catch (e) {
      throw new StepFailed(e as Error, s.item, done);
    }
    if (!done.includes(s.item)) done.push(s.item);
  }
  return open;
}

// stillWaiting are the waits of a decision the inbox still has, as it is now: those done since, as a pull request of a
// batch that merged before another failed, are not done twice. The row of a pull request's decisions changes its key
// as they are answered, so it is found by its pull request.
export function stillWaiting(targets: Target[], now: Target[]): Target[] {
  return targets.flatMap((w) => {
    const found = w.kind === "decisions" ? now.find((x) => x.kind === "decisions" && x.decisions.pull === w.decisions.pull) : now.find((x) => x.key === w.key);
    return found ? [found] : [];
  });
}

// questionOf is the question of a pull request's decisions a decision of the review is about, as the inbox has it now.
export function questionOf(d: ReviewDecision, now: Target[]): PullQuestion | undefined {
  if (!d.part) return undefined;
  // The row's key is decisions:<owner/name#n>:<ids>.
  const pull = d.items[0]?.split(":")[1];
  const pq = now.flatMap((w) => (w.kind === "decisions" && w.decisions.pull === pull ? [w.decisions] : []))[0];
  return pq?.questions.find((q) => q.id === d.part);
}

// pending says whether a question about a decision of a pull request still waits for the user: unanswered, left to
// talk over, or with a review comment that waits for their OK.
export function pending(q?: PullQuestion): boolean {
  if (!q) return false;
  const a = q.answer;
  return !a || a.choice === "talk" || drafted(a);
}

// questionsOf makes of the row of a pull request's decisions a decision of the review for each question that waits:
// leave it, change it or talk it over, as kamar recommends; or, for a review comment that waits, publish it as the
// user leaves it, or drop it.
export function questionsOf(key: string, pq: PullQuestions): ReviewDecision[] {
  const out: ReviewDecision[] = [];
  for (const q of pq.questions) {
    if (!pending(q)) continue;
    const a = q.answer;
    const base = { items: [key], part: q.id, title: q.decision.what, why: "", unasked: "", facts: [], fallback: true };
    if (a && a.choice !== "talk") {
      out.push({
        ...base,
        summary: a.draft || "",
        question: "",
        options: [{ ...opt("publish"), question: q.id, draft: a.draft }, { ...opt("drop"), question: q.id }, opt("later")],
        recommended: 1,
      });
      continue;
    }
    const options: ReviewOption[] = q.ask.options.flatMap((o, i) =>
      o.do === "talk" && a?.choice === "talk" ? [] : [{ ...opt("decide"), question: q.id, answer: i + 1, pd: o.do, instead: q.decision.instead, ours: !!pq.task }],
    );
    out.push({
      ...base,
      summary: q.ask.context || "",
      question: q.ask.question,
      options: [...options, opt("later")].slice(0, 4),
      recommended: Math.max(1, options.findIndex((o) => o.answer === q.ask.recommended) + 1),
    });
  }
  return out;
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
    case "scheduled":
      return firstLine(w.task.task);
    case "proposal":
      return w.proposal.why;
    case "setup":
      return w.setup.repo;
    case "decisions":
      return w.decisions.title;
    case "chat":
      return w.chat.title;
  }
}

// Outcome is what the user decided on a decision of the review: the option, or later; draft says changes were left in
// a draft, and sent that the page closed as it went to kamar, before it heard whether kamar took it: it holds the
// answers the inbox had to it by then, so that one of before is not taken for this one.
export interface Outcome {
  does: Does;
  label: string;
  draft?: boolean;
  sent?: string[];
}

// answersTo names the answers the inbox has, as it is now, to what is decided on these waits: the one to its question,
// or the review comments that wait on its pull requests.
export function answersTo(d: ReviewDecision, targets: Target[], now: Target[]): string[] {
  const pulls = new Set(targets.flatMap((w) => (w.kind === "pull" ? [w.pull.pull] : [])));
  const comments = now.flatMap((w) =>
    w.kind === "decisions" && pulls.has(w.decisions.pull) ? w.decisions.questions.filter((q) => q.id.startsWith("changes-") && pending(q)) : [],
  );
  return (d.part ? [questionOf(d, now)] : comments).flatMap((q) => (q?.answer ? [q.id + "@" + q.answer.at] : []));
}

// landed says whether the inbox, as it is now, shows that kamar took what was decided on these waits. What was asked of
// a task's agent it does not show: that counts as taken.
export function landed(o: Outcome, d: ReviewDecision, targets: Target[], now: Target[]): boolean {
  const answered = (ws: Target[]) => answersTo(d, ws, now).some((a) => !o.sent?.includes(a));
  if (o.does === "changes") return !o.draft || (answered(targets) && stillWaiting(targets, now).every((w) => !draftOnly(w) || answered([w])));
  if (d.part) {
    const q = questionOf(d, now);
    return o.does === "decide" ? !q || answered(targets) : !pending(q);
  }
  const keys = new Set(targets.map((w) => w.key));
  const pulls = new Set(targets.flatMap((w) => (w.kind === "pull" ? [w.pull.pull] : [])));
  return !now.some((w) => keys.has(w.key) || (w.kind === "pull" && pulls.has(w.pull.pull)));
}

// Tally counts what a review came to: what merged, what was answered, approved or rejected, prepared, left in a draft,
// and left for later.
export function tally(outcomes: Outcome[], sizes: number[]): Record<"merged" | "answered" | "decided" | "drafts" | "asked" | "later" | "prepared", number> {
  const out = { merged: 0, answered: 0, decided: 0, drafts: 0, asked: 0, later: 0, prepared: 0 };
  outcomes.forEach((o, i) => {
    const n = sizes[i] || 1;
    if (o.does === "merge") out.merged += n;
    else if (o.does === "answer" || o.does === "reply") out.answered += n;
    else if (o.does === "approve" || o.does === "reject" || o.does === "apply" || o.does === "decide" || o.does === "publish" || o.does === "drop") out.decided += n;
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
