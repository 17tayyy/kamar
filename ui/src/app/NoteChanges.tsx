import { ChevronRight, LoaderCircle } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { again, useData } from "~/data/api";
import { changeAsks, changeOf, type ChangeLines, type NoteChange } from "~/data/brainPage";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { at as whenIs } from "~/work/format";
import { day } from "~/work/notes";
import { focus, plainButton } from "./look";
import { turnBack } from "./noteSaid";
import { whoDid } from "./Past";
import { box, H3, item } from "./WorkParts";

const signs = { same: "", added: "+", removed: "−" };
// near is how many lines around each one that changed are shown with it.
const near = 2;

// Diff is what a change took out and put in, with the lines far from any of them folded.
function Diff({ lines }: { lines: ChangeLines["lines"] }) {
  const [whole, setWhole] = useState(false);
  if (!lines.some((l) => l.op !== "same")) return <p className="px-3 py-2 text-app-mut text-app-sm">{t("knows.change.same")}</p>;
  const shown = lines.map((_, i) => whole || lines.slice(Math.max(0, i - near), i + near + 1).some((l) => l.op !== "same"));
  const rows: ReactNode[] = [];
  for (let i = 0; i < lines.length; i++) {
    if (!shown[i]) {
      const from = i;
      while (i + 1 < lines.length && !shown[i + 1]) i++;
      rows.push(
        <button
          className={cn(
            "block w-full cursor-pointer bg-app-soft px-3 py-0.75 text-start font-sans text-app-mut hover:text-app-fg phone:min-h-app-touch",
            focus,
            "focus-visible:-outline-offset-2",
          )}
          data-fold=""
          key={from}
          onClick={() => setWhole(true)}
          type="button"
        >
          {tn("knows.change.fold", i - from + 1)}
        </button>,
      );
      continue;
    }
    const l = lines[i];
    rows.push(
      <div className={cn("flex gap-2 px-3", l.op === "added" && "bg-app-green-soft", l.op === "removed" && "bg-app-red-soft")} data-op={l.op} key={i}>
        <span aria-hidden="true" className="w-2 shrink-0 select-none text-app-mut">
          {signs[l.op]}
        </span>
        {l.op !== "same" && <span className="sr-only">{t(`knows.change.${l.op}`)}</span>}
        <span className="min-w-0 flex-1 wrap-anywhere whitespace-pre-wrap">{l.text || " "}</span>
      </div>,
    );
  }
  return <div className="relative py-1.5 font-mono text-app-xs leading-5">{rows}</div>;
}

// Unfolded is what a change did, asked for as it unfolds, with the way to turn it back. gone says the note is no longer in
// the brain, which has one button of its own for that.
function Unfolded({ seq, address, gone }: { seq: number; address: string; gone?: boolean }) {
  const { data, error } = useData<ChangeLines>(changeAsks(seq));
  const [going, setGoing] = useState(false);
  if (!data)
    return (
      <div className="flex items-center gap-2 px-3 py-2 text-app-mut text-app-sm" role={error ? "alert" : "status"}>
        {error ? (
          <>
            <span className="min-w-0 flex-1 wrap-anywhere">{error}</span>
            <button className={cn(plainButton, focus)} onClick={() => again(changeAsks(seq))} type="button">
              {t("gate.retry")}
            </button>
          </>
        ) : (
          <>
            <LoaderCircle aria-hidden="true" className="size-3.5 animate-spin motion-reduce:animate-none" />
            {t("prs.loading")}
          </>
        )}
      </div>
    );
  const can = gone ? undefined : data.can;
  return (
    <>
      <Diff lines={data.lines} />
      {can && (
        <div className="flex px-3 pt-1 pb-2.5">
          <button
            className={cn(plainButton, focus)}
            data-turn={can}
            disabled={going}
            onClick={async () => {
              setGoing(true);
              await turnBack(data, address);
              setGoing(false);
            }}
            type="button"
          >
            {t(can === "undo" ? "knows.fix.undo" : "knows.change.back")}
          </button>
        </div>
      )}
    </>
  );
}

function says(c: NoteChange): string {
  const did = c.is && c.is !== "changed" ? t(`knows.past.${c.is}`) : t(`knows.did.${c.what}`);
  const who = c.who ? whoDid({ ...c, by: c.who }) : c.by_kamar ? "kamar" : c.by;
  return [did, who].filter(Boolean).join(" · ");
}

// Changes are the versions of a note, each of which unfolds with what it did. The one the address has is unfolded.
export function Changes({ changes, address, gone }: { changes: NoteChange[]; address: string; gone?: boolean }) {
  const asked = changeOf(address);
  const [open, setOpen] = useState<number | undefined>(asked);
  const row = useRef<HTMLLIElement>(null);
  useEffect(() => {
    if (!asked) return;
    setOpen(asked);
    row.current?.scrollIntoView?.({ block: "nearest" });
  }, [asked]);
  if (!changes.length) return null;
  return (
    <div data-changes="">
      <H3>{t("knows.history")}</H3>
      <ul className={box}>
        {changes.map((c) => (
          <li className="border-app-line border-t first:border-t-0" key={c.seq} ref={c.seq === asked ? row : undefined}>
            <button
              aria-expanded={open === c.seq}
              className={cn(item, "cursor-pointer text-start hover:bg-app-hov", focus, "focus-visible:-outline-offset-2")}
              data-change={c.seq}
              onClick={() => setOpen(open === c.seq ? undefined : c.seq)}
              type="button"
            >
              <span className="min-w-0 flex-1 wrap-anywhere">{says(c)}</span>
              <time className="shrink-0 text-app-mut text-app-sm" dateTime={c.at} title={whenIs(c.at)}>
                {day(c.at)}
              </time>
              <ChevronRight aria-hidden="true" className={cn("size-3.5 shrink-0 text-app-mut", open === c.seq && "rotate-90")} />
            </button>
            {open === c.seq && (
              <div className="border-app-line border-t" data-unfolded={c.seq}>
                <Unfolded address={address} gone={gone} seq={c.seq} />
              </div>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}
