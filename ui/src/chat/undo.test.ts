// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { getSchema } from "@tiptap/core";
import Document from "@tiptap/extension-document";
import Paragraph from "@tiptap/extension-paragraph";
import Text from "@tiptap/extension-text";
import { history, undo } from "@tiptap/pm/history";
import { EditorState, type Transaction } from "@tiptap/pm/state";
import { expect, it } from "vitest";
import { groupUndo, undoPause, type ChangeKind } from "./undo";

function box() {
  let clock = 0;
  let previous: ChangeKind | null = null;
  let state = EditorState.create({ schema: getSchema([Document, Paragraph, Text]), plugins: [history({ newGroupDelay: undoPause })] });
  const dispatch = (tr: Transaction) => {
    clock += 80;
    tr.setTime(clock);
    previous = groupUndo(tr, previous);
    state = state.apply(tr);
  };
  const api = {
    text: () => state.doc.textContent,
    type: (s: string) => {
      for (const letter of s) dispatch(state.tr.insertText(letter));
      return api;
    },
    backspace: (n: number) => {
      for (let i = 0; i < n; i += 1) dispatch(state.tr.delete(state.selection.from - 1, state.selection.from));
      return api;
    },
    paste: (s: string) => {
      dispatch(state.tr.insertText(s).setMeta("uiEvent", "paste"));
      return api;
    },
    undo: () => {
      undo(state, dispatch);
      return api;
    },
  };
  return api;
}

it("starts a new step when typing turns into deleting, and back", () => {
  const b = box().type("hello world").backspace(5).type("there");
  expect(b.text()).toBe("hello there");
  expect(b.undo().text()).toBe("hello ");
  expect(b.undo().text()).toBe("hello world");
  expect(b.undo().text()).toBe("");
});

it("gives a paste its own step", () => {
  const b = box().type("see ").paste("pasted text").type(" ok");
  expect(b.undo().text()).toBe("see pasted text");
  expect(b.undo().text()).toBe("see ");
});
