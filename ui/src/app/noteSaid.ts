import { toast } from "~/components/Toast";
import { act, undoable } from "~/data/act";
import { again, api, ApiError, changed } from "~/data/api";
import {
  askOf,
  brainAddress,
  changeAsks,
  folded,
  noteAsks,
  noteRef,
  noteWork,
  renamed,
  type ChangeLines,
  type BrainCard,
  type BrainPage,
  type BrainRow,
  type BrainVault,
  type NoteGone,
  type NoteWhole,
  type NoteWords,
} from "~/data/brainPage";
import { draftOf, keepOff, lasting, moveDraft, send, setDraft } from "~/data/drafts";
import type { Change } from "~/data/live";
import { t } from "~/i18n";
import { navigate, path as here } from "~/router";
import { note } from "./noting";

// What the user says of a note, and what they teach. What is written stays on this device until kamar has it.
export const fixKey = (path: string) => lasting("note-fix:" + path);
export const teachKey = lasting("teach");
export const teachProject = lasting("teach:project");
// aboutMe is that the user chose themselves, which is not the same as not having chosen.
export const aboutMe = "-";
// backTo has the path of the note whose field the user goes back to from a notice, until its panel is there.
export const backTo = "note-fix:back";

const goTo = (path: string) => navigate(brainAddress(here() === "/brain" ? askOf(location.search) : {}, { work: noteWork(path) }));

// onNote changes a note where it is open, by whichever of its names it was asked for.
const onNote =
  (path: string, to: (n: NoteWhole) => NoteWhole): Change =>
  (asked, data) => {
    if (!asked.startsWith("/brain/note?")) return data;
    const n = data as NoteWhole | NoteGone;
    return n.gone || n.path !== path ? data : to(n);
  };

const isSecret = (e: unknown) => e instanceof ApiError && e.data.code === "secret";

// why says in the user's words what kamar did not save.
const why = (e: unknown) => (isSecret(e) ? t("knows.secret") : t("knows.fix.notSaved", { why: (e as Error).message }));

// correctNote says what is wrong with a note. It gives nothing once kamar has it, or else why not, with what was written
// back in its field. When the note is no longer open by then, a notice says it, and leads back to the field.
export async function correctNote({ path, title }: Pick<NoteWhole, "path" | "title">, text: string, isOpen: () => boolean): Promise<string | undefined> {
  const said = text.trim();
  const settle = send(fixKey(path), text);
  let failed: unknown;
  const now = new Date().toISOString();
  const took = await act(
    () =>
      api("/wong/notes/correct", { path, text: said }).catch((e) => {
        failed = e;
        throw e;
      }),
    { change: onNote(path, (n) => ({ ...n, words: { said, at: now, day: now.slice(0, 10), state: "rewriting" } })), failed: () => {} },
  );
  if (isSecret(failed)) keepOff(fixKey(path));
  settle(took);
  if (took) return undefined;
  // Deleted meanwhile, the note itself says so, with what was written.
  if (failed instanceof ApiError && failed.status === 404) changed();
  if (!isOpen())
    toast(why(failed), {
      kind: "error",
      sub: title,
      open: () => {
        setDraft(backTo, path);
        goTo(path);
      },
    });
  return why(failed);
}

export const undoCorrection = ({ path, title }: Pick<NoteWhole, "path" | "title">) =>
  act(() => api("/wong/notes/undo-correction", { path }), {
    change: onNote(path, (n) => (n.words?.state === "done" ? n : { ...n, words: undefined })),
    sub: title,
  });

export const rewriteAgain = ({ path, title }: Pick<NoteWhole, "path" | "title">) =>
  act(() => api("/wong/notes/rewrite", { path }), {
    change: onNote(path, (n) => ({ ...n, words: n.words && ({ ...n.words, state: "rewriting" } satisfies NoteWords) })),
    sub: title,
  });

function withoutItem(vault: BrainVault, path: string): BrainVault {
  const at = vault.items.findIndex((x) => x.path === path);
  if (at < 0) return vault;
  const gone = vault.items[at];
  const less = <T extends BrainPage["kinds"]>(kinds: T): T => ({ ...kinds, [gone.kind]: kinds[gone.kind] - 1 });
  const after = (i: number) => (i > at ? i - 1 : i);
  return {
    ...vault,
    notes: vault.notes - 1,
    kinds: less(vault.kinds),
    // An empty folder stays until kamar answers: the notes say theirs by its place.
    cards: vault.cards.map((c, i) => (gone.in.includes(i) ? { ...c, notes: c.notes - 1, kinds: less(c.kinds) } : c)),
    items: vault.items.filter((_, i) => i !== at),
    links: vault.links.filter((l) => !l.includes(at)).map(([a, b]) => [after(a), after(b)]),
  };
}

