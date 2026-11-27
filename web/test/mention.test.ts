import assert from "node:assert/strict";
import { test } from "node:test";
import { mentionLine, mentionName, mentionQuery, mentionRef, pickMention, splitMentions, withMentions, type Mention } from "../src/mention.ts";

const task: Mention = {
  kind: "task",
  id: "3f2a9c1e",
  title: 'Fix the "login" page',
};
const pull: Mention = {
  kind: "pull",
  id: "acme/api#42",
  title: "Faster search",
};
const release: Mention = {
  kind: "release",
  id: "acme/api@v1.4.0",
  title: "v1.4.0",
};
const note: Mention = {
  kind: "note",
  id: "projects/api/deploys-need-a-tag.md",
  title: "Deploys need a tag",
};

test("each mention reaches Claude with kamar's tool that reads it and its path", () => {
  assert.deepEqual(mentionRef(task), {
    tool: "get_task",
    args: { id: "3f2a9c1e" },
    path: "/api/tasks/3f2a9c1e",
    link: "/tasks/3f2a9c1e",
  });
  assert.deepEqual(mentionRef(pull), {
    tool: "get_pull",
    args: { repo: "acme/api", number: 42 },
    path: "/api/pulls/acme/api/42",
    link: "/pulls/acme/api/42",
  });
  assert.deepEqual(mentionRef(release), {
    tool: "list_releases",
    args: { repo: "acme/api" },
    path: "/api/releases/acme/api/v1.4.0",
    link: "/releases/acme/api/v1.4.0",
  });
  assert.equal(mentionRef(note).tool, "read_note");
  assert.equal(mentionRef(note).path, "projects/api/deploys-need-a-tag.md");
  assert.equal(mentionLine(task), '- task "3f2a9c1e" "Fix the \\"login\\" page": get_task {"id":"3f2a9c1e"} · GET /api/tasks/3f2a9c1e');
  assert.equal(
    mentionLine(note),
    '- note "projects/api/deploys-need-a-tag.md" "Deploys need a tag": read_note {"note":"projects/api/deploys-need-a-tag.md"} · the note projects/api/deploys-need-a-tag.md',
  );
});

test("what is sent holds the text and a block of what it mentions, which the thread takes off again", () => {
  const sent = withMentions("why did @Fix the login fail?\n", [task, pull, task, release, note]);
  assert.ok(sent.startsWith("why did @Fix the login fail?\n\n<kamar-mentions>\n"));
  assert.ok(sent.endsWith("</kamar-mentions>"));
  assert.equal(sent.split("\n- task").length, 2, "a mention made twice goes once");
  assert.deepEqual(splitMentions(sent), {
    text: "why did @Fix the login fail?",
    mentions: [task, pull, release, note],
  });
  assert.equal(withMentions("only text", []), "only text");
  assert.deepEqual(splitMentions(withMentions("", [pull])), {
    text: "",
    mentions: [pull],
  });
});

test("a message that only looks like it has mentions keeps its text", () => {
  for (const text of ["no block here", "<kamar-mentions>\nnothing that reads\n</kamar-mentions>", "</kamar-mentions>"]) {
    assert.deepEqual(splitMentions(text), { text, mentions: [] });
  }
});

test("an @ starts a mention at the start of the text or after a space, up to the caret", () => {
  assert.deepEqual(mentionQuery("@", 1), { start: 0, query: "" });
  assert.deepEqual(mentionQuery("look at @fix log", 16), {
    start: 8,
    query: "fix log",
  });
  assert.deepEqual(mentionQuery("look at @fix log and more", 12), {
    start: 8,
    query: "fix",
  });
  assert.equal(mentionQuery("mail me at me@example.com", 25), null);
  assert.equal(mentionQuery("@first\nline", 11), null);
  assert.equal(mentionQuery("@ fix", 5), null);
  assert.equal(mentionQuery("@a  b", 5), null);
  assert.equal(mentionQuery("no mention", 10), null);
});

test("picking a mention leaves its short name where it was written", () => {
  const text = "look at @fix and tell me";
  const q = mentionQuery(text, 12)!;
  assert.deepEqual(pickMention(text, q, task), {
    text: 'look at @Fix the "login" page and tell me',
    caret: 30,
  });
  assert.equal(mentionName(pull), "#42");
  assert.equal(mentionName(release), "v1.4.0");
  assert.equal(mentionName(note), "deploys-need-a-tag");
  assert.equal(mentionName({ kind: "task", id: "abc", title: "" }), "abc");
});
