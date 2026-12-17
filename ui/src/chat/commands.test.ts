import { expect, test } from "vitest";
import { searchCommands } from "./commands";

const commands = [
  { name: "compact", description: "Free up context by summarizing the conversation" },
  { name: "code-review", description: "Review the current diff" },
  { name: "kamar:maintain-brain", description: "Keep the notes tidy" },
  { name: "review", description: "Review a pull request" },
];
const names = (q: string) => searchCommands(commands, q).map((c) => c.name);

test("with nothing written, every command is offered in Claude's order", () => {
  expect(names("")).toEqual(commands.map((c) => c.name));
});

test("the name comes first, then a word of it, then what it does", () => {
  expect(names("review")).toEqual(["review", "code-review"]);
  expect(names("maintain")).toEqual(["kamar:maintain-brain"]);
  expect(names("context")).toEqual(["compact"]);
  expect(names("notes")).toEqual(["kamar:maintain-brain"]);
});

test("letters in order find a name, and nothing else matches", () => {
  expect(names("cdrv")).toEqual(["code-review"]);
  expect(names("xyz")).toEqual([]);
});
