import { Pencil, Plus, X } from "lucide-react";
import { createContext, useContext, useEffect, useRef, useState, type FocusEvent, type KeyboardEvent, type MouseEvent, type ReactNode } from "react";
import { send, setAside, setDraft, useDraft } from "~/data/drafts";
import type { Point } from "~/data/own";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { focus } from "./look";
import { field } from "./WorkParts";

const small = "cursor-pointer rounded-app-badge px-1.5 font-medium hover:bg-app-hov hover:text-app-fg phone:min-h-app-touch phone:px-3";
const area = cn(field, "field-sizing-content min-h-8.5 max-h-[60dvh] phone:min-h-app-touch");

// Unsaved is under what was written and kamar does not have, as when it did not take it or the app closed before.
export function Unsaved({ save, forget }: { save: () => void; forget: () => void }) {
  return (
    <p className="flex flex-wrap items-center gap-1 pt-1 text-app-mut text-app-sm" data-unsaved="">
      <span className="me-1 text-app-amber">{t("own.unsaved")}</span>
      <button className={cn(small, focus)} onClick={save} type="button">
        {t("own.save")}
      </button>
      <button className={cn(small, focus)} onClick={forget} type="button">
        {t("own.forget")}
      </button>
    </p>
  );
}

// Shown is a text that a press turns into its field; a press on a link in it, or one that ends a selection, does not.
function Shown({ name, open, remove, children }: { name: string; open?: () => void; remove?: () => void; children: ReactNode }) {
  if (!open) return <>{children}</>;
  const press = (e: MouseEvent) => {
    if (!(e.target as Element).closest("a, button") && !getSelection()?.toString()) open();
  };
  const icon =
    "grid size-6 cursor-pointer place-items-center rounded-app-badge text-app-mut opacity-0 hover:bg-app-hov hover:text-app-fg focus-visible:opacity-100 group-hover/shown:opacity-100 [&>svg]:size-3.25";
  return (
    <div
      className={cn("group/shown relative -mx-1.5 cursor-text rounded-app-badge px-1.5 hover:bg-app-hov", remove && "pointer-coarse:pe-10 phone:pe-10")}
      data-shown={name}
      onClick={press}
    >
      {children}
      <span className="absolute end-0.5 top-0 flex rounded-app-badge group-hover/shown:bg-app-soft">
        <button aria-label={t("own.edit", { name })} className={cn(icon, "phone:hidden", focus)} onClick={open} title={t("own.edit", { name })} type="button">
          <Pencil />
        </button>
        {remove && (
          <button
            aria-label={t("own.remove", { name })}
            className={cn(icon, "pointer-coarse:opacity-100 phone:size-8", focus)}
            onClick={remove}
            title={t("own.remove", { name })}
            type="button"
          >
            <X />
          </button>
        )}
      </span>
    </div>
  );
}

interface EditableProps {
  // name is what it is, for who does not see it, and draft where what is written waits until kamar has it.
  name: string;
  draft: string;
  value: string;
  // onSave keeps it, and says whether kamar took it. Without it the text is only read.
  onSave?: (text: string) => Promise<boolean>;
  onRemove?: () => void;
  // onLeave runs once its field closes, for one that was only there to add something.
  onLeave?: () => void;
  // line says it is one line, which Enter saves; adding opens it as a field; needed says that it is never empty.
  line?: boolean;
  adding?: boolean;
  needed?: boolean;
  // more says it is one more of a list, and not what a field says.
  more?: boolean;
  className?: string;
  children?: ReactNode;
}

// Answered says whether what is shown is what kamar answered, with nothing over it that is still on its way.
export const Answered = createContext(false);

// useWritten is what waits in a field; none while what is shown says the same. It is forgotten once kamar says it, as
// when it took it and the app closed before, and not for something on its way that says it too: that may come back.
export function useWritten(draft: string, same: (written: string) => boolean): string {
  const written = useDraft(draft);
  const has = !!written && same(written);
  const took = useContext(Answered) && has;
  useEffect(() => {
    if (took) setDraft(draft, "");
  }, [draft, took]);
  return has ? "" : written;
}

// Editable is a text that is edited where it is read. Leaving its field saves it, and what kamar does not take comes
// back to it.
export function Editable({ name, draft, value, onSave, onRemove, onLeave, line, adding, needed, more, className, children }: EditableProps) {
  const written = useWritten(draft, (w) => w === value);
  const [editing, setEditing] = useState(!!adding);
  const [focused, setFocused] = useState(false);
  const box = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    const el = box.current;
    if (!editing || !el) return;
    el.focus();
    el.setSelectionRange(el.value.length, el.value.length);
  }, [editing]);
  // empty has a field the user cleared stay so: a draft of nothing is none. Another of its list may come back to it then,
  // which kamar did not take: it is shown, for nothing else has it.
  const [empty, setEmpty] = useState(false);
  const text = empty && !(more && written) ? "" : written || value;
  const leave = () => {
    setEditing(false);
    setEmpty(false);
    onLeave?.();
  };
  const close = () => {
    if (written) setDraft(draft, "");
    leave();
  };
  const save = async () => {
    const said = text.trim();
    // Cleared, one that is never empty stays as it was, and so does what came back to it meanwhile.
    if (!text && needed) return leave();
    if (said === value.trim() || (!said && needed)) return close();
    const settle = send(draft, said, more ? "more" : "version");
    close();
    settle(await onSave!(said));
  };
  if (!onSave || (!editing && !written))
    return (
      <Shown name={name} open={onSave && (() => setEditing(true))} remove={onSave && onRemove}>
        {children}
      </Shown>
    );
  return (
    <div data-editing={name}>
      <textarea
        aria-label={name}
        className={cn(area, className)}
        onBlur={() => {
          setFocused(false);
          void save();
        }}
        onChange={(e) => {
          const now = line ? e.target.value.replace(/\n/g, " ") : e.target.value;
          setEmpty(!now);
          setDraft(draft, now);
          setEditing(true);
        }}
        onFocus={() => {
          setFocused(true);
          setEditing(true);
        }}
        onKeyDown={(e: KeyboardEvent<HTMLTextAreaElement>) => {
          if (e.key !== "Enter" || e.nativeEvent.isComposing || !(line || e.metaKey || e.ctrlKey)) return;
          e.preventDefault();
          e.currentTarget.blur();
        }}
        ref={box}
        rows={line ? 1 : 3}
        value={text}
      />
      {written && !focused && !editing && <Unsaved forget={close} save={() => void save()} />}
    </div>
  );
}

