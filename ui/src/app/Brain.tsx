import { ArrowDownWideNarrow, Bot, Check, ChevronDown, ChevronRight, Maximize, Plus, Search, User, Waypoints } from "lucide-react";
import { closeMenu, openMenu } from "~/components/work/ContextMenu";
import { useDeferredValue, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { often } from "~/data/api";
import {
  askOf,
  brainAddress,
  cardAsked,
  countOf,
  isVault,
  kindOf,
  kinds,
  lists,
  listsOf,
  nameOf,
  noteIn,
  openOver,
  vaultAsks,
  type BrainAsk,
  type BrainCard,
  type BrainPage as BrainData,
  type BrainRow,
  type BrainVault,
  type By,
  type NoteFail,
} from "~/data/brainPage";
import type { FrameData } from "~/data/frame";
import { useKept } from "~/data/kept";
import { locale, t, tn } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link, navigate, query, useAddress, useQuery } from "~/router";
import { useMedium, usePhone } from "~/work/phone";
import { BrainGraph } from "./BrainGraph";
import { foldFolder, graphOver, kindLook, loadMore, rowAddress, showGraph, unfoldArchived, useFolders, useGraphOver, useRows, useTaken, type Folder } from "./brainView";
import { Past } from "./Past";
import { useHold } from "./historyView";
import { settingsLink } from "./settingsNav";
import { focus, iconButton, plainButton, rise, smallButton, touchButton } from "./look";
import { note } from "./noting";
import { Older } from "./Older";
import { ProjectMark } from "./ProjectMark";

export const box = "overflow-hidden rounded-app-card border border-app-line bg-app-card shadow-app";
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
function Words({ q = "" }: { q?: string }) {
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
  return (
    <div
      className="flex h-8 min-w-0 flex-1 items-center gap-2 rounded-app-row border border-app-line bg-app-card px-2.5 focus-within:border-app-mut phone:h-app-touch"
      role="search"
    >
      <Search aria-hidden="true" className="size-3.5 shrink-0 text-app-mut" />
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
    </div>
  );
}

const kindsSay = (of: BrainCard["kinds"]) =>
  kinds
    .filter((k) => countOf(of, k))
    .map((k) => `${t(`knows.${k}`)}: ${countOf(of, k)}`)
    .join("\n");

// The order the types have over the graph.
const inGraph = ["how", "pitfall", "decision", "preference"] as const satisfies (typeof kinds)[number][];

// Kinds turns on and off the notes of each type, in the folders and in the graph. With all of them off they are all back.
// Over the graph each has its name, and over the folders, where there is no graph, how many it has.
function Kinds({ ask, of, named }: { ask: BrainAsk; of: BrainCard["kinds"]; named?: boolean }) {
  const on = ask.only ?? [...kinds];
  const turn = (k: (typeof kinds)[number]) => go({ ...ask, only: kinds.filter((x) => (x === k ? !on.includes(x) : on.includes(x))) });
  return (
    <div aria-label={t("knows.filters")} className={cn("flex gap-1", named && "w-fit flex-wrap")} role="group">
      {(named ? inGraph : kinds).map((k) => {
        const { icon: Icon, color } = kindLook[k];
        const says = `${t(`knows.${k}`)}: ${countOf(of, k)}`;
        return (
          <button
            aria-label={says}
            aria-pressed={on.includes(k)}
            className={cn(
              "flex h-6.5 min-w-0 cursor-pointer items-center justify-center gap-1.25 rounded-app-badge border border-app-line bg-app-card font-medium text-app-fg2 text-app-xs tabular-nums hover:bg-app-hov phone:h-app-touch phone:text-app-sm",
              named ? "px-2 aria-[pressed=false]:*:opacity-42" : "flex-1 aria-[pressed=false]:border-transparent aria-[pressed=false]:opacity-42",
              focus,
            )}
            data-brain-kind={k}
            key={k}
            onClick={() => turn(k)}
            title={says}
            type="button"
          >
            <Icon aria-hidden="true" className={cn("size-3.5 shrink-0", color)} />
            <span>{named ? t(`knows.${k}`) : countOf(of, k)}</span>
          </button>
        );
      })}
    </div>
  );
}

interface Named {
  path: string;
  title: string;
  short?: string;
  kind: BrainRow["kind"];
  used?: number;
}

