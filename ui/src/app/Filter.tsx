import { ListFilter, X } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { usePhone } from "~/work/phone";
import { focus, iconButton, plainButton, touchButton } from "./look";

// The filter of a page: a button in its header, on a phone too, and a row under it with the words and what it is of.

const box = cn(
  "h-7.5 min-w-0 rounded-app-row border border-app-line bg-app-card px-2.25 text-app-fg outline-none placeholder:text-app-mut phone:h-app-touch phone:text-base",
  focus,
);

interface WordsProps {
  q?: string;
  go: (q: string) => void;
  label: string;
}

// Words is where the words of a filter are written: they are looked for once the user stops.
export function Words({ q = "", go, label, className, autoFocus }: WordsProps & { className?: string; autoFocus?: boolean }) {
  const [words, setWords] = useState(q);
  const now = useRef({ q, go });
  now.current = { q, go };
  useEffect(() => {
    if (words.trim() === now.current.q) return;
    const timer = window.setTimeout(() => now.current.go(words.trim()), 250);
    return () => window.clearTimeout(timer);
  }, [words]);
  // Taken off from the button of the header, the words go too.
  useEffect(() => {
    if (!q) setWords("");
  }, [q]);
  return (
    <input
      aria-label={label}
      autoFocus={autoFocus}
      className={className ?? cn(box, "w-60 phone:w-full")}
      onChange={(e) => setWords(e.target.value)}
      placeholder={label}
      type="search"
      value={words}
    />
  );
}

export function FilterRow({ on, children, ...words }: WordsProps & { on: boolean; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-2 border-app-line border-b px-4.5 py-2 phone:px-4" data-filter="" role="search">
      <Words {...words} autoFocus={!on} />
      {children}
    </div>
  );
}

interface PickProps {
  label: string;
  all: string;
  of: string[];
  value?: string;
  go: (value: string) => void;
  // name is how one of them is said, when it is not as it is.
  name?: (value: string) => string;
  className?: string;
}

export function Pick({ label, all, of, value = "", go, name, className }: PickProps) {
  return (
    <select
      aria-label={label}
      className={className ? cn(className, focus) : cn(box, "max-w-55 phone:max-w-none phone:flex-1")}
      data-on={value ? "" : undefined}
      onChange={(e) => go(e.target.value)}
      value={value}
    >
      <option value="">{all}</option>
      {[...new Set([...of, ...(value ? [value] : [])])].map((x) => (
        <option key={x} value={x}>
          {name?.(x) ?? x}
        </option>
      ))}
    </select>
  );
}

// FilterTop is how to open the filter, that there is one, and how to take it off with one press.
export function FilterTop({ on, open, show, clear }: { on: boolean; open: boolean; show: (open: boolean) => void; clear: () => void }) {
  const phone = usePhone();
  return (
    <>
      {!phone && <span className="flex-1" />}
      {on && (
        <button
          aria-label={t("prs.unfilter")}
          className={cn(plainButton, "h-6.5 px-2 text-app-sm phone:w-app-touch phone:px-0", focus)}
          data-unfilter=""
          onClick={() => {
            show(false);
            clear();
          }}
          title={t("prs.unfilter")}
          type="button"
        >
          {!phone && t("prs.filtering")}
          <X />
        </button>
      )}
      <button
        aria-label={t("prs.filter")}
        aria-pressed={on || open}
        className={cn(phone ? touchButton : iconButton, focus, "relative aria-pressed:bg-app-sel aria-pressed:text-app-fg")}
        data-filter-button=""
        onClick={() => show(!open)}
        title={t("prs.filter")}
        type="button"
      >
        <ListFilter />
        {on && <i aria-hidden="true" className="absolute end-1 top-1 size-1.5 rounded-full bg-app-on" />}
      </button>
    </>
  );
}
