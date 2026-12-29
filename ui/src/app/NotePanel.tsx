import { ChevronRight, File, FileQuestion, GitPullRequest, LaptopMinimal, LoaderCircle, Pencil, PlugZap, Trash2, Undo2, User } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Markdown } from "~/components/work/Markdown";
import { again, load, useData } from "~/data/api";
import {
  brainAddress,
  headOf,
  isNote,
  kindOf,
  nameOf,
  noteAsks,
  noteRef,
  noteWork,
  openOver,
  renamed,
  isChange,
  type NoteGone,
  type NoteTask,
  type NoteWhole,
} from "~/data/brainPage";
import { moveDraft, setDraft, useDraft } from "~/data/drafts";
import type { FrameData } from "~/data/frame";
import { pullWork } from "~/data/whole";
import { locale, t, tn } from "~/i18n";
import { useShortcuts } from "~/lib/keyboard";
import { cn } from "~/lib/utils";
import { link, navigate } from "~/router";
import { ago, shortRepo } from "~/work/format";
import { day, findingText, linked } from "~/work/notes";
import type { Beside } from "./beside";
import { placeName, Whose } from "./Brain";
import { kindLook, noteActions, noteHere, placeAt } from "./brainView";
import { Loading } from "./Loading";
import { aside, focus, headline, mainButton, plainButton, roomyText, splitFoot } from "./look";
import { Changes } from "./NoteChanges";
import { backTo, correctNote, fixKey, forgetNote, recoverNote, rewriteAgain, teachInstead, undoCorrection } from "./noteSaid";
import { leaveField, PanelTop, useFocusBack } from "./PanelTop";
import { whoDid } from "./Past";
import { StateIcon, taskStanding } from "./StateIcon";
import { box, field, H3, item, Point, Unread } from "./WorkParts";

interface Props {
  id: string;
  beside: Beside;
  address: string;
  frame: FrameData;
  phone: boolean;
  wide: boolean;
  setWide: (wide: boolean) => void;
}