const rowLook = cn(
  "flex w-full min-w-0 items-center gap-2 rounded-app-row px-2 text-app-fg2 hover:bg-app-hov aria-[current=true]:bg-app-sel aria-[current=true]:text-app-fg",
  focus,
  "focus-visible:-outline-offset-2",
);

// Item is a note by its short name, whose sentence is read over it. More goes at its end, and why, under it.
function Item({ note: r, more, why, inside }: { note: Named; more?: ReactNode; why?: ReactNode; inside?: boolean }) {
  const address = useAddress();
  const open = noteIn(address) === r.path;
  const kind = kindOf(r.kind);
  const { icon: Icon, color } = kindLook[kind];
  return (
    <a
      aria-current={open || undefined}
      className={cn(rowLook, inside && "ps-7", why ? "items-start py-1.25" : "h-app-row phone:h-app-touch")}
      data-kind={kind}
      data-row={r.path}
      title={r.used ? `${r.title}\n${tn("knows.usedBy", r.used)}` : r.title}
      {...link(rowAddress(r, address))}
    >
      <Icon aria-hidden="true" className={cn("size-3.5 shrink-0", why ? "mt-0.5" : "", color)} />
      <span className="sr-only">{t(`knows.${kind}`)}</span>
      <span className="min-w-0 flex-1">
        <span className="block truncate phone:text-app-touch" data-title="">
          {nameOf(r)}
        </span>
        {why}
      </span>
      {more && <span className="flex shrink-0 items-center gap-2">{more}</span>}
    </a>
  );
}

// Row is a note in what a search or a list gives, with whose it is and why it is there.
function Row({ row: r, frame, data }: { row: BrainRow; frame: FrameData; data?: BrainData }) {
  const why = r.unused && data && (
    <span className="block wrap-anywhere text-app-mut text-app-sm" data-unused={r.unused}>
      {whyUnused(r, data)}
    </span>
  );
  const used = r.used ? tn("knows.usedBy", r.used) : "";
  return (
    <Item
      more={
        <>
          {!r.helped && r.used > 0 && (
            <span className="flex items-center gap-1 text-app-mut text-app-xs tabular-nums" data-used={r.used} title={used}>
              <Bot aria-hidden="true" className="size-3" />
              <span aria-hidden="true">{r.used}</span>
              <span className="sr-only">{used}</span>
            </span>
          )}
          <Whose frame={frame} of={r} />
        </>
      }
      note={r}
      why={
        r.helped ? (
          <span className="block text-app-mut text-app-sm" data-helped={r.helped}>
            {t("knows.said.why", { said: t("knows.said.helped"), why: tn("knows.helped", r.helped) })}
          </span>
        ) : (
          why
        )
      }
    />
  );
}

// inFolder is how many notes of a folder are drawn at first, and with each more.
const inFolder = 100;

function FolderRows({ folder: f }: { folder: Folder }) {
  const [n, setN] = useState(inFolder);
  return (
    <>
      {f.notes.slice(0, n).map((x) => (
        <Item inside key={x.path} note={x} />
      ))}
      {f.notes.length > n && <Older asks={false} bringing="" load={() => setN(n + inFolder)} n={n} />}
    </>
  );
}

