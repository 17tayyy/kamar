import { Pencil, Trash2 } from "lucide-react";
import type { KeyboardEvent, ReactNode } from "react";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { focus, iconButton, mainButton, plainButton } from "./look";
import { field } from "./WorkParts";

interface TypedProps {
  label: string;
  value: string;
  set: (text: string) => void;
  secret?: boolean;
  placeholder?: string;
  start?: boolean;
  // lines makes it a text of so many lines, where Enter is one more.
  lines?: number;
}

// Typed is a field of what is only saved by its button, or by Enter in it. Escape leaves the field first.
export function Typed({ label, value, set, secret, placeholder, start, lines }: TypedProps) {
  const props = {
    "aria-label": label,
    autoComplete: secret ? "new-password" : "off",
    autoFocus: start,
    className: cn(field, "font-mono", lines ? "py-2 text-app-sm" : "h-8 px-2.25 py-0 phone:h-app-touch"),
    onChange: (e: { target: { value: string } }) => set(e.target.value),
    onKeyDown: (e: KeyboardEvent<HTMLElement>) => {
      if (e.key !== "Escape" || e.nativeEvent.isComposing) return;
      e.preventDefault();
      e.stopPropagation();
      e.currentTarget.blur();
    },
    placeholder,
    spellCheck: false,
    value,
  };
  return lines ? <textarea {...props} rows={lines} /> : <input {...props} type={secret ? "password" : "text"} />;
}

export const Named = ({ label, off, says, children }: { label: string; off?: boolean; says?: string; children: ReactNode }) => (
  <div className={cn("min-w-0", off && "opacity-42")} inert={off}>
    <div aria-hidden="true" className="mb-1 text-app-mut text-app-sm phone:text-app">
      {label}
    </div>
    {children}
    {says && (
      <p className="mt-1.5 text-app-mut text-app-sm phone:text-app" data-says="field">
        {says}
      </p>
    )}
  </div>
);

// Item is a check or a key: its row, with what is done to it in sight, and under it its fields once it is to be changed.
export const Item = ({ row, children, ...data }: { row: ReactNode; children?: ReactNode; "data-gate"?: string; "data-key"?: string; "data-mcp"?: string }) => (
  <div className="border-app-line border-b [&>[data-row]]:border-b-0" {...data}>
    {row}
    {children && <div className="grid grid-cols-2 gap-x-3 gap-y-2.5 pb-3.5 phone:grid-cols-1">{children}</div>}
  </div>
);

export function Deeds({ name, open, change, remove }: { name: string; open: boolean; change: () => void; remove: () => void }) {
  const big = cn(iconButton, "phone:size-app-touch phone:[&>svg]:size-4.75", focus);
  return (
    <span className="flex gap-0.5">
      <button
        aria-expanded={open}
        aria-label={t("set.p.change", { name })}
        className={cn(big, "aria-expanded:bg-app-sel")}
        data-deed="change"
        onClick={change}
        title={t("set.p.change", { name })}
        type="button"
      >
        <Pencil />
      </button>
      <button
        aria-label={t("common.remove") + " " + name}
        className={big}
        data-deed="remove"
        onClick={() => {
          // A field half written is kept before, as a phone does not leave it when a button is pressed.
          (document.activeElement as HTMLElement | null)?.blur?.();
          remove();
        }}
        title={t("common.remove")}
        type="button"
      >
        <Trash2 />
      </button>
    </span>
  );
}

// NewOne is the form of a new one, which is only saved by its button: half of it is of no use.
export function NewOne({ label, ready, add, cancel, children }: { label: string; ready: boolean; add: () => void; cancel: () => void; children: ReactNode }) {
  return (
    <form
      aria-label={label}
      className="grid grid-cols-2 gap-x-3 gap-y-2.5 border-app-line border-b py-3.5 phone:grid-cols-1"
      data-new=""
      onSubmit={(e) => {
        e.preventDefault();
        if (ready) add();
      }}
    >
      {children}
      <div className="col-span-full flex gap-2 phone:[&>button]:flex-1">
        <button className={cn(mainButton, focus)} data-deed="add" disabled={!ready} type="submit">
          {label}
        </button>
        <button className={cn(plainButton, focus)} onClick={cancel} type="button">
          {t("common.cancel")}
        </button>
      </div>
    </form>
  );
}
