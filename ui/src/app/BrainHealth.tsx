import { BookOpen, ChevronLeft, ChevronRight, CircleCheck, Puzzle, RefreshCw, Undo2 } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Markdown } from "~/components/work/Markdown";
import { act } from "~/data/act";
import { api, seldom, useData } from "~/data/api";
import { healthAsks, isHealth, skillAsks, type BrainHealth, type FixedNote } from "~/data/brainHealth";
import { brainAddress, brainHome, kindOf, noteWork } from "~/data/brainPage";
import type { FrameData } from "~/data/frame";
import type { LibrarianRun } from "~/data/work";
import { t } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link, useQuery } from "~/router";
import { ago, at as clockAt } from "~/work/format";
import { applied, runSays, shelfSays } from "~/work/librarian";
import { librarianWords } from "~/work/notices";
import { findingText } from "~/work/notes";
import { Whose } from "./Brain";
import { kindLook } from "./brainView";
import { box, focus, heading, plainButton } from "./look";
import { settingsLink } from "./settingsNav";

// How many of its last runs the librarian shows.
const runsShown = 7;

const onHealth = (change: (h: BrainHealth) => BrainHealth) => (path: string, data: unknown) => (path === healthAsks && isHealth(data) ? change(data) : data);

const check = () => act(() => api("/brain/health/check", {}), { change: onHealth((h) => ({ ...h, checking: true, failed: undefined })) });
const run = () => act(() => api("/brain/librarian", {}), { change: onHealth((h) => ({ ...h, librarian: { ...h.librarian, working: true } })) });
const undo = (r: LibrarianRun) =>
  act(() => api("/brain/librarian/undo", { at: r.at }), {
    says: t("knows.health.undone"),
    change: onHealth((h) => ({ ...h, librarian: { ...h.librarian, runs: h.librarian.runs.map((x) => (x.at === r.at ? { ...x, undone: new Date().toISOString() } : x)) } })),
  });

const line =
  "flex w-full min-w-0 items-center gap-2.5 border-app-line border-b px-3.5 py-1.75 text-start last:border-b-0 phone:min-h-13 phone:items-start phone:px-3.25 phone:py-2.75";
const presses = cn(line, "cursor-pointer hover:bg-app-hov aria-[current=true]:bg-app-sel", focus, "focus-visible:-outline-offset-2");
const small = "h-7 shrink-0 px-2.5 text-app-sm phone:h-app-touch";

function Texts({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <span className="min-w-0 flex-1">
      <span className="block truncate font-medium phone:line-clamp-2 phone:whitespace-normal phone:text-app-touch" data-title="">
        {title}
      </span>
      {children && <span className="block wrap-anywhere text-app-mut text-app-sm">{children}</span>}
    </span>
  );
}

const Nothing = ({ children }: { children: string }) => (
  <p className="rounded-app-card border border-app-line2 border-dashed px-4 py-5 text-center text-app-mut" data-none="">
    {children}
  </p>
);

const Set = ({ row, children }: { row: string; children: string }) => (
  <a className={cn("text-app-fg underline underline-offset-3", focus)} {...settingsLink("agents", row)}>
    {children}
  </a>
);

// Sound is how many notes agree with what they cite, as of the last check, and the button that has kamar check them now.
function Sound({ data: h }: { data: BrainHealth }) {
  return (
    <section
      className={cn(box, "flex items-center gap-x-4 gap-y-3 px-3.5 py-3.25 phone:flex-col phone:items-stretch @max-[480px]:flex-col @max-[480px]:items-stretch")}
      data-sound=""
    >
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-baseline gap-x-2">
          <span className="whitespace-nowrap font-semibold text-[25px] leading-[1.2] tracking-[-0.03em] tabular-nums" data-value="">
            {h.notes ? t("knows.health.of", { n: h.at ? h.sound : "–", of: h.notes }) : "–"}
          </span>
          <span className="text-app-fg2">{h.notes ? t("knows.health.sound") : t("knows.empty")}</span>
        </p>
        <p className="mt-0.5 text-app-mut text-app-sm" data-checked="" role="status">
          {h.checking ? t("knows.health.checkingNow") : h.at ? t("knows.health.checked", { when: ago(h.at) }) : t("knows.health.never")}
        </p>
        {h.failed && !h.checking && (
          <p className="mt-0.5 wrap-anywhere text-app-red text-app-sm" data-failed="" role="alert">
            {t("knows.health.failed", { why: h.failed })}
          </p>
        )}
        {h.off && (
          <p className="mt-0.5 text-app-mut text-app-sm" data-off="">
            {t("knows.health.off")} <Set row="brain-on">{t("knows.emptyTurnOn")}</Set>
          </p>
        )}
      </div>
      <button className={cn(plainButton, small, focus)} data-check="" disabled={h.checking} onClick={check} type="button">
        <RefreshCw aria-hidden="true" className={cn(h.checking && "animate-spin motion-reduce:animate-none")} />
        {t(h.checking ? "knows.health.checking" : "knows.health.check")}
      </button>
    </section>
  );
}

