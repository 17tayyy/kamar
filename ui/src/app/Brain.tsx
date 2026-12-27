import { ArrowDownWideNarrow, Bot, Check, ChevronDown, ChevronRight, Plus, Search, User } from "lucide-react";
import { closeMenu, openMenu } from "~/components/work/ContextMenu";
import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  askOf,
  brainAddress,
  cardAsked,
  countOf,
  kindOf,
  kinds,
  lists,
  noteWork,
  openOver,
  type BrainAsk,
  type BrainCard,
  type BrainPage as BrainData,
  type BrainRow,
  type By,
  type NoteFail,
} from "~/data/brainPage";
import type { FrameData } from "~/data/frame";
import { locale, t, tn } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link, navigate, query, useAddress, useQuery } from "~/router";
import { brainPath } from "~/work/notes";
import { usePhone } from "~/work/phone";
import { groupsOf, kindLook, loadMore, rowAddress, unfoldArchived, useRows } from "./brainView";
import { Past } from "./Past";
import { useHold } from "./historyView";
import { settingsLink } from "./settingsNav";
import { focus, plainButton } from "./look";
import { note } from "./noting";
import { Older } from "./Older";
import { ProjectMark } from "./ProjectMark";

export const box = "overflow-hidden rounded-app-card border border-app-line bg-app-card shadow-app";
const pill = cn(
  "flex h-6.75 shrink-0 cursor-pointer items-center gap-1.75 whitespace-nowrap rounded-app-row px-2.25 font-medium text-app-mut hover:text-app-fg aria-pressed:bg-app-sel aria-pressed:text-app-fg phone:h-app-touch phone:px-3 phone:text-app-touch",
  focus,
  "focus-visible:-outline-offset-2",
);
export const heading = "mt-7 mb-2.25 flex items-center gap-2 font-semibold text-app phone:text-app-touch";
const longDay = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });

export const placeName = (of: Pick<BrainRow, "place" | "project">) => of.project ?? t(of.place === "me" ? "knows.me" : "knows.other");

// Whose is the mark of whose a note is: a project, the user or neither.
export function Whose({ of, frame, named }: { of: Pick<BrainRow, "place" | "project">; frame: FrameData; named?: boolean }) {
  const name = placeName(of);
  return (
    <span className="shrink-0" title={named ? undefined : name}>
      {of.place === "me" ? (
        <span aria-hidden="true" className="grid size-4 place-items-center rounded-app-mark bg-app-gray-soft text-app-fg2">
          <User className="size-2.75" />
        </span>
      ) : (
        <ProjectMark
          at={Math.max(
            0,
            frame.projects.findIndex((p) => p.name === of.project),
          )}
          name={of.project ?? ""}
        />
      )}
      {!named && <span className="sr-only">{name}</span>}
    </span>
  );
}

const go = (ask: BrainAsk) => navigate(brainAddress(ask, { work: query("work"), of: new URLSearchParams(location.search).getAll("of") }), true);

// Words is the search. What is written waits a moment before it is asked for.
function Words({ data, q = "" }: { data: BrainData; q?: string }) {
  const [words, setWords] = useState(q);
  const sent = useRef(q);
  useEffect(() => {
    if (words.trim() === sent.current) return;
    const timer = window.setTimeout(() => {
      sent.current = words.trim();
      // The words search the notes: what has changed gives way to what they find.
      go({ ...askOf(location.search), view: undefined, q: sent.current });
    }, 250);
    return () => window.clearTimeout(timer);
  }, [words]);
  // One that comes from the address, as going back, takes the place of what was written.
  useEffect(() => {
    if (q === sent.current) return;
    sent.current = q;
    setWords(q);
  }, [q]);
  const since = data.since ? t("knows.since", { day: longDay.format(new Date(data.since + "T00:00:00Z")) }) : t("knows.sinceNone");
  return (
    <div
      className="flex h-9.5 items-center gap-2.25 rounded-app-card border border-app-line bg-app-card px-3 shadow-app focus-within:border-app-mut phone:h-app-touch"
      role="search"
    >
      <Search aria-hidden="true" className="size-4 shrink-0 text-app-mut" />
      <input
        aria-label={t("knows.search")}
        className="h-full min-w-0 flex-1 bg-transparent outline-none placeholder:text-app-mut phone:text-base"
        data-brain-search=""
        onChange={(e) => setWords(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== "Escape") return;
          e.preventDefault();
          e.currentTarget.blur();
        }}
        placeholder={t("knows.search")}
        type="search"
        value={words}
      />
      <span className="shrink-0 whitespace-nowrap text-app-mut text-app-xs tabular-nums phone:hidden" data-brain-count="" title={since}>
        {tn("knows.notes", data.notes)} · {tn("knows.used", data.used)}
      </span>
    </div>
  );
}