// NotePanel is a note of the brain, open beside any page: drawn whole from one answer.
export function NotePanel({ id, beside: { page, known, at: place, list, total, address: to, closed, seen, split }, address, frame, phone, wide, setWide }: Props) {
  // asks says whether the user opened or closed the field of each note, which is open too while it has something written.
  const [asks, setAsks] = useState<Record<string, boolean | undefined>>({});
  // held is the note whose field the user went to. One open by itself, for what was left in it, takes no key from them.
  const [held, setHeld] = useState("");
  useEffect(() => setHeld((was) => (was && noteWork(was) === id ? was : "")), [id]);
  // A note asked for by its name or by a path it had is the same one once the address has the path it has now.
  const [moved, setMoved] = useState({ to: "", ref: "" });
  const ref = moved.to === id ? moved.ref : noteRef(id);
  const { data, error, status } = useData<NoteWhole | NoteGone>(noteAsks(ref));
  const path = data && !data.gone ? data.path : undefined;
  useEffect(() => {
    if (!path || noteWork(path) === id) return;
    // What was written of it goes with it.
    const old = noteRef(id);
    moveDraft(fixKey(old), fixKey(path));
    setAsks((all) => ({ ...all, [path]: all[old] ?? all[path] }));
    setHeld((was) => (was === old ? path : was));
    setMoved({ to: noteWork(path), ref });
    navigate(renamed(address, path), true);
  }, [path, id, ref, address]);

  const draft = fixKey(path ?? noteRef(id));
  const written = useDraft(draft);
  const [failed, setFailed] = useState({ path: "", why: "" });
  const asking = !!path && (asks[path] ?? !!written);
  const ask = (open: boolean) => path && setAsks((all) => ({ ...all, [path]: open }));
  const goToField = (path: string) => {
    setAsks((all) => ({ ...all, [path]: true }));
    setHeld(path);
  };
  const back = useDraft(backTo);
  useEffect(() => {
    if (!path || (back !== path && back !== noteRef(id))) return;
    setDraft(backTo, "");
    goToField(path);
  }, [back, path, id]);
  const shown = useRef<string>(undefined);
  useEffect(() => {
    shown.current = path;
    return () => void (shown.current = undefined);
  }, [path]);
  const correct = async () => {
    if (!data || data.gone || !written.trim()) return;
    ask(false);
    setFailed({ path: "", why: "" });
    const isOpen = () => shown.current === data.path;
    const why = await correctNote(data, written, isOpen);
    if (!why) return;
    setFailed({ path: data.path, why });
    if (isOpen()) goToField(data.path);
    else setAsks((all) => ({ ...all, [data.path]: undefined }));
  };
  const forget = () => {
    if (!data || data.gone) return;
    forgetNote(data);
    close();
  };

  const at = placeAt(list, id, address);
  const foot = cn(
    "flex shrink-0 gap-2 border-app-line border-t px-5 py-2.75 phone:px-4 phone:pt-2.5 phone:pb-[calc(12px+env(safe-area-inset-bottom))]",
    (wide || split) && !phone && cn("justify-end [&>*]:min-w-30 [&>*]:flex-none", splitFoot),
  );
  const step = (by: number) => {
    const next = at < 0 ? undefined : list[at + by];
    if (next) navigate(to(next, false), true);
  };
  const close = () => navigate(closed);
  const full = (wide || !!split) && !phone;
  useShortcuts([
    { keys: "j", run: () => step(1) },
    { keys: "k", run: () => step(-1) },
    { keys: "f", run: () => !phone && !split && setWide(!wide) },
    { keys: "escape", run: close },
  ]);
  useEffect(() => {
    if (!full && !phone && known) document.querySelector(seen)?.scrollIntoView?.({ block: "nearest" });
  }, [id, full, phone, known, seen]);
  useFocusBack();
  // Those beside it come behind it, so that passing to them shows no wait.
  const near = [list[at - 1], list[at + 1]].map((p) => (p && at >= 0 && isNote(p.id) ? noteAsks(noteRef(p.id)) : "")).join(" ");
  const drawn = !!data;
  useEffect(() => {
    if (drawn) for (const path of near.split(" ").filter(Boolean)) void load(path);
  }, [drawn, near]);
  return (
    <aside
      aria-label={data ? headOf(data).name : (place?.title ?? t("knows.note"))}
      className={cn("flex min-w-0 flex-col bg-app-bg text-app text-app-fg", aside(phone, full))}
      data-panel="work"
      data-split={(split && !phone) || undefined}
      data-wide={full || undefined}
      data-work={id}
      onKeyDown={leaveField}
    >
      <PanelTop
        actions={path ? noteActions(path) : []}
        at={at}
        close={close}
        n={total ?? list.length}
        page={page}
        phone={phone}
        setWide={setWide}
        split={split && !phone}
        step={step}
        where={t("knows.note")}
        wide={wide}
      />
      <div className="min-h-0 flex-1 overflow-y-auto" key={id}>
        <div
          className={cn(
            "relative flex min-h-full min-w-0 flex-col px-5 pt-1.5 pb-7 phone:px-4 [[data-vault]_&]:mx-auto [[data-vault]_&]:max-w-198 [[data-vault]_&]:px-7",
            full && roomyText,
          )}
        >
          {data?.gone ? (
            <Gone address={address} frame={frame} note={data} teach={() => teachInstead(data, draft)} written={written} />
          ) : data ? (
            <Note
              address={address}
              fix={
                asking && (
                  <Fix
                    failed={failed.path === path ? failed.why : ""}
                    held={held === path}
                    leave={() => setHeld("")}
                    send={() => void correct()}
                    text={written}
                    write={(text) => {
                      ask(true);
                      setDraft(fixKey(data.path), text);
                    }}
                  />
                )
              }
              frame={frame}
              note={data}
            />
          ) : error ? (
            <Missing name={noteRef(id)} never={status === 404} path={noteAsks(ref)} why={error} />
          ) : (
            <Loading />
          )}
        </div>
      </div>
      {data?.gone && !!data.recovers && (
        <footer className={foot}>
          <Recover address={address} key={data.recovers} note={data} />
        </footer>
      )}
      {path && (
        <footer className={foot} data-note-foot="">
          {asking ? (
            <>
              <button className={cn(mainButton, "flex-1", focus)} data-fix-send="" disabled={!written.trim()} onClick={() => void correct()} type="button">
                {t("knows.fix.send")}
              </button>
              <button className={cn(plainButton, focus)} onClick={() => ask(false)} type="button">
                {t("common.cancel")}
              </button>
            </>
          ) : (
            <>
              <button className={cn(plainButton, "flex-1", focus)} data-fix="" onClick={() => goToField(path)} type="button">
                <Pencil aria-hidden="true" />
                {t("knows.fix")}
              </button>
              <button className={cn(plainButton, "flex-1", focus)} data-forget="" onClick={forget} type="button">
                <Trash2 aria-hidden="true" />
                {t("knows.forget")}
              </button>
            </>
          )}
        </footer>
      )}
    </aside>
  );
}

