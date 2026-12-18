import { X } from "lucide-react";
import type { ComponentProps, ReactNode } from "react";
import { Button } from "~/components/ui/button";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";

// The pieces of the forms of scheduled tasks, guards and the settings.

export const inputClass =
  "h-8 w-full min-w-0 rounded-lg border border-input bg-popover px-2.5 text-foreground text-sm outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/24 disabled:opacity-64 dark:bg-input/32 max-md:h-9 max-md:text-base";

export function Input({ className, ...props }: ComponentProps<"input">) {
  return <input className={cn(inputClass, className)} {...props} />;
}

export function Textarea({ className, ...props }: ComponentProps<"textarea">) {
  return <textarea className={cn(inputClass, "h-auto min-h-28 resize-y py-2 leading-normal max-md:h-auto", className)} {...props} />;
}

export function Switch({ on, label, onChange, disabled }: { on: boolean; label: string; onChange: (on: boolean) => void; disabled?: boolean }) {
  return (
    <button
      aria-checked={on}
      aria-label={label}
      className={cn(
        "relative h-5 w-8.5 shrink-0 cursor-pointer rounded-full outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:cursor-default disabled:opacity-50 pointer-coarse:after:absolute pointer-coarse:after:-inset-3",
        on ? "bg-success" : "bg-muted-foreground/35",
      )}
      disabled={disabled}
      onClick={(e) => {
        e.preventDefault();
        e.stopPropagation();
        onChange(!on);
      }}
      role="switch"
      type="button"
    >
      <span className={cn("absolute top-0.5 left-0.5 size-4 rounded-full bg-white shadow-sm transition-transform", on && "translate-x-3.5")} />
    </button>
  );
}

// Segments picks one of two or three options that are all in sight.
export function Segments<T extends string>({ value, options, onChange, label }: { value: T; options: { value: T; label: string }[]; onChange: (v: T) => void; label: string }) {
  return (
    <div aria-label={label} className="flex w-fit max-w-full flex-wrap gap-0.5 rounded-lg bg-muted p-0.5" role="radiogroup">
      {options.map((o) => (
        <button
          aria-checked={o.value === value}
          className="h-7 cursor-pointer whitespace-nowrap rounded-md px-2.5 text-muted-foreground text-xs outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring aria-checked:bg-popover aria-checked:text-foreground aria-checked:shadow-xs dark:aria-checked:bg-input max-md:h-8"
          key={o.value}
          onClick={() => onChange(o.value)}
          role="radio"
          type="button"
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

// Toggles picks any of a few options that are all in sight.
export function Toggles({ options, label }: { options: { key: string; label: string; title?: string; on: boolean; press: () => void }[]; label: string }) {
  return (
    <div aria-label={label} className="flex flex-wrap gap-1.5" role="group">
      {options.map((o) => (
        <button
          aria-pressed={o.on}
          className="h-7 min-w-9 max-w-full cursor-pointer truncate rounded-md border border-input px-2 text-muted-foreground text-xs outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring aria-pressed:border-primary aria-pressed:bg-primary aria-pressed:text-primary-foreground max-md:h-9 max-md:min-w-10"
          key={o.key}
          onClick={o.press}
          title={o.title}
          type="button"
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

export function Hint({ children }: { children: ReactNode }) {
  return <p className="text-muted-foreground text-xs leading-normal">{children}</p>;
}

export function Failure({ children }: { children: ReactNode }) {
  return (
    <div
      className="wrap-anywhere flex flex-col items-start gap-2 rounded-lg border border-destructive/24 bg-destructive/6 px-3 py-2 text-destructive-foreground text-sm"
      role="alert"
    >
      {children}
    </div>
  );
}

// Labeled is a field of a side panel under its name; with htmlFor, the name is the field's label.
export function Labeled({ label, htmlFor, children }: { label: string; htmlFor?: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col items-start gap-1.5">
      {htmlFor ? (
        <label className="font-medium text-xs" htmlFor={htmlFor}>
          {label}
        </label>
      ) : (
        <span className="font-medium text-xs">{label}</span>
      )}
      {children}
    </div>
  );
}

// SidePanel is what edits the thing picked in a list, on its right; on a phone it takes the list's place.
export function SidePanel({ icon, title, onClose, foot, children }: { icon: ReactNode; title: string; onClose: () => void; foot: ReactNode; children: ReactNode }) {
  return (
    <aside aria-label={title} className="flex w-105 max-w-[50%] shrink-0 flex-col border-l bg-background max-md:w-full max-md:max-w-none max-md:border-l-0">
      <header className="flex h-12 shrink-0 items-center gap-2 border-b px-4 [&>svg]:size-4 [&>svg]:shrink-0 [&>svg]:text-muted-foreground">
        {icon}
        <h2 className="min-w-0 flex-1 truncate font-medium text-sm">{title}</h2>
        <Button aria-label={t("common.close")} onClick={onClose} size="icon-sm" variant="ghost-muted">
          <X />
        </Button>
      </header>
      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-4">{children}</div>
      <footer className="flex shrink-0 flex-wrap items-center gap-1.5 border-t px-4 py-2.5">{foot}</footer>
    </aside>
  );
}
