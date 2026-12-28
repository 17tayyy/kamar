import { createElement } from "react";
import { dismiss, toast } from "~/components/Toast";
import { anyMachine, PlaceIcon, placeName } from "~/components/work/MachinePicker";
import type { Attached } from "~/data/files";
import { act, undoable } from "~/data/act";
import { api, peek } from "~/data/api";
import { both, ideaFirst, made, noted, onIdea, onOwn, ownFirst, startsOnce, withoutIdea, type After, type BoardIdea, type BoardIssue } from "~/data/board";
import type { FrameData, FrameProject } from "~/data/frame";
import type { Change } from "~/data/live";
import { firstLine, isDefined, type Capture, type Definition, type IdeaView, type IssueView } from "~/data/own";
import { ideaWork, issueWork, workAddress, workPath, type IssueKind, type Item } from "~/data/whole";
import { t } from "~/i18n";
import { navigate } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { choose, type Choice } from "./Choose";
import { isFree, note, type Noting } from "./noting";
import { ProjectMark } from "./ProjectMark";

// ownOf are the projects whose ideas and issues are kept in kamar: those of the others go in Linear.
export const ownOf = (projects: FrameProject[]) => projects.filter((p) => !p.linear);

export const projectChoices = (projects: FrameProject[], of = projects): Choice[] =>
  of.map((p) => ({ value: p.name, label: p.name, mark: createElement(ProjectMark, { at: projects.indexOf(p), name: p.name }) }));

export const placeChoices = (computers: FrameData["computers"]): Choice[] =>
  [anyMachine, "server", ...computers.flatMap((c) => c.name || [])].map((value) => ({
    value,
    label: placeName(value),
    mark: createElement(PlaceIcon, { machine: value === "server" ? "" : value, size: 14 }),
  }));

export const repoChoices = (repos: string[]): Choice[] => repos.map((r) => ({ value: r, label: r }));

// oneOf asks which of these it is, but for when there is only one.
const oneOf = (title: string, choices: Choice[]) => (choices.length === 1 ? Promise.resolve(choices[0].value) : choose(title, choices));

interface Where {
  project: string;
  repo?: string;
}

// whereOf is the project and the repository of an issue to be, asking for what nobody said; none when the user leaves it.
async function whereOf(project: string | undefined, projects: FrameProject[]): Promise<Where | undefined> {
  const own = ownOf(projects);
  if (!project && !own.length) {
    toast(t("own.noProjects"), { kind: "error" });
    return undefined;
  }
  const name = project || (await oneOf(t("own.whichProject"), projectChoices(projects, own)));
  if (!name) return undefined;
  const repos = projects.find((p) => p.name === name)?.repos ?? [];
  const repo = repos.length ? await oneOf(t("own.whichRepo"), repoChoices(repos)) : undefined;
  return repos.length && !repo ? undefined : { project: name, repo };
}

// repoFor is the repository an issue is carried out in, asked for when it is not known.
export function repoFor(issue: Pick<BoardIssue, "repo" | "project">, projects: FrameProject[]): Promise<string | undefined> {
  if (issue.repo) return Promise.resolve(issue.repo);
  const repos = projects.find((p) => p.name === issue.project)?.repos ?? projects.flatMap((p) => p.repos);
  return oneOf(t("own.whichRepo"), repoChoices(repos));
}

// onView changes what is open whole of an idea or an issue.
const onView =
  <T>(work: string, to: (view: T) => T): Change =>
  (path, data) =>
    path === workPath(work) ? to(data as T) : data;

const onIdeaView = (id: string, to: (idea: IdeaView) => IdeaView) => onView(ideaWork(id), to);
const onIssueView = (ref: string, to: (issue: IssueView) => IssueView) => onView(issueWork("kamar", ref), to);

// started is an issue open whole whose task is on its way: it is not started twice.
export const started = (kind: IssueKind, ref: string) =>
  onView<IssueView>(issueWork(kind, ref), (v) => ({ ...v, state: kind === "kamar" ? "running" : v.state, task: { id: "", state: "queued" } }));

type Filed = { keep?: string[]; files?: Attached[] };

const sending = (files?: Attached[]) => files?.map(({ name, type, data }) => ({ name, type, data }));
const filed = (had: Capture[], { keep, files = [] }: Filed): Capture[] => [
  ...had.filter((c) => !keep || keep.includes(c.id)),
  ...files.map(({ id, name, type, size, preview }) => ({ id, name, type, size, preview })),
];

