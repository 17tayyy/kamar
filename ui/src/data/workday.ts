import { peek } from "./api";
import type { FrameData } from "./frame";
import { kept } from "./kept";

// The day of the history, the board and the inbox, which goes from seven to seven where the settings say the user is,
// wherever the browser is: what ended at three in the night is of the day before. workdayOf in internal/api/history.go is
// kamar's side of it, and the frame says the hour and the zone.

const usual: NonNullable<FrameData["workday"]> = { starts: 7 };
const ruleNow = () => ((peek("/frame").data ?? kept("/frame")) as FrameData | undefined)?.workday ?? usual;

const how = { year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", hourCycle: "h23" } as const;
const clocks = new Map<string, Intl.DateTimeFormat>();

function clockIn(zone = "") {
  let clock = clocks.get(zone);
  if (!clock) {
    try {
      clock = new Intl.DateTimeFormat("en-US", { ...how, timeZone: zone || undefined });
    } catch {
      // A zone this browser does not know.
      clock = new Intl.DateTimeFormat("en-US", how);
    }
    clocks.set(zone, clock);
  }
  return clock;
}

const length = 86_400_000;
const since = (day: string) => Date.parse(day + "T00:00:00Z");

// workdayOf is the day something is of, as a date alone.
export function workdayOf(at: string | number | Date): string {
  const { starts, zone } = ruleNow();
  const of = Object.fromEntries(
    clockIn(zone)
      .formatToParts(new Date(at))
      .map((p) => [p.type, p.value]),
  );
  const date = `${of.year}-${of.month}-${of.day}`;
  return Number(of.hour) < starts ? new Date(since(date) - length).toISOString().slice(0, 10) : date;
}

// workdaysAgo is how many days before another something was, 0 for the same one.
export const workdaysAgo = (at: string | number | Date, from: string | number | Date = Date.now()) => Math.round((since(workdayOf(from)) - since(workdayOf(at))) / length);
export const isToday = (at: string | number | Date) => workdaysAgo(at) === 0;
