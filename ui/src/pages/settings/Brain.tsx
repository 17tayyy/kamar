import { BookOpen, ChevronRight, CircleCheck, FileText, Puzzle, RefreshCw, Search, Undo2 } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";
import { Chip, type Tone } from "~/components/work/Chip";
import { Failure, Hint, inputClass } from "~/components/work/Form";
import { Markdown } from "~/components/work/Markdown";
import { Box, Row, Section } from "~/components/work/SetField";
import { Skeleton } from "~/components/work/Skeleton";
import { act } from "~/data/act";
import { api, changed, seldom, useData } from "~/data/api";
import type { BrainChange, BrainNote, BrainSkill, BrainWeek, ChangeView, DiffLine, Librarian, Library, NoteView, Upkeep } from "~/data/brain";
import type { LibrarianRun, Settings } from "~/data/work";
import { t, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, navigate, query, useAddress } from "~/router";
import { at as clockAt, ago } from "~/work/format";
import { applied, runSays, shelfSays } from "~/work/librarian";
import { librarianWords } from "~/work/notices";
import { brainPath, changePath, day, findingText, kindName, linked, notePath, shelfName, uses } from "~/work/notes";
import { anchor } from "~/work/options";
import { keep, NumberOpt, SwitchOpt, TextOpt } from "./fields";
import { Advanced } from "./Opt";

const views = ["", "history", "health", "notes"] as const;
type View = (typeof views)[number];

// Brain is what kamar's agents know and keep by themselves: what it does and its settings, what changed in it, with a
// way back, how it stands, and a search to read a note. Nothing in it waits for the user.
export function Brain({ s }: { s: Settings }) {
  useAddress();
  const asked = query("view") as View;
  const view = views.includes(asked) ? asked : "";
  const change = view === "history" && query("change");
  const note = view === "notes" && query("note");
  return (
    <>
      <nav aria-label={t("nav.memory")} className="mb-6 flex gap-4 overflow-x-auto overflow-y-hidden border-b [scrollbar-width:none]">
        {views.map((v) => (
          <a
            aria-current={v === view ? "page" : undefined}
            className="-mb-px whitespace-nowrap border-transparent border-b-2 py-2 text-muted-foreground text-sm outline-none hover:text-foreground focus-visible:text-foreground focus-visible:underline aria-[current=page]:border-foreground aria-[current=page]:font-medium aria-[current=page]:text-foreground max-md:py-3"
            key={v}
            {...link(brainPath + (v ? "?view=" + v : ""))}
          >
            {t(`brain.view.${v || "how"}`)}
          </a>
        ))}
      </nav>
      {view === "" && <How s={s} />}
      {view === "history" && (change ? <Change key={change} seq={change} /> : <History />)}
      {view === "health" && <Health s={s} />}
      {view === "notes" && (note ? <Note key={note} path={note} /> : <Notes />)}
    </>
  );
}

const steps: { key: string; title: Key; desc: Key }[] = [
  { key: "learn", title: "settings.brainLearn", desc: "brain.learnDesc" },
  { key: "review_notes", title: "settings.brainKeep", desc: "brain.keepDesc" },
  { key: "brain.on", title: "settings.brainCheck", desc: "brain.checkDesc" },
  { key: "librarian.on", title: "settings.brainLibrarian", desc: "brain.librarianDesc" },
  { key: "prompt_notes.on", title: "settings.brainPrompt", desc: "settings.brainPromptDesc" },
];

