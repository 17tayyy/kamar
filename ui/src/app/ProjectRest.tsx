import { LoaderCircle } from "lucide-react";
import type { ReactNode } from "react";
import { repoRef, type ListChange, type ProjectNow, type RepoNow, type RepoPart } from "~/data/projectSettings";
import type { Inside } from "~/data/settingsAt";
import { toast } from "~/components/Toast";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { Switch } from "./AutoBits";
import { Segs } from "./AutoFields";
import { focus, plainButton } from "./look";
import { McpServers } from "./ProjectMcp";
import { askProposal, refused, removeRepo, savePart } from "./projectSave";
import { restChanged, restRows, type RestRow } from "./restRows";
import { Written } from "./SettingsFields";
import { openSettings } from "./settingsNav";
import { block, Fold, h3, Says, SetLine } from "./SettingsRow";

const Group = ({ title, children }: { title: string; children: ReactNode }) => (
  <section aria-label={title} className={block}>
    <h3 className={h3}>{title}</h3>
    {children}
  </section>
);

const linesOf = (text: string) =>
  text
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);

// changeOf is what was added to a list and taken out of it since the user began to write, for what another device changed
// meanwhile to stay.
function changeOf(text: string, had: string): ListChange | undefined {
  const [now, before] = [linesOf(text), linesOf(had)];
  const change = { add: now.filter((l) => !before.includes(l)), drop: before.filter((l) => !now.includes(l)) };
  return change.add.length || change.drop.length ? change : undefined;
}

// Propose asks for a proposal and says there how it goes, as the proposal itself is over all the settings, out of sight.
function Propose({ r, inside }: { r: RepoNow; inside: Inside }) {
  const says =
    r.proposal === "detecting" ? "set.p.proposeReading" : r.proposal === "ready" ? "set.p.proposeReady" : r.proposal === "failed" ? "set.p.proposeFailed" : "set.p.proposeSays";
  return (
    <SetLine id="propose" label={t("set.p.propose")} says={<Says name="propose">{t(says)}</Says>}>
      {r.proposal === "detecting" ? (
        <span className="flex items-center gap-2 text-app-mut" role="status">
          <LoaderCircle className="size-4 shrink-0 animate-spin motion-reduce:animate-none" />
          {t("set.p.proposeWait")}
        </span>
      ) : r.proposal === "ready" ? (
        <button className={cn(plainButton, focus)} data-deed="see-proposal" onClick={() => openSettings("projects", "proposal", inside)} type="button">
          {t("set.p.proposeSee")}
        </button>
      ) : (
        <button className={cn(plainButton, focus)} data-deed="propose" onClick={() => void askProposal(r.source, r.name)} type="button">
          {t(r.proposal ? "suggest.again" : "set.p.proposeGo")}
        </button>
      )}
    </SetLine>
  );
}

// leaving is who signs in a project that this repository, its only one, would leave empty: kamar forgets them with it.
const leaving = (project: ProjectNow) => (project.repos.length < 2 ? project.author : "");

