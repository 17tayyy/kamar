import { ArrowUpRight, Check, ChevronRight, CircleAlert, CircleHelp, Globe, LoaderCircle, RotateCcw, Settings, X } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Markdown } from "~/components/work/Markdown";
import type { Placed } from "~/data/board";
import { workHere } from "~/data/prs";
import {
  approve,
  dropProposal,
  failedOf,
  isBack,
  isPublic,
  leaveProposal,
  ofTask,
  onlyIssues,
  onlyNotes,
  proposalWork,
  retryIssues,
  summaryOf,
  whereOf,
  whyNot,
  whyUnsure,
  type ProposalView,
  type ProposedItem,
} from "~/data/proposals";
import { setupOf } from "~/data/whole";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, navigate } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { ago } from "~/work/format";
import { Label } from "./BoardBits";
import { unsettle } from "./inboxView";
import { Meta, Sheet } from "./ItemPanel";
import { box, focus, headline, mainButton, plainButton, smallButton } from "./look";
import { settingsLink } from "./settingsNav";
import { SourceMark } from "./SourceMark";
import { prose } from "./WorkParts";

const main = cn(mainButton, "flex-1", focus);
const plain = cn(plainButton, focus);
const under = cn("underline decoration-app-line2 underline-offset-3 hover:decoration-app-fg", focus);

interface Props {
  p: ProposalView;
  full: boolean;
  // reviewing says the user goes through what waits, and passes to the next as they decide.
  reviewing: boolean;
  done: (taken?: boolean) => void;
  open: (work: string) => void;
}

const titleOf = (p: ProposalView) => (onlyNotes(p) ? "prop.notes" : !onlyIssues(p) ? "prop.fixes" : p.state === "pending" ? "prop.title" : "prop.proposed");

// ProposalPanel is what kamar proposes, for the user to decide it and see what came of it: the issues of a report and what
// a task learned to fix, or something of before, which can only be read and discarded.
export function ProposalPanel({ p, full, reviewing, done, open }: Props) {
  const [left, setLeft] = useState<number[]>([]);
  const [issues, decides] = [onlyIssues(p), ofTask(p)];
  const pending = p.state === "pending";
  const keep = p.items.flatMap((_, i) => (left.includes(i) ? [] : [i]));
  const anyone = [...new Set(p.items.flatMap((i, at) => (keep.includes(at) && isPublic(p, i) ? [i.repo!] : [])))];
  const next = () => reviewing && done(true);
  const failed = failedOf(p);
  const back = isBack(p);
  const work = proposalWork(p.id);
  const undone = () => unsettle(work);
  const reopen = () => navigate(workHere(work));
  // What waited gives way to the next as it is tried again; what did not, as something settled today, stays to say how it goes.
  const retry = (one?: number) => {
    const passes = reviewing && back;
    void retryIssues(p, one, undone, passes ? reopen : undefined);
    if (passes) next();
  };
  const drop = (
    <button
      className={plain}
      data-deed="discard"
      onClick={() => {
        dropProposal(p, undone);
        next();
      }}
      type="button"
    >
      {t("prop.drop")}
    </button>
  );
  let foot: ReactNode;
  if (pending)
    foot = decides ? (
      <>
        <button
          className={main}
          data-deed="create"
          disabled={!keep.length}
          onClick={() => {
            void approve(p, keep, undone, reviewing ? reopen : undefined);
            next();
          }}
          type="button"
        >
          {tn(issues ? "prop.create" : "prop.accept", keep.length)}
        </button>
        {drop}
      </>
    ) : (
      drop
    );
  else if (failed || back)
    // On a phone both may not fit side by side.
    foot = (
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2 phone:*:flex-auto">
        {failed > 0 && (
          <button className={main} data-deed="retry" onClick={() => retry()} type="button">
            <RotateCcw />
            {tn("prop.retry", failed)}
          </button>
        )}
        {back && (
          <button
            className={plain}
            data-deed="leave"
            onClick={() => {
              leaveProposal(p.id, p.report_of, undone);
              next();
            }}
            type="button"
          >
            {t("board.menu.leave")}
          </button>
        )}
      </div>
    );
  return (
    <Sheet foot={foot} full={full}>
      <h2 className={cn("mb-1.75", headline)}>{decides ? tn(titleOf(p), p.items.length) : t("board.proposal")}</h2>
      <Meta>
        {p.report && (
          <span className="min-w-0 wrap-anywhere">
            {t(p.items.some((i) => i.reported) || !p.task ? "prop.from" : "prop.fromWork")}{" "}
            <a className={cn(under, "text-app-fg2")} data-report={p.report} {...link(workHere(p.report))}>
              {unmarked(p.report_of || p.report)}
            </a>
          </span>
        )}
        <span>{ago(p.created)}</span>
      </Meta>
      <Stands p={p} open={open} />
      {!decides && <Markdown className={prose} text={p.why} />}
      {pending && decides && anyone.length > 0 && (
        <p className="mb-3 flex gap-2 rounded-app-card bg-app-amber-soft px-3.5 py-2.5 text-app-amber" data-public={anyone.join(",")} role="note">
          <Globe className="mt-0.5 size-3.5 shrink-0" />
          <span className="min-w-0 wrap-anywhere">{t("prop.public", { repo: anyone.join(", ") })}</span>
        </p>
      )}
      <ul className="flex flex-col gap-2">
        {p.items.map((item, i) => (
          <ItemRow
            item={item}
            key={i}
            p={p}
            pick={pending && decides ? { on: !left.includes(i), set: (on) => setLeft((was) => (on ? was.filter((x) => x !== i) : [...was, i])) } : undefined}
            retry={() => retry(i)}
          />
        ))}
      </ul>
    </Sheet>
  );
}

