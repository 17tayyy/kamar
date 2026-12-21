import { expect, test } from "vitest";
import * as brain from "./brain";
import * as connections from "./connections";
import * as performance from "./performance";
import * as pulls from "./pulls";
import * as schedules from "./schedules";
import * as settings from "./settings";
import * as timeline from "./timeline";
import * as turn from "./turn";
import * as work from "./work";

test("no word is in two files, where the last would change the other's pages", () => {
  for (const lang of ["en", "es"] as const) {
    const keys = [brain, connections, performance, pulls, schedules, settings, timeline, turn, work].flatMap((words) => Object.keys(words[lang]));
    expect(keys.filter((key, i) => keys.indexOf(key) !== i)).toEqual([]);
  }
});