// How says first what each switch is for, since they read alike.
function How({ s }: { s: Settings }) {
  const { brain, librarian: lib, prompt_notes: notes, note_use: use } = s;
  const putBrain = (next: Partial<typeof brain>) => keep({ brain: { ...brain, ...next } });
  const putLib = (next: Partial<typeof lib>) => keep({ librarian: { ...lib, ...next } });
  const putNotes = (next: Partial<typeof notes>) => keep({ prompt_notes: { ...notes, ...next } });
  const putUse = (next: Partial<typeof use>) => keep({ note_use: { ...use, ...next } });
  return (
    <>
      <Section desc={t("brain.desc")} title={t("settings.brainHow")}>
        <ol className="list-decimal space-y-1.5 rounded-xl bg-muted/60 py-3.5 ps-9 pe-4 text-sm marker:text-muted-foreground">
          {steps.map((x) => (
            <li key={x.key}>
              <a className="font-medium underline decoration-foreground/24 underline-offset-3 hover:decoration-foreground" {...link(brainPath + "#" + anchor(x.key))}>
                {t(x.title)}
              </a>
              <span className="text-muted-foreground"> · {t(x.desc)}</span>
            </li>
          ))}
        </ol>
      </Section>
      <Section title={t("settings.brainFromTasks")}>
        <Box>
          <SwitchOpt k="learn" on={s.learn} set={(learn) => keep({ learn })} />
          <NumberOpt disabled={!s.learn} hi={10} k="learn_notes" lo={1} now={s.learn_notes} set={(learn_notes) => keep({ learn_notes })} />
          <SwitchOpt disabled={!s.learn} k="review_notes" on={s.review_notes} set={(review_notes) => keep({ review_notes })} />
        </Box>
      </Section>
      <Section title={t("settings.brainKeeping")}>
        <Box>
          <SwitchOpt k="brain.on" on={brain.on} set={(on) => putBrain({ on })} />
          <NumberOpt disabled={!brain.on} hi={50} k="brain.fixes_per_day" lo={1} now={brain.fixes_per_day} set={(fixes_per_day) => putBrain({ fixes_per_day })} />
          <SwitchOpt k="librarian.on" on={lib.on} set={(on) => putLib({ on })} />
          <TextOpt disabled={!lib.on} k="librarian.at" now={lib.at} ok={(v) => /^\d\d:\d\d$/.test(v)} set={(at) => putLib({ at })} type="time" />
        </Box>
      </Section>
      <Section title={t("settings.brainSessions")}>
        <Box>
          <SwitchOpt k="prompt_notes.on" on={notes.on} set={(on) => putNotes({ on })} />
          <NumberOpt disabled={!notes.on} hi={10} k="prompt_notes.max" lo={1} now={notes.max} set={(max) => putNotes({ max })} />
        </Box>
        <Advanced n={12}>
          <NumberOpt hi={24} k="brain.index_kb" lo={2} now={brain.index_kb} set={(index_kb) => putBrain({ index_kb })} />
          <NumberOpt hi={100} k="brain.most_read" lo={1} now={brain.most_read} set={(most_read) => putBrain({ most_read })} />
          <NumberOpt hi={200} k="librarian.notes_per_day" lo={1} now={lib.notes_per_day} set={(notes_per_day) => putLib({ notes_per_day })} />
          <NumberOpt hi={104} k="librarian.idle_weeks" lo={2} now={lib.idle_weeks} set={(idle_weeks) => putLib({ idle_weeks })} />
          <NumberOpt hi={50} k="prompt_notes.min_score" lo={2} now={notes.min_score} set={(min_score) => putNotes({ min_score })} step={0.5} whole={false} />
          <NumberOpt hi={100} k="prompt_notes.best_share" lo={10} now={Math.round(notes.best_share * 100)} set={(n) => putNotes({ best_share: n / 100 })} step={5} />
          <SwitchOpt k="note_use.search_off" on={use.search_off} set={(search_off) => putUse({ search_off })} />
          <NumberOpt
            disabled={use.search_off}
            hi={50}
            k="note_use.search_weight"
            lo={1}
            now={Math.round(use.search_weight * 100)}
            set={(n) => putUse({ search_weight: n / 100 })}
          />
          <NumberOpt hi={52} k="note_use.unused_weeks" lo={1} now={use.unused_weeks} set={(unused_weeks) => putUse({ unused_weeks })} />
          <NumberOpt hi={500} k="note_use.repeat_score" lo={10} now={use.repeat_score} set={(repeat_score) => putUse({ repeat_score })} step={5} />
          <NumberOpt hi={104} k="note_use.half_life_weeks" lo={1} now={use.half_life_weeks} set={(half_life_weeks) => putUse({ half_life_weeks })} />
          <NumberOpt hi={100} k="note_use.ignored_after" lo={1} now={use.ignored_after} set={(ignored_after) => putUse({ ignored_after })} />
        </Advanced>
      </Section>
    </>
  );
}