// ideaToIssue makes an issue of an idea, and gives its reference once kamar has it.
export async function ideaToIssue(idea: Pick<BoardIdea, "id" | "title" | "project">, projects: FrameProject[]): Promise<string | undefined> {
  const where = await whereOf(idea.project, projects);
  if (!where) return undefined;
  let ref: string | undefined;
  await act(async () => (ref = (await api<IssueView>(`/ideas/${idea.id}/issue`, where)).ref), {
    change: made({ title: idea.title, ...where, kind: "kamar", issue_kind: "kamar", starts: "person" }, idea.id),
  });
  return ref;
}

export interface IdeaEdit extends Filed {
  text?: string;
  project?: string;
}

export function editIdea(id: string, { files, ...edit }: IdeaEdit) {
  const { keep, ...said } = edit;
  return act(() => api("/ideas/" + id, { ...edit, files: sending(files) }), {
    change: both(
      onIdeaView(id, (v) => ({ ...v, ...said, files: filed(v.files, { keep, files }) })),
      onIdea(id, (c) => ({
        ...c,
        ...said,
        title: said.text === undefined ? c.title : firstLine(said.text),
        files: (keep ? keep.length : c.files || 0) + (files?.length || 0),
      })),
    ),
  });
}

// dropCapture takes a capture out once there is no undoing it, by those there are then: another may have come since. As
// the page goes away there is no time to ask, and it goes by those the page has.
export function dropCapture(item: Item, capture: Capture, title: string) {
  if (item.is === "wait") return;
  const work = item.is === "idea" ? ideaWork(item.id) : issueWork("kamar", item.ref);
  const run = async (leaving: boolean) => {
    const path = workPath(work)!;
    const now = ((leaving && peek(path).data) || (await api(path))) as IdeaView | IssueView;
    const files = ("own" in now ? now.own!.files : (now as IdeaView).files).filter((c) => c.id !== capture.id);
    await api(item.is === "idea" ? "/ideas/" + item.id : "/issues/" + item.ref, { keep: files.map((c) => c.id) });
  };
  const less = (files: Capture[]) => files.filter((c) => c.id !== capture.id);
  undoable(t("own.removed"), run, {
    change:
      item.is === "idea" ? onIdeaView(item.id, (v) => ({ ...v, files: less(v.files) })) : onIssueView(item.ref, (v) => ({ ...v, own: { ...v.own!, files: less(v.own!.files) } })),
    sub: unmarked(title),
  });
}

export const putIdeaFirst = (idea: BoardIdea) =>
  act(() => api(`/ideas/${idea.id}/order`, { position: 0 }), { change: ideaFirst(idea.id), says: t("board.isFirst"), sub: unmarked(idea.title) });

export const dropIdea = (idea: Pick<BoardIdea, "id" | "title">) =>
  undoable(t("own.dropped"), () => api(`/ideas/${idea.id}/drop`, {}), {
    change: both(
      withoutIdea(idea.id),
      onIdeaView(idea.id, (v) => ({ ...v, state: "dropped" })),
    ),
    sub: unmarked(idea.title),
  });

export const restoreIdea = (idea: Pick<BoardIdea, "id" | "title" | "project">) =>
  act(() => api(`/ideas/${idea.id}/restore`, {}), {
    change: both(
      noted({ text: idea.title, from: "app", at: new Date().toISOString(), ...idea }),
      onIdeaView(idea.id, (v) => ({ ...v, state: "open" })),
    ),
    says: t("own.restored"),
    sub: unmarked(idea.title),
  });

export interface IssueEdit extends Filed {
  title?: string;
  text?: string;
  project?: string;
  repo?: string;
  priority?: number;
  labels?: string[];
  definition?: Definition;
  start_mode?: "manual" | "auto";
  after?: After[];
  machine?: string;
}

// editIssue changes an open issue of kamar's own, on the board and where it is open whole.
export function editIssue(ref: string, edit: IssueEdit, projects: FrameProject[] = []) {
  const { files, keep, after, text, definition, start_mode, machine, ...said } = edit;
  const moved = said.project === undefined ? undefined : projects.find((p) => p.name === said.project)?.repos;
  const shown = moved && said.repo === undefined ? { ...said, repo: moved.length === 1 ? moved[0] : undefined } : said;
  const body = { ...edit, files: sending(files), after: after?.map((a) => a.issue ?? a.task) };
  return act(() => api("/issues/" + ref, body), {
    change: both(
      onIssueView(ref, (v) => {
        const own = v.own!;
        return {
          ...v,
          ...shown,
          own: {
            ...own,
            text: text ?? own.text,
            definition: definition ?? own.definition,
            start_mode: start_mode ?? own.start_mode,
            after: after ?? own.after,
            machine: machine ?? own.machine,
            files: filed(own.files, { keep, files }),
          },
        };
      }),
      onOwn(ref, (c) => ({
        ...c,
        ...shown,
        machine: machine || c.machine,
        defined: definition ? isDefined(definition) : c.defined,
        after: after ?? c.after,
        starts: startsOnce(c, { after, start_mode }),
      })),
    ),
  });
}

