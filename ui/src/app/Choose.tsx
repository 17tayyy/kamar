import { useSyncExternalStore, type KeyboardEvent, type ReactNode } from "react";
import { cn } from "~/lib/utils";
import { Layer } from "./Layer";
import { focus } from "./look";

export interface Choice {
  value: string;
  label: string;
  mark?: ReactNode;
}

interface Asked {
  title: string;
  choices: Choice[];
  done: (value?: string) => void;
}

let asked: Asked | null = null;
const watchers = new Set<() => void>();
const set = (now: Asked | null) => {
  asked = now;
  watchers.forEach((w) => w());
};

// choose asks the user for one of a few things, and gives nothing when they leave it.
export function choose(title: string, choices: Choice[]): Promise<string | undefined> {
  asked?.done();
  return new Promise((done) =>
    set({
      title,
      choices,
      done: (value) => {
        set(null);
        done(value);
      },
    }),
  );
}

// Choose is the window choose opens, mounted once in the app.
export function Choose({ phone }: { phone: boolean }) {
  const now = useSyncExternalStore(
    (w) => {
      watchers.add(w);
      return () => watchers.delete(w);
    },
    () => asked,
  );
  const move = (e: KeyboardEvent<HTMLElement>) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    const all = [...e.currentTarget.querySelectorAll("button")];
    e.preventDefault();
    all[(all.indexOf(document.activeElement as HTMLButtonElement) + (e.key === "ArrowDown" ? 1 : -1) + all.length) % all.length]?.focus();
  };
  return (
    <Layer label={now?.title ?? ""} onClose={() => now?.done()} open={!!now} phone={phone}>
      <h2 className="shrink-0 px-4 pt-4 pb-2 font-semibold phone:text-app-touch">{now?.title}</h2>
      <div className="min-h-0 overflow-y-auto p-1.25 pt-0" data-choices="" onKeyDown={move}>
        {now?.choices.map((c, i) => (
          <button
            autoFocus={i === 0}
            className={cn(
              "flex min-h-9 w-full min-w-0 cursor-pointer items-center gap-2.5 rounded-app-row px-2.75 text-start font-medium hover:bg-app-hov focus-visible:bg-app-hov phone:min-h-app-touch phone:text-app-touch [&>svg]:size-4 [&>svg]:shrink-0 [&>svg]:text-app-mut",
              focus,
            )}
            data-choice={c.value}
            key={c.value}
            onClick={() => now.done(c.value)}
            type="button"
          >
            {c.mark}
            <span className="min-w-0 flex-1 truncate">{c.label}</span>
          </button>
        ))}
      </div>
    </Layer>
  );
}