const actionTone: Record<string, Tone> = { created: "green", deleted: "red", undone: "gray", restored: "blue", verified: "green" };

function Action({ action }: { action: string }) {
  const key = ("wong.action." + action) as Key;
  const said = t(key);
  return <Chip tone={actionTone[action] ?? "blue"}>{said === key ? action : said}</Chip>;
}

function Delta({ c }: { c: BrainChange }) {
  return (
    <>
      {!!c.plus && <span className="font-normal text-success-foreground text-xs tabular-nums">+{c.plus}</span>}
      {!!c.minus && <span className="font-normal text-destructive-foreground text-xs tabular-nums">−{c.minus}</span>}
    </>
  );
}

function ChangeRow({ c, end }: { c: BrainChange; end?: ReactNode }) {
  return (
    <Row
      end={end}
      icon={<FileText />}
      sub={[c.shelf && shelfName(c.shelf), c.machine, ago(c.at), c.also ? t("wong.alsoFiles", { n: c.also }) : ""].filter(Boolean).join(" · ")}
      title={
        <>
          <a className="min-w-0 truncate outline-none hover:underline focus-visible:underline" {...link(changePath(c.seq))}>
            {c.name}
          </a>
          <Action action={c.action} />
          <Delta c={c} />
        </>
      }
    />
  );
}

// undo takes a change back. What it leaves is a change too, so that the list has it, and this one is no longer the
// latest of its note.
function undo(c: BrainChange): Promise<boolean> {
  return act(() => api(`/wong/changes/${c.seq}/undo`, {}), {
    says: t("wong.undone"),
    sub: c.name,
    change: (path, data) => {
      if (path.split("?")[0] !== "/wong/changes") return data;
      const list = data as { changes: BrainChange[] };
      return { ...list, changes: list.changes.map((x) => (x.seq === c.seq ? { ...x, latest: false } : x)) };
    },
  });
}

// History is every change to the brain, the newest first, signed by the computer that made it, each with its way back.
function History() {
  const [before, setBefore] = useState<number[]>([]);
  return (
    <Section desc={t("brain.historyDesc")} title={t("wong.history")}>
      <Box>
        {[0, ...before].map((b, i) => (
          <HistoryPart before={b} key={b} last={i === before.length} onOlder={(seq) => setBefore([...before, seq])} />
        ))}
      </Box>
    </Section>
  );
}

function HistoryPart({ before, last, onOlder }: { before: number; last: boolean; onOlder: (seq: number) => void }) {
  const { data, error } = useData<{ changes: BrainChange[]; older?: number }>("/wong/changes" + (before ? "?before=" + before : ""), before ? seldom : undefined);
  return (
    <>
      {error && !data && <Failure>{t("common.error", { why: error })}</Failure>}
      {!data && !error && <Skeleton rows={6} />}
      {data?.changes?.map((c) => (
        <ChangeRow
          c={c}
          end={
            // Undoing a new note deletes it, which its page says first; an older version is brought back from there too.
            c.latest && c.action !== "created" ? (
              <Button aria-label={t("brain.undoOf", { name: c.name })} onClick={() => undo(c)} variant="ghost-muted">
                <Undo2 /> <span className="max-sm:hidden">{t("wong.undo")}</span>
              </Button>
            ) : (
              <Button aria-label={t("brain.seeOf", { name: c.name })} render={<a {...link(changePath(c.seq))} />} size="icon-sm" variant="ghost-muted">
                <ChevronRight />
              </Button>
            )
          }
          key={c.seq}
        />
      ))}
      {data && !before && !data.changes?.length && <p className="px-4 py-6 text-center text-muted-foreground text-sm">{t("wong.noChanges")}</p>}
      {last && data?.older && (
        <div className="p-2 text-center">
          <Button onClick={() => onOlder(data.older!)} variant="ghost-muted">
            {t("wong.older")}
          </Button>
        </div>
      )}
    </>
  );
}