function Fixed({ note: n, frame }: { note: FixedNote; frame: FrameData }) {
  const open = useQuery("work") === noteWork(n.path);
  const { icon: Icon, color } = n.kind ? kindLook[kindOf(n.kind)] : { icon: CircleCheck, color: "text-app-mut" };
  return (
    <a aria-current={open || undefined} className={presses} data-row={n.path} {...link(brainAddress({ view: "health" }, { work: noteWork(n.path) }))}>
      <Icon aria-hidden="true" className={cn("size-3.5 shrink-0 phone:mt-1", color)} />
      <Texts title={n.title}>{n.was.map((w) => `${w.ref}: ${findingText(w.message)}`).join(" · ")}</Texts>
      <span className="flex shrink-0 items-center gap-2.5 phone:mt-0.5">
        <Whose frame={frame} of={n} />
        <time className="text-app-mut text-app-sm tabular-nums @max-[480px]:hidden" dateTime={n.at}>
          {ago(n.at)}
        </time>
      </span>
    </a>
  );
}

function Run({ run: r }: { run: LibrarianRun }) {
  const did = [r.by === "hand" && t("knows.health.byHand"), ...r.shelves.map((k) => shelfSays(k, librarianWords)), r.held && t("librarian.held", { why: r.held })];
  return (
    <div className={line} data-run={r.at}>
      <BookOpen aria-hidden="true" className="size-3.5 shrink-0 text-app-mut phone:mt-1" />
      <Texts title={runSays(r, librarianWords).title}>{[clockAt(r.at), ...did].filter(Boolean).join(" · ")}</Texts>
      {r.undone ? (
        <span className="shrink-0 text-app-mut text-app-sm phone:mt-0.5" data-undone="">
          {t("knows.health.isUndone")}
        </span>
      ) : (
        applied(r) && (
          <button className={cn(plainButton, small, focus)} data-undo="" onClick={() => undo(r)} type="button">
            <Undo2 aria-hidden="true" />
            {t("knows.health.undo")}
          </button>
        )
      )}
    </div>
  );
}

// nextSays is when the librarian comes next. One whose time has come has the hour of kamar's clock as its next.
const nextSays = (next: string) => (Date.parse(next) < Date.now() + 60_000 ? t("knows.health.due") : t("knows.health.next", { when: ago(next) }));

function Librarian({ data: { librarian: l, idle_weeks: weeks, off } }: { data: BrainHealth }) {
  const runs = l.runs.slice(0, runsShown);
  return (
    <section data-librarian="">
      <div className="mt-7 mb-2.25 flex items-start gap-3 @max-[480px]:flex-col @max-[480px]:items-stretch @max-[480px]:gap-2">
        <div className="min-w-0 flex-1">
          <h2 className="font-semibold phone:text-app-touch">{t("knows.health.librarian")}</h2>
          <p className="text-app-mut text-app-sm">{t("knows.health.librarianDoes", { weeks })}</p>
          <p className="text-app-mut text-app-sm" data-when="" role="status">
            {l.working ? (
              t("knows.health.runningNow")
            ) : l.on ? (
              [t("knows.health.each", { at: l.at }), l.next && nextSays(l.next)].filter(Boolean).join(" ")
            ) : off ? (
              // With the check of the notes off it does not come either, whatever its own setting says.
              <>
                {t("knows.health.librarianCheckOff")} <Set row="brain-on">{t("knows.health.checkTurnOn")}</Set>
              </>
            ) : (
              <>
                {t("knows.health.librarianOff")} <Set row="librarian-on">{t("knows.emptyTurnOn")}</Set>
              </>
            )}
          </p>
        </div>
        <button className={cn(plainButton, small, focus)} data-run-now="" disabled={l.working} onClick={run} type="button">
          <BookOpen aria-hidden="true" />
          {t(l.working ? "knows.health.running" : "knows.health.run")}
        </button>
      </div>
      {runs.length ? (
        <div className={box}>
          {runs.map((r) => (
            <Run key={r.at} run={r} />
          ))}
        </div>
      ) : (
        <Nothing>{t("knows.health.noRuns")}</Nothing>
      )}
    </section>
  );
}

function sourceSays(source: string) {
  if (source === "copied into the brain") return t("knows.health.copied");
  const from = /^copied from (.+)$/.exec(source)?.[1];
  return from ? t("knows.health.copiedFrom", { from }) : source;
}

