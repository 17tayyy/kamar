import { useCallback, useEffect, useState } from "react";
import { peek, seldom, watchAll } from "./api";
import type { Loaded } from "./live";

// size is how many of a list come each time.
const size = 60;

// opened and shown keep, for each list, how far the user opened it and what it last showed whole, so that coming back
// to the page shows what it had.
const opened = new Map<string, number>();
const shown = new Map<string, unknown[]>();

// pagesOf are the addresses of the pages of a list loaded so far and the next one to ask for, up to so many; whole says
// all of them are there, and more that kamar has others after them. idOf says where a page ended.
function pagesOf<T>(path: string, pages: number, idOf: (last: T) => string, get: (path: string) => Loaded) {
  const paths: string[] = [];
  const items: T[] = [];
  let after = "";
  for (let i = 0; i < pages; i++) {
    const page = `${path}&limit=${size}${after && "&after=" + encodeURIComponent(after)}`;
    paths.push(page);
    const { data, error } = get(page) as Loaded<T[]>;
    if (!data) return { paths, items, whole: false, more: true, error };
    items.push(...data);
    if (data.length < size) return { paths, items, whole: true, more: false, error };
    after = idOf(data[data.length - 1]);
  }
  return { paths, items, whole: true, more: true, error: undefined };
}

// usePaged is a list that comes a page at a time, kept up to date as far as the user opened it.
export function usePaged<T>(path: string, idOf: (last: T) => string) {
  const [pages, setPages] = useState(() => opened.get(path) ?? 1);
  useEffect(() => setPages(opened.get(path) ?? 1), [path]);
  const [, redraw] = useState(0);
  const now = pagesOf(path, pages, idOf, peek);
  if (now.whole) shown.set(path, now.items);
  const addresses = now.paths.join("\n");
  useEffect(() => watchAll(addresses.split("\n"), seldom / 4, () => redraw((n) => n + 1)), [addresses]);
  const more = useCallback(() => {
    if (!now.whole || !now.more) return;
    opened.set(path, pages + 1);
    setPages(pages + 1);
  }, [path, pages, now.whole, now.more]);
  return { items: now.whole ? now.items : (shown.get(path) as T[] | undefined), more: now.more, loading: !now.whole, error: now.error, loadMore: more };
}