// Diff is a file's change line by line, the lines far from any change folded.
function Diff({ lines }: { lines: DiffLine[] }) {
  const [open, setOpen] = useState<Set<number>>(new Set());
  const near = lines.map((_, i) => lines.slice(Math.max(0, i - 3), i + 4).some((l) => l.op !== "same"));
  const all = !near.includes(true);
  const rows: ReactNode[] = [];
  for (let i = 0; i < lines.length; i++) {
    if (!near[i] && !all && !open.has(i)) {
      const start = i;
      while (i + 1 < lines.length && !near[i + 1]) i++;
      const end = i;
      rows.push(
        <button
          className="block w-full cursor-pointer bg-muted/60 px-3 py-1 text-start text-muted-foreground hover:text-foreground"
          key={"fold" + start}
          onClick={() => setOpen(new Set([...open, ...Array.from({ length: end - start + 1 }, (_, k) => start + k)]))}
          type="button"
        >
          ⋯ {t("wong.sameLines", { n: end - start + 1 })}
        </button>,
      );
      continue;
    }
    const l = lines[i];
    rows.push(
      <div
        className={cn("flex gap-2 px-3", l.op === "added" && "bg-success/10 text-success-foreground", l.op === "removed" && "bg-destructive/8 text-destructive-foreground")}
        key={i}
      >
        <span aria-label={l.op === "same" ? undefined : t(`brain.line.${l.op}`)} className="w-2 shrink-0 select-none">
          {l.op === "added" ? "+" : l.op === "removed" ? "−" : ""}
        </span>
        <span className="wrap-anywhere min-w-0 whitespace-pre-wrap">{l.text || " "}</span>
      </div>,
    );
  }
  return <div className="overflow-hidden rounded-b-xl py-1.5 font-mono text-xs leading-5">{rows}</div>;
}

const isNote = (path: string) => /\.md$/.test(path) && !/MEMORY\.md$/.test(path);