// Folders are the notes by whose they are: the user's own, those of each project and the others, folded until the user
// unfolds them on this device.
function Folders({ folders, frame }: { folders: Folder[]; frame: FrameData }) {
  return (
    <div data-folders="">
      {folders.map((f) => (
        <section data-folder={f.key} key={f.key}>
          <button
            aria-expanded={f.open}
            className={cn(
              "flex h-app-row w-full min-w-0 cursor-pointer items-center gap-2 rounded-app-row px-2 text-start font-medium hover:bg-app-hov phone:h-app-touch phone:text-app-touch",
              focus,
              "focus-visible:-outline-offset-2",
            )}
            onClick={() => foldFolder(f.key, !f.open)}
            title={[f.card.about?.join(", "), kindsSay(f.card.kinds)].filter(Boolean).join("\n")}
            type="button"
          >
            <ChevronRight
              aria-hidden="true"
              className={cn("size-3 shrink-0 text-app-mut transition-transform duration-280 ease-app motion-reduce:transition-none", f.open && "rotate-90")}
            />
            <Whose frame={frame} named of={f.card} />
            <span className="min-w-0 flex-1 truncate">{placeName(f.card)}</span>
            <span className="shrink-0 font-normal text-app-mut text-app-xs tabular-nums">{f.notes.length}</span>
          </button>
          {f.open && (
            <div className={rise}>
              <FolderRows folder={f} />
            </div>
          )}
        </section>
      ))}
    </div>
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
    <div className="pr-2 pb-2 pl-7.5 text-app-mut text-app-sm" data-fails={f.how}>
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
      <h2 className={cn(heading, "mt-2 mb-0.5 px-2")}>
        {t(`knows.by.${by}`)}
        <span className="font-normal text-app-mut tabular-nums">{data.notes}</span>
      </h2>
      <p className="mb-2 px-2 text-app-mut text-app-sm" data-counted={data.since ?? ""}>
        {[t(`knows.by.${by}.hint`), data.since ? t("knows.by.since", { day: longDay.format(new Date(data.since + "T00:00:00Z")) }) : t("knows.by.sinceNone")].join(" ")}
      </p>
      {rows.length > 0 ? (
        <div>
          {rows.map((r) => (
            <div key={r.path}>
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

type Looks = By | "changes";

// LookedAt is the button beside the search that puts a list in the place of the folders: the most useful notes, those not
// used, those that fail or what has changed.
function LookedAt({ ask }: { ask: BrainAsk }) {
  const now: Looks | undefined = ask.view === "changes" ? "changes" : ask.by;
  const name = (x?: Looks) => t(x === "changes" ? "knows.changes" : x ? `knows.by.${x}` : "knows.by.recent");
  const pick = (x?: Looks) => {
    // The words search the notes, and not what has changed.
    if (x === "changes") go({ only: ask.only, about: ask.about, view: "changes" });
    else go({ ...ask, view: undefined, by: x });
  };
  const choices = () =>
    [undefined, ...lists, "changes" as const].map((x) => (
      <button
        aria-checked={x === now}
        className="whitespace-nowrap"
        data-by-choice={x ?? "recent"}
        key={x ?? "recent"}
        onClick={() => {
          closeMenu();
          pick(x);
        }}
        role="menuitemradio"
        type="button"
      >
        <Check aria-hidden="true" className={cn(x !== now && "invisible")} size={14} /> {name(x)}
      </button>
    ));
  return (
    <button
      aria-haspopup="menu"
      aria-label={t("knows.by", { by: name(now) })}
      className={cn(iconButton, "size-8 border border-app-line phone:size-app-touch", now && "bg-app-sel text-app-fg", focus)}
      data-brain-by={now ?? "recent"}
      onClick={(e) => openMenu(e.currentTarget, choices)}
      title={name(now)}
      type="button"
    >
      <ArrowDownWideNarrow aria-hidden="true" />
    </button>
  );
}

// Where chooses whose notes a list has, all of them or those of a folder, and takes off the folder an address asks for.
function Where({ ask, cards }: { ask: BrainAsk; cards: BrainCard[] }) {
  const now = cards.find((c) => cardAsked(c) === ask.about);
  const choices = () =>
    [undefined, ...cards].map((c) => {
      const about = c && cardAsked(c);
      return (
        <button
          aria-checked={about === ask.about}
          data-about-choice={about ?? "all"}
          key={about ?? "all"}
          onClick={() => {
            closeMenu();
            go({ ...ask, about });
          }}
          role="menuitemradio"
          type="button"
        >
          <Check aria-hidden="true" className={cn(about !== ask.about && "invisible")} size={14} /> {c ? placeName(c) : t("knows.about.all")}
        </button>
      );
    });
  return (
    <button aria-haspopup="menu" className={cn(smallButton, "w-fit", focus)} data-about={ask.about ?? "all"} onClick={(e) => openMenu(e.currentTarget, choices)} type="button">
      <span className="min-w-0 truncate">{now ? placeName(now) : t("knows.about.all")}</span>
      <ChevronDown aria-hidden="true" />
    </button>
  );
}

const Rows = ({ rows, frame }: { rows: BrainRow[]; frame: FrameData }) => (
  <div>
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

// BrainTop is the button to teach it something, at the right of the title, with a note open the one that goes back to the
// whole graph, and where there is no room for the graph, the one that opens it.
export function BrainTop() {
  const phone = usePhone();
  const medium = useMedium();
  const over = useGraphOver();
  const address = useAddress();
  const taken = useTaken();
  const hides = askOf(address).view !== "health" && (phone || (medium && (taken || !!query("work"))));
  return (
    <span className="ms-auto flex shrink-0 items-center gap-1">
      {!phone && !!query("work") && askOf(address).view !== "health" && (
        <button
          className={cn(plainButton, "h-7 shrink-0 border-transparent bg-transparent px-2.5 text-app", focus)}
          data-graph-all=""
          onClick={() => navigate(brainAddress(askOf(address)))}
          type="button"
        >
          <Maximize aria-hidden="true" />
          {t("knows.graph.all")}
        </button>
      )}
      {hides && (
        <button
          aria-label={t(over ? "knows.graph.hide" : "knows.graph.show")}
          aria-pressed={over}
          className={cn(phone ? touchButton : iconButton, "aria-pressed:bg-app-sel aria-pressed:text-app-fg", focus)}
          data-graph-button=""
          onClick={() => showGraph(!over)}
          title={t(over ? "knows.graph.hide" : "knows.graph.show")}
          type="button"
        >
          <Waypoints />
        </button>
      )}
      <button
        aria-label={t("knows.teach")}
        className={cn(plainButton, "relative h-7 shrink-0 px-2.5 text-app after:absolute after:-inset-1 phone:h-9! phone:px-2.5", focus)}
        data-teach=""
        onClick={() => note("teach")}
        type="button"
      >
        <Plus className="phone:hidden" />
        {t(phone ? "knows.teach.short" : "knows.teach")}
      </button>
    </span>
  );
}

// BrainPage is what kamar knows, to go through as a vault: its folders, or what takes their place, and its graph, with
// the note that is open between them.
export function BrainPage({ data, frame }: { data: BrainData | BrainVault; frame: FrameData }) {
  const project = useStored(projectKey);
  const phone = usePhone();
  const medium = useMedium();
  const address = useAddress();
  const work = useQuery("work");
  const over = useGraphOver();
  const taken = useTaken();
  const ask = askOf(address);
  const vaultPath = vaultAsks(project);
  const all = useKept<BrainVault>(vaultPath, often).data;
  const vault = all ?? (isVault(data) ? data : undefined);
  const page = isVault(data) ? undefined : data;
  const listed = useRows(page, address, project);
  const { found, archived } = listed;
  const scroller = useRef<HTMLDivElement>(null);
  const scrolled = useHold(scroller, listed.past ?? found ?? [], listed.of);
  // A folder is of the whole brain: with a project in the bar there is only its own.
  const stray = !!project && !!ask.about;
  useEffect(() => {
    if (stray) go({ ...askOf(location.search), about: undefined });
  }, [stray]);
  // Beside a note there is no room for both: what is opened is what is seen.
  useEffect(() => {
    if (!phone && graphOver()) showGraph(false);
  }, [work, taken, phone]);
  useEffect(() => () => showGraph(false), []);
  const folders = useFolders(vault, ask);
  const list = listsOf(ask);
  const says = page ?? vault;
  const none = vault ? !vault.notes && !ask.q : !!page && !page.cards.length && !ask.q;
  const [own] = project && says ? says.cards : [];
  const names = useMemo(() => new Map(vault?.items.map((x) => [x.path, x])), [vault]);
  const matches = useDeferredValue(list && !listed.past ? (page?.matches ?? found?.map((r) => r.path)) : undefined);
  const beside = (!!work || taken) && !phone;
  const hidden = phone ? !over : medium && beside && !over;
  return (
    <>
      <div className={cn("flex min-h-0 min-w-0 flex-col text-app", phone ? "flex-1" : "w-72 shrink-0 border-app-line border-e", rise)} data-vault-side="">
        <div className="flex shrink-0 flex-col gap-2 px-2.5 pt-2.5 pb-2 phone:px-4 phone:pt-1">
          <div className="flex items-center gap-1.5">
            <Words q={ask.q} />
            <LookedAt ask={ask} />
          </div>
          {/* The graph has them. Where it is not seen, they are here on a phone, and elsewhere once one is off. */}
          {hidden && !none && says && (phone || ask.only) && <Kinds ask={ask} of={says.kinds} />}
          {!project && (list || !!ask.about) && !!(vault ?? says)?.cards.length && <Where ask={ask} cards={(vault ?? says)!.cards} />}
          {!!own?.about?.length && (
            <p className="flex items-center gap-2 px-1 text-app-mut text-app-sm" data-own="">
              <Whose frame={frame} of={own} />
              <span className="min-w-0 truncate">{own.about.join(", ")}</span>
            </p>
          )}
        </div>
        <div
          // relative: what only a screen reader reads is out of the flow, and would make the frame around scroll too.
          className="@container relative min-h-0 flex-1 overflow-y-auto px-1.5 pb-4 [overflow-anchor:none] phone:px-2"
          data-brain=""
          onScroll={scrolled}
          ref={scroller}
        >
          {none && !listed.past ? (
            <Nothing hint={says?.learns ? t("knows.emptyLearns") : <Learns />}>{t("knows.empty")}</Nothing>
          ) : !list ? (
            <Folders folders={folders} frame={frame} />
          ) : (
            page && (
              <div className={rise} data-list-of={listed.past ? "changes" : (page.by ?? "words")} key={listed.of ? listed.of.split("&")[0] : undefined}>
                {listed.past ? (
                  <Past days={listed.past} frame={frame} names={names} today={page.today}>
                    {!listed.past.length && !listed.more && <Nothing>{t("knows.past.none")}</Nothing>}
                    {listed.more && <Older asks={false} bringing={listed.bringing} load={() => loadMore(page, address, project)} n={listed.past.flatMap((d) => d.rows).length} />}
                  </Past>
                ) : (
                  <>
                    {page.by ? (
                      <Listed by={page.by} data={page} frame={frame} rows={found ?? []} />
                    ) : (
                      !!found?.length && (
                        <div data-found="">
                          <Rows frame={frame} rows={found} />
                        </div>
                      )
                    )}
                    {!page.by && !found?.length && !listed.more && <Nothing>{t("knows.none")}</Nothing>}
                    {listed.more && <Older asks={false} bringing={listed.bringing} load={() => loadMore(page, address, project)} n={found?.length ?? 0} />}
                    {!!archived?.notes && !listed.more && (
                      <section data-archived="">
                        <button
                          aria-expanded={archived.unfolded}
                          className={cn(
                            "mt-3 mb-1 flex h-app-row w-full cursor-pointer items-center gap-1.5 rounded-app-row px-2 font-semibold hover:bg-app-hov phone:h-app-touch phone:text-app-touch",
                            focus,
                          )}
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
                            {archived.more && <Older asks={false} bringing={archived.bringing} load={() => loadMore(page, address, project, true)} n={archived.rows.length} />}
                          </>
                        )}
                      </section>
                    )}
                  </>
                )}
              </div>
            )
          )}
        </div>
        <div className="flex shrink-0 flex-col gap-0.5 border-app-line border-t px-3.5 py-2 text-app-sm phone:px-4">
          {!!says?.notes && <Counts data={says} />}
          <a
            className={cn("w-fit text-app-mut hover:text-app-fg phone:flex phone:min-h-app-touch phone:items-center", focus)}
            data-brain-health=""
            {...link(brainAddress({ view: "health" }))}
          >
            {t("knows.how.link")}
          </a>
        </div>
      </div>
      <div
        className={cn(
          "min-h-0 min-w-0 bg-app-bg",
          rise,
          phone || (medium && beside) ? "absolute inset-y-0 end-0 z-10" : "relative order-1",
          phone ? "start-0" : medium && beside ? "start-72" : beside ? "w-[36%] min-w-80 max-w-135 shrink-0 border-app-line border-s" : "flex-1",
          hidden && "hidden",
        )}
        data-graph-side={hidden ? "hidden" : beside ? "beside" : "whole"}
      >
        {vault && !none && !hidden && (
          <BrainGraph
            about={ask.about}
            found={matches}
            only={ask.only}
            open={noteIn(address)}
            openNote={(path) => {
              if (!phone) showGraph(false);
              navigate(rowAddress({ path }, address));
            }}
            vault={vault}
          >
            <Kinds ask={ask} named of={(says ?? vault).kinds} />
          </BrainGraph>
        )}
      </div>
    </>
  );
}

function Counts({ data }: { data: Pick<BrainData, "notes" | "used" | "since"> }) {
  const since = data.since ? t("knows.since", { day: longDay.format(new Date(data.since + "T00:00:00Z")) }) : t("knows.sinceNone");
  return (
    <span className="text-app-mut tabular-nums" data-brain-count="" title={since}>
      {tn("knows.notes", data.notes)} · {tn("knows.used", data.used)}
    </span>
  );
}
