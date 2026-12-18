import { expect, it } from "vitest";
import { boxOf, change, send, write, writtenIn } from "./outbox";

const line = (text: string) => ({ type: "paragraph", content: [{ type: "text", text }] });
const file = (name: string) => ({ id: name, name, type: "text/plain", data: "", size: 1 });

// sending has a message leave the box of a draft, and says how it goes when asked.
function sending(draft: string) {
  write(draft, [line("one"), line("two")]);
  let went = () => {};
  let failed = (_: Error) => {};
  const done = send(
    draft,
    { text: "one\ntwo", files: [file("a.txt")], content: writtenIn(draft) },
    () =>
      new Promise((yes, no) => {
        went = yes;
        failed = no;
      }),
  );
  return { done, went: () => went(), failed: (why: string) => failed(new Error(why)) };
}

it("takes the message out of the box and of this device only once it got there", async () => {
  const on = sending("goes");
  expect(writtenIn("goes")).toEqual([]);
  expect(localStorage.getItem("kamar.draft.goes")).toContain("two");
  write("goes", [line("three")]);
  expect(writtenIn("goes")).toEqual([line("three")]);
  on.went();
  await on.done;
  expect(boxOf("goes")).toEqual({ files: [], going: undefined, failed: "" });
  expect(writtenIn("goes")).toEqual([line("three")]);
  expect(localStorage.getItem("kamar.draft.goes")).not.toContain("two");
});

it("puts a message that did not go back before what was written since, with its files and why", async () => {
  const on = sending("stays");
  write("stays", [line("three")]);
  change("stays", { files: [file("b.txt")] });
  on.failed("no room");
  await on.done;
  expect(writtenIn("stays")).toEqual([line("one"), line("two"), line("three")]);
  expect(boxOf("stays")).toEqual({ files: [file("a.txt"), file("b.txt")], going: undefined, failed: "no room" });
});
