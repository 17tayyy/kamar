import { ChevronLeft, X } from "lucide-react";
import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { toast } from "~/components/Toast";
import { lasting, send as sendDraft, setDraft, useCameBack, useDraft } from "~/data/drafts";
import { addFiles, removeFiles, sendFiles, useKeptFiles } from "~/data/fileDrafts";
import type { FrameData } from "~/data/frame";
import { firstLine } from "~/data/own";
import { issueWork, workAddress } from "~/data/whole";
import { t } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { navigate } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { Captures, take, useFiles } from "./Captures";
import { focus, iconButton, touchButton } from "./look";
import { isFree, note, overPanel, type Noting } from "./noting";
import { createIssue, ownOf, saveIdea } from "./ownActions";
import { ProjectMark } from "./ProjectMark";

export function Choice({ on, phone, onClick, children }: { on: boolean; phone: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      aria-pressed={on}
      className={cn(
        "flex min-w-0 max-w-full cursor-pointer items-center gap-1.5 rounded-app-row border border-app-line px-2.25 font-medium text-app-mut hover:bg-app-hov hover:text-app-fg aria-pressed:bg-app-sel aria-pressed:text-app-fg",
        phone ? "h-app-touch" : "h-6.75",
        focus,
      )}
      onClick={onClick}
      type="button"
    >
      {children}
    </button>
  );
}

export function Choices({ label, children }: { label: string; children: ReactNode }) {
  const id = useId();
  return (
    <>
      <h3 className="mt-5.5 mb-2 font-semibold text-app-sm phone:mt-6 phone:text-app-touch" id={id}>
        {label}
      </h3>
      <div aria-labelledby={id} className="flex flex-wrap gap-1.5" role="group">
        {children}
      </div>
    </>
  );
}

interface Props {
  // noting is what the panel was opened for, which is what its first button does; empty while it is closed.
  noting: Noting | "";
  onClose: () => void;
  projects: FrameData["projects"];
  phone: boolean;
  // over has it cover the right of the page, and not take that room from it.
  over: boolean;
}

// What is written stays on this device until kamar has it, also with the panel or the app closed.
const textKey = lasting("note");
const projectDraft = lasting("note:project");
const filesKey = "note";
// none is that the user chose no project, which is not the same as not having chosen.
const none = "-";

