// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { describe, expect, it } from "vitest";
import { historyOf, step, type Position } from "./history";

const entries = historyOf([
  { id: "m1", prompt: "first" },
  { id: "m2", prompt: "second" },
  { id: "m3", prompt: "third" },
]);
const back = (position: Position | null, current: string) => step("back", entries, position, current);
const forward = (position: Position | null, current: string) => step("forward", entries, position, current);

describe("historyOf", () => {
  it("leaves out the empty ones and keeps the latest of two alike in a row", () => {
    const said = historyOf([
      { id: "m1", prompt: "go" },
      { id: "m2", prompt: "go" },
      { id: "m3", prompt: " " },
      { id: "m4", prompt: "stop" },
    ]);
    expect(said.map((e) => e.id)).toEqual(["m2", "m4"]);
  });
});

describe("step", () => {
  it("walks back from the newest entry, and stops at the oldest", () => {
    const first = back(null, "");
    expect(first).toEqual({ position: { id: "m3", recalled: "third" }, prompt: "third" });
    expect(back(first!.position, "third")?.prompt).toBe("second");
    expect(back({ id: "m1", recalled: "first" }, "first")).toBeNull();
  });

  it("walks forward and empties the box past the newest entry", () => {
    const newer = forward({ id: "m2", recalled: "second" }, "second");
    expect(newer?.prompt).toBe("third");
    expect(forward(newer!.position, "third")).toEqual({ position: null, prompt: "" });
  });

  it("treats an edited recall as a fresh draft", () => {
    const position = { id: "m3", recalled: "third" };
    expect(back(position, "third edited")).toBeNull();
    expect(forward(position, "third edited")).toBeNull();
    expect(back(position, "")?.position).toEqual(position);
  });
});