// Change is one change: what it did to each file, and the way to undo it or to bring back the version it left.
function Change({ seq }: { seq: string }) {
  const { data, error } = useData<ChangeView>("/wong/changes/" + encodeURIComponent(seq));
  const [busy, setBusy] = useState(false);
  if (!data) return error ? <Failure>{t("common.error", { why: error })}</Failure> : <Skeleton rows={8} />;
  const c = data.change;
  const created = c.action === "created";
  async function back(what: "undo" | "restore") {
    setBusy(true);
    const took = what === "undo" ? await undo(c) : await act(() => api(`/wong/changes/${c.seq}/restore`, { base: data!.base || "" }), { says: t("memory.restored"), sub: c.name });
    setBusy(false);
    if (took) navigate(brainPath + "?view=history");
  }
  return (
    <article>
      <a className="mb-3 inline-block text-muted-foreground text-xs hover:text-foreground" {...link(brainPath + "?view=history")}>
        ← {t("wong.history")}
      </a>
      <header className="mb-5 flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="wrap-anywhere font-medium text-base">{c.name}</h2>
          <p className="mt-1 flex flex-wrap items-center gap-2 text-muted-foreground text-xs">
            <Action action={c.action} /> {t("wong.byOn", { who: c.machine })} {ago(c.at)} <Delta c={c} />
          </p>
        </div>
        <div className="flex flex-wrap gap-1.5">
          {!c.deleted && isNote(c.path) && (
            <Button render={<a {...link(notePath(c.path))} />} variant="ghost-muted">
              {t("wong.open")}
            </Button>
          )}
          {c.latest ? (
            <Button disabled={busy} onClick={() => back("undo")} variant={created ? "destructive-outline" : "default"}>
              <Undo2 /> {created ? t("wong.deleteNote") : t("wong.undoChange")}
            </Button>
          ) : (
            !c.deleted && (
              <Button disabled={busy} onClick={() => back("restore")}>
                <Undo2 /> {t("wong.restoreVersion")}
              </Button>
            )
          )}
        </div>
      </header>
      {((c.latest && created) || !c.latest) && (
        <p className="mb-4 rounded-lg bg-muted px-3 py-2 text-muted-foreground text-xs leading-normal" role="note">
          {c.latest ? t("wong.undoCreated") : c.deleted ? t("wong.deletedVersion") : t("wong.laterExists")}
        </p>
      )}
      {data.files.map((f) => (
        <section aria-label={f.path} className="mb-4 rounded-xl border bg-card" key={f.path}>
          <h3 className="wrap-anywhere border-b px-3 py-2 font-mono text-muted-foreground text-xs">{f.from ? f.from + " → " + f.path : f.path}</h3>
          <Diff lines={f.lines || []} />
        </section>
      ))}
    </article>
  );
}

function Figure({ n, children }: { n: string | number; children: ReactNode }) {
  return (
    <div className="min-w-0 px-4 py-3.5">
      <div className="font-semibold text-xl tabular-nums">{n}</div>
      <div className="text-muted-foreground text-xs leading-normal">{children}</div>
    </div>
  );
}

// Health is how the brain stands: how many of its notes agree with what they cite, what kamar put right this week, and
// what the librarian did. kamar sees to the rest by itself, so nothing here is a list of work.
function Health({ s }: { s: Settings }) {
  const { data: lib, error } = useData<Library>("/wong/library", seldom);
  const { data: up } = useData<Upkeep>("/brain/upkeep", seldom);
  const { data: week } = useData<BrainWeek>("/wong/week", seldom);
  const [checking, setChecking] = useState(false);
  const notes = lib?.notes?.filter((n) => !n.archived) || [];
  // Sound are the notes the check went through and found nothing in; with none checked yet there is nothing to say.
  const sound = notes.filter((n) => n.status === "verified").length;
  const checked = notes.some((n) => n.status);
  async function check() {
    setChecking(true);
    try {
      await api("/brain/check", {});
      changed();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setChecking(false);
    }
  }
  return (
    <>
      <Section
        action={
          <Button disabled={checking} onClick={check} variant="outline">
            <RefreshCw className={cn(checking && "animate-spin motion-reduce:animate-none")} /> {checking ? t("upkeep.checking") : t("upkeep.check")}
          </Button>
        }
        desc={up?.off ? t("brain.healthOff") : t("brain.healthDesc")}
        title={t("brain.view.health")}
      >
        {error && !lib && <Failure>{t("common.error", { why: error })}</Failure>}
        {lib && (
          <div className="grid grid-cols-3 divide-x rounded-xl border bg-card max-sm:grid-cols-1 max-sm:divide-x-0 max-sm:divide-y">
            <Figure n={checked ? Math.floor((sound / notes.length) * 100) + " %" : "–"}>{t("brain.sound")}</Figure>
            <Figure n={notes.length}>{t("brain.notes")}</Figure>
            <Figure n={week?.fixed?.length ?? "…"}>{t("brain.fixedWeek")}</Figure>
          </div>
        )}
        <p className="mt-2.5 text-muted-foreground text-xs">{up?.at ? t("upkeep.checked", { when: ago(up.at) }) : up ? t("upkeep.never") : ""}</p>
      </Section>
      {!!week?.fixed?.length && (
        <Section desc={t("brain.fixedDesc", { since: day(week.since) })} title={t("wong.fixed")}>
          <Box>
            {week.fixed.map((f) => (
              <a className="block outline-none hover:bg-accent/50 focus-visible:bg-accent" key={f.path + f.ref} {...link(notePath(f.path))}>
                <Row icon={<CircleCheck />} sub={`${findingText(f.message)} · ${f.ref} · ${ago(f.at)}`} title={f.name} />
              </a>
            ))}
          </Box>
        </Section>
      )}
      <LibrarianRuns weeks={s.librarian.idle_weeks} />
      <Skills />
    </>
  );
}

