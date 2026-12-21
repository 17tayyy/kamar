import { expect, test } from "vitest";
import { editorLink, mergeRefusal, opensPr, quickActionOf, type GitView } from "./GitActionsControl";

const clean: GitView = {
  branch: "kamar/chat-a",
  base: "main",
  commits: [],
  uncommitted: { files: [], additions: 0, deletions: 0, more: 0 },
  pushed: false,
  up_to_date: false,
  in_turn: false,
  pr: null,
  message: "Greet by name",
};
const pr = { repo: "acme/api", number: 7, url: "https://github.com/acme/api/pull/7", state: "open", draft: true, merged: false, mergeable: true, ci: "success" };

test("the quick action is the next thing to do with the worktree, from committing to merging", () => {
  expect(quickActionOf(clean)).toBeNull();
  // kamar leaves out how many more files there are when there are none.
  const changed = { ...clean, uncommitted: { files: [{ path: "greet.sh", additions: 2, deletions: 1 }], additions: 2, deletions: 1 } };
  expect(quickActionOf(changed)).toMatchObject({ kind: "commit", disabled: undefined });
  expect(quickActionOf({ ...changed, in_turn: true })?.disabled).toBe("Claude is working: commit once its turn ends");
  const committed = { ...clean, commits: [{ sha: "abc1234", subject: "Greet by name" }] };
  expect(quickActionOf(committed)?.kind).toBe("pr");
  expect(quickActionOf({ ...committed, pr })?.kind).toBe("push");
  expect(quickActionOf({ ...committed, pr, up_to_date: true })?.kind).toBe("merge");
  expect(quickActionOf({ ...committed, pr: { ...pr, ci: "pending" }, up_to_date: true })?.kind).toBe("view");
  expect(quickActionOf({ ...committed, pr: { ...pr, merged: true, state: "merged" }, up_to_date: true })?.label).toBe("Merged");
});

test("once its pull request is merged or closed, a change after it opens a new one", () => {
  const merged = { ...pr, state: "closed", merged: true, draft: false, head_sha: "abc1234" };
  const committed = { ...clean, head: "abc1234", commits: [{ sha: "abc1234", subject: "Greet by name" }], up_to_date: true };
  expect(opensPr({ ...committed, pr: merged })).toBe(false);
  expect(quickActionOf({ ...committed, pr: merged })?.label).toBe("Merged");
  const more = { ...committed, head: "def5678", commits: [...committed.commits, { sha: "def5678", subject: "Greet louder" }], up_to_date: false };
  expect(opensPr({ ...more, pr: merged })).toBe(true);
  expect(quickActionOf({ ...more, pr: merged })).toMatchObject({ kind: "pr", label: "Create PR" });
  const closed = { ...pr, state: "closed", head_sha: "abc1234" };
  expect(opensPr({ ...committed, pr: closed })).toBe(true);
  expect(opensPr({ ...committed, pr })).toBe(false);
  expect(opensPr({ ...clean, pr: closed })).toBe(false);
  // While kamar cannot read it, it cannot tell whether one is open.
  const unread = { ...pr, state: "", merged: false, error: "github: 502 Bad Gateway" };
  expect(opensPr({ ...more, pr: unread })).toBe(false);
  expect(quickActionOf({ ...more, pr: unread, up_to_date: true })).toMatchObject({
    kind: "hint",
    disabled: "kamar cannot read the pull request on GitHub now: github: 502 Bad Gateway",
  });
  // One merged whose checks it cannot read is still merged.
  expect(opensPr({ ...more, pr: { ...merged, error: "github: reading the statuses: 403" } })).toBe(true);
});

test("a pull request merges only once its checks pass and GitHub can", () => {
  expect(mergeRefusal({ ...clean, pr })).toBeUndefined();
  expect(mergeRefusal({ ...clean, pr: { ...pr, ci: "failure" } })).toBe("Its checks failed");
  expect(mergeRefusal({ ...clean, pr: { ...pr, mergeable: false } })).toBe("GitHub cannot merge it yet");
  expect(mergeRefusal(clean)).toBe("GitHub cannot merge it yet");
  // With no checks yet, as right after it opens or on a repository whose checks skip drafts, only a draft goes on: to be
  // marked ready, which may start them.
  const ready = { ...pr, draft: false, ci: "none" };
  expect(mergeRefusal({ ...clean, pr: ready })).toBe("No check has run on it yet: merge it once they have run and passed");
  expect(quickActionOf({ ...clean, pr: ready, up_to_date: true })?.kind).toBe("view");
  expect(mergeRefusal({ ...clean, pr: { ...pr, ci: "none" } })).toBeUndefined();
  expect(mergeRefusal({ ...clean, pr: { ...ready, ci: "success" } })).toBeUndefined();
  // Once marked ready, it waits a moment for the checks skipped on the draft, and says so.
  const readying = { ...ready, ci: "pending", waits_until: "2026-03-01T09:01:30Z" };
  expect(mergeRefusal({ ...clean, pr: readying })).toBe("Now that it is ready, GitHub may run the checks it skipped on the draft: kamar waits a minute and a half for them");
  expect(quickActionOf({ ...clean, pr: readying, up_to_date: true })).toMatchObject({ kind: "hint", disabled: mergeRefusal({ ...clean, pr: readying }) });
  // Statuses kamar cannot read block it, and the app says why rather than offer it.
  const unread = { ...ready, ci: "success", error: "github: reading the statuses of acme/api@abc1234: 403 Forbidden" };
  expect(mergeRefusal({ ...clean, pr: unread })).toBe("kamar cannot read the pull request on GitHub now: github: reading the statuses of acme/api@abc1234: 403 Forbidden");
  expect(quickActionOf({ ...clean, pr: unread, up_to_date: true })).toMatchObject({ kind: "hint", disabled: mergeRefusal({ ...clean, pr: unread }) });
  expect(mergeRefusal({ ...clean, pr: { ...unread, draft: true } })).toBeDefined();
});

test("a file opens in the editor by its path where the worktree is", () => {
  expect(editorLink("vscode", "/data/chats/a/greet.sh", 3)).toBe("vscode://file/data/chats/a/greet.sh:3");
  expect(editorLink("cursor", "/data/chats/a")).toBe("cursor://file/data/chats/a");
  expect(editorLink("vscode", "/home/ada/chats/a/greet.sh", 3, "Ubuntu-24.04")).toBe("vscode://vscode-remote/wsl+Ubuntu-24.04/home/ada/chats/a/greet.sh:3");
  expect(editorLink("vscode", "/data/chats/a/notes#1.md", 2)).toBe("vscode://file/data/chats/a/notes%231.md:2");
  expect(editorLink("vscode", "/data/chats/a/my notes/50%.md")).toBe("vscode://file/data/chats/a/my%20notes/50%25.md");
});