const kindsSay = (of: BrainCard["kinds"]) =>
  kinds
    .filter((k) => countOf(of, k))
    .map((k) => `${t(`knows.${k}`)}: ${countOf(of, k)}`)
    .join("\n");

function Card({ card: c, on, press, frame }: { card: BrainCard; on: boolean; press: () => void; frame: FrameData }) {
  return (
    <button
      aria-pressed={on}
      className={cn(
        "flex min-w-0 cursor-pointer flex-col gap-1.5 rounded-app-card border border-app-line bg-app-card px-3 py-2.5 text-start shadow-app hover:border-app-line2 aria-pressed:border-app-fg phone:w-55 phone:shrink-0",
        focus,
      )}
      data-card={cardAsked(c)}
      onClick={press}
      type="button"
    >
      <span className="flex w-full min-w-0 items-center gap-2 font-medium">
        <Whose frame={frame} named of={c} />
        <span className="min-w-0 flex-1 truncate">{placeName(c)}</span>
        <span className="font-normal text-app-mut text-app-sm tabular-nums">{c.notes}</span>
      </span>
      <span className="line-clamp-3 w-full flex-1 text-app-mut text-app-xs">{c.about?.join(", ")}</span>
      <span className="flex h-1 w-full gap-0.5 overflow-hidden rounded-full" data-kinds="" title={kindsSay(c.kinds)}>
        {kinds.map((k) => countOf(c.kinds, k) > 0 && <i className={cn("opacity-75", kindLook[k].bar)} key={k} style={{ flex: countOf(c.kinds, k) }} />)}
      </span>
      <span className="sr-only">{kindsSay(c.kinds)}</span>
    </button>
  );
}

function Row({ row: r, frame, data }: { row: BrainRow; frame: FrameData; data?: BrainData }) {
  const address = useAddress();
  const work = useQuery("work");
  const kind = kindOf(r.kind);
  const { icon: Icon, color } = kindLook[kind];
  const used = r.used ? tn("knows.usedBy", r.used) : t("knows.usedBy.none");
  return (
    <a
      aria-current={work === noteWork(r.path) || undefined}
      className={cn(
        "flex w-full min-w-0 items-center gap-2.5 border-app-line border-b px-3.5 py-1.75 last:border-b-0 hover:bg-app-hov aria-[current=true]:bg-app-sel phone:min-h-13 phone:items-start phone:px-3.25 phone:py-2.75",
        focus,
        "focus-visible:-outline-offset-2",
      )}
      data-kind={kind}
      data-row={r.path}
      {...link(rowAddress(r, address))}
    >
      <span className="shrink-0 phone:mt-1" title={t(`knows.${kind}`)}>
        <Icon aria-hidden="true" className={cn("size-3.5", color)} />
        <span className="sr-only">{t(`knows.${kind}`)}</span>
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate font-medium phone:line-clamp-2 phone:whitespace-normal phone:text-app-touch" data-title="">
          {r.title}
        </span>
        {r.unused && data ? (
          <span className="block wrap-anywhere text-app-mut text-app-sm" data-unused={r.unused}>
            {whyUnused(r, data)}
          </span>
        ) : (
          r.says && !r.fails && <span className="block truncate text-app-mut text-app-sm">{r.says}</span>
        )}
      </span>
      <span className="flex shrink-0 items-center gap-2.5 phone:mt-0.5">
        {r.helped ? (
          <span
            className="text-app-fg2 text-app-sm tabular-nums not-phone:@max-[480px]:after:content-[attr(data-helped)]"
            data-helped={r.helped}
            title={tn("knows.helped", r.helped)}
          >
            <span className="not-phone:@max-[480px]:sr-only">{tn("knows.helped", r.helped)}</span>
          </span>
        ) : (
          <span className="flex items-center gap-1 text-app-mut text-app-sm tabular-nums" data-used={r.used} title={used}>
            <Bot aria-hidden="true" className="size-3.5" />
            <span aria-hidden="true">{r.used}</span>
            <span className="sr-only">{used}</span>
          </span>
        )}
        <Whose frame={frame} of={r} />
      </span>
    </a>
  );
}

