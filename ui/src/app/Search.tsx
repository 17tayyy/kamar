import { Brain, Repeat, Search as SearchIcon, Settings, Undo2, X, type LucideIcon } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { api, seldom } from "~/data/api";
import type { BrainNote } from "~/data/brain";
import { projectOf, type FrameData } from "~/data/frame";
import { useKept } from "~/data/kept";
import { settingsOver } from "~/data/settingsAt";
import { windowPath, type SettingsData } from "~/data/settingsWindow";
import { ideaWork, issueWork, pullWork, workAddress } from "~/data/whole";
import type { Guard, PullLine, Schedule, TaskLine } from "~/data/work";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { navigate } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { subText } from "~/work/guards";
import { notePath } from "~/work/notes";
import { Layer } from "./Layer";
import { focus, touchButton } from "./look";
import { restoreIdea, restoreIssue } from "./ownActions";
import type { AppPage } from "./pages";
import { openSettings } from "./settingsNav";
import { hitsOf, sectionName, type Hit as SettingHit } from "./settingsRows";
import { pullStanding, StateIcon, taskStanding, type Standing } from "./StateIcon";

interface Hit {
  key: string;
  // icon is that of a place, a note, a setting or what is automatic; a task and a pull request have the one of where they stand.
  icon?: LucideIcon;
  standing?: Standing;
  text: string;
  kind: string;
  repo?: string;
  to: string;
  // open is how it opens when it is over the page, and not at an address of its own.
  open?: () => void;
  // restore brings back one that was dropped.
  restore?: () => Promise<boolean>;
  // issue is the one it is, of GitHub or Linear, or the one its task carries out, as a work.
  issue?: string;
}

// Kept is an idea or an issue as GET /search gives it; "issue" is one of GitHub.
interface Kept {
  kind: "idea" | "kamar" | "issue" | "linear";
  ref: string;
  title: string;
  state: string;
}

const kept = (kind: Kept["kind"], asked: string) =>
  api<{ items: Kept[] | null; errors?: Record<string, string> }>(`/search?kind=${kind}&q=${asked}`).then(({ items, errors }) => {
    if (errors?.[kind]) throw new Error(errors[kind]);
    return items;
  });

// One that became an issue, or a task, is found as that.
const goesOn = new Set(["open", "dropped"]);

function ownHit({ kind, ref, title, state }: Kept): Hit {
  const dropped = state === "dropped";
  const idea = kind === "idea";
  const says = t(idea ? "frame.state.idea" : "frame.state.issue");
  return {
    key: kind + ref,
    standing: idea ? { state: "idea", place: "ideas" } : { state: "issue", place: "issues" },
    text: unmarked(title),
    kind: [idea ? says : `${says} ${ref}`, dropped && t("own.isDropped").toLowerCase()].filter(Boolean).join(" · "),
    to: workAddress(idea ? ideaWork(ref) : issueWork("kamar", ref)),
    restore: dropped ? () => (idea ? restoreIdea({ id: ref, title }) : restoreIssue({ issue: ref, title })) : undefined,
  };
}

function theirHit({ kind, ref, title }: Kept): Hit {
  const issue = issueWork(kind === "linear" ? "linear" : "github", ref);
  return { key: kind + ref, standing: { state: "issue", place: "issues" }, text: unmarked(title), kind: `${t("frame.state.issue")} ${ref}`, to: workAddress(issue), issue };
}

const settingHit = (h: SettingHit): Hit => ({
  key: "s" + h.key,
  icon: Settings,
  text: h.label,
  kind: h.key.startsWith("page:")
    ? h.says
    : h.key.startsWith("section:")
      ? t("frame.found.setting")
      : `${t("frame.found.setting")} · ${h.inside && h.row ? h.says : sectionName(h.section)}`,
  to: h.to ?? settingsOver("/", h.place ?? h.section, h.row, h.inside),
  open: h.to ? undefined : () => openSettings(h.place ?? h.section, h.row, h.inside),
});

// settingsFor leaves out the settings that each project has alike, unless one is named: they would fill the list.
const settingsFor = (data: SettingsData | undefined, q: string) =>
  hitsOf(data, q)
    .filter((h) => !h.alike)
    .map(settingHit);

const plain = (s: string) => s.toLowerCase().normalize("NFD").replace(/\p{M}/gu, "");
const each = 12;
const latest = 30;

interface Found {
  q: string;
  hits: Hit[];
  // theirs are the issues of GitHub and Linear, once they answer.
  theirs?: Hit[];
  error?: string;
}

const work = (x: TaskLine): Hit => {
  const standing = taskStanding(x);
  return {
    key: "t" + x.id,
    standing,
    text: unmarked(x.task),
    kind: t(`frame.place.${standing.place}`),
    repo: x.repo,
    to: workAddress(x.id),
    issue: x.issue && x.issue_kind && x.state !== "cancelled" ? issueWork(x.issue_kind, x.issue) : undefined,
  };
};

interface Auto {
  id: string;
  name: string;
  does: string;
  to: string;
}