function Missing({ never, name, path, why }: { never: boolean; name: string; path: string; why: string }) {
  const Icon = never ? FileQuestion : PlugZap;
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center text-app-mut" role="alert">
      <Icon className="size-5" />
      <p>{never ? t("knows.never") : <Unread why={why} />}</p>
      {never ? (
        <a
          className={cn(plainButton, focus)}
          data-find=""
          {...link(isChange(name) ? brainAddress({ view: "changes" }) : brainAddress({ q: name.replace(/^.*\/|\.md$/g, "").replaceAll("-", " ") }))}
        >
          {t(isChange(name) ? "knows.changes" : "knows.neverFind")}
        </a>
      ) : (
        <button className={cn(plainButton, focus)} onClick={() => again(path)} type="button">
          {t("gate.retry")}
        </button>
      )}
    </div>
  );
}

// Head is the name a note goes by, as in the folders and in the graph, and its sentence whole under it, as the text.
function Head({ of }: { of: NoteWhole | NoteGone }) {
  const { name, sentence } = headOf(of);
  return (
    <>
      <h2 className={cn("mb-1.75", headline)}>{name}</h2>
      {sentence && (
        <p className="mb-2 text-app-fg2 wrap-anywhere has-[+.bg-app-soft]:mb-3.5" data-sentence="">
          {sentence}
        </p>
      )}
    </>
  );
}

interface FixProps {
  text: string;
  write: (text: string) => void;
  send: () => void;
  failed: string;
  held: boolean;
  leave: () => void;
}

// Fix is the field where the user says what is wrong with a note. It has the focus when they went to it.
function Fix({ text, write, send, failed, held, leave }: FixProps) {
  const box = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    if (!held) return;
    box.current?.focus();
    box.current?.scrollIntoView?.({ block: "nearest" });
  }, [held]);
  return (
    <div data-fixing="">
      <H3>{t("knows.fix.asks")}</H3>
      <textarea
        aria-label={t("knows.fix.asks")}
        className={field}
        onBlur={leave}
        onChange={(e) => write(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) send();
        }}
        placeholder={t("knows.fix.hint")}
        ref={box}
        rows={4}
        value={text}
      />
      {failed && (
        <p className="mt-2 text-app-red wrap-anywhere" role="alert">
          {failed}
        </p>
      )}
    </div>
  );
}

const longDay = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", timeZone: "UTC" });
const longDayOf = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });

// on is a day as the page writes it in a sentence, with its year when it is another.
function on(day: string) {
  const at = new Date(day + "T00:00:00Z");
  return (at.getUTCFullYear() === new Date().getFullYear() ? longDay : longDayOf).format(at);
}

const quiet = cn("shrink-0 cursor-pointer font-medium text-app-fg2 underline decoration-app-line2 underline-offset-3 hover:text-app-fg phone:min-h-app-touch", focus);