// whyUnused says which of the two things happens to a note that is not used, and that the user's sessions do read it.
function whyUnused(r: BrainRow, data: BrainData): string {
  const counted = !!data.since && Date.parse(data.today) - Date.parse(data.since) >= data.weeks! * 7 * 86_400_000;
  const why = r.unused === "ignored" ? tn("knows.unused.ignored", r.used) : counted ? tn("knows.unused.notGiven", data.weeks!) : t("knows.unused.notCounted");
  return [why, r.read && tn("knows.reads", r.read)].filter(Boolean).join(" · ");
}

// Fail is the last time a note failed, with the work it was in, which opens beside the page.
function Fail({ fail: f }: { fail: NoteFail }) {
  const address = useAddress();
  const said = t(`knows.said.${f.how}`);
  return (
    <div className="-mt-1 pr-3.5 pb-2 pl-9.5 text-app-mut text-app-sm phone:pr-3.25 phone:pb-1 phone:pl-9.25" data-fails={f.how}>
      <p className="wrap-anywhere">{f.why ? t("knows.said.why", { said, why: f.why }) : said}</p>
      {f.gone ? (
        <p className="mt-0.5">{t("knows.task.gone")}</p>
      ) : (
        <a
          className={cn("mt-0.5 flex w-fit max-w-full items-center gap-1 text-app-fg2 hover:text-app-fg phone:min-h-app-touch", focus)}
          data-fail-task={f.task}
          {...link(openOver(f.task, address))}
        >
          <span className="truncate underline decoration-app-line2 underline-offset-3">{f.title || f.task}</span>
          <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-app-mut" />
        </a>
      )}
    </div>
  );
}

// Listed are the notes of one of the lists, which says since when it counts.
function Listed({ by, data, rows, frame }: { by: By; data: BrainData; rows: BrainRow[]; frame: FrameData }) {
  return (
    <section data-list={by}>
      <h2 className={cn(heading, "mb-0.5")}>
        {t(`knows.by.${by}`)}
        <span className="font-normal text-app-mut tabular-nums">{data.notes}</span>
      </h2>
      <p className="mb-2.25 text-app-mut text-app-sm" data-counted={data.since ?? ""}>
        {[t(`knows.by.${by}.hint`), data.since ? t("knows.by.since", { day: longDay.format(new Date(data.since + "T00:00:00Z")) }) : t("knows.by.sinceNone")].join(" ")}
      </p>
      {rows.length > 0 ? (
        <div className={box}>
          {rows.map((r) => (
            <div className="border-app-line border-b last:border-b-0 [&>a]:border-b-0" key={r.path}>
              <Row data={data} frame={frame} row={r} />
              {r.fails && <Fail fail={r.fails} />}
            </div>
          ))}
        </div>
      ) : (
        <Nothing>{t(`knows.by.${by}.none`)}</Nothing>
      )}
    </section>
  );
}

// LookedAt is the button that chooses what the notes are looked at by. Where the page is narrow, as on a phone or beside a
// panel, it is its icon alone, in sight however far the filter goes.
function LookedAt({ by, pick }: { by?: By; pick: (by?: By) => void }) {
  const name = (x?: By) => t(x ? `knows.by.${x}` : "knows.by.recent");
  const choices = () =>
    [undefined, ...lists].map((x) => (
      <button
        aria-checked={x === by}
        className="flex min-h-8 w-full cursor-pointer items-center gap-2 whitespace-nowrap rounded-sm px-2 text-start text-sm outline-none hover:bg-accent focus-visible:bg-accent phone:h-app-touch"
        data-by-choice={x ?? "recent"}
        key={x ?? "recent"}
        onClick={() => {
          closeMenu();
          pick(x);
        }}
        role="menuitemradio"
        type="button"
      >
        <Check aria-hidden="true" className={cn(x !== by && "invisible")} size={14} /> {name(x)}
      </button>
    ));
  return (
    <button
      aria-haspopup="menu"
      aria-label={t("knows.by", { by: name(by) })}
      className={cn(pill, by && "text-app-fg", "@max-[840px]:sticky @max-[840px]:right-0 @max-[840px]:z-1 @max-[840px]:bg-app-bg")}
      data-brain-by={by ?? "recent"}
      onClick={(e) => openMenu(e.currentTarget, choices)}
      type="button"
    >
      <ArrowDownWideNarrow aria-hidden="true" className="size-3.5 phone:size-4.5" />
      <span className="@max-[840px]:hidden">{name(by)}</span>
      <ChevronDown aria-hidden="true" className="size-3.5 @max-[840px]:hidden" />
    </button>
  );
}

