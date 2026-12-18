import { expect, test } from "vitest";
import { mentionName, splitMentions, withMentions, type Mention } from "./mention";

const mentions: Mention[] = [
  { kind: "task", id: "ab12cd34", title: 'Fix the "cart" total' },
  { kind: "pull", id: "acme/shop#7", title: "Show the total" },
  { kind: "note", id: "projects/shop/cart-total.md", title: "How totals round" },
];

// The current web writes and reads this same text, and kamar keeps it: it must not change.
const kept = `Look at these

<kamar-mentions>
The user points at these in kamar; read each with kamar's tool named, or at its path:
- task "ab12cd34" "Fix the \\"cart\\" total": get_task {"id":"ab12cd34"} · GET /api/tasks/ab12cd34
- pull "acme/shop#7" "Show the total": get_pull {"repo":"acme/shop","number":7} · GET /api/pulls/acme/shop/7
- note "projects/shop/cart-total.md" "How totals round": read_note {"note":"projects/shop/cart-total.md"} · the note projects/shop/cart-total.md
</kamar-mentions>`;

test("the mentions go after the text as the current web writes them, each once", () => {
  expect(withMentions("Look at these\n", [...mentions, mentions[0]])).toBe(kept);
  expect(withMentions("Nothing to point at", [])).toBe("Nothing to point at");
});

test("the thread reads them back from a message kept before", () => {
  expect(splitMentions(kept)).toEqual({ text: "Look at these", mentions });
  expect(splitMentions("Only <kamar-mentions> in words")).toEqual({ text: "Only <kamar-mentions> in words", mentions: [] });
});

test("a mention has a short name in the text", () => {
  expect(mentions.map(mentionName)).toEqual(['Fix the "cart" total', "#7", "cart-total"]);
});