// automatic is what runs on its own, whole: the routes that give it take no words to look for.
async function automatic(): Promise<Auto[]> {
  const [schedules, guards] = await Promise.all([api<Schedule[] | null>("/schedules"), api<Guard[] | null>("/guards")]);
  return [
    ...(schedules || []).map((s) => ({ id: s.id, name: s.name, does: s.task, to: "/schedules?open=" + s.id })),
    ...(guards || []).map((g) => ({ id: g.id, name: g.name, does: subText(g).does, to: "/guards?open=" + g.id })),
  ];
}

async function find(q: string, autos: () => Promise<Auto[]>): Promise<Found> {
  if (!q) {
    return api<TaskLine[] | null>(`/tasks?limit=${latest}`).then(
      (tasks) => ({ q, hits: (tasks || []).map(work) }),
      (e: Error) => ({ q, hits: [], error: e.message }),
    );
  }
  const asked = encodeURIComponent(q);
  const [ideas, issues, tasks, pulls, notes, auto] = await Promise.allSettled([
    kept("idea", asked),
    kept("kamar", asked),
    api<TaskLine[] | null>(`/tasks?limit=${each}&q=${asked}`),
    api<PullLine[] | null>(`/pulls?state=all&limit=${each}&q=${asked}`),
    api<(BrainNote & { title: string })[] | null>(`/memory/notes?q=${asked}`),
    autos(),
  ]);
  const got = <T,>(r: PromiseSettledResult<T[] | null>) => (r.status === "fulfilled" && r.value) || [];
  const failed = [ideas, issues, tasks, pulls, notes, auto].find((r) => r.status === "rejected");
  return {
    q,
    error: failed && String((failed.reason as Error).message),
    hits: [
      ...[got(ideas), got(issues)].flatMap((found) =>
        found
          .filter((x) => goesOn.has(x.state))
          .slice(0, each)
          .map(ownHit),
      ),
      ...got(tasks).map(work),
      ...got(pulls).map((x) => ({
        key: "p" + x.pull,
        standing: pullStanding(x),
        text: unmarked(x.title),
        kind: `${t("frame.found.pull")} ${x.pull.split("#")[1]}`,
        repo: x.pull.split("#")[0],
        to: workAddress(x.task || pullWork(x.pull)),
      })),
      ...got(notes)
        .slice(0, each)
        .map((x) => ({ key: "n" + x.path, icon: Brain, text: x.title, kind: t("frame.found.note"), to: notePath(x.path) })),
      ...got(auto)
        .filter((x) => plain(x.name + " " + x.does).includes(plain(q)))
        .map((x) => ({ key: "a" + x.id, icon: Repeat, text: x.name, kind: t("frame.auto"), to: x.to })),
    ],
  };
}

// elsewhere finds the issues of GitHub and Linear, which are asked for there and take longer than what kamar has.
async function elsewhere(q: string): Promise<{ hits: Hit[]; error?: string }> {
  const got = await Promise.allSettled((["issue", "linear"] as const).map((kind) => kept(kind, encodeURIComponent(q))));
  const failed = got.find((r) => r.status === "rejected");
  return { hits: got.flatMap((r) => (r.status === "fulfilled" && r.value ? r.value.slice(0, each).map(theirHit) : [])), error: failed && String((failed.reason as Error).message) };
}

// withTheirs adds to what kamar found the issues that live elsewhere, but for those whose task is there already.
function withTheirs(found: Found, { hits, error }: { hits: Hit[]; error?: string }): Found {
  const taken = new Set(found.hits.flatMap((h) => h.issue?.toLowerCase() ?? []));
  return { ...found, theirs: hits.filter((h) => !taken.has(h.issue!.toLowerCase())), error: found.error ?? error };
}

