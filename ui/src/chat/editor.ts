// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { Extension, Node, type Editor } from "@tiptap/core";
import Document from "@tiptap/extension-document";
import HardBreak from "@tiptap/extension-hard-break";
import Paragraph from "@tiptap/extension-paragraph";
import Text from "@tiptap/extension-text";
import { Placeholder, UndoRedo } from "@tiptap/extensions";
import { Plugin } from "@tiptap/pm/state";
import type { Node as Doc } from "@tiptap/pm/model";
import { mentionName, type Mention } from "./mention";
import { detectTrigger, startsPrompt, type Trigger } from "./trigger";
import { groupUndo, undoPause, type ChangeKind } from "./undo";

// The box is plain text in paragraphs, as it goes to Claude, with each mention as one piece of it.
const MentionNode = Node.create({
  name: "mention",
  group: "inline",
  inline: true,
  atom: true,
  addAttributes: () => ({ kind: { default: "task" }, id: { default: "" }, title: { default: "" } }),
  parseHTML: () => [{ tag: "span[data-mention]", getAttrs: (el) => ({ kind: el.dataset.mention, id: el.dataset.id, title: el.title }) }],
  renderHTML: ({ node }) => [
    "span",
    { "data-mention": node.attrs.kind, "data-id": node.attrs.id, title: node.attrs.title, class: "rounded bg-info/12 px-1 py-0.5 font-medium text-info-foreground" },
    "@" + mentionName(node.attrs as Mention),
  ],
  renderText: ({ node }) => "@" + mentionName(node.attrs as Mention),
});

const UndoGroups = Extension.create({
  name: "undoGroups",
  addProseMirrorPlugins() {
    let previous: ChangeKind | null = null;
    return [
      new Plugin({
        filterTransaction: (tr) => {
          previous = groupUndo(tr, previous);
          return true;
        },
      }),
    ];
  },
});

export const extensions = (placeholder: () => string) => [
  Document,
  Paragraph,
  Text,
  HardBreak,
  MentionNode,
  UndoGroups,
  UndoRedo.configure({ newGroupDelay: undoPause }),
  Placeholder.configure({ placeholder }),
];

// written is what the box says: its text, with each mention by its short name, and the mentions in it.
export function written(doc: Doc): { text: string; mentions: Mention[] } {
  const mentions: Mention[] = [];
  const text = doc.textBetween(0, doc.content.size, "\n", (node) => {
    if (node.type.name !== "mention") return "\n";
    const { kind, id, title } = node.attrs as Mention;
    mentions.push({ kind, id, title });
    return "@" + mentionName({ kind, id, title });
  });
  return { text, mentions };
}

// paragraphs are the content of a box that says text, where each of the mentions is a piece again.
export function paragraphs(text: string, mentions: Mention[] = []) {
  const pieces = (line: string, left: Mention[]): object[] => {
    if (!line) return [];
    const [mention, ...rest] = left;
    if (!mention) return [{ type: "text", text: line }];
    return line.split("@" + mentionName(mention)).flatMap((part, i) => [...(i ? [{ type: "mention", attrs: mention }] : []), ...pieces(part, rest)]);
  };
  return { type: "doc", content: text.split("\n").map((line) => ({ type: "paragraph", content: pieces(line, mentions) })) };
}

export interface Menu extends Trigger {
  // from and to are where the trigger is in the document, and first says the message starts with it.
  from: number;
  to: number;
  first: boolean;
}

// menuAt is the menu the caret opens, with none while some text is selected.
export function menuAt(editor: Editor): Menu | null {
  const { $from, empty } = editor.state.selection;
  if (!empty || !$from.parent.isTextblock) return null;
  // Each letter and each piece is one place in the document, and one letter here.
  const line = $from.parent.textBetween(0, $from.parent.content.size, undefined, (node) => (node.type.name === "hardBreak" ? "\n" : "\ufffc"));
  const trigger = detectTrigger(line, $from.parentOffset);
  if (!trigger) return null;
  const block = $from.start();
  const before = editor.state.doc.textBetween(0, block + trigger.start, "\n", "\ufffc");
  return { ...trigger, from: block + trigger.start, to: block + trigger.end, first: startsPrompt(before, { start: before.length }) };
}
