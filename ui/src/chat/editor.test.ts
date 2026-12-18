// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { Editor } from "@tiptap/core";
import { afterAll, afterEach, describe, expect, it } from "vitest";
import { extensions, menuAt, paragraphs, written } from "./editor";

let editor: Editor;
const box = (text = "") => (editor = new Editor({ element: document.createElement("div"), extensions: extensions(() => ""), content: paragraphs(text) }));
afterEach(() => editor.destroy());
// An editor still looks at its page a moment after it closes, which has to be there.
afterAll(() => new Promise<void>((done) => setTimeout(done, 50)));

const mention = { kind: "task", id: "ab12cd34", title: "Fix the cart total" } as const;

describe("written", () => {
  it("gives back the text as it was written, with its empty lines", () => {
    const text = "one\n\n  two\nthree";
    expect(written(box(text).state.doc)).toEqual({ text, mentions: [] });
  });

  it("says each mention by its short name, and which they are", () => {
    box("See ").commands.focus("end");
    editor.commands.insertContent([
      { type: "mention", attrs: mention },
      { type: "text", text: " now" },
    ]);
    expect(written(editor.state.doc)).toEqual({ text: "See @Fix the cart total now", mentions: [mention] });
  });
});

it("puts the mentions of a message said before back in its text", () => {
  box();
  const text = "Compare @#7 with @Fix the cart total";
  const mentions = [{ kind: "pull", id: "acme/shop#7", title: "Show the total" } as const, mention];
  editor.commands.setContent(paragraphs(text, mentions));
  expect(written(editor.state.doc)).toEqual({ text, mentions });
});

describe("menuAt", () => {
  it("finds the trigger where it is in the document, also after a mention", () => {
    box("first\nSee ").commands.focus("end");
    editor.commands.insertContent([
      { type: "mention", attrs: mention },
      { type: "text", text: " and @car" },
    ]);
    const menu = menuAt(editor)!;
    expect(menu).toMatchObject({ kind: "mention", query: "car" });
    expect(editor.state.doc.textBetween(menu.from, menu.to)).toBe("@car");
  });

  it("finds a command at the start of the message and after a word", () => {
    box("\n/com").commands.focus("end");
    expect(menuAt(editor)).toMatchObject({ kind: "slash", query: "com" });
    box("Use /com").commands.focus("end");
    expect(menuAt(editor)).toMatchObject({ kind: "slash", query: "com" });
  });

  it("opens none with text selected", () => {
    box("/com").commands.selectAll();
    expect(menuAt(editor)).toBeNull();
  });
});