// Said is what the user said of a note: over its text of always until an agent wrote it again, with how that goes, and then
// a line that unfolds it. Of a note they taught, whose text it is, only how putting it in order goes.
function Said({ note: n }: { note: NoteWhole }) {
  const [open, setOpen] = useState(false);
  const w = n.words;
  if (!w || (w.taught && w.state === "done")) return null;
  const undo = !w.taught && (
    <button className={quiet} data-undo-fix="" onClick={() => void undoCorrection(n)} type="button">
      {t("knows.fix.undo")}
    </button>
  );
  const said = <p className="whitespace-pre-wrap text-app-fg wrap-anywhere">{w.said}</p>;
  if (w.state === "done")
    return (
      <div className="-mt-1 mb-3.5" data-said="done">
        <button
          aria-expanded={open}
          className={cn("flex cursor-pointer items-center gap-1.5 text-app-mut text-app-sm hover:text-app-fg phone:min-h-app-touch", focus)}
          onClick={() => setOpen(!open)}
          type="button"
        >
          <Pencil aria-hidden="true" className="size-3 shrink-0" />
          {t("knows.fix.when", { day: on(w.day) })}
          <ChevronRight aria-hidden="true" className={cn("size-3.5 shrink-0", open && "rotate-90")} />
        </button>
        {open && (
          <div className="mt-1.5 rounded-app-card bg-app-soft px-3 py-2.5">
            {said}
            <p className="mt-1.5 flex text-app-sm">{undo}</p>
          </div>
        )}
      </div>
    );
  const how = w.taught && w.state !== "undone" ? t(`knows.order.${w.state}`) : t(`knows.fix.${w.state}`);
  return (
    <div className="mb-3.5 rounded-app-card bg-app-soft px-3 py-2.5" data-said={w.state}>
      {!w.taught && (
        <>
          <p className="mb-0.5 font-medium text-app-mut text-app-sm">{t("knows.fix.said")}</p>
          {said}
        </>
      )}
      <div className={cn("flex flex-wrap items-center gap-x-3 gap-y-1 text-app-mut text-app-sm", !w.taught && "mt-2 phone:mt-0 phone:-mb-2.5")}>
        <span className="flex min-w-0 items-center gap-1.5" role="status">
          {w.state === "rewriting" && <LoaderCircle aria-hidden="true" className="size-3.5 shrink-0 animate-spin motion-reduce:animate-none" />}
          {how}
        </span>
        {(w.state === "failed" || w.state === "undone") && (
          <button className={quiet} data-rewrite="" onClick={() => void rewriteAgain(n)} type="button">
            {t("knows.fix.again")}
          </button>
        )}
        {undo}
      </div>
    </div>
  );
}

function Recover({ note, address }: { note: NoteGone; address: string }) {
  const [going, setGoing] = useState(false);
  return (
    <button
      className={cn(mainButton, "flex-1", focus)}
      data-recover=""
      disabled={going}
      onClick={async () => {
        setGoing(true);
        await recoverNote(note, address);
        setGoing(false);
      }}
      type="button"
    >
      <Undo2 aria-hidden="true" />
      {t("knows.recover")}
    </button>
  );
}

function Gone({ note: n, address, frame, written, teach }: { note: NoteGone; address: string; frame: FrameData; written: string; teach: () => void }) {
  return (
    <div data-gone="">
      <p className="mb-2 flex items-center gap-1.5 text-app-mut text-app-sm">
        <Whose frame={frame} named of={n} />
        {placeName(n)}
      </p>
      <Head of={n} />
      {written.trim() && (
        <div className="mb-3.5 rounded-app-card bg-app-soft px-3 py-2.5" data-gone-written="" role="status">
          <p className="font-medium">{t("knows.fix.gone")}</p>
          <p className="text-app-mut text-app-sm">{t("knows.fix.goneYours")}</p>
          <p className="mt-2 whitespace-pre-wrap wrap-anywhere">{written}</p>
          <button className={cn(plainButton, "mt-2.5", focus)} data-teach-instead="" onClick={teach} type="button">
            {t("knows.fix.teach")}
          </button>
        </div>
      )}
      <div className="mb-3.5 rounded-app-card bg-app-soft px-3 py-2.5">
        <p className="font-medium">{t("knows.gone")}</p>
        <p className="mt-0.5 text-app-mut text-app-sm">
          {[
            t(n.changes[0]?.is === "forgotten" ? "knows.forgottenWhen" : "knows.goneWhen", { when: ago(n.at) }),
            n.changes[0]?.who ? whoDid({ ...n.changes[0], by: n.changes[0].who }) : n.by,
          ]
            .filter(Boolean)
            .join(" · ")}
        </p>
      </div>
      {n.body && (
        <div data-body="">
          <Markdown className="text-[length:inherit] text-app-fg2 [&_strong]:text-app-fg" text={linked(n.body, (name) => noteHere(name, address))} />
        </div>
      )}
      <Changes address={address} changes={n.changes} gone />
    </div>
  );
}

