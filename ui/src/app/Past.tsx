import { Archive, ArchiveRestore, ArrowRightLeft, ChevronRight, Layers, Moon, Pencil, Plus, Trash2, Undo2, Upload, type LucideIcon } from "lucide-react";
import { createContext, useContext, useState, type ReactNode } from "react";
import { askOf, brainAddress, changeOf, nameOf, noteWork, type PastBy, type PastDay, type PastNote, type PastRow, type VaultNote } from "~/data/brainPage";
import type { FrameData } from "~/data/frame";
import { historyAddress } from "~/data/history";
import { locale, t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useAddress, useQuery } from "~/router";
import { box, heading, Whose } from "./Brain";
import { pastDayName } from "./brainView";
import { focus } from "./look";

const looks: Record<PastRow["what"], { icon: LucideIcon; color: string }> = {
  learned: { icon: Plus, color: "text-app-green" },
  noted: { icon: Plus, color: "text-app-green" },
  taught: { icon: Plus, color: "text-app-green" },
  corrected: { icon: Pencil, color: "text-app-blue" },
  forgotten: { icon: Trash2, color: "text-app-red" },
  deleted: { icon: Trash2, color: "text-app-red" },
  recovered: { icon: Undo2, color: "text-app-green" },
  restored: { icon: Undo2, color: "text-app-mut" },
  undone: { icon: Undo2, color: "text-app-mut" },
  undone_all: { icon: Undo2, color: "text-app-mut" },
  changed: { icon: Layers, color: "text-app-violet" },
  archived: { icon: Archive, color: "text-app-amber" },
  unarchived: { icon: ArchiveRestore, color: "text-app-amber" },
  moved: { icon: ArrowRightLeft, color: "text-app-mut" },
  renamed: { icon: Pencil, color: "text-app-mut" },
  night: { icon: Moon, color: "text-app-mut" },
  upload: { icon: Upload, color: "text-app-mut" },
};

const hour = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" });

// whoDid says who made a change, and nothing when it is not known.
export function whoDid({ by, machine, task_title: title }: PastBy): string {
  if (by === "session") return machine ? t("knows.who.session", { machine }) : t("knows.who.sessionAny");
  if (by === "task") return title || t("knows.task.gone");
  return by ? t(`knows.who.${by}`) : "";
}

const line = "flex w-full min-w-0 items-center gap-2.5 px-3.5 py-1.75 text-start phone:min-h-13 phone:items-start phone:px-3.25 phone:py-2.75";
const presses = cn(line, "cursor-pointer hover:bg-app-hov aria-[current=true]:bg-app-sel", focus, "focus-visible:-outline-offset-2");

function Inside({ row: r, title, sub, frame, end }: { row: PastRow; title: string; sub?: string; frame: FrameData; end?: ReactNode }) {
  const { icon: Icon, color } = looks[r.what];
  return (
    <>
      <Icon aria-hidden="true" className={cn("size-3.5 shrink-0 phone:mt-1", color)} />
      <span className="min-w-0 flex-1">
        <span className={cn("font-medium phone:line-clamp-2 phone:whitespace-normal phone:text-app-touch", sub ? "block truncate" : "line-clamp-2")} data-title="">
          {title}
        </span>
        {sub && (
          <span className="line-clamp-2 text-app-mut text-app-sm" data-did="">
            {sub}
          </span>
        )}
      </span>
      {/* In the narrow column of the brain the hour goes under the mark, and leaves its room to the words. */}
      <span className="flex shrink-0 items-center gap-2.5 phone:mt-0.5 [[data-vault]_&]:flex-col [[data-vault]_&]:items-end [[data-vault]_&]:gap-0.5">
        {end}
        {!r.count && <Whose frame={frame} of={r} />}
        <time className="min-w-9.5 text-end text-app-mut text-app-sm tabular-nums" dateTime={r.at}>
          {hour.format(new Date(r.at))}
        </time>
      </span>
    </>
  );
}

const Fold = ({ open }: { open: boolean }) => <ChevronRight aria-hidden="true" className={cn("size-3.5 text-app-mut", open && "rotate-90")} />;

// Open is the change of the line that is open: the one the address has or, with none there, the last one of the note.
const Open = createContext<number | undefined>(undefined);