function SkillText({ path }: { path: string }) {
  const { data, error } = useData<{ content: string }>(skillAsks(path), seldom);
  return (
    <div className="border-app-line border-b bg-app-soft px-3.5 py-3 last:border-b-0 phone:px-3.25" data-skill-text={path}>
      {data ? (
        <Markdown className="text-[length:inherit] text-app-fg2 [&_strong]:text-app-fg" text={data.content.replace(/^---\n[\s\S]*?\n---\n/, "")} />
      ) : (
        <p className="text-app-mut text-app-sm" role="status">
          {error ? t("knows.health.noSkill", { why: error }) : t("knows.health.bringing")}
        </p>
      )}
    </div>
  );
}

function Skills({ data }: { data: BrainHealth }) {
  const [open, setOpen] = useState<string>();
  return (
    <section data-skills="">
      <h2 className={cn(heading, "mb-0.5")}>
        {t("knows.health.skills")}
        {data.skills.length > 0 && <span className="font-normal text-app-mut tabular-nums">{data.skills.length}</span>}
      </h2>
      <p className="mb-2.25 text-app-mut text-app-sm">{t("knows.health.skillsDoes")}</p>
      {data.skills.length ? (
        <div className={box}>
          {data.skills.map((k) => {
            const on = !!k.path && open === k.path;
            const says = (
              <>
                <Puzzle aria-hidden="true" className="size-3.5 shrink-0 text-app-mut phone:mt-1" />
                <Texts title={k.name}>{[k.description, sourceSays(k.source)].filter(Boolean).join(" · ")}</Texts>
              </>
            );
            return (
              <div className="border-app-line border-b last:border-b-0" key={k.name + k.source}>
                {k.path ? (
                  <button aria-expanded={on} className={cn(presses, "border-b-0")} data-skill={k.name} onClick={() => setOpen(on ? undefined : k.path)} type="button">
                    {says}
                    <ChevronRight aria-hidden="true" className={cn("size-3.5 shrink-0 text-app-mut phone:mt-1", on && "rotate-90")} />
                  </button>
                ) : (
                  <div className={cn(line, "border-b-0")} data-skill={k.name}>
                    {says}
                  </div>
                )}
                {on && <SkillText path={k.path!} />}
              </div>
            );
          })}
        </div>
      ) : (
        <Nothing>{t("knows.health.noSkills")}</Nothing>
      )}
    </section>
  );
}

// BrainHealthPage is how the brain stands and how kamar keeps it in order, drawn whole from one answer. It is of all of the
// brain, whatever project the bar has.
export function BrainHealthPage({ data, frame }: { data: BrainHealth; frame: FrameData }) {
  const project = useStored(projectKey);
  return (
    <div
      // relative: what only a screen reader reads is out of the flow, and would make the frame around scroll too.
      className="@container relative flex min-h-0 flex-1 flex-col overflow-y-auto text-app"
      data-brain-health-page=""
    >
      <div className="@container mx-auto w-full max-w-270 px-8 @max-[544px]:px-4 pt-6.5 pb-10 phone:px-4 phone:pt-1">
        <a
          className={cn(
            "-ms-1 inline-flex items-center gap-0.5 rounded-app-badge pe-1 font-medium text-app-mut text-app-sm hover:text-app-fg phone:min-h-app-touch [&>svg]:size-3.5",
            focus,
          )}
          data-to-notes=""
          {...link(brainHome)}
        >
          <ChevronLeft aria-hidden="true" />
          {t("knows.health.back")}
        </a>
        <h2 className="mt-1 mb-2.25 flex flex-wrap items-baseline gap-x-2 gap-y-0.5 font-semibold phone:text-app-touch">
          {t("knows.how.link")}
          {project && <span className="font-normal text-app-mut">{t("knows.health.all")}</span>}
        </h2>
        <Sound data={data} />
        <section data-fixed="">
          <h2 className={heading}>
            {t("knows.health.fixed")}
            {data.fixed.length > 0 && <span className="font-normal text-app-mut tabular-nums">{data.fixed.length}</span>}
          </h2>
          {data.fixed.length ? (
            <div className={box}>
              {data.fixed.map((n) => (
                <Fixed frame={frame} key={n.path} note={n} />
              ))}
            </div>
          ) : (
            <Nothing>{t("knows.health.noFixed")}</Nothing>
          )}
        </section>
        <Librarian data={data} />
        <Skills data={data} />
        <p className="mt-10 text-center text-app-sm">
          <a className={cn("inline-flex items-center text-app-mut hover:text-app-fg phone:min-h-app-touch", focus)} data-health-settings="" {...settingsLink("agents", "brain-on")}>
            {t("knows.health.settings")}
          </a>
        </p>
      </div>
    </div>
  );
}
