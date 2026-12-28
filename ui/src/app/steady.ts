import { useRef } from "react";

// useSteady gives each item of a list a key that stays when one of its parts changes, for the field in use not to be lost.
// same are the ways in which one is the one it was, the surest first.
export function useSteady<T>(items: T[], same: ((a: T, b: T) => boolean)[]): number[] {
  const had = useRef<{ key: number; item: T }[]>([]);
  const next = useRef(0);
  const left = [...had.current];
  const keys: (number | undefined)[] = items.map(() => undefined);
  const [surest, ...others] = same;
  const take = (item: T, is: (a: T, b: T) => boolean) => {
    const i = left.findIndex((x) => is(x.item, item));
    return i < 0 ? undefined : left.splice(i, 1)[0].key;
  };
  items.forEach((item, i) => (keys[i] = take(item, surest)));
  items.forEach((item, i) => {
    for (const is of others) keys[i] ??= take(item, is);
  });
  const all = keys.map((key) => key ?? next.current++);
  had.current = items.map((item, i) => ({ key: all[i], item }));
  return all;
}