const Rows = ({ rows, frame }: { rows: BrainRow[]; frame: FrameData }) => (
  <div className={box}>
    {rows.map((r) => (
      <Row frame={frame} key={r.path} row={r} />
    ))}
  </div>
);

const Nothing = ({ children, hint }: { children: string; hint?: ReactNode }) => (
  <div className="mt-7 rounded-app-card border border-app-line2 border-dashed px-4 py-8 text-center text-app-mut" data-empty="" role="status">
    <p>{children}</p>
    {hint && <p className="mt-1 text-app-sm">{hint}</p>}
  </div>
);

const Learns = () => (
  <>
    {t("knows.emptyOff")}{" "}
    <a className={cn("text-app-fg underline underline-offset-3", focus)} {...settingsLink("agents", "learn")}>
      {t("knows.emptyTurnOn")}
    </a>
  </>
);

// BrainTop is the button to teach it something, at the right of the title.
export function BrainTop() {
  return (
    <button
      className={cn(plainButton, "relative ms-auto h-7 shrink-0 px-2.5 text-app after:absolute after:-inset-1 phone:h-9! phone:px-2.5", focus)}
      data-teach=""
      onClick={() => note("teach")}
      type="button"
    >
      <Plus className="phone:hidden" />
      {t("knows.teach")}
    </button>
  );
}