// Names are the notes there are now, for each to go by its short name.
const Names = createContext<Map<string, VaultNote>>(new Map());
function useName() {
  const names = useContext(Names);
  return ({ path, title }: PastNote) => nameOf({ title, short: names.get(path ?? "")?.short });
}

function openIn(days: PastDay[], address: string, work: string) {
  const rows = days
    .flatMap((d) => d.rows)
    .flatMap((r) => (r.count ? (r.notes ?? []) : [r]))
    .filter((r) => r.path && noteWork(r.path) === work);
  const change = changeOf(address);
  return (change ? rows.find((r) => r.seq === change) : rows[0])?.seq;
}

// useOpens gives the link that opens a note with one of its changes unfolded, and whether it is the one open.
function useOpens() {
  const address = useAddress();
  const open = useContext(Open);
  return ({ path, seq }: PastNote) => ({
    "aria-current": seq === open || undefined,
    ...link(brainAddress(askOf(address), { work: noteWork(path!), change: seq })),
  });
}

// One is a line of a note, which opens it with that change unfolded.
function One({ row: r, frame }: { row: PastRow; frame: FrameData }) {
  const opens = useOpens();
  const name = useName();
  const sub = [t(`knows.past.${r.what as Exclude<PastRow["what"], "night" | "upload" | "undone_all">}`), whoDid(r), r.into && t("knows.past.into", { title: r.into.title ?? "" })]
    .filter(Boolean)
    .join(" · ");
  return (
    <a className={presses} data-past={r.what} data-row={r.key} title={[r.title, sub].filter(Boolean).join("\n")} {...opens(r)}>
      <Inside frame={frame} row={r} sub={sub} title={name(r)} />
    </a>
  );
}

// Many is a line of several notes at once: a night opens in the history while that has it, and then, as an undoing does,
// unfolds here with the notes it touched.
function Many({ row: r, frame }: { row: PastRow; frame: FrameData }) {
  const [open, setOpen] = useState(false);
  const opens = useOpens();
  const name = useName();
  const n = r.count ?? 0;
  if (r.what === "upload")
    return (
      <div className={line} data-past="upload" data-row={r.key}>
        <Inside frame={frame} row={r} title={tn("knows.past.upload", n, { machine: r.machine ?? "" })} />
      </div>
    );
  const title = r.what === "night" ? tn("knows.past.night", n) : tn("knows.past.undoneAll", n);
  if (r.history)
    return (
      <a className={presses} data-past={r.what} data-row={r.key} {...link(historyAddress({}, { day: r.history_day, work: r.history }))}>
        <Inside end={<Fold open={false} />} frame={frame} row={r} title={title} />
      </a>
    );
  return (
    <>
      <button aria-expanded={open} className={presses} data-past={r.what} data-row={r.key} onClick={() => setOpen(!open)} type="button">
        <Inside end={<Fold open={open} />} frame={frame} row={r} title={title} />
      </button>
      {open && (
        <ul className="border-app-line border-t bg-app-soft py-1" data-past-notes={r.key}>
          {r.notes?.map((x) => (
            <li key={x.seq}>
              <a
                className={cn(presses, "py-1.25 pl-9.5 phone:min-h-app-touch phone:items-center phone:py-1.5 phone:pl-9.25")}
                data-past-note={x.path}
                title={x.title}
                {...opens(x)}
              >
                <span className="min-w-0 flex-1 truncate phone:text-app-touch">{name(x)}</span>
                <Whose frame={frame} of={x} />
              </a>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}

// Past is what has changed in the brain, by day, in the place of its notes. What is under the last day goes as children.
export function Past({ days, today, frame, names, children }: { days: PastDay[]; today: string; frame: FrameData; names: Map<string, VaultNote>; children: ReactNode }) {
  const open = openIn(days, useAddress(), useQuery("work"));
  return (
    <Open value={open}>
      <Names value={names}>
        <div data-brain-past="">
          {days.map((d) => (
            <section data-group={d.day} key={d.day}>
              <h2 className={heading}>{pastDayName(d.day, today)}</h2>
              <ul className={box}>
                {d.rows.map((r) => (
                  <li className="border-app-line border-b last:border-b-0" key={r.key}>
                    {r.count ? <Many frame={frame} row={r} /> : <One frame={frame} row={r} />}
                  </li>
                ))}
              </ul>
            </section>
          ))}
          {children}
        </div>
      </Names>
    </Open>
  );
}