// takeOut takes one out of what an issue says, at once. A press puts back only that one, in what the issue says by then:
// more may have been written since. It says whether kamar took it.
export async function takeOut(issue: IssueView, key: "what" | "done_when" | "out" | "decided", i: number): Promise<boolean> {
  const { ref, title, own } = issue;
  const list: unknown[] = own!.definition[key] ?? [];
  const id = toast(t("own.removed"), {
    kind: "info",
    sub: unmarked(title),
    ms: 5_000,
    undo: () => {
      dismiss(id);
      const now = (peek(workPath(issueWork("kamar", ref))!).data as IssueView | undefined)?.own?.definition;
      if (now) void editIssue(ref, { definition: { ...now, [key]: ((now[key] as unknown[] | null) ?? []).toSpliced(i, 0, list[i]) } });
    },
  });
  // Not taken, it is there again and there is nothing to undo.
  const took = await editIssue(ref, { definition: { ...own!.definition, [key]: list.toSpliced(i, 1) } });
  if (!took) dismiss(id);
  return took;
}

export const putOwnFirst = (issue: BoardIssue) =>
  act(() => api("/issues/order", { item: issue.issue, position: 0 }), { change: ownFirst(issue.issue!), says: t("board.isFirst"), sub: unmarked(issue.title) });

export async function moveOwn(issue: BoardIssue, computers: FrameData["computers"]) {
  const machine = await choose(
    t("own.whichComputer"),
    placeChoices(computers).filter((c) => c.value !== issue.machine),
  );
  if (machine) await editIssue(issue.issue!, { machine });
}

export const dropIssue = (issue: Pick<BoardIssue, "issue" | "title">) =>
  undoable(t("own.dropped"), () => api(`/issues/${issue.issue}/drop`, {}), {
    change: both(
      onOwn(issue.issue!, () => undefined),
      onIssueView(issue.issue!, (v) => ({ ...v, state: "dropped" })),
    ),
    sub: unmarked(issue.title),
  });

export const restoreIssue = (issue: Pick<BoardIssue, "issue" | "title" | "project">) =>
  act(() => api(`/issues/${issue.issue}/restore`, {}), {
    change: both(
      made({ kind: "kamar", issue_kind: "kamar", starts: "person", ...issue }),
      onIssueView(issue.issue!, (v) => ({ ...v, state: "open" })),
    ),
    says: t("own.restored"),
    sub: unmarked(issue.title),
  });

export interface Written {
  text: string;
  project: string;
  repo?: string;
  files: Attached[];
}

// notTaken says what kamar did not take and why. What was written is back in its panel, which opens by itself or, for who
// does something else by then, with a press.
const notTaken = (what: Noting, sub: string) => (why: string) =>
  void toast(t(what === "idea" ? "frame.ideaFailed" : "own.createFailed", { why }), { kind: "error", sub: unmarked(sub), open: isFree() ? undefined : () => note(what) });

// saveIdea and createIssue keep what the user wrote, and say whether kamar took it.
export async function saveIdea({ text, project, files }: Written): Promise<boolean> {
  const title = firstLine(text) || files[0]?.name || "";
  const says = t("frame.ideaSaved");
  const said = toast(says, { sub: unmarked(title) });
  let id = "";
  const took = await act(async () => ({ id } = await api<IdeaView>("/ideas", { text, project, files: sending(files) })), {
    change: noted({ id: "", title, text, project: project || undefined, files: files.length, from: "app", at: new Date().toISOString() }),
    failed: notTaken("idea", title),
  });
  // It can be opened once kamar gives its name.
  dismiss(said, true);
  if (took) toast(says, { sub: unmarked(title), ms: 4_000, open: () => navigate(workAddress(ideaWork(id))) });
  return took;
}

export async function createIssue({ text, project, repo, files }: Written): Promise<string | undefined> {
  const title = firstLine(text);
  let ref: string | undefined;
  await act(async () => (ref = (await api<IssueView>("/issues", { title, text, project, repo, files: sending(files) })).ref), {
    change: made({ title, project, repo, files: files.length, kind: "kamar", issue_kind: "kamar", starts: "person" }),
    failed: notTaken("issue", title),
  });
  return ref;
}