// Idea writes down an idea, or an issue at once, in a panel at the right of the page.
export function Idea({ noting, onClose, projects, phone, over }: Props) {
  const open = !!noting;
  const shown = useStored(projectKey);
  const text = useDraft(textKey);
  const picked = useDraft(projectDraft);
  const [repoPicked, setRepo] = useState("");
  const files = useKeptFiles(filesKey);
  // lacks says what an issue needs and an idea does not.
  const [lacks, setLacks] = useState<"" | "own.needsProject" | "own.needsRepo">("");
  const field = useRef<HTMLTextAreaElement>(null);
  const close = useRef(onClose);
  close.current = onClose;
  const opened = useRef(open);
  opened.current = open;
  const own = ownOf(projects);
  const project = own.find((p) => p.name === (picked || shown)) ?? (own.length === 1 && picked !== none ? own[0] : undefined);
  const repo = project?.repos.length === 1 ? project.repos[0] : project?.repos.find((r) => r === repoPicked);

  const add = (given: File[]) => void take(given, files, (added) => void addFiles(filesKey, added));
  const { over: dropping, takes } = useFiles(add);

  useCameBack(textKey, () => toast(t("own.cameBack"), { kind: "info", ms: 10_000, open: () => note("idea") }));
  useEffect(() => {
    if (!open) return;
    const from = document.activeElement;
    field.current?.focus();
    const key = (e: KeyboardEvent) => {
      // What is open over the panel closes first.
      if (e.key !== "Escape" || e.defaultPrevented || document.querySelector(overPanel)) return;
      e.preventDefault();
      e.stopPropagation();
      close.current();
    };
    window.addEventListener("keydown", key, true);
    return () => {
      window.removeEventListener("keydown", key, true);
      if (from instanceof HTMLElement && document.activeElement === document.body) from.focus();
    };
  }, [open]);
  useEffect(() => setLacks(""), [project, repo, noting]);

  // send closes the panel at once, and opens it again with all that was written when kamar does not take it. Whoever does
  // something else meanwhile goes on with it, and what comes next is a press away.
  async function send(what: Noting) {
    if (what === "issue" ? !text.trim() : !text.trim() && !files.length) return;
    if (what === "issue" && (!project || (project.repos.length > 1 && !repo))) return setLacks(project ? "own.needsRepo" : "own.needsProject");
    const written = { text: text.trim(), project: project?.name ?? "", repo, files };
    const sent = [sendDraft(textKey, written.text, "apart"), sendDraft(projectDraft, picked, "with")];
    onClose();
    const took = await sendFiles<boolean | string | undefined>(filesKey, files, () => (what === "idea" ? saveIdea(written) : createIssue(written)));
    sent.forEach((settle) => settle(!!took));
    if (!took) return void (isFree() && note(what));
    if (typeof took !== "string") return;
    const show = () => navigate(workAddress(issueWork("kamar", took)));
    if (isFree() && !opened.current) show();
    else toast(t("own.created"), { sub: unmarked(firstLine(written.text)), ms: 4_000, open: show });
  }

  if (!open) return null;
  const title = t(noting === "issue" ? "own.newIssue" : "frame.idea");
  const canSave = !!text.trim() || files.length > 0;
  const button = (what: Noting) => (
    <button
      className={cn(
        "min-w-0 flex-1 cursor-pointer truncate rounded-app-row px-3 font-medium disabled:cursor-default disabled:opacity-42",
        what === noting ? "order-first bg-app-primary text-app-primary-fg hover:opacity-88" : "border border-app-line bg-app-card hover:bg-app-hov",
        phone ? "h-app-touch text-app-touch" : "h-8",
        focus,
      )}
      data-note={what}
      disabled={what === "idea" ? !canSave : !text.trim()}
      onClick={() => void send(what)}
      type="button"
    >
      {t(what === "idea" ? "frame.ideaSave" : "own.createIssue")}
    </button>
  );
  return (
    <aside
      aria-label={title}
      className={cn(
        "flex flex-col bg-app-bg text-app text-app-fg",
        phone ? "fixed inset-0 z-40" : "w-app-aside shrink-0 border-app-line border-s",
        over && !phone && "absolute inset-y-0 end-0 z-30 shadow-app-pop",
        dropping && "outline outline-app-on -outline-offset-2",
      )}
      data-panel="idea"
      {...takes}
    >
      <header className={cn("flex shrink-0 items-center", phone ? "h-app-top-phone px-1" : "h-app-top gap-0.5 ps-5 pe-2.5")}>
        {phone && (
          <button aria-label={t("common.back")} className={cn(touchButton, focus)} onClick={onClose} type="button">
            <ChevronLeft />
          </button>
        )}
        <h2 className="min-w-0 flex-1 truncate font-medium text-app-mut phone:text-sm">{title}</h2>
        {!phone && (
          <button aria-label={t("common.close")} className={cn(iconButton, focus)} onClick={onClose} title={t("common.close") + "  Esc"} type="button">
            <X />
          </button>
        )}
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto px-5 pt-2.5 pb-2.5 phone:px-4 phone:pt-2 phone:pb-6.5">
        <textarea
          aria-label={title}
          className={cn(
            "mb-2.5 block w-full resize-none rounded-app-row border border-app-line bg-app-card px-2.75 py-2 outline-none placeholder:text-app-mut focus:border-app-mut",
            phone && "text-base",
          )}
          onChange={(e) => setDraft(textKey, e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void send(noting || "idea");
          }}
          placeholder={t(noting === "issue" ? "own.newIssueHint" : "frame.ideaHint")}
          ref={field}
          rows={5}
          value={text}
        />
        <Captures
          files={files}
          onFiles={add}
          onRemove={(c) =>
            void removeFiles(
              filesKey,
              files.filter((f) => f.id === c.id),
            )
          }
          phone={phone}
        />
        {own.length > 0 && (
          <Choices label={t("frame.ideaWhere")}>
            <Choice on={!project} onClick={() => setDraft(projectDraft, none)} phone={phone}>
              {t("own.noProject")}
            </Choice>
            {own.map((p) => (
              <Choice key={p.name} on={p === project} onClick={() => setDraft(projectDraft, p.name)} phone={phone}>
                <ProjectMark at={projects.indexOf(p)} name={p.name} />
                <span className="truncate">{p.name}</span>
              </Choice>
            ))}
          </Choices>
        )}
        {project && project.repos.length > 1 && (noting === "issue" || lacks === "own.needsRepo" || !!repo) && (
          <Choices label={t("frame.ideaRepo")}>
            {project.repos.map((r) => (
              <Choice key={r} on={r === repo} onClick={() => setRepo(r)} phone={phone}>
                <span className="truncate">{r}</span>
              </Choice>
            ))}
          </Choices>
        )}
        {lacks && (
          <p className="mt-3 text-app-red" role="alert">
            {t(own.length ? lacks : "own.noProjects")}
          </p>
        )}
      </div>
      <footer className="flex shrink-0 gap-2 border-app-line border-t px-5 py-2.75 phone:px-4 phone:pt-2.5 phone:pb-[calc(12px+env(safe-area-inset-bottom))]">
        {button("idea")}
        {button("issue")}
      </footer>
    </aside>
  );
}
