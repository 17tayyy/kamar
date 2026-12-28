import { useEffect, useMemo } from "react";
import { built } from "~/version";
import { load, useData } from "./api";
import type { Loaded } from "./live";

// What kamar last answered to the frame and the pages of the new app, kept on this device for them to open with it at
// once. An answer of another version of kamar is not read: its shape may be another.
const prefix = "kamar.kept:";
// The browser gives the app a few megabytes for everything: an answer over this is asked for each time.
const most = 1_000_000;

// secretName are the fields that would hold a secret: no answer the app keeps has one, and none is ever written.
const secretName = /(^|_)(token|password|passphrase|private_?key|api_?key|access_?key|client_?secret|secret_?value|authorization|cookie)s?$/i;

// holdsText tells a secret from a count, as the tokens a task used.
const holdsText = (value: unknown): boolean => typeof value === "string" || (!!value && typeof value === "object" && Object.values(value).some(holdsText));
const withoutSecrets = (key: string, value: unknown) => (secretName.test(key) && holdsText(value) ? undefined : value);

export function keep(path: string, data: unknown) {
  try {
    const text = JSON.stringify({ built, data }, withoutSecrets);
    if (text.length > most) localStorage.removeItem(prefix + path);
    else localStorage.setItem(prefix + path, text);
  } catch {
    // Without room or storage, the page asks for it the next time.
  }
}

export function kept<T>(path: string): T | undefined {
  try {
    const was = JSON.parse(localStorage.getItem(prefix + path) || "null") as { built: string; data: T } | null;
    return was?.built === built ? was.data : undefined;
  } catch {
    return undefined;
  }
}

// forgetKept takes everything kept off this device, as when it is unpaired.
export function forgetKept() {
  try {
    for (const key of Object.keys(localStorage)) if (key.startsWith(prefix)) localStorage.removeItem(key);
  } catch {
    // Nothing is kept where storage does not work.
  }
}

export type Kept<T> = Loaded<T> & { fresh: boolean };

// useKept is what a path answers, kept up to date, and what this device kept of it until kamar answers. fresh says
// kamar answered since the app opened, and an error beside the data that the data may be old. A null path is of a page
// that asks for nothing, and what is asked for with keeps off is not kept, as what a filter finds.
export function useKept<T>(path: string | null, pace: number, keeps = true): Kept<T> {
  const live = useData<T>(path, pace);
  const before = useMemo(() => (path ? kept<T>(path) : undefined), [path]);
  const fresh = live.data !== undefined;
  useEffect(() => {
    if (path && keeps && live.data !== undefined) keep(path, live.data);
  }, [path, live.data, keeps]);
  useEffect(() => {
    if (live.status === 401) forgetKept();
  }, [live.status]);
  return { ...live, data: fresh ? live.data : before, fresh };
}

// useAhead loads the paths behind what the user looks at, one at a time, once ready.
export function useAhead(paths: string[], ready: boolean) {
  const all = paths.join("\n");
  useEffect(() => {
    if (!ready || !all) return;
    let gone = false;
    void (async () => {
      for (const path of all.split("\n")) {
        if (gone) return;
        const { data } = await load(path);
        if (data !== undefined) keep(path, data);
      }
    })();
    return () => {
      gone = true;
    };
  }, [all, ready]);
}