function Note({ note: n, address, frame, fix }: { note: NoteWhole; address: string; frame: FrameData; fix: ReactNode }) {
  const kind = kindOf(n.kind);
  const { icon: Icon, color } = kindLook[kind];
  const reads = Object.values(n.reads).reduce((sum, x) => sum + x, 0);
  return (
    <>
      <p className="mb-2 flex flex-wrap items-center gap-x-3.25 gap-y-1 text-app-mut text-app-sm">
        <span className="flex items-center gap-1.5" data-whose="">
          <Whose frame={frame} named of={n} />
          {placeName(n)}
        </span>
        <span className="flex items-center gap-1.5" data-note-kind={kind}>
          <Icon aria-hidden="true" className={cn("size-3.5", color)} />
          {t(`knows.${kind}`)}
        </span>
        {n.archived && <span>{t("knows.isArchived")}</span>}
      </p>
      <Head of={n} />
      <Said key={n.words?.at} note={n} />
      <div data-body="">
        <Markdown className="text-[length:inherit] text-app-fg2 [&_strong]:text-app-fg" text={linked(n.body, (name) => noteHere(name, address))} />
      </div>
      <Around address={address} has={(how) => how !== "related"} note={n} title={t("knows.linked")} />
      {fix}
      {!!n.given.files?.length && (
        <div data-files="">
          <H3>{t("knows.files")}</H3>
          <ul className="flex flex-wrap gap-1.5">
            {n.given.files.map((f) => (
              <li className="flex min-w-0 items-center gap-1.25 rounded-app-badge bg-app-soft px-1.75 py-0.75 font-mono text-app-xs" key={f}>
                <File aria-hidden="true" className="size-3 shrink-0 text-app-mut" />
                <span className="min-w-0 wrap-anywhere">{f}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
      <Origin address={address} note={n} />
      <Tasks address={address} note={n} />
      {reads > 0 && (
        <p className="mt-2.5 text-app-mut text-app-sm" data-reads="">
          {tn("knows.reads", reads)}
        </p>
      )}
      <Changes address={address} changes={n.changes} />
      <More address={address} note={n} />
    </>
  );
}

const pressed = cn(item, "hover:bg-app-hov", focus, "focus-visible:-outline-offset-2");

function Origin({ note: { origin: o }, address }: { note: NoteWhole; address: string }) {
  const number = o?.pull?.split("#")[1] ?? "";
  const says = !o
    ? t("knows.from.none")
    : o.from === "task"
      ? t(o.gone ? "knows.from.taskGone" : "knows.from.task")
      : o.from === "pull"
        ? t(o.by ? `knows.from.pull.${o.by}` : "knows.from.pull", { n: number })
        : o.from === "user"
          ? t("knows.from.user")
          : t("knows.from.computer", { machine: o.machine ?? "" });
  const opens = o?.from === "task" && !o.gone ? o.task : o?.from === "pull" ? pullWork(o.pull!) : undefined;
  const when = o?.day && day(o.day + "T12:00:00");
  const icon =
    o?.from === "pull" ? (
      <GitPullRequest aria-hidden="true" className="size-3.5 shrink-0 text-app-mut" />
    ) : o?.from === "computer" ? (
      <LaptopMinimal aria-hidden="true" className="size-3.5 shrink-0 text-app-mut" />
    ) : o?.from === "user" ? (
      <User aria-hidden="true" className="size-3.5 shrink-0 text-app-mut" />
    ) : (
      o?.state && <StateIcon standing={taskStanding({ state: o.state })} />
    );
  const inside = (
    <>
      {icon}
      <span className="min-w-0 flex-1">
        <span className="block wrap-anywhere">{o?.title ? says : <span className={cn(!o && "text-app-mut")}>{says}</span>}</span>
        {o?.title && <span className="block truncate text-app-mut text-app-sm">{o.title}</span>}
      </span>
      {when && <span className="shrink-0 text-app-mut text-app-sm">{when}</span>}
      {opens && <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-app-mut" />}
    </>
  );
  return (
    <div data-origin={o?.from ?? "none"}>
      <H3>{t("knows.from")}</H3>
      <div className={box}>
        {opens ? (
          <a className={pressed} {...link(openOver(opens, address))}>
            {inside}
          </a>
        ) : (
          <div className={item}>{inside}</div>
        )}
      </div>
    </div>
  );
}

const firstTasks = 5;

// taskSays is what a piece of work said of the note, and what its reviewer had to say again.
function taskSays(x: NoteTask): string {
  const why = (said: string, because?: string) => (because ? t("knows.said.why", { said, why: because }) : said);
  return [x.running && t("knows.task.running"), x.said && why(t(`knows.said.${x.said}`), x.why), x.repeated && why(t("knows.said.repeated"), x.repeated_why)]
    .filter(Boolean)
    .join(" · ");
}

function Tasks({ note: n, address }: { note: NoteWhole; address: string }) {
  const [all, setAll] = useState(false);
  return (
    <div data-tasks="">
      <H3 more={n.used || undefined}>{t("knows.tasks")}</H3>
      {!n.tasks.length && <p className="text-app-mut">{t("knows.tasks.none")}</p>}
      {n.tasks.length > 0 && (
        <div className={box}>
          {(all ? n.tasks : n.tasks.slice(0, firstTasks)).map((x) => {
            const says = taskSays(x);
            const inside = (
              <>
                {x.state && <StateIcon standing={taskStanding({ state: x.state })} />}
                <span className="min-w-0 flex-1">
                  <span className={cn("block wrap-anywhere", x.gone && "text-app-mut")}>{x.title || t("knows.task.gone")}</span>
                  {says && <span className="block wrap-anywhere text-app-mut text-app-sm">{says}</span>}
                </span>
                {x.at && !x.running && <span className="shrink-0 text-app-mut text-app-sm">{ago(x.at)}</span>}
              </>
            );
            return x.gone ? (
              <div className={item} data-note-task={x.task} key={x.task}>
                {inside}
              </div>
            ) : (
              <a className={pressed} data-note-task={x.task} key={x.task} {...link(openOver(x.task, address))}>
                {inside}
              </a>
            );
          })}
        </div>
      )}
      {!all && n.tasks.length > firstTasks && (
        <button
          className={cn("mt-2 cursor-pointer text-app-mut text-app-sm hover:text-app-fg phone:min-h-app-touch", focus)}
          data-tasks-more=""
          onClick={() => setAll(true)}
          type="button"
        >
          {t("knows.tasks.more")}
        </button>
      )}
    </div>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-app-mut">{label}</dt>
      <dd className="min-w-0 wrap-anywhere">{children}</dd>
    </>
  );
}

function givenTo({ given: g }: NoteWhole): string {
  if (g.sessions) return t("knows.given.sessions");
  if (g.to !== "repos") return t(g.to === "all" ? "knows.given.all" : "knows.given.nobody");
  return (g.repos ?? []).map((r) => t(r.start ? "knows.given.start" : "knows.given.files", { repo: shortRepo(r.repo) })).join(" · ");
}

// Around are the notes beside one, by how they are: those tied to it, whichever of the two links to the other, or those that
// only look like it.
function Around({ note: n, title, has, address }: { note: NoteWhole; title: string; has: (how: NoteWhole["around"][number]["how"]) => boolean; address: string }) {
  const all = n.around.filter((x) => has(x.how));
  if (!all.length) return null;
  return (
    <div data-linked={all.length}>
      <H3 more={all.length}>{title}</H3>
      <div className={box}>
        {all.map((x) => {
          const { icon: Icon, color } = kindLook[kindOf(x.kind)];
          return (
            <a className={pressed} data-around={x.path} key={x.path} title={x.title} {...link(noteHere(x.path, address))}>
              <Icon aria-hidden="true" className={cn("size-3.5 shrink-0", color)} />
              <span className="min-w-0 flex-1">
                <span className={cn("block wrap-anywhere", x.archived && "text-app-mut")}>{nameOf(x)}</span>
                <span className="block text-app-mut text-app-sm">
                  {t(`knows.around.${x.how}`)}
                  {x.archived && ` · ${t("knows.isArchived")}`}
                </span>
              </span>
            </a>
          );
        })}
      </div>
    </div>
  );
}

// How a note reached the user's sessions that read it.
const readVias = ["prompt", "file", "search", "index", "other"] as const;

function More({ note: n, address }: { note: NoteWhole; address: string }) {
  const [open, setOpen] = useState(false);
  const [raw, setRaw] = useState(false);
  const said = (["helped", "unused", "confused", "repeated"] as const)
    .filter((k) => n.said[k])
    .map((k) => `${t(`knows.said.${k}`)}: ${n.said[k]}`)
    .join(" · ");
  const reads = readVias
    .filter((v) => n.reads[v])
    .map((v) => `${t(`metrics.notes.via.${v}`)}: ${n.reads[v]}`)
    .join(" · ");
  return (
    <div className="mt-5.5" data-more="">
      <button
        aria-expanded={open}
        className={cn("flex cursor-pointer items-center gap-1.5 font-semibold text-app-sm phone:min-h-app-touch phone:text-app-touch", focus)}
        onClick={() => setOpen(!open)}
        type="button"
      >
        <ChevronRight aria-hidden="true" className={cn("size-3.5 text-app-mut", open && "rotate-90")} />
        {t("knows.more")}
      </button>
      {open && (
        <>
          <dl className="mt-2 grid grid-cols-[max-content_1fr] gap-x-5 gap-y-1.5 text-app-sm">
            <Fact label={t("knows.f.file")}>{n.path}</Fact>
            <Fact label={t("knows.f.name")}>{n.name}</Fact>
            {n.type && <Fact label={t("knows.f.type")}>{n.type}</Fact>}
            {n.description && <Fact label={t("knows.f.description")}>{n.description}</Fact>}
            {!!n.tags?.length && <Fact label={t("knows.f.tags")}>{n.tags.join(", ")}</Fact>}
            {!!n.sources?.length && <Fact label={t("knows.f.sources")}>{n.sources.join(", ")}</Fact>}
            <Fact label={t("knows.f.given")}>{givenTo(n)}</Fact>
            {said && <Fact label={t("knows.f.said")}>{said}</Fact>}
            {reads && <Fact label={t("knows.f.reads")}>{reads}</Fact>}
            {n.verified && <Fact label={t("knows.f.verified")}>{day(n.verified)}</Fact>}
            {n.checked && <Fact label={t("knows.f.checked")}>{ago(n.checked)}</Fact>}
            {n.error && <Fact label={t("knows.f.error")}>{n.error}</Fact>}
          </dl>
          {!!n.findings?.length && (
            <>
              <H3>{t("knows.f.findings")}</H3>
              {n.findings.map((f) => (
                <Point icon={FileQuestion} key={f.ref + f.message}>
                  {[f.ref, findingText(f.message)].filter(Boolean).join(": ")}
                </Point>
              ))}
            </>
          )}
          <Around address={address} has={(how) => how === "related"} note={n} title={t("knows.f.around")} />
          <button aria-pressed={raw} className={cn(plainButton, "mt-4", focus)} data-markdown="" onClick={() => setRaw(!raw)} type="button">
            {t(raw ? "knows.text" : "knows.markdown")}
          </button>
          {raw && <pre className="mt-3 rounded-app-card bg-app-soft p-3 font-mono text-app-xs leading-5 wrap-anywhere whitespace-pre-wrap">{n.content}</pre>}
        </>
      )}
    </div>
  );
}