// BrainPage is what kamar knows, to search and read: whose the notes are, of what type and the notes by day, drawn whole
// from one answer.
export function BrainPage({ data, frame }: { data: BrainData; frame: FrameData }) {
  const project = useStored(projectKey);
  const phone = usePhone();
  const address = useAddress();
  const ask = askOf(address);
  const listed = useRows(data, address, project);
  const { days, found, archived } = listed;
  const page = useRef<HTMLDivElement>(null);
  const scrolled = useHold(page, listed.past ?? found ?? days, listed.of);
  // A card is of the whole brain: with a project in the bar there are none.
  const stray = !!project && !!ask.about;
  useEffect(() => {
    if (stray) go({ ...askOf(location.search), about: undefined });
  }, [stray]);
  // What has changed is at the end of the filter: where that does not fit, as beside a panel, it stays in sight while on.
  const filters = useRef<HTMLDivElement>(null);
  const past = !!listed.past;
  useEffect(() => {
    const el = filters.current;
    if (!past || !el) return;
    const toEnd = () => {
      el.scrollLeft = el.scrollWidth;
    };
    toEnd();
    if (typeof ResizeObserver === "undefined") return;
    const sizes = new ResizeObserver(toEnd);
    // Its types too: they take more room as their counts grow.
    for (const x of [el, ...el.children]) sizes.observe(x);
    return () => sizes.disconnect();
  }, [past]);
  const none = !data.cards.length && !ask.q;
  const groups = groupsOf(days, data.today, listed.more);
  const all = kinds.reduce((n, k) => n + countOf(data.kinds, k), 0);
  const [own] = project ? data.cards : [];
  return (
    <div
      // relative: what only a screen reader reads is out of the flow, and would make the frame around scroll too.
      className="relative flex min-h-0 flex-1 flex-col overflow-y-auto text-app [overflow-anchor:none]"
      data-brain=""
      onScroll={scrolled}
      ref={page}
    >
      <div className="@container mx-auto w-full max-w-270 px-8 pt-6.5 pb-10 phone:px-4 phone:pt-1">
        <Words data={data} q={ask.q} />
        {project
          ? // Its mark alone would say nothing: the header already names the project.
            !!own?.about?.length && (
              <p className="mt-3.5 flex items-center gap-2 text-app-fg2" data-own="">
                <Whose frame={frame} of={own} />
                <span className="min-w-0">{own.about.join(", ")}</span>
              </p>
            )
          : data.cards.length > 0 && (
              // relative, as above: else what a card says to a screen reader makes a phone's page scroll sideways.
              <div className={phone ? "relative -mx-4 mt-3.5 overflow-x-auto px-4 pb-1 [scrollbar-width:none]" : "mt-3.5"}>
                <div aria-label={t("knows.cards")} className={phone ? "flex w-max gap-2.5" : "grid grid-cols-[repeat(auto-fill,minmax(180px,1fr))] gap-2.5"} role="group">
                  {data.cards.map((c) => {
                    const about = cardAsked(c);
                    const on = ask.about === about;
                    return <Card card={c} frame={frame} key={about} on={on} press={() => go({ ...ask, about: on ? undefined : about })} />;
                  })}
                </div>
              </div>
            )}
        {(!none || listed.past) && (
          // At the right of the filter, what the list is looked at by and what has changed.
          <div className="-mx-2.25 mt-5 -mb-2 flex items-center gap-2 overflow-x-auto phone:-mx-3 [scrollbar-width:none]" data-brain-filters="" ref={filters}>
            <div aria-label={t("knows.filters")} className="flex gap-px" role="group">
              {([undefined, ...kinds] as const).map((k) => (
                <button aria-pressed={ask.kind === k} className={pill} data-brain-kind={k ?? "all"} key={k ?? "all"} onClick={() => go({ ...ask, kind: k })} type="button">
                  {t(k ? `knows.${k}` : "knows.all")}
                  <span className="text-app-sm tabular-nums opacity-80">{k ? countOf(data.kinds, k) : all}</span>
                </button>
              ))}
            </div>
            <span className="flex-1" />
            <LookedAt by={ask.by} pick={(by) => go({ ...ask, view: undefined, by })} />
            <button
              aria-pressed={ask.view === "changes"}
              className={pill}
              data-brain-changes=""
              onClick={() => go(ask.view ? { ...ask, view: undefined } : { kind: ask.kind, about: ask.about, view: "changes" })}
              type="button"
            >
              {t("knows.changes")}
            </button>
          </div>
        )}
        {listed.past ? (
          <Past days={listed.past} frame={frame} today={data.today}>
            {!listed.past.length && !listed.more && <Nothing>{t("knows.past.none")}</Nothing>}
            {listed.more && <Older asks={false} bringing={listed.bringing} load={() => loadMore(data, address, project)} n={listed.past.flatMap((d) => d.rows).length} />}
          </Past>
        ) : none ? (
          <Nothing hint={data.learns ? t("knows.emptyLearns") : <Learns />}>{t("knows.empty")}</Nothing>
        ) : (
          <>
            {data.by && <Listed by={data.by} data={data} frame={frame} rows={found ?? []} />}
            {data.by
              ? null
              : found
                ? found.length > 0 && (
                    <div className="mt-6" data-found="">
                      <Rows frame={frame} rows={found} />
                    </div>
                  )
                : groups.map((g) => (
                    <section data-group={g.key} key={g.key}>
                      <h2 className={heading}>
                        {g.name}
                        {g.notes !== undefined && <span className="font-normal text-app-mut tabular-nums">{g.notes}</span>}
                      </h2>
                      <Rows frame={frame} rows={g.rows} />
                    </section>
                  ))}
            {!data.by && !(found ?? groups).length && !listed.more && <Nothing>{t("knows.none")}</Nothing>}
            {listed.more && <Older asks={false} bringing={listed.bringing} load={() => loadMore(data, address, project)} n={(found ?? groups.flatMap((g) => g.rows)).length} />}
            {!!archived?.notes && !listed.more && (
              <section data-archived="">
                <button
                  aria-expanded={archived.unfolded}
                  className={cn("mt-6 mb-2 flex min-h-7 cursor-pointer items-center gap-1.5 font-semibold phone:min-h-app-touch phone:text-app-touch", focus)}
                  onClick={() => unfoldArchived(listed.of)}
                  type="button"
                >
                  <ChevronRight aria-hidden="true" className={cn("size-3.5 text-app-mut", archived.unfolded && "rotate-90")} />
                  {t("knows.archived")}
                  <span className="font-normal text-app-mut tabular-nums">{archived.notes}</span>
                </button>
                {archived.unfolded && (
                  <>
                    <Rows frame={frame} rows={archived.rows} />
                    {archived.more && <Older asks={false} bringing={archived.bringing} load={() => loadMore(data, address, project, true)} n={archived.rows.length} />}
                  </>
                )}
              </section>
            )}
          </>
        )}
        <p className="mt-10 text-center text-app-sm">
          <a className={cn("inline-flex items-center text-app-mut hover:text-app-fg phone:min-h-app-touch", focus)} data-brain-health="" {...link(brainPath + "?view=health")}>
            {t("knows.how.link")}
          </a>
        </p>
      </div>
    </div>
  );
}
