import { ChevronRight, FolderX } from "lucide-react";
import { useLayoutEffect, useRef, type ReactNode } from "react";
import { placeName } from "~/components/work/MachinePicker";
import { goesAlone, repoAt, repoRef, type ProjectNow, type RepoNow } from "~/data/projectSettings";
import { elsewhere, type Inside } from "~/data/settingsAt";
import type { SettingsData } from "~/data/settingsWindow";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { Message } from "~/pages/Message";
import { link, useHash } from "~/router";
import { Switch } from "./AutoBits";
import { Segs } from "./AutoFields";
import { Loading } from "./Loading";
import { focus, plainButton } from "./look";
import { Checks } from "./ProjectChecks";
import { Keys } from "./ProjectKeys";
import { ProjectMark } from "./ProjectMark";
import { refused, renameProject, saveAuthor, savePart } from "./projectSave";
import { Written } from "./SettingsFields";
import { openSettings, settingsLink, stayAt, toListOf } from "./settingsNav";
import { block, h3, Read, Says, SetLine, under, useWanted } from "./SettingsRow";

interface Opened {
  project: ProjectNow;
  repo: RepoNow;
  at: number;
}

// projectOpen is the project and the repository an address has open: "gone" when kamar has none like that, and nothing for
// the list of them. A project whose name changed is found by its repository.
export function projectOpen(projects: ProjectNow[], { project: name, repo: ref }: Inside): Opened | "gone" | undefined {
  if (!name && !ref) return undefined;
  const project = projects.find((p) => p.name === name);
  const found = ref ? ((project && repoAt([project], ref)) ?? repoAt(projects, ref)) : project && { project, repo: project.repos[0] };
  if (found === "many") return undefined;
  return found ? { ...found, at: projects.indexOf(found.project) } : "gone";
}

