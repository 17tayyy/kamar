import { ArrowUpRight, Check, Clock as ClockIcon, FolderGit2, Hand, Inbox, Pencil, Play, Plus, Terminal, Trash2, Undo2, X, Zap } from "lucide-react";
import { useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { closeMenu, openMenu } from "~/components/work/ContextMenu";
import { Markdown } from "~/components/work/Markdown";
import { PlaceIcon, placeName } from "~/components/work/MachinePicker";
import type { Attached } from "~/chat/files";
import type { After, Board, BoardIssue, Placed } from "~/data/board";
import { draftOf, draftsUnder, lasting, send, setAside, setDraft, useDraftsUnder } from "~/data/drafts";
import { isFromBefore, removeFiles, sendFiles, useKeptFiles } from "~/data/fileDrafts";
import type { FrameData } from "~/data/frame";
import { firstLine, isDefined, taskOf, type Capture, type Decided, type Definition, type IdeaView, type IssueView, type Point } from "~/data/own";
import { workHere } from "~/data/prs";
import { ideaWork, issueWork, type Item } from "~/data/whole";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { ago } from "~/work/format";
import { Label, Priority, Ref } from "./BoardBits";
import { behind, startIssue } from "./boardActions";
import { Captures, take, useFiles } from "./Captures";
import type { Choice } from "./Choose";
import { Add, Answered, Editable, EditablePoint, isField, Unsaved, useWritten } from "./Editable";
import { focus } from "./look";
import {
  dropCapture,
  dropIdea,
  editIdea,
  editIssue,
  ideaToIssue,
  ownOf,
  placeChoices,
  projectChoices,
  repoChoices,
  restoreIdea,
  restoreIssue,
  takeOut,
  type IssueEdit,
} from "./ownActions";
import { usePressed } from "./pressed";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";
import { Datum, H3, prose } from "./WorkParts";

const pressed =
  "flex h-8 min-w-0 cursor-pointer items-center justify-center gap-1.5 whitespace-nowrap rounded-app-row px-3 font-medium disabled:cursor-default disabled:opacity-42 phone:h-app-touch phone:text-app-touch [&>svg]:size-3.5";
const main = cn(pressed, "flex-1 bg-app-primary text-app-primary-fg hover:opacity-88", focus);
const plain = cn(pressed, "border border-app-line bg-app-card hover:bg-app-hov", focus);
const headline = "text-pretty font-semibold leading-[1.32] tracking-[-.016em] wrap-anywhere";
// A line the user broke stays broken: what they write is no Markdown of theirs.
const said = cn(prose, "py-0.5 [&_p]:whitespace-pre-line");

export interface ItemProps {
  item: Item;
  // view is all kamar has of it, and placed its card, which is there before.
  view?: IdeaView | IssueView;
  placed?: Placed;
  board?: Board;
  frame: FrameData;
  full: boolean;
  phone: boolean;
  // open shows another work in its place, and done leaves it.
  open: (work: string) => void;
  done: () => void;
}

// ItemPanel is what is open beside the board and is no work yet: an idea, an issue with no task, or something that is
// decided in the inbox.
export function ItemPanel(props: ItemProps) {
  const { item, view, placed, full } = props;
  if (item.is === "wait") return <Wait full={full} placed={placed} />;
  if (!view)
    return (
      <Sheet full={full}>
        <h2 className={cn("mb-1.75", full ? "text-[22px]" : "text-lg", headline)}>{placed && unmarked(placed.card.title)}</h2>
      </Sheet>
    );
  if (item.is === "idea") return <Idea {...props} idea={view as IdeaView} />;
  const issue = view as IssueView;
  return issue.own ? <Own {...props} issue={issue} /> : <Theirs {...props} issue={issue} />;
}

interface SheetProps {
  full: boolean;
  rail?: ReactNode;
  foot?: ReactNode;
  onFiles?: (files: File[]) => void;
  children: ReactNode;
}

function Sheet({ full, rail, foot, onFiles, children }: SheetProps) {
  const { over, takes } = useFiles(onFiles);
  const presses = usePressed();
  return (
    <>
      <div
        className={cn(
          "flex min-h-0 flex-1 overflow-y-auto [scrollbar-color:var(--app-track)_transparent] [scrollbar-width:thin]",
          full && "items-start",
          over && "bg-app-soft outline outline-app-line2 -outline-offset-4",
        )}
        data-work-body=""
        {...presses}
        {...takes}
      >
        <div className={cn("min-w-0 flex-1 px-5 pt-1.5 pb-2.5 phone:px-4", full && "mx-auto w-full max-w-198 px-9 pt-7.5")}>
          {children}
          {rail && !full && (
            <div className="pb-5">
              <H3>{t("detail.data")}</H3>
              {rail}
            </div>
          )}
        </div>
        {rail && full && (
          <div className="sticky top-0 min-h-full w-72 shrink-0 border-app-line border-s px-5.5 py-5 [&>h3]:mt-1.5">
            <H3>{t("detail.data")}</H3>
            {rail}
          </div>
        )}
      </div>
      {foot && (
        <footer className="shrink-0 border-app-line border-t px-5 py-2.75 phone:px-4 phone:pt-2.5 phone:pb-[calc(12px+env(safe-area-inset-bottom))]" data-foot="">
          <div className={cn("flex items-center gap-2", full && "justify-end [&>*]:min-w-30 [&>*]:flex-none")}>{foot}</div>
        </footer>
      )}
    </>
  );
}

const Meta = ({ children }: { children: ReactNode }) => (
  <div className="mb-3 flex flex-wrap items-center gap-x-3.25 gap-y-1.5 text-app-mut text-app-sm [&_svg]:size-3.25">{children}</div>
);

// Pick is a value that a press changes for one of a few.
export function Pick({ name, now, choices, pick, children }: { name: string; now?: string; choices: Choice[]; pick?: (value: string) => void; children: ReactNode }) {
  if (!pick || !choices.length) return <>{children}</>;
  const menu = () =>
    choices.map((c) => (
      <button
        aria-checked={c.value === now}
        className="phone:h-app-touch"
        data-pick={c.value}
        key={c.value}
        onClick={() => {
          closeMenu();
          if (c.value !== now) pick(c.value);
        }}
        role="menuitem"
        type="button"
      >
        {c.mark}
        <span className="min-w-0 max-w-72 flex-1 truncate">{c.label}</span>
        {c.value === now && <Check size={14} />}
      </button>
    ));
  return (
    <button
      aria-haspopup="menu"
      aria-label={t("own.edit", { name })}
      className={cn("-mx-1.75 flex min-h-6.5 min-w-0 cursor-pointer items-center gap-1.5 rounded-app-badge px-1.75 hover:bg-app-hov phone:min-h-app-touch", focus)}
      data-picks={name}
      onClick={(e) => openMenu(e.currentTarget, menu)}
      type="button"
    >
      {children}
    </button>
  );
}

const Mut = ({ children }: { children: ReactNode }) => <span className="font-normal text-app-mut">{children}</span>;

function Project({ name, frame, pick, none }: { name?: string; frame: FrameData; pick?: (name: string) => void; none?: boolean }) {
  const choices = projectChoices(frame.projects, ownOf(frame.projects));
  if (none) choices.unshift({ value: "", label: t("own.noProject"), mark: <ProjectMark at={0} name="" /> });
  return (
    <Datum label={t("detail.project")}>
      <Pick choices={choices} name={t("detail.project")} now={name ?? ""} pick={pick}>
        {name ? (
          <>
            <ProjectMark
              at={Math.max(
                0,
                frame.projects.findIndex((p) => p.name === name),
              )}
              name={name}
            />
            <span className="truncate">{name}</span>
          </>
        ) : (
          <Mut>{t("own.noProject")}</Mut>
        )}
      </Pick>
    </Datum>
  );
}

export const fromIcon = { app: Pencil, session: Terminal };

function Idea({ idea, item, frame, full, phone, open, done }: ItemProps & { idea: IdeaView }) {
  const [busy, setBusy] = useState(false);
  const isOpen = idea.state === "open";
  const title = firstLine(idea.text) || idea.files[0]?.name || "";
  const cut = title.endsWith("…");
  const rest = cut ? idea.text : idea.text.trim().split("\n").slice(1).join("\n").trim();
  const own = { id: idea.id, title, project: idea.project };
  const From = fromIcon[idea.from] ?? Pencil;
  const given = useGiven(ideaWork(idea.id), idea.files, (files) => editIdea(idea.id, { files }));
  const make = async () => {
    if (busy) return;
    setBusy(true);
    const ref = await ideaToIssue(own, frame.projects);
    setBusy(false);
    if (ref) open(issueWork("kamar", ref));
  };
  return (
    <Sheet
      foot={
        idea.state === "dropped" ? (
          <button className={main} data-deed="restore" onClick={() => void restoreIdea(own)} type="button">
            <Undo2 />
            {t("own.restore")}
          </button>
        ) : idea.state === "issue" ? (
          idea.issue && (
            <a className={main} data-deed="open" {...link(workHere(issueWork("kamar", idea.issue)))}>
              {t("own.openIssue")}
            </a>
          )
        ) : (
          <>
            <button className={main} data-deed="issue" disabled={busy} onClick={() => void make()} type="button">
              {t("own.isIssue")}
            </button>
            <button
              className={plain}
              data-deed="drop"
              onClick={() => {
                dropIdea(own);
                done();
              }}
              type="button"
            >
              <Trash2 />
              {t("own.drop")}
            </button>
          </>
        )
      }
      full={full}
      onFiles={isOpen ? given.add : undefined}
      rail={
        <dl data-rail="">
          <Project frame={frame} name={idea.project} none pick={isOpen ? (project) => void editIdea(idea.id, { project }) : undefined} />
          <Datum label={t("own.origin")}>
            <From />
            {t(`own.from.${idea.from}`)}
          </Datum>
          <Datum label={t("own.written")}>{ago(idea.created)}</Datum>
        </dl>
      }
    >
      <Editable
        draft={lasting(`idea:${idea.id}`)}
        name={t("own.ideaText")}
        needed={!idea.files.length}
        onSave={isOpen ? (text) => editIdea(idea.id, { text }) : undefined}
        value={idea.text}
      >
        <h2 className={cn("mb-1.75", full ? "text-[22px]" : "text-lg", headline)}>{unmarked(title)}</h2>
        <Meta>
          <span className="flex items-center gap-1.25">
            <From />
            {t(`own.from.${idea.from}`)}
          </span>
          <span>{ago(idea.created)}</span>
          {idea.state === "dropped" && <span className="font-medium text-app-fg2">{t("own.isDropped")}</span>}
        </Meta>
        {rest && <Markdown className={cn(said, "mb-3")} text={rest} />}
      </Editable>
      <Shots files={idea.files} given={isOpen ? given : undefined} phone={phone} remove={(c) => dropCapture(item, c, title)} />
    </Sheet>
  );
}

type Given = ReturnType<typeof useGiven>;

// useGiven has the captures given to an idea or an issue stay on this device until kamar takes them. left are those it
// did not take, without those of before the app closed that are among its files: kamar did take them.
function useGiven(work: string, has: Capture[], save: (files: Attached[]) => Promise<boolean>) {
  const kept = useKeptFiles(work);
  const taken = kept.filter((f) => isFromBefore(f) && has.some((c) => c.name === f.name && c.size === f.size));
  const left = kept.filter((f) => !taken.includes(f));
  const answered = useContext(Answered);
  useEffect(() => {
    if (answered && taken.length) void removeFiles(work, taken);
  });
  const send = (files: Attached[]) => void sendFiles(work, files, () => save(files));
  return {
    left,
    add: (files: File[]) => void take(files, [], send),
    again: () => send(left),
    forget: (files: Capture[]) =>
      void removeFiles(
        work,
        left.filter((f) => files.some((c) => c.id === f.id)),
      ),
  };
}

// Shots are the captures of an idea or an issue; given takes more, while it is open.
function Shots({ files, phone, given, remove }: { files: Capture[]; phone: boolean; given?: Given; remove: (c: Capture) => void }) {
  if (!files.length && !given) return null;
  return (
    <>
      <H3 more={files.length > 1 && files.length}>{t("own.captures")}</H3>
      {!!given?.left.length && (
        <div className="mb-3" data-unsent="">
          <Captures files={given.left} onRemove={(c) => given.forget([c])} phone={phone} />
          <Unsaved forget={() => given.forget(given.left)} save={given.again} />
        </div>
      )}
      <Captures files={files} onFiles={given?.add} onRemove={given && remove} phone={phone} />
    </>
  );
}

const priorities = [0, 1, 2, 3, 4] as const;
const without = <T,>(list: T[], i: number) => list.filter((_, j) => j !== i);
// named gives each of a list a name by what it says, and not by its place, which changes with those before it. One said
// twice counts.
function named<T>(list: T[]) {
  const says = list.map((x) => JSON.stringify(x));
  return list.map((x, i) => ({ x, i, name: says[i] + (says.slice(0, i).filter((s) => s === says[i]).length || "") }));
}
// had is whether a draft says what is in a list already. What the agent decided is not said by the user until they do.
const had = (list: (string | Point | Decided)[]) => (written: string) =>
  list.some((x) => (typeof x === "string" ? x === written : "what" in x ? x.by === "person" && x.what === written : JSON.stringify(x) === written));
const hasLabel = (labels: string[], written: string) => labels.some((l) => l.toLowerCase() === written.trim().toLowerCase());
// saidAs is the name, as named gives it, of what a draft of each list says once it is there.
const saidAs = {
  what: (written: string) => JSON.stringify(written),
  done: (written: string) => written,
  out: (written: string) => JSON.stringify(written),
  decided: (written: string) => JSON.stringify({ what: written, by: "person" }),
  label: (written: string) => written.toLowerCase(),
};
// replaced is when kamar took what was done to a point, by the box it had, and turns gives each thing sent its order.
const replaced = new Map<string, number>();
let turns = 0;
const instead = <T,>(list: T[], i: number, x: T) => list.map((o, j) => (j === i ? x : o));

function Own({ issue, item, placed, board, frame, full, phone, open }: ItemProps & { issue: IssueView }) {
  const own = issue.own!;
  const { ref } = issue;
  const isOpen = issue.state === "open";
  const save = (edit: IssueEdit) => editIssue(ref, edit, frame.projects);
  const can = <A extends unknown[]>(does: (...a: A) => Promise<boolean>) => (isOpen ? does : undefined);
  const draft = (part: string) => lasting(`issue:${ref}:${part}`);
  const def: Definition = own.definition;
  const lists = { what: def.what ?? [], done_when: def.done_when ?? [], out: def.out ?? [], decided: def.decided ?? [] };
  const define = (part: Partial<Definition>) => save({ definition: { ...def, ...part } });
  const given = useGiven(issueWork("kamar", ref), own.files, (files) => save({ files }));
  const card: BoardIssue =
    placed?.column === "issues" ? placed.card : { title: issue.title, issue: ref, kind: "kamar", repo: issue.repo, project: issue.project, starts: "person" };
  const isDefinedNow = isDefined(def);

  const kept = useDraftsUnder(draft(""));
  // at is the box of a stray the user is writing in. It stays until they leave it, though it says nothing for a moment, or
  // what is there already: without its field, what they write next would go nowhere.
  const [at, setAt] = useState<string>();
  const drafts = at && !kept.includes(at) ? [...kept, at].sort() : kept;
  const loose = (part: string, list: unknown[]) => {
    const mine = new Set(["new", ...named(list).map((x) => x.name)].map((name) => draft(`${part}:${name}`)));
    return drafts.filter((k) => k.startsWith(draft(part + ":")) && !mine.has(k));
  };
  // strays are the drafts of what is not there any more, as when an agent wrote it anew: they are kept to be added.
  const strays = (part: string, list: (string | Point | Decided)[]) => (isOpen ? loose(part, list).filter((k) => k === at || !had(list)(draftOf(k))) : []);
  const labels = issue.labels ?? [];
  const isLabel = (written: string) => hasLabel(labels, written);
  const [nextLabel, labelsLeft] = [draft("label:new"), drafts.filter((k) => k.startsWith(draft("label:")) && k !== draft("label:new"))];
  const labelBoxes = [nextLabel, ...labelsLeft.filter((k) => k === at || !isLabel(draftOf(k)))];
  // Those kamar has already go, and not only out of sight: once that is taken out, they would be offered again. While
  // something is on its way they only wait out of sight, for it may be what says them.
  const answered = useContext(Answered);
  const taken = Object.entries({ what: lists.what, done: lists.done_when, out: lists.out, decided: lists.decided })
    .flatMap(([part, list]) => loose(part, list).filter((k) => had(list)(draftOf(k))))
    .concat(labelsLeft.filter((k) => isLabel(draftOf(k))))
    .filter((k) => k !== at)
    .join("\0");
  useEffect(() => {
    if (answered && taken) taken.split("\0").forEach((k) => setDraft(k, ""));
  }, [answered, taken]);

  // A point written twice before kamar had it has each version in a box of its own, for a box goes by what its point says.
  // later is the box where what a draft says was written over: if kamar took neither, only the last one is left, in the
  // place of the first.
  const later = (part: keyof typeof saidAs, written: string) => draft(`${part}:${saidAs[part](written)}`);
  const twice = (["what", "done", "out", "decided"] as const)
    .flatMap((part) => {
      const free = new Set(loose(part, part === "done" ? lists.done_when : lists[part]));
      return drafts.filter((k) => k.startsWith(draft(part + ":"))).flatMap((k) => (free.has(later(part, draftOf(k))) ? [[k, later(part, draftOf(k))]] : []));
    })
    .find(([first, last]) => first !== last)
    ?.join("\0");
  useEffect(() => {
    if (!answered || !twice) return;
    const [first, last] = twice.split("\0");
    setDraft(first, draftOf(last));
    setDraft(last, "");
  }, [answered, twice]);
  // over is something done to a point. Once kamar has it, what the point said on its way there is not offered again,
  // whether it failed before or fails later.
  const over = async (part: keyof typeof saidAs, id: string, run: () => Promise<boolean>) => {
    const [box, turn] = [draft(`${part}:${id}`), ++turns];
    const took = await run();
    if (!took) return false;
    replaced.set(box, turn);
    for (const k of draftsUnder(draft(part + ":"))) if (later(part, draftOf(k)) === box) setDraft(k, "");
    return true;
  };
  // put keeps a point, or a label, as it is written, and says whether kamar has it, or what was done to it since.
  const put = async (part: keyof typeof saidAs, written: string, edit: Partial<Definition> | { labels: string[] }) => {
    const turn = ++turns;
    return (await ("labels" in edit ? save(edit) : define(edit))) || (replaced.get(later(part, written)) ?? 0) > turn;
  };
  // more adds one to a list, unless it is there: kamar may have had it all along, and have said so while its field was
  // written in. If only something still on its way says it, it is not sent again and goes back to its box, out of sight:
  // it is offered if that fails too, and forgotten once kamar has it.
  const more = async (key: keyof typeof lists, written: string, x: string | Point | Decided) =>
    had(lists[key])(written) ? answered : put(key === "done_when" ? "done" : key, written, { [key]: [...lists[key], x] });

  const lines = (key: "what" | "out", name: string) => {
    const list = lists[key];
    if (!list.length && !isOpen) return null;
    return (
      <Part empty={!list.length} name={name}>
        {named(list).map(({ x, i, name: id }) => (
          <Bullet key={id}>
            <Editable
              draft={draft(`${key}:${id}`)}
              name={name}
              onRemove={() => void over(key, id, () => takeOut(issue, key, i))}
              onSave={can((said: string) => over(key, id, () => put(key, said, { [key]: said ? instead(list, i, said) : without(list, i) })))}
              value={x}
            >
              <Markdown className={said} text={x} />
            </Editable>
          </Bullet>
        ))}
        {strays(key, list).map((k) => (
          <Stray box={k} key={k} write={setAt}>
            <Editable draft={k} more name={name} onSave={(said) => more(key, said, said)} value="" />
          </Stray>
        ))}
        {isOpen && (
          <Add draft={draft(key + ":new")} had={had(list)} name={name}>
            {(now) => <Editable draft={draft(key + ":new")} more name={name} onSave={(said) => more(key, said, said)} value="" {...now} />}
          </Add>
        )}
      </Part>
    );
  };
  const decided = (by: Decided["by"]) => {
    const all = lists.decided;
    const name = t(`own.by.${by}`);
    const some = all.some((d) => d.by === by);
    if (!some && (by === "agent" || !isOpen)) return null;
    return (
      <div data-decided={by}>
        {some && <h4 className="mt-2.5 mb-0.5 font-medium text-app-mut text-app-sm phone:text-sm">{name}</h4>}
        {named(all).map(
          ({ x: d, i, name: id }) =>
            d.by === by && (
              <Bullet key={id}>
                <Editable
                  draft={draft(`decided:${id}`)}
                  name={name}
                  onRemove={() => void over("decided", id, () => takeOut(issue, "decided", i))}
                  // What the user writes over is theirs from then on.
                  onSave={can((what: string) => over("decided", id, () => put("decided", what, { decided: what ? instead(all, i, { what, by: "person" }) : without(all, i) })))}
                  value={d.what}
                >
                  <Markdown className={said} text={d.what} />
                </Editable>
              </Bullet>
            ),
        )}
        {by === "person" &&
          strays("decided", all).map((k) => (
            <Stray box={k} key={k} write={setAt}>
              <Editable draft={k} more name={name} onSave={(what) => more("decided", what, { what, by })} value="" />
            </Stray>
          ))}
        {by === "person" && isOpen && (
          <Add draft={draft("decided:new")} had={had(all)} name={t("own.decided")}>
            {(now) => <Editable draft={draft("decided:new")} more name={t("own.decided")} onSave={(what) => more("decided", what, { what, by })} value="" {...now} />}
          </Add>
        )}
      </div>
    );
  };

  return (
    <Sheet
      foot={
        issue.state === "dropped" ? (
          <button className={main} data-deed="restore" onClick={() => void restoreIssue({ issue: ref, title: issue.title, project: issue.project })} type="button">
            <Undo2 />
            {t("own.restore")}
          </button>
        ) : (
          isOpen && <Start card={card} frame={frame} open={open} />
        )
      }
      full={full}
      onFiles={isOpen ? given.add : undefined}
      rail={
        <OwnRail board={board} frame={frame} issue={issue} save={isOpen ? save : undefined}>
          {isOpen ? (
            <LabelsEdited
              add={(label) => put("label", label, { labels: [...labels, label] })}
              boxes={labelBoxes}
              known={own.project_labels ?? []}
              labels={labels}
              write={setAt}
              remove={(label) => void over("label", saidAs.label(label), () => save({ labels: labels.filter((l) => l !== label) }))}
            />
          ) : (
            <Labels labels={labels} />
          )}
        </OwnRail>
      }
    >
      <Editable
        className={cn("font-semibold", full ? "text-[22px]" : "text-lg")}
        draft={draft("title")}
        line
        name={t("own.title")}
        needed
        onSave={can((title: string) => save({ title }))}
        value={issue.title}
      >
        <h2 className={cn("mb-1.75", full ? "text-[22px]" : "text-lg", headline)}>{unmarked(issue.title)}</h2>
      </Editable>
      <Meta>
        <Ref card={{ title: "", issue: ref, issue_kind: "kamar" }} />
        {card.starts === "after" && !!card.after?.length && (
          <span className="flex min-w-0 items-center gap-1.25">
            <ClockIcon className="shrink-0" />
            <span className="min-w-0 wrap-anywhere">{t("board.afterTitle", { title: behind(card) })}</span>
          </span>
        )}
        {issue.state === "dropped" && <span className="font-medium text-app-fg2">{t("own.isDropped")}</span>}
      </Meta>
      {!isDefinedNow && isOpen && <p className="mb-1 rounded-app-card bg-app-soft px-3.5 py-2.5 text-app-mut">{t("own.undefinedNote")}</p>}
      {!isDefinedNow && <Said draft={draft("text")} onSave={can((text: string) => save({ text }))} text={own.text} />}
      {(def.why || isOpen) && (
        <Part empty={!def.why} name={t("own.why")}>
          {def.why ? (
            <Editable draft={draft("why")} name={t("own.why")} onSave={can((why: string) => define({ why }))} value={def.why}>
              <Markdown className={said} text={def.why} />
            </Editable>
          ) : (
            <Add draft={draft("why")} name={t("own.why")}>
              {(now) => <Editable draft={draft("why")} name={t("own.why")} onSave={(why) => define({ why })} value="" {...now} />}
            </Add>
          )}
        </Part>
      )}
      {lines("what", t("own.what"))}
      {(lists.done_when.length > 0 || isOpen) && (
        <Part empty={!lists.done_when.length} name={t("own.doneWhen")}>
          {named(lists.done_when).map(({ x: p, i, name: id }) => (
            <div className="flex items-start gap-2.25 py-0.75" data-point="" key={id}>
              <span aria-hidden="true" className="mt-1.25">
                <StateIcon standing={{ state: "issue", place: "issues" }} />
              </span>
              <div className="min-w-0 flex-1">
                <EditablePoint
                  draft={draft(`done:${id}`)}
                  onRemove={() => void over("done", id, () => takeOut(issue, "done_when", i))}
                  onSave={can((p) => over("done", id, () => put("done", JSON.stringify(p), { done_when: instead(lists.done_when, i, p) })))}
                  value={p}
                >
                  <Markdown className={said} text={p.point} />
                  <Markdown className="wrap-anywhere text-app-mut text-app-sm phone:text-sm" text={t("own.proofOf", { proof: p.proof })} />
                </EditablePoint>
              </div>
            </div>
          ))}
          {strays("done", lists.done_when).map((k) => (
            <Stray box={k} key={k} write={setAt}>
              <EditablePoint draft={k} more onSave={(p) => more("done_when", JSON.stringify(p), p)} value={{ point: "", proof: "" }} />
            </Stray>
          ))}
          {isOpen && (
            <Add draft={draft("done:new")} had={had(lists.done_when)} name={t("own.doneWhen")}>
              {(now) => <EditablePoint draft={draft("done:new")} more onSave={(p) => more("done_when", JSON.stringify(p), p)} value={{ point: "", proof: "" }} {...now} />}
            </Add>
          )}
        </Part>
      )}
      {lines("out", t("own.out"))}
      {(lists.decided.length > 0 || isOpen) && (
        <Part empty={!lists.decided.length} name={t("own.decided")}>
          {decided("person")}
          {decided("agent")}
        </Part>
      )}
      {isDefinedNow && (own.text || isOpen) && <Said draft={draft("text")} onSave={can((text: string) => save({ text }))} text={own.text} />}
      <Shots files={own.files} given={isOpen ? given : undefined} phone={phone} remove={(c) => dropCapture(item, c, issue.title)} />
    </Sheet>
  );
}

// Stray is the field of a draft that is there only for what it says, and tells which one is written in: its buttons are not.
function Stray({ box, write, children }: { box: string; write: (box?: string) => void; children: ReactNode }) {
  return (
    <div
      className="contents [&>[data-editing]]:mb-1.5"
      onBlur={(e) => !(isField(e.relatedTarget) && e.currentTarget.contains(e.relatedTarget)) && write()}
      onFocus={(e) => isField(e.target) && write(box)}
    >
      {children}
    </div>
  );
}

// Part is a section of an issue. An empty one says so in a quieter head.
function Part({ name, empty, children }: { name: string; empty: boolean; children: ReactNode }) {
  return (
    <section
      className={cn(empty && "flex flex-wrap items-center gap-x-3 [&_[data-editing]]:w-full [&>h3]:mt-1.5 [&>h3]:mb-1 [&>h3]:font-medium [&>h3]:text-app-mut")}
      data-part={name}
    >
      <H3>{name}</H3>
      {children}
    </section>
  );
}

const Bullet = ({ children }: { children: ReactNode }) => (
  <div className="flex items-start gap-2.25 py-0.75">
    <span aria-hidden="true" className="mx-1.25 mt-2.5 size-1 shrink-0 rounded-full bg-app-mut" />
    <div className="min-w-0 flex-1">{children}</div>
  </div>
);

function Said({ text, draft, onSave }: { text: string; draft: string; onSave?: (text: string) => Promise<boolean> }) {
  if (!text && !onSave) return null;
  return (
    <Part empty={!text} name={t("own.text")}>
      {text ? (
        <Editable draft={draft} name={t("own.text")} onSave={onSave} value={text}>
          <Markdown className={said} text={text} />
        </Editable>
      ) : (
        <Add draft={draft} name={t("own.text")}>
          {(now) => <Editable draft={draft} name={t("own.text")} onSave={onSave} value="" {...now} />}
        </Add>
      )}
    </Part>
  );
}

// Start is the foot of an issue: starting it, or what it waits for.
function Start({ card, frame, open }: { card: BoardIssue; frame: FrameData; open: (work: string) => void }) {
  const [busy, setBusy] = useState(false);
  if (card.starts === "after")
    return (
      <p className="flex min-w-0 items-center gap-1.75 text-app-mut">
        <ClockIcon className="size-3.5 shrink-0" />
        <span className="min-w-0 wrap-anywhere">{t("board.behind", { title: behind(card) })}</span>
      </p>
    );
  const start = async () => {
    if (busy) return;
    setBusy(true);
    const task = await startIssue(card, frame.projects);
    setBusy(false);
    if (task) open(task);
  };
  return (
    <button className={main} data-deed="start" disabled={busy} onClick={() => void start()} type="button">
      <Play />
      {t("detail.start")}
    </button>
  );
}

// nameOf is what an issue goes behind, a task or another issue, by the id kamar knows it by.
const nameOf = (a: After) => a.issue ?? a.task ?? "";
const titleOf = (a: After) => (a.title && unmarked(a.title)) || nameOf(a);

interface OwnRailProps {
  issue: IssueView;
  board?: Board;
  frame: FrameData;
  save?: (edit: IssueEdit) => Promise<boolean>;
  // children are its labels, which are written as its points are.
  children: ReactNode;
}

function OwnRail({ issue, board, frame, save, children }: OwnRailProps) {
  const own = issue.own!;
  const change = <T,>(edit: (value: T) => IssueEdit) => save && ((value: T) => void save(edit(value)));
  const repos = frame.projects.find((p) => p.name === issue.project)?.repos ?? [];
  // It goes behind what is not done yet: an issue of kamar's own, or a task.
  const before: After[] = [
    ...(board?.issues ?? []).flatMap((i): After[] =>
      i.task ? [{ task: i.task, title: i.title }] : i.kind === "kamar" && i.issue && i.issue !== issue.ref ? [{ issue: i.issue, title: i.title }] : [],
    ),
    ...(board?.working ?? []).flatMap((w): After[] => (w.task ? [{ task: w.task, title: w.title }] : [])),
  ].filter((a: After) => !own.after.some((o) => nameOf(o) === nameOf(a)));
  return (
    <dl data-rail="">
      <Datum label={t("own.priority")}>
        <Pick
          choices={priorities.map((n) => ({ value: String(n), label: t(`own.priority.${n}`), mark: n ? <Priority issue={{ priority: n }} /> : <span className="w-3.25" /> }))}
          name={t("own.priority")}
          now={String(issue.priority ?? 0)}
          pick={change((n: string) => ({ priority: Number(n) }))}
        >
          {issue.priority ? (
            <>
              <Priority issue={issue} />
              {t(`own.priority.${issue.priority as 1}`)}
            </>
          ) : (
            <Mut>{t("own.priority.0")}</Mut>
          )}
        </Pick>
      </Datum>
      <Datum label={t("own.labels")}>{children}</Datum>
      <Project frame={frame} name={issue.project} pick={change((project: string) => ({ project }))} />
      {repos.length > 1 && (
        <Datum label={t("own.repo")}>
          <Pick choices={repoChoices(repos)} name={t("own.repo")} now={issue.repo} pick={change((repo: string) => ({ repo }))}>
            {issue.repo ? <span className="truncate">{issue.repo}</span> : <Mut>{t("own.noRepo")}</Mut>}
          </Pick>
        </Datum>
      )}
      <Datum label={t("own.computer")}>
        <Pick
          choices={[{ value: "", label: t("own.computerAny") }, ...placeChoices(frame.computers)]}
          name={t("own.computer")}
          now={own.machine}
          pick={change((machine: string) => ({ machine }))}
        >
          {own.machine ? (
            <>
              <PlaceIcon machine={own.machine === "server" ? "" : own.machine} size={14} />
              <span className="truncate">{placeName(own.machine)}</span>
            </>
          ) : (
            <Mut>{t("own.computerAny")}</Mut>
          )}
        </Pick>
      </Datum>
      <Datum label={t("own.starts")}>
        <Pick
          choices={(["manual", "auto"] as const).map((value) => ({ value, label: t(`own.starts.${value}`), mark: value === "auto" ? <Zap size={14} /> : <Hand size={14} /> }))}
          name={t("own.starts")}
          now={own.start_mode}
          pick={change((start_mode: string) => ({ start_mode: start_mode as "manual" | "auto" }))}
        >
          {own.start_mode === "auto" ? <Zap /> : <Hand />}
          {t(`own.starts.${own.start_mode === "auto" ? "auto" : "manual"}`)}
        </Pick>
      </Datum>
      <Datum label={t("own.after")}>
        <span className="flex min-w-0 flex-col items-start py-1">
          {own.after.map((a) => (
            <span className="flex max-w-full items-center gap-1" data-after={nameOf(a)} key={nameOf(a)}>
              <a className={cn("min-w-0 truncate underline decoration-app-line2 underline-offset-3", focus)} {...link(workHere(a.issue ? issueWork("kamar", a.issue) : a.task!))}>
                {titleOf(a)}
              </a>
              {save && (
                <button
                  aria-label={t("own.remove", { name: titleOf(a) })}
                  className={cn("grid size-6 shrink-0 cursor-pointer place-items-center rounded-app-badge text-app-mut hover:bg-app-hov phone:size-app-touch", focus)}
                  onClick={() => void save({ after: own.after.filter((o) => o !== a) })}
                  type="button"
                >
                  <X />
                </button>
              )}
            </span>
          ))}
          <Pick
            choices={before.map((a) => ({ value: nameOf(a), label: titleOf(a) }))}
            name={t("own.after")}
            pick={change((id: string) => ({ after: [...own.after, before.find((a) => nameOf(a) === id)!] }))}
          >
            {own.after.length ? save && before.length > 0 && <Plus className="text-app-mut" /> : <Mut>{t("own.nothing")}</Mut>}
          </Pick>
        </span>
      </Datum>
      {own.idea && (
        <Datum label={t("own.idea")}>
          <a className={cn("min-w-0 truncate underline decoration-app-line2 underline-offset-3", focus)} data-idea={own.idea.id} {...link(workHere(ideaWork(own.idea.id)))}>
            {unmarked(firstLine(own.idea.text)) || t("own.ideaText")}
          </a>
        </Datum>
      )}
      <Datum label={t("own.written")}>{ago(own.created)}</Datum>
    </dl>
  );
}

function Labels({ labels }: { labels: string[] }) {
  if (!labels.length) return <Mut>{t("own.nothing")}</Mut>;
  return (
    <span className="flex flex-wrap gap-1 py-1">
      {labels.map((l) => (
        <Label key={l} name={l} />
      ))}
    </span>
  );
}

interface LabelsEditedProps {
  labels: string[];
  // known are those its project uses, and boxes where one is written until kamar has it: the next one's, and those of
  // each one it did not take.
  known: string[];
  boxes: string[];
  add: (label: string) => Promise<boolean>;
  remove: (label: string) => void;
  // write tells which of those not taken is written in.
  write: (box?: string) => void;
}

// LabelsEdited are written and there they are; those its project uses are a press away.
function LabelsEdited({ labels, known, boxes: [next, ...others], add, remove, write }: LabelsEditedProps) {
  const has = (label: string) => hasLabel(labels, label);
  return (
    <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1 py-1">
      {labels.map((l) => (
        <Label key={l} name={l}>
          <button
            aria-label={t("own.remove", { name: l })}
            className={cn("-me-1 grid size-4.5 cursor-pointer place-items-center rounded-[4px] text-app-mut hover:bg-app-hov hover:text-app-fg phone:size-8", focus)}
            onClick={() => remove(l)}
            type="button"
          >
            <X className="size-3!" />
          </button>
        </Label>
      ))}
      <LabelField add={add} draft={next} has={has} known={known} />
      {others.map((k) => (
        <Stray box={k} key={k} write={write}>
          <LabelField add={add} apart draft={k} has={has} known={known} />
        </Stray>
      ))}
    </div>
  );
}

interface LabelFieldProps extends Pick<LabelsEditedProps, "known" | "add"> {
  draft: string;
  has: (label: string) => boolean;
  // apart gives it a line of its own, as each one that was not taken has under the next one's.
  apart?: boolean;
}

// LabelField is where a label is written, seen whole. Leaving it adds the label, and what kamar does not take comes back
// to it.
function LabelField({ draft, known, has, add, apart }: LabelFieldProps) {
  const [writing, setWriting] = useState(false);
  const text = useWritten(draft, (w) => !writing && has(w));
  // Leaving the field sends what was typed, and not again what kamar did not take as it was.
  const typed = useRef(false);
  const answered = useContext(Answered);
  const put = async (written: string) => {
    typed.current = false;
    const label = written.trim();
    if (!label || (answered && has(label))) return setDraft(draft, "");
    if (has(label)) {
      // Only something on its way says it, which may fail: until kamar answers, it waits out of sight in a box beside.
      setDraft(draft, label);
      return setAside(draft);
    }
    const settle = send(draft, label, "more");
    settle(await add(label));
  };
  const near = known.filter((l) => !has(l) && l.toLowerCase().includes(text.trim().toLowerCase())).slice(0, 6);
  return (
    <>
      <input
        aria-label={t("own.label")}
        className={cn(
          "h-6.5 rounded-app-badge bg-transparent px-1.5 font-normal outline-none placeholder:text-app-mut hover:bg-app-hov focus:bg-app-hov phone:h-app-touch phone:text-base",
          apart ? "w-full" : "field-sizing-content min-w-28 max-w-full",
        )}
        onBlur={() => {
          setWriting(false);
          if (typed.current) void put(text);
        }}
        onChange={(e) => {
          typed.current = true;
          if (e.target.value.endsWith(",")) void put(e.target.value.slice(0, -1));
          else setDraft(draft, e.target.value);
        }}
        onFocus={() => setWriting(true)}
        onKeyDown={(e) => {
          if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
          e.preventDefault();
          void put(text);
        }}
        placeholder={t("own.label")}
        value={text}
      />
      {writing && near.length > 0 && (
        <span className="flex w-full flex-wrap gap-1 pt-0.5" data-labels="known">
          {near.map((l) => (
            <button
              className={cn("cursor-pointer rounded-app-badge opacity-80 hover:opacity-100 phone:py-1.5", focus)}
              key={l}
              // It takes the press before the field loses the focus, which would add what was half written.
              onMouseDown={(e) => {
                e.preventDefault();
                void put(l);
              }}
              onClick={(e) => e.detail === 0 && void put(l)}
              type="button"
            >
              <Label name={l} />
            </button>
          ))}
        </span>
      )}
      {text && !writing && (
        <div className="w-full">
          <Unsaved forget={() => setDraft(draft, "")} save={() => void put(text)} />
        </div>
      )}
    </>
  );
}

const sources = { github: "GitHub", linear: "Linear", kamar: "kamar" };

// Theirs is an issue of GitHub or Linear, which is read here and changed there.
function Theirs({ issue, placed, frame, full, open }: ItemProps & { issue: IssueView }) {
  const source = sources[issue.kind];
  const card: BoardIssue =
    placed?.column === "issues" ? placed.card : { title: issue.title, issue: issue.ref, kind: issue.kind, repo: issue.repo, project: issue.project, starts: "person" };
  return (
    <Sheet
      foot={!taskOf(issue) && <Start card={card} frame={frame} open={open} />}
      full={full}
      rail={
        <dl data-rail="">
          {!!issue.priority && (
            <Datum label={t("own.priority")}>
              <Priority issue={issue} />
              {t(`own.priority.${issue.priority as 1}`)}
            </Datum>
          )}
          {!!issue.labels?.length && (
            <Datum label={t("own.labels")}>
              <Labels labels={issue.labels} />
            </Datum>
          )}
          {card.project && <Project frame={frame} name={card.project} />}
          <Datum label={t("own.repo")}>
            <FolderGit2 />
            {card.repo ? <span className="truncate">{card.repo}</span> : <Mut>{t("own.noRepo")}</Mut>}
          </Datum>
          {issue.creator && <Datum label={t("detail.author")}>{issue.creator}</Datum>}
        </dl>
      }
    >
      <h2 className={cn("mb-1.75", full ? "text-[22px]" : "text-lg", headline)}>{unmarked(issue.title)}</h2>
      <Meta>
        <Ref card={{ title: "", issue: issue.ref, issue_kind: issue.kind }} />
        {issue.url && (
          <a
            className={cn("flex items-center gap-1 underline decoration-app-line2 underline-offset-3 hover:text-app-fg", focus)}
            data-slot="source"
            href={issue.url}
            rel="noreferrer"
            target="_blank"
          >
            {t("own.openIn", { source })}
            <ArrowUpRight />
          </a>
        )}
        {issue.updated && <span>{ago(issue.updated)}</span>}
      </Meta>
      {issue.body && <Markdown className={prose} text={issue.body} />}
      {!!issue.comments?.length && (
        <>
          <H3 more={issue.comments.length}>{t("own.comments")}</H3>
          {issue.comments.map((c, i) => (
            <div className="border-app-line border-t py-2.5 first-of-type:border-t-0" key={i}>
              <p className="mb-1 text-app-mut text-app-sm">
                <span className="font-medium text-app-fg2">{c.author}</span> · {ago(c.at)}
              </p>
              <Markdown className={prose} text={c.body} />
            </div>
          ))}
        </>
      )}
    </Sheet>
  );
}

// Wait is a proposal or a setup, which are read and decided in the inbox.
function Wait({ placed, full }: { placed?: Placed; full: boolean }) {
  if (placed?.column !== "waiting") return <Sheet full={full}>{null}</Sheet>;
  const { card } = placed;
  const kind = card.kind === "setup" ? "setup" : "proposal";
  return (
    <Sheet
      foot={
        <a className={main} data-deed="inbox" {...link("/inbox?view=waits")}>
          <Inbox />
          {t("own.wait.open")}
        </a>
      }
      full={full}
    >
      <h2 className={cn("mb-1.75", full ? "text-[22px]" : "text-lg", headline)}>{unmarked(card.title)}</h2>
      <Meta>
        <span>{t(`board.${kind}`)}</span>
        {card.repo && card.repo !== card.title && <span>{card.repo}</span>}
        {card.since && <span>{ago(card.since)}</span>}
      </Meta>
      <p className={prose}>{t(`own.wait.${kind}`)}</p>
    </Sheet>
  );
}
