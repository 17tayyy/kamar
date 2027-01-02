import { useEffect, useReducer } from "react";
import { locale, t } from "~/i18n";
import { workdayOf, workdaysAgo } from "~/data/workday";
import { historySeenKey, store, stored, useStoredOf } from "~/lib/stored";

// What ended while the user was away: from when they left the history until they came back to it. Who comes back before
// three hours had not left, for what is there not to go as they read something else.
const stays = 3 * 3_600_000;
const minute = 60_000;
const day = 24 * 60 * minute;
// The most the history looks back for who comes back.
const week = 7 * day;

interface Seen {
  since: number;
  came: number;
  last: number;
}

// Until it is noted, when they came is the end of this minute, for it not to change with each look.
function seenBy(now: number): Seen {
  let seen: Partial<Seen> | undefined;
  try {
    seen = JSON.parse(stored(historySeenKey) || "{}") as Partial<Seen>;
  } catch {
    // What is kept is not of this.
  }
  const came = Math.ceil(now / minute) * minute;
  if (!seen?.last) return { since: 0, came, last: now };
  if (now - seen.last > stays) return { since: seen.last, came, last: seen.last };
  return { since: seen.since || 0, came: seen.came || seen.last, last: seen.last };
}

export interface Away {
  // since is when they left, or 0 for one who had not been at the history, and came when they were back.
  since: number;
  came: number;
}

export function useAway(): Away {
  const since = useStoredOf(() => seenBy(Date.now()).since);
  const came = useStoredOf(() => seenBy(Date.now()).came);
  return { since: since && Math.max(since, came - week), came };
}

// useSeen notes that the user is at the history while at says so: as it opens, and then as they do something, since a window
// can be left open with nobody there.
export function useSeen(at: boolean) {
  const [, redraw] = useReducer((n: number) => n + 1, 0);
  useEffect(() => {
    if (!at) return;
    let noted = 0;
    const note = () => {
      const now = Date.now();
      if (now - noted < minute / 2) return;
      noted = now;
      store(historySeenKey, JSON.stringify({ ...seenBy(now), last: now }));
    };
    note();
    const does = ["pointermove", "pointerdown", "keydown", "wheel", "focus"];
    does.forEach((what) => window.addEventListener(what, note, { passive: true }));
    // Left alone for long, what was new is no longer.
    const timer = window.setInterval(redraw, minute);
    return () => {
      does.forEach((what) => window.removeEventListener(what, note));
      window.clearInterval(timer);
    };
  }, [at]);
}

const hour = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" });
const weekday = new Intl.DateTimeFormat(locale, { weekday: "long", timeZone: "UTC" });

// clockOf is an hour with what goes before it in a sentence.
export const clockOf = (at: Date) => t(at.getHours() === 1 ? "history.clock.one" : "history.clock", { hour: hour.format(at) });

// awaySays is from when until when the user was away.
export function awaySays({ since, came }: Away) {
  const [left, back] = [new Date(since), new Date(came)];
  const days = workdaysAgo(left, back);
  if (days === 0) return t("history.away.today", { from: hour.format(left), to: hour.format(back) });
  if (days === 1) return t("history.away.yesterday", { clock: clockOf(left) });
  return days < 7 ? t("history.away.day", { day: weekday.format(new Date(workdayOf(left))) }) : t("history.away.week");
}
