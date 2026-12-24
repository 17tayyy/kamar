import { Bot, ChevronRight, Search, User } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { askOf, brainAddress, cardAsked, countOf, kindOf, kinds, noteWork, type BrainAsk, type BrainCard, type BrainPage as BrainData, type BrainRow } from "~/data/brainPage";
import type { FrameData } from "~/data/frame";
import { locale, t, tn } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link, navigate, query, useAddress, useQuery } from "~/router";
import { brainPath } from "~/work/notes";
import { anchor } from "~/work/options";
import { usePhone } from "~/work/phone";
import { groupsOf, kindLook, loadMore, rowAddress, unfoldArchived, useRows } from "./brainView";
import { useHold } from "./historyView";
import { focus } from "./look";
import { Older } from "./Older";
import { ProjectMark } from "./ProjectMark";

const box = "overflow-hidden rounded-app-card border border-app-line bg-app-card shadow-app";
const pill = cn(
  "flex h-6.75 shrink-0 cursor-pointer items-center gap-1.75 whitespace-nowrap rounded-app-row px-2.25 font-medium text-app-mut hover:text-app-fg aria-pressed:bg-app-sel aria-pressed:text-app-fg phone:h-app-touch phone:px-3 phone:text-app-touch",
  focus,
  "focus-visible:-outline-offset-2",
);
const heading = "mt-7 mb-2.25 flex items-center gap-2 font-semibold text-app phone:text-app-touch";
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
      go({ ...askOf(location.search), q: sent.current });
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
      <span className="line-clamp-2 w-full flex-1 text-app-mut text-app-xs">{c.about?.join(", ")}</span>
      <span className="flex h-1 w-full gap-0.5 overflow-hidden rounded-full" data-kinds="" title={kindsSay(c.kinds)}>
        {kinds.map((k) => countOf(c.kinds, k) > 0 && <i className={cn("opacity-75", kindLook[k].bar)} key={k} style={{ flex: countOf(c.kinds, k) }} />)}
      </span>
      <span className="sr-only">{kindsSay(c.kinds)}</span>
    </button>
  );
}

function Row({ row: r, frame }: { row: BrainRow; frame: FrameData }) {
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
        {r.says && <span className="block truncate text-app-mut text-app-sm">{r.says}</span>}
      </span>
      <span className="flex shrink-0 items-center gap-2.5 phone:mt-0.5">
        <span className="flex items-center gap-1 text-app-mut text-app-sm tabular-nums" data-used={r.used} title={used}>
          <Bot aria-hidden="true" className="size-3.5" />
          <span aria-hidden="true">{r.used}</span>
          <span className="sr-only">{used}</span>
        </span>
        <Whose frame={frame} of={r} />
      </span>
    </a>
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
    <a className={cn("text-app-fg underline underline-offset-3", focus)} {...link(brainPath + "#" + anchor("learn"))}>
      {t("knows.emptyTurnOn")}
    </a>
  </>
);

// BrainPage is what kamar knows, to search and read: whose the notes are, of what type and the notes by day, drawn whole
// from one answer. The button to teach it something goes at the right of the header, as top, once there is one.
export function BrainPage({ data, frame }: { data: BrainData; frame: FrameData }) {
  const project = useStored(projectKey);
  const phone = usePhone();
  const address = useAddress();
  const ask = askOf(address);
  const listed = useRows(data, address, project);
  const { days, found, archived } = listed;
  const page = useRef<HTMLDivElement>(null);
  const scrolled = useHold(page, found ?? days, listed.of);
  // A card is of the whole brain: with a project in the bar there are none.
  const stray = !!project && !!ask.about;
  useEffect(() => {
    if (stray) go({ ...askOf(location.search), about: undefined });
  }, [stray]);
  const none = !data.cards.length && !ask.q;
  const groups = groupsOf(days, data.today, listed.more);
  const all = kinds.reduce((n, k) => n + countOf(data.kinds, k), 0);
  const [own] = project ? data.cards : [];
  return (
    <div
      // relative: what only a screen reader reads is out of the flow, and would make the frame around scroll too.
      className="relative flex min-h-0 flex-1 flex-col overflow-y-auto text-app [overflow-anchor:none] [scrollbar-color:var(--app-track)_transparent] [scrollbar-width:thin]"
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
        {!none && (
          // At the right of the filter goes first what the list is looked at by, and then what has changed.
          <div className="-mx-2.25 mt-5 -mb-2 flex items-center gap-2 overflow-x-auto phone:-mx-3 [scrollbar-width:none]" data-brain-filters="">
            <div aria-label={t("knows.filters")} className="flex gap-px" role="group">
              {([undefined, ...kinds] as const).map((k) => (
                <button aria-pressed={ask.kind === k} className={pill} data-brain-kind={k ?? "all"} key={k ?? "all"} onClick={() => go({ ...ask, kind: k })} type="button">
                  {t(k ? `knows.${k}` : "knows.all")}
                  <span className="text-app-sm tabular-nums opacity-80">{k ? countOf(data.kinds, k) : all}</span>
                </button>
              ))}
            </div>
            <span className="flex-1" />
            <a className={pill} data-brain-changes="" {...link(brainPath + "?view=history")}>
              {t("knows.changes")}
            </a>
          </div>
        )}
        {none ? (
          <Nothing hint={data.learns ? t("knows.emptyLearns") : <Learns />}>{t("knows.empty")}</Nothing>
        ) : (
          <>
            {found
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
            {!(found ?? groups).length && !listed.more && <Nothing>{t("knows.none")}</Nothing>}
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
