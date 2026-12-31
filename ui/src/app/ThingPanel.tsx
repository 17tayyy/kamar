import { ChevronRight, ExternalLink, FileQuestion, LoaderCircle, PencilLine, PlugZap, TriangleAlert } from "lucide-react";
import { useEffect, type ReactNode } from "react";
import { PageView } from "~/components/pages/PageView";
import { act } from "~/data/act";
import { again, api, useData } from "~/data/api";
import { dayOf, filterOf, historyAddress, releaseOf, type HistoryRow } from "~/data/history";
import type { Risk } from "~/data/work";
import { t, type Key } from "~/i18n";
import { useShortcuts } from "~/lib/keyboard";
import { cn } from "~/lib/utils";
import { link, navigate } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { ago, at as whenIs, shortRepo } from "~/work/format";
import { shelfSays } from "~/work/librarian";
import { librarianWords } from "~/work/notices";
import { isPlace, type Beside } from "./beside";
import { eventOf, hourOf } from "./HistoryRows";
import { Loading } from "./Loading";
import { aside, focus, headline, mainButton, plainButton, roomyText } from "./look";
import { leaveField, PanelTop, useFocusBack } from "./PanelTop";
import { box, H3, item, Point, prose } from "./WorkParts";

// ReleaseView is a release as GET /releases/{owner}/{name}/{tag} answers it.
interface ReleaseView {
  repo: string;
  name: string;
  at: string;
  previous?: string;
  pulls: { number: number; title: string; author: string; summary?: string; task?: string }[];
  commits?: { sha: string; subject: string; author: string }[];
  notes?: { headline: string; summary: string; groups?: { title: string; items: string[] }[]; risks?: (Risk & { pull?: number })[]; error?: string };
  writing: boolean;
}

// Unanswered is why the page beside did not come, and how to ask for it once more.
export interface Unanswered {
  why: string;
  retry: () => void;
}

interface Props {
  id: string;
  failed?: Unanswered;
  beside: Beside;
  address: string;
  phone: boolean;
  wide: boolean;
  setWide: (wide: boolean) => void;
}

// ThingPanel is what opens beside the history and is no work: a page, a release, or something that happened.
export function ThingPanel({ id, failed, beside: { page, known, at: place, list, address: to, closed, seen, split }, address, phone, wide, setWide }: Props) {
  const at = list.findIndex((p) => isPlace(p, id));
  const step = (by: number) => {
    const next = at < 0 ? undefined : list[at + by];
    if (next) navigate(to(next, false), true);
  };
  const close = () => navigate(closed);
  const [, kind, rest] = /^(\w+):(.*)$/.exec(id)!;
  const full = (wide || !!split) && !phone;
  // The whole of a page is the page alone, at its own address. One passed to from what had all the width keeps it.
  const widen = kind === "page" && !full ? () => navigate("/pages/" + rest) : setWide;
  useShortcuts([
    { keys: "j", run: () => step(1) },
    { keys: "k", run: () => step(-1) },
    { keys: "f", run: () => !phone && !split && widen(!wide) },
    { keys: "escape", run: close },
  ]);
  useEffect(() => {
    if (!full && !phone && known) document.querySelector(seen)?.scrollIntoView?.({ block: "nearest" });
  }, [id, full, phone, known, seen]);
  useFocusBack();
  const row = place?.row;
  return (
    <aside
      aria-label={(place?.title && unmarked(place.title)) || t(kind === "release" ? "history.changes" : "history.event")}
      className={cn("flex min-w-0 flex-col bg-app-bg text-app text-app-fg", aside(phone, full))}
      data-panel="work"
      data-split={(split && !phone) || undefined}
      data-wide={full || undefined}
      data-work={id}
      onKeyDown={leaveField}
    >
      <PanelTop
        actions={place?.actions?.() ?? []}
        at={at}
        close={close}
        n={list.length}
        page={page}
        phone={phone}
        setWide={widen}
        standing={place?.standing}
        split={split && !phone}
        step={step}
        where={place?.where ?? t("frame.history")}
        wide={wide}
      />
      {kind === "page" ? (
        <>
          {phone && (
            <a className={cn(plainButton, "mx-4 mb-2 shrink-0", focus)} data-whole="" {...link("/pages/" + rest)}>
              {t("history.whole")}
            </a>
          )}
          <PageView id={rest} key={rest} />
        </>
      ) : (
        <div className="min-h-0 flex-1 overflow-y-auto">
          <div className={cn("flex min-h-full min-w-0 flex-col px-5 pt-1.5 pb-7 phone:px-4", full && roomyText)}>
            {kind === "release" ? (
              <Release address={address} id={id} />
            ) : row ? (
              <Happened row={row} />
            ) : known ? (
              <Missing says={t("history.gone")} />
            ) : failed ? (
              <Missing retry={failed.retry} says={failed.why} />
            ) : (
              <Loading />
            )}
          </div>
        </div>
      )}
    </aside>
  );
}

const Title = ({ children }: { children: ReactNode }) => <h2 className={cn("mb-1.75", headline)}>{children}</h2>;
const Under = ({ children }: { children: ReactNode }) => <p className="mb-3 flex flex-wrap items-center gap-x-3.25 gap-y-1 text-app-mut text-app-sm">{children}</p>;

export function Missing({ says, retry }: { says: string; retry?: () => void }) {
  const Icon = retry ? PlugZap : FileQuestion;
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center text-app-mut" role="alert">
      <Icon className="size-5" />
      <p className="wrap-anywhere">{says}</p>
      {retry && (
        <button className={cn(plainButton, focus)} onClick={retry} type="button">
          {t("gate.retry")}
        </button>
      )}
    </div>
  );
}