// Projects is the section of the projects: the list of them, or the one that is open.
export function Projects({ data, inside, seek, fresh }: { data: SettingsData; inside: Inside; seek: number; fresh: boolean }) {
  const { projects, problem } = data.projects;
  const open = projectOpen(projects, inside);
  const hash = useHash();
  const one = open === "gone" ? undefined : open;
  const [name, repo] = [one?.project.name, one && repoRef(projects, one.repo)];
  // The address says which are open, also once the project has another name.
  useLayoutEffect(() => {
    if (name && (inside.project !== name || inside.repo !== repo)) stayAt({ project: name, repo }, hash.replace(/^#(opt-)?/, ""));
  }, [name, repo, inside.project, inside.repo]);
  if (open === "gone")
    // What the device kept may be of before it was added.
    return fresh ? (
      <Message icon={FolderX} text={t("set.p.goneSays")} title={t("set.p.gone", { name: inside.repo ?? inside.project ?? "" })}>
        <button className={cn(plainButton, focus)} data-to-projects="" onClick={() => toListOf("projects")} type="button">
          {t("set.p.back")}
        </button>
      </Message>
    ) : (
      <Loading />
    );
  return (
    <>
      {problem && <Says name="problem">{t("set.p.problem", { why: problem })}</Says>}
      {one ? <Project data={data} key={one.repo.source} project={one.project} r={one.repo} seek={seek} /> : <List projects={projects} />}
    </>
  );
}

function aloneSays(repos: RepoNow[]): string {
  const n = repos.filter(goesAlone).length;
  if (!n) return "";
  return n === repos.length ? t("set.p.alone") : t("set.p.aloneIn", { n, all: repos.length });
}

function List({ projects }: { projects: ProjectNow[] }) {
  return (
    <div data-projects="">
      {projects.map((p, i) => (
        <button
          className={cn(
            "-mx-2.5 flex min-h-13 w-[calc(100%+20px)] cursor-pointer items-center gap-3 rounded-app-row px-2.5 py-2.75 text-start hover:bg-app-hov phone:py-3.25",
            "relative after:absolute after:inset-x-2.5 after:bottom-0 after:h-px after:bg-app-line",
            focus,
          )}
          data-open-project={p.name}
          key={p.name}
          onClick={() => openSettings("projects", "", { project: p.name })}
          type="button"
        >
          <span className="min-w-0 flex-1">
            <span className="flex min-w-0 items-center gap-2 font-medium phone:text-app-touch">
              <ProjectMark at={i} name={p.name} />
              <span className="truncate">{p.name}</span>
            </span>
            <span className="mt-px block wrap-anywhere text-app-mut text-app-sm phone:text-app">
              <span className="font-mono">{p.repos.map((r) => r.name).join(", ")}</span>
              {" · "}
              {tn(
                "set.p.checksN",
                p.repos.reduce((n, r) => n + r.gates.length, 0),
              )}
            </span>
            {p.repos.map((r) =>
              r.missing || r.proposal === "ready" ? (
                <span className="mt-px block wrap-anywhere text-app-amber text-app-sm phone:text-app" data-warns={r.name} key={r.source}>
                  {[r.missing && t("set.p.missing", { repo: r.name }), r.proposal === "ready" && t("set.p.proposal", { repo: r.name })].filter(Boolean).join(" · ")}
                </span>
              ) : null,
            )}
          </span>
          <span className="shrink-0 text-app-mut text-app-sm" data-alone="">
            {aloneSays(p.repos)}
          </span>
          <ChevronRight className="size-4 shrink-0 text-app-mut" />
        </button>
      ))}
      <SetLine id="add-project" label={t("set.p.add")} says={<Says>{t("set.p.addSays")}</Says>}>
        <a className={cn(plainButton, focus)} {...link("/settings/repos")}>
          {t("set.p.addGo")}
        </a>
      </SetLine>
    </div>
  );
}

const Part = ({ title, children }: { title: string; children: ReactNode }) => (
  <section aria-label={title} className={block}>
    <h3 className={h3}>{title}</h3>
    {children}
  </section>
);

function Project({ data, project, r, seek }: { data: SettingsData; project: ProjectNow; r: RepoNow; seek: number }) {
  const box = useRef<HTMLDivElement>(null);
  useWanted(box, seek);
  const page = "/settings/repos/" + encodeURIComponent(r.source);
  return (
    <div data-project-open={project.name} data-repo-open={r.name} ref={box}>
      {project.repos.length > 1 && (
        <div aria-label={t("set.p.repo")} className="mb-5 flex flex-wrap gap-1.5" role="group">
          {project.repos.map((x) => (
            <button
              aria-pressed={x.source === r.source}
              className={cn(
                "h-7.5 max-w-full cursor-pointer truncate rounded-app-row border border-app-line px-2.5 font-medium text-app-mut text-app-sm hover:text-app-fg aria-pressed:bg-app-sel aria-pressed:text-app-fg phone:h-app-touch phone:px-3.5",
                focus,
              )}
              data-repo={x.name}
              key={x.source}
              onClick={() => stayAt({ project: project.name, repo: repoRef(data.projects.projects, x) })}
              type="button"
            >
              {x.name}
            </button>
          ))}
        </div>
      )}
      {r.missing && <Note name="missing">{t("set.p.missing", { repo: r.name })}</Note>}
      <Alone r={r} />
      <Part title={t("set.p.gates")}>
        {r.proposal && (
          <Note name="proposal" quiet={r.proposal === "detecting"}>
            {t(proposalSays[r.proposal], { repo: r.name })}{" "}
            {r.proposal !== "detecting" && (
              <a className={cn(under, focus)} {...link(page + "/agents")}>
                {t(r.proposal === "ready" ? "set.p.proposalGo" : "set.p.proposalWhy")}
              </a>
            )}
          </Note>
        )}
        <Checks r={r} />
      </Part>
      <Part title={t("set.p.keys")}>
        <Keys header={data.projects.header} r={r} />
      </Part>
      <Work data={data} page={page} r={r} />
      <Part title={t("set.p.whole")}>
        <SetLine id="name" label={t("set.p.name")} says={<Says>{t("set.p.nameSays")}</Says>}>
          <Written
            className="w-52"
            label={t("set.p.name")}
            save={(text) => {
              if (!text.trim()) return refused(t("set.p.no.project_empty"), t("set.p.name"));
              if (text.trim() !== project.name) void renameProject(project.name, text.trim());
            }}
            value={project.name}
          />
        </SetLine>
        <SetLine id="author" label={t("set.p.author")} says={<Says>{t("set.p.authorSays")}</Says>}>
          <Written
            className="w-64"
            label={t("set.p.author")}
            placeholder={t("set.p.authorHint")}
            save={(text) => void (text.trim() !== project.author && saveAuthor(project.name, text.trim()))}
            value={project.author}
          />
        </SetLine>
      </Part>
    </div>
  );
}

// Where the proposal of an agent stands: only the one that is ready waits for the user.
const proposalSays = { ready: "set.p.proposal", detecting: "set.p.proposalReading", failed: "set.p.proposalFailed" } as const;

const Note = ({ name, quiet, children }: { name: string; quiet?: boolean; children: ReactNode }) => (
  <p
    className={cn("mb-2 wrap-anywhere rounded-app-row px-3 py-2 text-app-sm phone:text-app", quiet ? "bg-app-soft text-app-mut" : "bg-app-amber-soft text-app-amber")}
    data-note={name}
  >
    {children}
  </p>
);

function Alone({ r }: { r: RepoNow }) {
  const off = !r.automerge;
  const save = (text: string) => {
    const n = Number(text.trim());
    if (!Number.isSafeInteger(n) || n < 1) return refused(t("set.p.no.lines"), t("set.p.lines"));
    if (n !== r.lines) void savePart(r.source, { lines: n }, t("set.p.lines"));
  };
  return (
    <Part title={t("set.p.alonePart")}>
      {!r.gates.length && <Note name="no-checks">{t("set.p.noChecks")}</Note>}
      <SetLine id="automerge" label={t("set.p.automerge")} says={<Says>{t(off ? "set.p.automergeOff" : "set.p.automergeOn")}</Says>}>
        <Switch label={t("set.p.automerge")} on={r.automerge} set={(automerge) => void savePart(r.source, { automerge }, t("set.p.automerge"))} />
      </SetLine>
      <SetLine id="protected" label={t("set.p.protected")} off={off} says={<Says>{t("set.p.protectedSays")}</Says>} wide>
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          {r.protected.map((p) => (
            <span className="inline-flex h-7.5 max-w-full items-center rounded-app-row bg-app-soft ps-2.5 pe-1 font-mono text-app-sm phone:h-app-touch" data-path={p} key={p}>
              <span className={cn("truncate", r.protected.length < 2 && "pe-1.5")}>{p}</span>
              {r.protected.length > 1 && (
                <button
                  aria-label={t("common.remove") + " " + p}
                  className={cn("grid size-6 shrink-0 cursor-pointer place-items-center rounded-app-badge text-app-mut hover:text-app-fg phone:size-app-touch", focus)}
                  onClick={() => void savePart(r.source, { unprotect: p }, p)}
                  type="button"
                >
                  ×
                </button>
              )}
            </span>
          ))}
          <Written
            className="w-52 font-mono"
            label={t("set.p.protect")}
            placeholder={t("set.p.protect")}
            save={(text) => void (text.trim() && savePart(r.source, { protect: text.trim() }, t("set.p.protected")))}
            value=""
          />
        </div>
      </SetLine>
      <SetLine id="lines" label={t("set.p.lines")} off={off} says={<Says>{t("set.p.linesSays")}</Says>}>
        <Written className="w-19 text-end tabular-nums" label={t("set.p.lines")} mode="numeric" save={save} value={String(r.lines)} />
        <span className="text-app-mut">{t("set.p.linesUnit")}</span>
      </SetLine>
      <p className="pt-2.5 text-app-mut text-app-sm phone:text-app" data-always="">
        {t("set.p.always")}
      </p>
    </Part>
  );
}

function Work({ data, page, r }: { data: SettingsData; page: string; r: RepoNow }) {
  const text = (id: string, of: "base" | "linear_team" | "linear_project", off = false, placeholder?: string) => {
    const label = t(`set.p.${id}` as "set.p.base");
    return (
      <SetLine id={id} label={label} off={off} says={<Says>{t(`set.p.${id}.says` as "set.p.base.says")}</Says>}>
        <Written
          className={cn("w-52", of === "base" && "font-mono")}
          label={label}
          placeholder={placeholder}
          save={(v) => void (v.trim() !== r[of] && savePart(r.source, { [of]: v.trim() }, label))}
          value={r[of]}
        />
      </SetLine>
    );
  };
  const noLinear = r.issues === "github";
  return (
    <Part title={t("set.p.work")}>
      {text("base", "base", false, r.branch || "main")}
      <SetLine
        id="issues"
        label={t("set.p.issues")}
        says={
          <>
            <Says>{t(`set.p.issues.${r.issues || "auto"}`)}</Says>
            {r.issues === "linear" && data.agents.sources.linear.state === "missing" && (
              <Says name="missing">
                <a className={cn(under, focus)} {...settingsLink("connections/linear")}>
                  {t("set.missing", { what: "Linear" })}
                </a>
              </Says>
            )}
          </>
        }
      >
        <Segs
          label={t("set.p.issues")}
          now={r.issues || "auto"}
          options={(["auto", "github", "linear"] as const).map((from) => [from, t(`settings.issues.${from}`)])}
          pick={(from) => void savePart(r.source, { issues: from === "auto" ? "" : from }, t("set.p.issues"))}
        />
      </SetLine>
      {text("linear-team", "linear_team", noLinear)}
      {text("linear-project", "linear_project", noLinear)}
      <SetLine id="computers" label={t("set.p.computers")} says={<Says>{t("set.p.computers.says")}</Says>}>
        <Read>{r.computers.map(placeName).join(", ") || t("set.p.computers.none")}</Read>
        <a className={cn(plainButton, focus)} {...link(elsewhere.computers)}>
          {t("set.p.computers.go")}
        </a>
      </SetLine>
      <SetLine id="rest" label={t("set.p.rest")} says={<Says>{t("set.p.restSays")}</Says>}>
        <a className={cn(plainButton, focus)} {...link(page)}>
          {t("set.p.restGo")}
        </a>
      </SetLine>
    </Part>
  );
}