function undoRun(r: LibrarianRun) {
  act(() => api("/brain/librarian/undo", { at: r.at }), {
    says: t("librarian.undoneToast"),
    change: (path, data) => {
      if (path !== "/brain/librarian") return data;
      const l = data as Librarian;
      return { ...l, runs: l.runs.map((x) => (x.at === r.at ? { ...x, undone: new Date().toISOString() } : x)) };
    },
  });
}

// LibrarianRuns is what the librarian does each day, a way to have it do it now, and what it wrote in its latest runs,
// with a way to undo each.
function LibrarianRuns({ weeks }: { weeks: number }) {
  const { data: l } = useData<Librarian>("/brain/librarian");
  const [starting, setStarting] = useState(false);
  if (!l) return null;
  const working = starting || l.working;
  async function run() {
    setStarting(true);
    await act(() => api("/brain/librarian", {}), { says: t("librarian.started") });
    setStarting(false);
  }
  return (
    <Section
      action={
        <Button disabled={working} onClick={run} variant="outline">
          <BookOpen /> {working ? t("librarian.running") : t("librarian.run")}
        </Button>
      }
      desc={l.on ? t("brain.librarianLead", { weeks }) : t("librarian.off")}
      title={t("librarian.section")}
    >
      <Box>
        {!l.runs?.length && <p className="px-4 py-3 text-muted-foreground text-sm">{t("librarian.never")}</p>}
        {l.runs?.slice(0, 7).map((r) => (
          <Row
            end={
              applied(r) &&
              !r.undone && (
                <Button onClick={() => undoRun(r)} variant="ghost-muted">
                  <Undo2 /> {t("librarian.undo")}
                </Button>
              )
            }
            icon={<BookOpen />}
            key={r.at}
            sub={[
              clockAt(r.at),
              r.by === "hand" && t("librarian.byHand"),
              ...r.shelves.map((k) => shelfSays(k, librarianWords)),
              r.held && t("librarian.held", { why: r.held }),
              r.undone && t("librarian.undone"),
            ]
              .filter(Boolean)
              .join(" · ")}
            title={runSays(r, librarianWords).title}
          />
        ))}
      </Box>
      {l.on && l.next && !working && <p className="mt-2.5 text-muted-foreground text-xs">{t("librarian.next", { when: ago(l.next) })}</p>}
    </Section>
  );
}

function skillSource(s: string) {
  if (s === "copied into the brain") return t("wong.copiedIn");
  const m = /^copied from (.+)$/.exec(s);
  return m ? t("wong.copiedFrom", { from: m[1] }) : s;
}