function Release({ id, address }: { id: string; address: string }) {
  const { repo, name } = releaseOf(id);
  const path = `/releases/${repo}/${encodeURIComponent(name)}`;
  const { data: r, error, status } = useData<ReleaseView>(path);
  if (!r) return error ? <Missing retry={status === 404 ? undefined : () => again(path)} says={status === 404 ? t("history.releaseGone") : error} /> : <Loading />;
  const notes = r.notes && !r.notes.error ? r.notes : undefined;
  const write = () =>
    act(() => api("/releases/notes", { repo: r.repo, name: r.name, again: !!r.notes }), {
      change: (at, data) => (at === path ? { ...(data as ReleaseView), writing: true } : data),
    });
  return (
    <>
      <Title>{notes?.headline || t("history.release", { repo: shortRepo(r.repo), name: r.name })}</Title>
      <Under>
        <span>
          {shortRepo(r.repo)} {r.name}
        </span>
        <time dateTime={r.at} title={whenIs(r.at)}>
          {ago(r.at)}
        </time>
      </Under>
      {notes ? (
        <div data-notes="">
          <p className={prose}>{notes.summary}</p>
          {notes.groups?.map((g) => (
            <div key={g.title}>
              <H3>{g.title}</H3>
              <ul className="list-disc ps-4.5 text-app-fg2 leading-[1.55]">
                {g.items.map((x) => (
                  <li className="wrap-anywhere" key={x}>
                    {x}
                  </li>
                ))}
              </ul>
            </div>
          ))}
          {!!notes.risks?.length && (
            <>
              <H3>{t("history.watch")}</H3>
              {notes.risks.map((x) => (
                <Point color={x.level === "high" ? "text-app-red" : "text-app-amber"} icon={TriangleAlert} key={x.what}>
                  {x.what}
                  {!!x.pull && <span className="ml-1.5 text-app-mut text-app-sm tabular-nums">#{x.pull}</span>}
                </Point>
              ))}
            </>
          )}
        </div>
      ) : r.writing ? (
        <p className="flex items-center gap-2 text-app-mut" role="status">
          <LoaderCircle className="size-3.5 animate-spin motion-reduce:animate-none" />
          {t("history.writing")}
        </p>
      ) : (
        <div data-unwritten="">
          <p className="mb-2.5 wrap-anywhere text-app-fg2">{r.notes?.error ? t("history.writeFailed", { why: r.notes.error }) : t("history.writeHint")}</p>
          <button className={cn(mainButton, focus)} data-deed="write" onClick={() => void write()} type="button">
            <PencilLine />
            {t("history.write")}
          </button>
        </div>
      )}
      {r.pulls.length > 0 && (
        <>
          <H3 more={r.pulls.length}>{t("history.changes")}</H3>
          <div className={box}>
            {r.pulls.map((p) => (
              <a
                className={cn(item, "hover:bg-app-hov", !notes && p.summary && "items-start", focus, "focus-visible:-outline-offset-2")}
                data-release-pull={p.number}
                key={p.number}
                {...link(historyAddress(filterOf(address), { day: dayOf(address), work: p.task || `${r.repo}/${p.number}`, of: id }))}
              >
                <span className="min-w-0 flex-1">
                  <span className="block font-medium wrap-anywhere">{(p.title && unmarked(p.title)) || `#${p.number}`}</span>
                  {!notes && p.summary && <span className="mt-0.5 block wrap-anywhere text-app-mut text-app-sm">{p.summary}</span>}
                </span>
                <span className="shrink-0 pt-0.5 text-app-mut text-app-sm tabular-nums">#{p.number}</span>
                <ChevronRight className="mt-1 size-3.5 shrink-0 text-app-mut" />
              </a>
            ))}
          </div>
        </>
      )}
      {!!r.commits?.length && (
        <>
          <H3 more={r.commits.length}>{t("history.commits")}</H3>
          <ul className={box}>
            {r.commits.map((c) => (
              <li className={item} key={c.sha}>
                <span className="min-w-0 flex-1 wrap-anywhere">{unmarked(c.subject)}</span>
                <span className="shrink-0 text-app-mut text-app-sm">{c.author}</span>
              </li>
            ))}
          </ul>
        </>
      )}
    </>
  );
}

// Happened is what a guard did, or what was done as the brain was gone through.
function Happened({ row: r }: { row: HistoryRow }) {
  const { icon: Icon, color, title, sub } = eventOf(r);
  return (
    <div data-happened={r.type}>
      <Title>{title}</Title>
      <Under>
        <Icon className={cn("size-3.5", color)} />
        <time dateTime={r.at}>{hourOf(r.at)}</time>
        <span>{sub}</span>
      </Under>
      {r.type === "flaky" || r.type === "guard" ? (
        <>
          {r.detail && (
            <>
              <H3>{t("history.whatFailed")}</H3>
              <p className={cn(prose, "whitespace-pre-wrap")}>{r.detail}</p>
            </>
          )}
          <H3>{t("history.subject")}</H3>
          <p className={prose}>{[r.repo, r.title].filter(Boolean).join(" · ")}</p>
          {r.url && (
            <a className={cn(plainButton, "mt-4 w-max", focus)} href={r.url} rel="noopener noreferrer" target="_blank">
              <ExternalLink />
              {t("prs.github")}
            </a>
          )}
        </>
      ) : (
        <>
          <H3>{t("history.shelves")}</H3>
          <ul className="list-disc ps-4.5 text-app-fg2 leading-[1.55]">
            {(r.shelves ?? []).map((k) => (
              <li className="wrap-anywhere" key={k.shelf}>
                {shelfSays(k, librarianWords)}
              </li>
            ))}
          </ul>
          {r.held && <p className="mt-3 text-app-mut">{t("librarian.held" as Key, { why: r.held })}</p>}
        </>
      )}
    </div>
  );
}