interface AddProps {
  name: string;
  draft: string;
  // had says whether what waits is there already: kamar took it, and the app closed before it knew.
  had?: (written: string) => boolean;
  children: (now: { adding: boolean; onLeave: () => void }) => ReactNode;
}

// isField says whether what has the focus is written in, and not one of the buttons beside it.
export const isField = (el: EventTarget | null) => el instanceof HTMLElement && el.matches("input, textarea");

// Add opens a field to write one more of something, and has it open while there is something not saved in it, or while it
// is written in: without its field, what the user writes next would go nowhere.
export function Add({ name, draft, had, children }: AddProps) {
  const [open, setOpen] = useState(false);
  const written = useWritten(draft, (w) => !open && !!had?.(w));
  if (open || written)
    return (
      <div className="contents" onFocus={(e) => isField(e.target) && setOpen(true)}>
        {children({ adding: open, onLeave: () => setOpen(false) })}
      </div>
    );
  return (
    <button
      aria-label={t("own.addTo", { name })}
      className={cn(
        "-ms-1.5 flex h-7 cursor-pointer items-center gap-1 rounded-app-badge px-1.5 text-app-mut text-app-sm hover:bg-app-hov hover:text-app-fg phone:h-app-touch phone:text-sm",
        focus,
      )}
      onClick={() => {
        setAside(draft);
        setOpen(true);
      }}
      type="button"
    >
      <Plus className="size-3.25" />
      {t("own.add")}
    </button>
  );
}

const parse = (written: string): Point | undefined => {
  try {
    return written ? (JSON.parse(written) as Point) : undefined;
  } catch {
    return undefined;
  }
};

const same = (a: Point | undefined, b: Point) => a?.point === b.point && a.proof === b.proof;

interface PointProps {
  draft: string;
  value: Point;
  onSave?: (p: Point) => Promise<boolean>;
  onRemove?: () => void;
  onLeave?: () => void;
  adding?: boolean;
  more?: boolean;
  children?: ReactNode;
}

// EditablePoint is one of those that say when an issue is done: what has to be so and how it is checked, both needed.
export function EditablePoint({ draft, value, onSave, onRemove, onLeave, adding, more, children }: PointProps) {
  const written = parse(useWritten(draft, (w) => same(parse(w), value)));
  const [editing, setEditing] = useState(!!adding);
  const [focused, setFocused] = useState(false);
  const [lacks, setLacks] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (editing) box.current?.querySelector("textarea")?.focus();
  }, [editing]);
  const now = written ?? value;
  const close = () => {
    setEditing(false);
    setLacks(false);
    if (written) setDraft(draft, "");
    onLeave?.();
  };
  const save = async () => {
    const said = { point: now.point.trim(), proof: now.proof.trim() };
    if (!written || (!said.point && !said.proof) || same(said, value)) return close();
    if (!said.point || !said.proof) return setLacks(true);
    const settle = send(draft, JSON.stringify(said), more ? "more" : "version");
    close();
    settle(await onSave!(said));
  };
  if (!onSave || (!editing && !written))
    return (
      <Shown name={t("own.doneWhen")} open={onSave && (() => setEditing(true))} remove={onSave && onRemove}>
        {children}
      </Shown>
    );
  const part = (key: keyof Point) => (
    <label className="block text-app-mut text-app-sm">
      {t(`own.${key}`)}
      <textarea
        aria-label={t(`own.${key}`)}
        className={cn(area, "mt-0.75 text-app text-app-fg")}
        onChange={(e) => {
          setEditing(true);
          setDraft(draft, JSON.stringify({ ...now, [key]: e.target.value }));
        }}
        onKeyDown={(e) => {
          if (e.key !== "Enter" || e.nativeEvent.isComposing || !(e.metaKey || e.ctrlKey)) return;
          e.preventDefault();
          e.currentTarget.blur();
        }}
        rows={1}
        value={now[key]}
      />
    </label>
  );
  return (
    <div
      className="flex flex-col gap-2 py-1"
      data-editing={t("own.doneWhen")}
      onBlur={(e: FocusEvent<HTMLDivElement>) => {
        if (e.currentTarget.contains(e.relatedTarget)) return;
        setFocused(false);
        void save();
      }}
      onFocus={() => setFocused(true)}
      ref={box}
    >
      {part("point")}
      {part("proof")}
      {lacks && (
        <p className="text-app-amber text-app-sm" role="alert">
          {t("own.pointNeeds")}
        </p>
      )}
      {written && !focused && <Unsaved forget={close} save={() => void save()} />}
    </div>
  );
}