// Skills are the ones the computers have, by where they come from; a copy the brain keeps opens under its row.
function Skills() {
  const { data } = useData<BrainSkill[]>("/wong/skills", seldom);
  const [open, setOpen] = useState<string>();
  const { data: text } = useData<{ content: string }>(open ? "/wong/skill?path=" + encodeURIComponent(open) : null, seldom);
  if (!data?.length) return null;
  return (
    <Section desc={t("wong.skillsDesc")} title={t("wong.skills")}>
      <Box>
        {data.map((k) => (
          <Row
            end={
              k.path && (
                <Button aria-expanded={open === k.path} onClick={() => setOpen(open === k.path ? undefined : k.path)} variant="ghost-muted">
                  {open === k.path ? t("common.close") : t("brain.read")}
                </Button>
              )
            }
            icon={<Puzzle />}
            key={k.name + k.source}
            sub={[k.description, skillSource(k.source)].filter(Boolean).join(" · ")}
            title={k.name}
          >
            {!!k.path &&
              open === k.path &&
              (text ? <Markdown className="mt-3 rounded-lg bg-muted/60 p-3" text={text.content.replace(/^---\n[\s\S]*?\n---\n/, "")} /> : <Skeleton rows={3} />)}
          </Row>
        ))}
      </Box>
    </Section>
  );
}

function NoteRow({ n }: { n: Pick<BrainNote, "path" | "name" | "description" | "shelf" | "kind"> }) {
  return (
    <a className="block outline-none hover:bg-accent/50 focus-visible:bg-accent" {...link(notePath(n.path))}>
      <Row
        icon={<FileText />}
        sub={<span className="line-clamp-2">{n.description}</span>}
        title={
          <>
            <span className="min-w-0 truncate">{n.name}</span>
            <span className="font-normal text-muted-foreground text-xs">{[shelfName(n.shelf), n.kind && kindName(n.kind)].filter(Boolean).join(" · ")}</span>
          </>
        }
      />
    </a>
  );
}

const firstNotes = 30;

// Notes is the search that finds a note to read; without words, the latest written.
function Notes() {
  const find = query("find");
  const [q, setQ] = useState("");
  const [asked, setAsked] = useState("");
  useEffect(() => {
    const timer = window.setTimeout(() => setAsked(q.trim()), 200);
    return () => window.clearTimeout(timer);
  }, [q]);
  const { data: lib, error } = useData<Library>("/wong/library", seldom);
  const { data: found, error: failed } = useData<BrainNote[]>(asked ? "/memory/notes?q=" + encodeURIComponent(asked) : null, seldom);

  // A link of a note to another names it without its path.
  useEffect(() => {
    if (!find || !lib) return;
    const hit = lib.notes.find((n) => n.name === find || n.path.endsWith("/" + find + ".md"));
    if (hit) navigate(notePath(hit.path), true);
    else setQ(find);
  }, [find, !!lib]);

  const latest = [...(lib?.notes || [])].filter((n) => !n.archived).sort((a, b) => Date.parse(b.written) - Date.parse(a.written));
  const list = asked ? found : lib && latest;
  const why = asked ? failed : error;
  return (
    <Section desc={t("brain.notesDesc")} title={t("brain.view.notes")}>
      <label className="relative mb-3 block">
        <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
        <input
          aria-label={t("brain.search")}
          className={cn(inputClass, "h-9 ps-8.5")}
          onChange={(e) => setQ(e.target.value)}
          placeholder={t("brain.search")}
          type="search"
          value={q}
        />
      </label>
      {why && !list && <Failure>{t("common.error", { why })}</Failure>}
      {!list && !why && <Skeleton rows={6} />}
      {list && (
        <Box>
          {list.slice(0, firstNotes).map((n) => (
            <NoteRow key={n.path} n={n} />
          ))}
          {!list.length && <p className="px-4 py-6 text-center text-muted-foreground text-sm">{asked ? t("brain.noneFound", { q: asked }) : t("brain.empty")}</p>}
        </Box>
      )}
      {list && list.length > firstNotes && (
        <div className="mt-2.5">
          <Hint>{asked ? t("brain.moreFound", { n: firstNotes, all: list.length }) : t("brain.latestOnly", { n: firstNotes, all: list.length })}</Hint>
        </div>
      )}
    </Section>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="wrap-anywhere min-w-0">{children}</dd>
    </>
  );
}