// Stands says what was decided of a proposal, here or on another device.
function Stands({ p, open }: { p: ProposalView; open: (work: string) => void }) {
  if (p.state === "pending") return null;
  const says = p.state === "rejected" ? t("prop.rejected") : p.state === "superseded" ? t(p.replaced_by ? "prop.replaced" : "prop.settled") : summaryOf(p) || t("prop.approved");
  return (
    <div className="mb-3 flex flex-wrap items-center gap-2 rounded-app-card bg-app-soft px-3.5 py-2.5 text-app-fg2" data-stands={p.state} role="status">
      <span className="min-w-0 flex-1 wrap-anywhere">{says}</span>
      {p.replaced_by && (
        <button className={cn(smallButton, focus)} data-deed="newer" onClick={() => open(proposalWork(p.replaced_by!))} type="button">
          {t("prop.newer")}
        </button>
      )}
    </div>
  );
}

interface RowProps {
  p: ProposalView;
  item: ProposedItem;
  // pick marks it to be done, while it is to decide.
  pick?: { on: boolean; set: (on: boolean) => void };
  retry: () => void;
}

function ItemRow({ p, item, pick, retry }: RowProps) {
  const [unfolded, setUnfolded] = useState(false);
  const [noted, setNoted] = useState(false);
  const title = unmarked(item.title || item.task?.split("\n")[0] || item.path || item.target || "");
  // The first line of a task is its title, above. In a note, the rest is of the fix of what it works around.
  const rest = item.task?.split("\n").slice(1).join("\n").trim();
  const text = item.kind === "issue" ? item.body : item.kind === "note" && item.note ? [rest, noteBody(item.note)].filter(Boolean).join("\n\n") : rest;
  // Turned down or left uncreated, the issue takes its note with it: whether it is kept is not the user's to decide.
  const withNote = item.kind === "issue" && (p.state === "pending" || (item.kept && item.made?.state !== "left")) && item.note;
  return (
    <li className={cn(box, "px-3.5 py-3", pick && !pick.on && "opacity-60")} data-issue={item.made?.state ?? (p.state === "pending" ? "asked" : "left")}>
      <label className={cn("flex gap-2.5", pick && "cursor-pointer")}>
        {pick && <input checked={pick.on} className="mt-0.75 size-4 shrink-0 accent-app-primary" onChange={(e) => pick.set(e.target.checked)} type="checkbox" />}
        <span className="min-w-0 flex-1 wrap-anywhere font-medium">{title}</span>
      </label>
      <div className={cn("mt-1.5 flex flex-wrap items-center gap-x-2.5 gap-y-1.5 text-app-mut text-app-sm", pick && "ps-6.5")}>
        {item.kind === "issue" && (
          <span className="flex min-w-0 items-center gap-1.25 [&_svg]:size-3.25 [&_svg]:shrink-0" data-where="">
            <SourceMark kind={item.repo ? "github" : "linear"} />
            <span className="min-w-0 wrap-anywhere">{whereOf(item)}</span>
          </span>
        )}
        {item.kind === "task" && <span data-where="">{t("prop.check")}</span>}
        {item.kind === "note" && <span data-where="">{t(item.archive ? "prop.noteArchive" : item.path ? "prop.noteChange" : "prop.noteNew")}</span>}
        {item.labels?.map((name) => (
          <Label key={name} name={name} />
        ))}
        {text && <Unfold name={t("prop.text")} on={unfolded} set={setUnfolded} />}
        {withNote && <Unfold data-unfold-note="" name={t("prop.note")} on={noted} set={setNoted} />}
      </div>
      {unfolded && <Markdown className={cn(prose, "mt-2", pick && "ps-6.5")} text={text!} />}
      {withNote && (
        <div className={cn("mt-1.5 text-app-mut text-app-sm", pick && "ps-6.5")} data-note="">
          {t("prop.withNote")}
          {noted && <Markdown className={cn(prose, "mt-2")} text={noteBody(item.note!)} />}
        </div>
      )}
      {p.state === "approved" && <Came item={item} retry={retry} />}
    </li>
  );
}