// withoutNote takes a note out of the lists of the brain, and out of what they count.
export const withoutNote =
  (path: string): Change =>
  (asked, data) => {
    if (asked.split("?")[0] === "/brain/vault") return withoutItem(data as BrainVault, path);
    if (asked.split("?")[0] !== "/brain") return data;
    const page = data as BrainPage;
    const rest = (rows: BrainRow[]) => rows.filter((r) => r.path !== path);
    const row = [...(page.rows ?? []), ...(page.days ?? []).flatMap((d) => d.rows)].find((r) => r.path === path);
    const archived = page.archived?.rows.some((r) => r.path === path);
    if (!row && !archived) return data;
    if (!row) return { ...page, archived: { ...page.archived!, notes: page.archived!.notes - 1, rows: rest(page.archived!.rows) } };
    const less = <T extends BrainPage["kinds"]>(kinds: T): T => ({ ...kinds, [row.kind]: kinds[row.kind] - 1 });
    const isOf = (c: BrainCard) => c.place === row.place && c.project === row.project;
    return {
      ...page,
      notes: page.notes - 1,
      kinds: less(page.kinds),
      cards: page.cards.flatMap((c) => (!isOf(c) ? c : c.notes > 1 ? { ...c, notes: c.notes - 1, kinds: less(c.kinds) } : [])),
      rows: page.rows && rest(page.rows),
      matches: page.matches?.filter((p) => p !== path),
      days: page.days?.flatMap((d) => (!d.rows.some((r) => r.path === path) ? d : d.notes > 1 ? { ...d, notes: d.notes - 1, rows: rest(d.rows) } : [])),
    };
  };

export const forgetNote = ({ path, title }: Pick<NoteWhole, "path" | "title">) =>
  undoable(t("knows.forgotten"), () => api("/wong/notes/forget", { path }), { change: withoutNote(path), sub: title });

const inAddress = (address: string) => new URLSearchParams(address.split("?")[1] ?? "").get("work") ?? "";

// turnBack undoes the last change of a note, or has it go back to what an older one left, and leaves the note open where it
// is after, as either may move it. When the note changed meanwhile, or another has its name by now, it says so, and the
// new one comes in.
export async function turnBack({ seq, can, base }: Pick<ChangeLines, "seq" | "can" | "base">, address: string): Promise<boolean> {
  const work = inAddress(address);
  const isOpen = () => inAddress(here() + location.search) === work;
  const now = () => {
    changed();
    again(noteAsks(noteRef(work)));
    again(changeAsks(seq));
  };
  try {
    const { path, gone } = await api<{ path?: string; gone?: boolean }>(`/brain/change/${seq}/${can}`, { base });
    now();
    toast(t(can === "undo" ? "knows.change.undone" : "knows.change.wentBack"));
    if (isOpen()) navigate(folded(path && !gone ? renamed(address, path) : address), true);
    return true;
  } catch (e) {
    now();
    const why = e instanceof ApiError && e.status === 409 && t(e.data.code === "taken" ? "knows.change.taken" : "knows.change.meanwhile");
    toast(why || (e as Error).message, { kind: "error" });
    return false;
  }
}

// recoverNote brings back a note that is gone, undoing what took it away.
export const recoverNote = ({ recovers }: NoteGone, address: string) => turnBack({ seq: recovers!, can: "undo" }, address);

// teachInstead takes what was written of a note that is gone to the panel that teaches, about what the note was. When that
// is not known, it is the project of the bar.
export function teachInstead({ place, project }: NoteGone, from: string) {
  moveDraft(from, teachKey);
  setDraft(teachProject, place === "me" ? aboutMe : (project ?? ""));
  note("teach");
}

// teach has kamar know something, and opens the note it is. It gives why when kamar did not take it, and what was written
// stays in its field, to which a notice leads when the panel is no longer open.
export async function teach(text: string, project: string, isOpen: () => boolean): Promise<string | undefined> {
  try {
    const { path } = await api<{ path: string }>("/wong/notes/teach", { text: text.trim(), project });
    if (draftOf(teachKey) === text) setDraft(teachKey, "");
    setDraft(teachProject, "");
    changed();
    const open = () => goTo(path);
    if (isOpen()) {
      open();
      toast(t("knows.teach.saved"));
    } else toast(t("knows.teach.saved"), { ms: 4_000, open });
    return undefined;
  } catch (e) {
    if (isSecret(e)) keepOff(teachKey);
    if (!isOpen()) toast(why(e), { kind: "error", sub: t("knows.teach"), open: () => note("teach") });
    return why(e);
  }
}