function givenTo(d: NoteView): string {
  if (d.audience === "sessions") return t("cb.givenSessions");
  if (d.applies_to?.length) return d.applies_to.join(", ");
  return d.scope?.startsWith("project:") ? t("cb.givenProject", { project: d.scope.slice("project:".length) }) : t("cb.givenAll");
}

// Note is a note to read: its text, where it came from, who is given it, the notes around it and how it changed.
function Note({ path }: { path: string }) {
  const { data: d, error } = useData<NoteView>("/wong/note?path=" + encodeURIComponent(path), seldom);
  const [raw, setRaw] = useState(false);
  const back = (
    <a className="mb-3 inline-block text-muted-foreground text-xs hover:text-foreground" {...link(brainPath + "?view=notes")}>
      ← {t("brain.view.notes")}
    </a>
  );
  if (!d)
    return (
      <>
        {back}
        {error ? <Failure>{t("common.error", { why: error })}</Failure> : <Skeleton rows={8} />}
      </>
    );
  const n = d.note;
  const around = [...new Map([...(d.links || []), ...(d.mentions || []), ...(d.related || [])].map((x) => [x.path, x])).values()];
  return (
    <article>
      {back}
      <h2 className="wrap-anywhere font-semibold text-lg">{n.name}</h2>
      {n.description && <p className="mt-1 text-muted-foreground text-sm leading-normal">{n.description}</p>}
      <dl className="my-5 grid grid-cols-[max-content_1fr] gap-x-5 gap-y-1.5 text-xs leading-5">
        <Fact label={t("brain.where")}>{[shelfName(n.shelf), n.kind && kindName(n.kind), n.archived && t("wong.archivedNote")].filter(Boolean).join(" · ")}</Fact>
        {!!n.tags?.length && <Fact label={t("wong.tags")}>{n.tags.join(", ")}</Fact>}
        <Fact label={t("cb.givenTo")}>{givenTo(d)}</Fact>
        {n.learned && (
          <Fact label={t("brain.learnedIn")}>
            <a className="underline decoration-foreground/24 underline-offset-3 hover:decoration-foreground" {...link("/tasks/" + n.learned.task)}>
              {n.learned.issue || n.learned.task}
            </a>
          </Fact>
        )}
        {n.verified && <Fact label={t("brain.verified")}>{day(n.verified)}</Fact>}
        {n.utility && uses(n.utility) && <Fact label={t("brain.use")}>{uses(n.utility)}</Fact>}
        {!!d.sources?.length && <Fact label={t("wong.sources")}>{d.sources.join(", ")}</Fact>}
      </dl>
      <div className="mb-2 flex justify-end">
        <Button aria-pressed={raw} onClick={() => setRaw(!raw)} size="sm" variant="ghost-muted">
          {raw ? t("wong.page") : "Markdown"}
        </Button>
      </div>
      <div className="rounded-xl border bg-card p-5 max-md:p-4">
        {raw ? <pre className="wrap-anywhere whitespace-pre-wrap font-mono text-xs leading-5">{d.content}</pre> : <Markdown text={linked(d.body ?? d.content)} />}
      </div>
      {around.length > 0 && (
        <section className="mt-6">
          <h3 className="mb-2 font-medium text-sm">{t("brain.around")}</h3>
          <ul className="flex flex-wrap gap-1.5">
            {around.map((x) => (
              <li className="min-w-0" key={x.path}>
                <Button className="max-w-full" render={<a {...link(notePath(x.path))} />} size="sm" variant="outline">
                  <span className="truncate">{x.name}</span>
                </Button>
              </li>
            ))}
          </ul>
        </section>
      )}
      {!!d.history?.length && (
        <section className="mt-6">
          <h3 className="mb-2 font-medium text-sm">{t("wong.history")}</h3>
          <Box>
            {d.history.map((c) => (
              <ChangeRow c={c} key={c.seq} />
            ))}
          </Box>
        </section>
      )}
    </article>
  );
}