// noteBody is what a note says, without its frontmatter.
const noteBody = (note: string) => note.replace(/^---\n[\s\S]*?\n---\n/, "").trim();

interface UnfoldProps {
  name: string;
  on: boolean;
  set: (on: boolean) => void;
  "data-unfold-note"?: string;
}

const Unfold = ({ name, on, set, ...data }: UnfoldProps) => (
  <button
    aria-expanded={on}
    className={cn("flex cursor-pointer items-center gap-0.75 rounded-app-badge font-medium hover:text-app-fg phone:min-h-app-touch [&>svg]:size-3.25", focus)}
    data-unfold=""
    onClick={() => set(!on)}
    type="button"
    {...data}
  >
    <ChevronRight className={cn(on && "rotate-90")} />
    {name}
  </button>
);

const came = "mt-2.5 flex items-start gap-1.75 border-app-line border-t pt-2.5 text-app-sm [&>svg]:mt-0.5 [&>svg]:size-3.5 [&>svg]:shrink-0";

// Came is what came of an item once the user decided.
function Came({ item, retry }: { item: ProposedItem; retry: () => void }) {
  const { made } = item;
  if (!item.kept)
    return (
      <p className={cn(came, "text-app-mut")}>
        <X />
        {t("prop.leftOut")}
      </p>
    );
  if (item.task_id)
    return (
      <p className={cn(came, "text-app-green")}>
        <Check />
        <a className={cn("font-medium", under)} data-queued={item.task_id} {...link(workHere(item.task_id))}>
          {t("prop.queued")}
        </a>
      </p>
    );
  if (!made)
    return item.outcome || item.url ? (
      <p className={cn(came, "text-app-mut")}>{item.url ? <Created href={item.url} name={item.url.replace(/^https?:\/\//, "")} /> : item.outcome}</p>
    ) : null;
  if (made.state === "waits" || made.state === "creating")
    return (
      <p className={cn(came, "text-app-mut")}>
        <LoaderCircle className={cn(made.state === "creating" && "animate-spin motion-reduce:animate-none")} />
        {t(made.state === "creating" ? "prop.creating" : "prop.waits")}
      </p>
    );
  if (made.state === "created")
    return (
      <div className={cn(came, "text-app-green")}>
        <Check />
        <span className="min-w-0 wrap-anywhere">
          {item.url ? <Created href={item.url} name={made.ref || item.url} /> : made.ref}
          {!!made.missing?.length && <span className="block text-app-mut">{t("prop.missing", { labels: made.missing.join(", ") })}</span>}
        </span>
      </div>
    );
  if (made.state === "left")
    return (
      <p className={cn(came, "text-app-mut")}>
        <X />
        {t(made.maybe ? "prop.leftMaybe" : "prop.leftMissing")}
      </p>
    );
  if (made.state === "failed")
    return (
      <p className={cn(came, "text-app-red")}>
        <CircleAlert />
        <span className="min-w-0 wrap-anywhere">{whyNot(item)}</span>
      </p>
    );
  return (
    <div className={cn(came, "text-app-amber")}>
      <CircleHelp />
      <span className="min-w-0 wrap-anywhere">
        {whyUnsure(item)}
        <button className={cn(smallButton, "mt-2 text-app-fg", focus)} data-deed="retry-one" onClick={retry} type="button">
          <RotateCcw />
          {t(item.repo ? "prop.retryOne" : "prop.lookOne")}
        </button>
      </span>
    </div>
  );
}

const Created = ({ href, name }: { href: string; name: string }) => (
  <a className={cn("inline-flex items-center gap-1 font-medium", under)} href={href} rel="noreferrer" target="_blank">
    {name}
    <ArrowUpRight className="size-3.25" />
  </a>
);

// SetupWait is what kamar proposes for a repository, which is read and decided in the settings of its project.
export function SetupWait({ of, placed, full }: { of: string; placed?: Placed; full: boolean }) {
  const source = setupOf(of);
  const card = placed?.column === "waiting" ? placed.card : undefined;
  return (
    <Sheet
      foot={
        source && (
          <a className={main} data-deed="setup" {...settingsLink("projects", "", { repo: source })}>
            <Settings />
            {t("prop.setupOpen")}
          </a>
        )
      }
      full={full}
    >
      <h2 className={cn("mb-1.75", headline)}>{unmarked(card?.title ?? "")}</h2>
      <p className={prose}>{t(card?.setup === "failed" ? "prop.setupFailed" : "own.wait.setup")}</p>
    </Sheet>
  );
}