// Rest is what hardly anyone touches of a repository, in its fold.
export function Rest({
  r,
  project,
  projects,
  usualDeps,
  open,
  setOpen,
}: {
  r: RepoNow;
  project: ProjectNow;
  projects: ProjectNow[];
  usualDeps: string[];
  open: boolean;
  setOpen: (open: boolean) => void;
}) {
  const { release } = r;
  const save = (part: RepoPart, id: RestRow) => void savePart(r.source, part, t(`set.p.${id}`));
  const toggle = (id: RestRow, on: boolean, part: (on: boolean) => RepoPart, says: string, off = false) => (
    <SetLine id={id} label={t(`set.p.${id}`)} off={off} says={<Says>{says}</Says>}>
      <Switch label={t(`set.p.${id}`)} on={on} set={(to) => save(part(to), id)} />
    </SetLine>
  );
  const text = (
    id: RestRow,
    value: string,
    part: (text: string) => RepoPart,
    says: string,
    { off, placeholder, mono }: { off?: boolean; placeholder?: string; mono?: boolean } = {},
  ) => (
    <SetLine id={id} label={t(`set.p.${id}`)} off={off} says={<Says>{says}</Says>}>
      <Written
        className={cn("w-52", mono && "font-mono")}
        label={t(`set.p.${id}`)}
        placeholder={placeholder}
        save={(v) => void (v.trim() !== value && save(part(v.trim()), id))}
        value={value}
      />
    </SetLine>
  );
  const list = (id: RestRow, value: string[], keep: (change: ListChange, left: string[]) => void, says: string, placeholder: string, off = false) => (
    <SetLine id={id} label={t(`set.p.${id}`)} off={off} says={<Says>{says}</Says>} wide>
      <Written
        className="h-auto py-2 font-mono text-app-sm phone:h-auto"
        label={t(`set.p.${id}`)}
        lines={Math.min(8, Math.max(3, value.length))}
        placeholder={placeholder}
        save={(v, had) => {
          const change = changeOf(v, had);
          if (change) keep(change, linesOf(v));
        }}
        value={value.join("\n")}
      />
    </SetLine>
  );
  const noLinear = r.issues === "github";
  const noSetup = !r.setup;
  const seen = r.visibility === "public" ? "public" : r.visibility === "private" ? "private" : "unknown";
  return (
    <Fold changed={restChanged(r, usualDeps)} n={restRows(r).length} open={open} setOpen={setOpen}>
      <Group title={t("set.p.g.repository")}>
        <SetLine
          id="project"
          label={t("set.p.project")}
          says={<Says>{leaving(project) ? t("set.p.projectSigned", { project: project.name, author: leaving(project) }) : t("set.p.projectSays")}</Says>}
        >
          <Written
            className="w-52"
            label={t("set.p.project")}
            list="set-projects"
            save={(v) => {
              if (!v.trim()) return refused(t("set.p.no.project_empty"), t("set.p.project"));
              if (v.trim() !== project.name) save({ project: v.trim() }, "project");
            }}
            value={project.name}
          />
          <datalist id="set-projects">
            {projects.map((p) => (
              <option key={p.name} value={p.name} />
            ))}
          </datalist>
        </SetLine>
        {toggle("public", r.public, (on) => ({ public: on }), t(seen === "public" ? "set.p.publicOnGitHub" : "set.p.publicSays"))}
        {toggle("fixes", r.fixes, (fixes) => ({ fixes }), t("set.p.fixesSays"))}
        <SetLine id="briefs" label={t("set.p.briefs")} says={<Says>{t(`set.p.briefs.${seen}`)}</Says>}>
          <Segs
            label={t("set.p.briefs")}
            now={r.briefs || "default"}
            options={(["default", "auto", "ask"] as const).map((b) => [b, t(`settings.briefs.${b}`)])}
            pick={(b) => save({ briefs: b === "default" ? "" : b }, "briefs")}
          />
        </SetLine>
        {text("linear-started", r.linear_started, (v) => ({ linear_started: v }), t("set.p.linear-startedSays"), { off: noLinear, placeholder: "In Progress" })}
        {text("linear-review", r.linear_review, (v) => ({ linear_review: v }), t("set.p.linear-reviewSays"), { off: noLinear, placeholder: "In Review" })}
      </Group>
      <Group title={t("set.p.g.copy")}>
        {toggle("ready", r.ready, (ready) => ({ ready }), t(noSetup ? "set.p.readyNoSetup" : "set.p.readySays"), noSetup)}
        {list(
          "deps",
          r.deps,
          (deps, left) => {
            save({ deps }, "deps");
            if (!left.length) toast(t("set.p.depsUsual"), { kind: "info", sub: t("set.p.deps") });
          },
          t("set.p.depsSays"),
          "pnpm-lock.yaml",
          noSetup || !r.ready,
        )}
        <SetLine id="verify" label={t("set.p.verify")} says={<Says>{t("set.p.verifySays")}</Says>} wide>
          <Written
            className="h-auto py-2 phone:h-auto"
            label={t("set.p.verify")}
            lines={Math.min(8, Math.max(3, r.verify.split("\n").length))}
            placeholder={t("settings.verifyHint")}
            save={(v) => void (v.trim() !== r.verify && save({ verify: v.trim() }, "verify"))}
            value={r.verify}
          />
        </SetLine>
        <Propose inside={{ project: project.name, repo: repoRef(projects, r) }} r={r} />
      </Group>
      <Group title={t("set.p.g.mcp")}>
        <McpServers r={r} />
      </Group>
      <Group title={t("set.p.g.production")}>
        {text("tags", release.tags, (tags) => ({ release: { tags } }), t("set.p.tagsSays"), { placeholder: "v*", mono: true })}
        {text("release-branch", release.branch, (branch) => ({ release: { branch } }), t("set.p.release-branchSays"), { mono: true })}
        {toggle("on-merge", release.on_merge, (on_merge) => ({ release: { on_merge } }), t("set.p.on-mergeSays"))}
        {!release.on_merge && toggle("notify", release.notify, (notify) => ({ release: { notify } }), t("set.p.notifySays"))}
        {list("sections", release.sections, (sections) => save({ release: { sections } }, "sections"), t("set.p.sectionsSays"), t("set.p.sectionsHint"), release.on_merge)}
        {list("files", release.files, (files) => save({ release: { files } }, "files"), t("set.p.filesSays"), "scripts/**", release.on_merge)}
      </Group>
    </Fold>
  );
}

// Remove takes a repository out, and says before what goes with it: the keys with addresses are forgotten, as without them
// their value would reach the agents.
export function Remove({ r, project }: { r: RepoNow; project: ProjectNow }) {
  const had = r.keys.filter((k) => k.updated);
  const names = (hosted: boolean) =>
    had
      .filter((k) => !!k.hosts.length === hosted)
      .map((k) => k.name)
      .join(", ");
  const says = [
    t("set.p.removeSays"),
    names(true) && t("set.p.removeKeys", { names: names(true) }),
    names(false) && t("set.p.removeKept", { names: names(false) }),
    leaving(project)
      ? t("set.p.removeSigned", { project: project.name, author: leaving(project) })
      : project.repos.length < 2 && t("set.p.removeProject", { project: project.name }),
  ].filter(Boolean);
  return (
    <div className="mt-5 border-app-line border-t">
      <SetLine id="remove" label={t("set.p.remove")} says={<Says name="remove">{says.join(" ")}</Says>}>
        <button
          className={cn(plainButton, "text-app-red", focus)}
          data-deed="remove-repo"
          onClick={() => {
            // The list goes first: what is open would say that it is gone.
            openSettings("projects");
            removeRepo(r.source, r.name);
          }}
          type="button"
        >
          {t("common.remove")}
        </button>
      </SetLine>
    </div>
  );
}
