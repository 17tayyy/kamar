import { useEffect, useRef, useState, type ComponentProps, type ReactNode } from "react";
import { Input, Switch, Textarea } from "~/components/work/Form";
import { cn } from "~/lib/utils";

// Section is a block of the settings: its title, what it is for, and an action on its right.
export function Section({ title, desc, action, children }: { title: string; desc?: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section aria-label={title} className="mb-8">
      <div className="mb-3 flex items-end justify-between gap-4">
        <div className="min-w-0">
          <h2 className="font-medium text-base">{title}</h2>
          {desc && <p className="mt-0.5 max-w-[68ch] text-muted-foreground text-sm">{desc}</p>}
        </div>
        {action}
      </div>
      {children}
    </section>
  );
}

// Box is a card of rows or fields, a line between each two.
export function Box({ className, ...props }: ComponentProps<"div">) {
  return <div className={cn("divide-y overflow-hidden rounded-xl border bg-card", className)} {...props} />;
}

// Field is one setting: its name, what it does and, as note, its default on the left, and how to change it on the
// right, or below when it is wide.
export function Field({ label, desc, note, children, wide, id }: { label: string; desc?: string; note?: string; children: ReactNode; wide?: boolean; id?: string }) {
  return (
    <div className={cn("flex gap-x-6 gap-y-2.5 px-4 py-3.5", wide ? "flex-col" : "items-center justify-between max-sm:flex-wrap")} id={id}>
      <div className="min-w-0 flex-1 max-sm:min-w-48">
        <div className="font-medium text-sm">{label}</div>
        {desc && <div className="mt-0.5 max-w-[68ch] text-muted-foreground text-xs leading-normal">{desc}</div>}
        {note && <div className="mt-0.5 text-muted-foreground text-xs">{note}</div>}
      </div>
      <div className={cn("min-w-0", wide ? "w-full" : "shrink-0")}>{children}</div>
    </div>
  );
}

// OnOff is a field that is only on or off.
export function OnOff({ label, desc, on, onChange }: { label: string; desc?: string; on: boolean; onChange: (on: boolean) => void }) {
  return (
    <Field desc={desc} label={label}>
      <Switch label={label} on={on} onChange={onChange} />
    </Field>
  );
}

// Row is a line of a Box: its icon, its title with what it says below, and what can be done on its right.
export function Row({
  icon,
  title,
  sub,
  end,
  children,
  className,
  ...props
}: { icon: ReactNode; title: ReactNode; sub?: ReactNode; end?: ReactNode } & Omit<ComponentProps<"div">, "title">) {
  return (
    <div className={cn("px-4 py-3", className)} {...props}>
      <div className="flex items-center gap-3 [&>svg]:size-4 [&>svg]:shrink-0 [&>svg]:text-muted-foreground">
        {icon}
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 font-medium text-sm">{title}</div>
          {sub && <div className="wrap-anywhere text-muted-foreground text-xs leading-normal">{sub}</div>}
        </div>
        {end && <div className="flex shrink-0 items-center gap-1.5">{end}</div>}
      </div>
      {children}
    </div>
  );
}

// Kept is a field that keeps what is typed in it once it is left, or on Enter when it is one line; Escape leaves it as
// it was.
export function Kept({
  value,
  onKeep,
  multiline,
  ok,
  ...props
}: { value: string; onKeep: (v: string) => void; multiline?: boolean; ok?: (v: string) => boolean } & Pick<
  ComponentProps<"input">,
  "className" | "placeholder" | "type" | "min" | "max" | "step" | "list" | "disabled" | "aria-label" | "id"
> & { rows?: number }) {
  const [typed, setTyped] = useState<string>();
  const dropped = useRef(false);
  // What was kept shows until the settings say it too.
  useEffect(() => setTyped(undefined), [value]);
  const common = {
    ...props,
    "data-passing": "",
    spellCheck: false,
    value: typed ?? value,
    onBlur: () => {
      const v = typed;
      setTyped(undefined);
      if (!dropped.current && v !== undefined && v !== value && (!ok || ok(v))) onKeep(v);
      dropped.current = false;
    },
  };
  const drop = (e: React.KeyboardEvent<HTMLElement>) => {
    dropped.current = true;
    e.currentTarget.blur();
  };
  if (multiline)
    return (
      <Textarea
        {...(common as ComponentProps<"textarea">)}
        className={cn("min-h-0", props.className)}
        onChange={(e) => setTyped(e.target.value)}
        onKeyDown={(e) => e.key === "Escape" && drop(e)}
      />
    );
  return (
    <Input
      {...(common as ComponentProps<"input">)}
      onChange={(e) => setTyped(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === "Enter") e.currentTarget.blur();
        if (e.key === "Escape") drop(e);
      }}
    />
  );
}