// Search finds ideas and issues, also those dropped, tasks, pull requests, notes, what is automatic and settings by their
// words, and with none has the pages and the latest tasks. What kamar has comes all together, and the issues of GitHub and
// Linear come later and go last: nothing moves from under the row that is chosen.
export function Search({ open, onClose, pages, phone, projects }: { open: boolean; onClose: () => void; pages: AppPage[]; phone: boolean; projects: FrameData["projects"] }) {
  const [text, setText] = useState("");
  const [found, setFound] = useState<Found>({ q: "", hits: [] });
  const [at, setAt] = useState(0);
  const list = useRef<HTMLDivElement>(null);
  // autos is asked for once each time the search opens, and again after a failure.
  const autos = useRef<Promise<Auto[]>>(undefined);
  const q = text.trim();

  useEffect(() => {
    if (open) return;
    setText("");
    autos.current = undefined;
  }, [open]);
  useEffect(() => {
    setAt(0);
    if (!open) return;
    let gone = false;
    const all = () =>
      (autos.current ??= automatic().catch((e) => {
        autos.current = undefined;
        throw e;
      }));
    const ask = async () => {
      const theirs = q ? elsewhere(q) : undefined;
      const own = await find(q, all);
      if (!gone) setFound(own);
      const more = await theirs;
      if (!gone && more) setFound((f) => (f.q === q ? withTheirs(f, more) : f));
    };
    const timer = window.setTimeout(() => void ask(), q ? 150 : 0);
    return () => {
      gone = true;
      window.clearTimeout(timer);
    };
  }, [open, q]);

  const settings = useKept<SettingsData>(open ? windowPath : null, seldom).data;
  const places = useMemo(() => pages.map((p) => ({ key: p.name, icon: p.icon, text: t(`frame.${p.name}`), kind: t("frame.goTo"), to: p.to })), [pages]);
  const answered = found.q === q;
  const known = answered ? found.hits : [];
  const theirs = (answered && found.theirs) || [];
  const hits: Hit[] = q ? [...known, ...places.filter((p) => plain(p.text).includes(plain(q))), ...settingsFor(settings, q), ...theirs] : [...places, ...known];
  const hot = Math.min(at, hits.length - 1);

  const go = ({ to, open }: Hit) => {
    onClose();
    if (open) open();
    else navigate(to);
  };
  // bring brings back one that was dropped, and stays in the search: it says so at once.
  const bring = async (h: Hit) => {
    const now = (as: Partial<Hit>) => setFound((f) => ({ ...f, hits: f.hits.map((x) => (x.key === h.key ? { ...x, ...as } : x)) }));
    now({ restore: undefined, kind: h.kind.split(" · ")[0] });
    if (!(await h.restore!())) now(h);
  };
  const move = (by: number) => {
    if (!hits.length) return;
    const next = (hot + by + hits.length) % hits.length;
    setAt(next);
    list.current?.children[next]?.scrollIntoView?.({ block: "nearest" });
  };

  return (
    <Layer label={t("nav.search")} onClose={onClose} open={open} phone={phone}>
      <div className={cn("flex h-12.5 shrink-0 items-center gap-2.5 border-app-line border-b ps-4", phone ? "pe-1" : "pe-4")}>
        <SearchIcon className="size-4 shrink-0 text-app-mut" />
        <input
          aria-activedescendant={hits[hot] && "found-" + hot}
          aria-controls="found"
          aria-expanded="true"
          aria-label={t("nav.search")}
          autoComplete="off"
          autoFocus
          className="h-full min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-app-mut"
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown" || e.key === "ArrowUp") {
              e.preventDefault();
              move(e.key === "ArrowDown" ? 1 : -1);
            }
            if (e.key === "Enter" && hits[hot] && !e.nativeEvent.isComposing) go(hits[hot]);
          }}
          placeholder={t("frame.search")}
          role="combobox"
          value={text}
        />
        {phone ? (
          <button aria-label={t("common.close")} className={touchButton} onClick={onClose} type="button">
            <X />
          </button>
        ) : (
          <kbd className="rounded-app-mark border border-app-line px-1 font-medium font-sans text-app-2xs text-app-mut">Esc</kbd>
        )}
      </div>
      {/* On a phone it opens from below: were it as high as what it finds, the field would move as it is written in. */}
      <div className={cn("min-h-0 overflow-y-auto p-1.25", phone && "h-[84dvh]")} id="found" ref={list} role="listbox">
        {hits.map((h, i) => (
          <div className="flex items-center gap-1" key={h.key} role="presentation">
            <button
              aria-selected={i === hot}
              className={cn(
                "flex flex-1 min-w-0 cursor-pointer items-center gap-2.5 rounded-app-row px-2.5 text-start aria-selected:bg-app-hov",
                phone ? "min-h-app-touch text-app-touch" : "min-h-9",
              )}
              id={"found-" + i}
              onClick={() => go(h)}
              onPointerMove={() => i !== hot && setAt(i)}
              role="option"
              tabIndex={-1}
              type="button"
            >
              <span className="grid size-4 shrink-0 place-items-center text-app-mut">
                {h.standing ? <StateIcon standing={h.standing} /> : h.icon && <h.icon className="size-4" />}
              </span>
              <span className="min-w-0 flex-1 truncate font-medium">{h.text}</span>
              <span className="max-w-1/2 shrink-0 truncate text-app-mut text-app-sm">{h.repo ? `${projectOf(projects, h.repo)} · ${h.kind}` : h.kind}</span>
            </button>
            {h.restore && (
              <button
                className={cn(
                  "flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-app-row border border-app-line px-2.25 font-medium text-app-sm hover:bg-app-hov phone:h-app-touch phone:w-app-touch phone:justify-center phone:px-0 [&>svg]:size-3.25 phone:[&>svg]:size-4.5",
                  focus,
                )}
                aria-label={`${t("own.restore")}: ${h.text}`}
                data-restore={h.key}
                onClick={() => void bring(h)}
                type="button"
              >
                <Undo2 />
                {!phone && t("own.restore")}
              </button>
            )}
          </div>
        ))}
        {q && answered && found.theirs && !hits.length && !found.error && <p className="p-5.5 text-center text-app-mut">{t("frame.searchNone")}</p>}
        {answered && found.error && (
          <p className="px-2.5 py-3 text-app-red" role="alert">
            {t("frame.searchFailed", { why: found.error })}
          </p>
        )}
      </div>
    </Layer>
  );
}
