import { useEffect, useRef } from "react";
import { seldom, watchAll } from "~/data/api";

// useWatched keeps up to date the pages that came one after another. Each is watched for as long as it is there, so that
// one more does not ask for all of them again.
export function useWatched(paths: string[], redraw: () => void) {
  const watched = useRef(new Map<string, () => void>());
  useEffect(() => {
    const all = watched.current;
    for (const path of paths) if (!all.has(path)) all.set(path, watchAll([path], seldom, redraw));
    for (const [path, stop] of all) {
      if (paths.includes(path)) continue;
      stop();
      all.delete(path);
    }
  }, [paths, redraw]);
  useEffect(() => {
    const all = watched.current;
    return () => {
      all.forEach((stop) => stop());
      all.clear();
    };
  }, []);
}
