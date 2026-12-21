import { expect, test } from "vitest";
import { editorLink, mergeRefusal, quickActionOf, type GitView } from "./GitActionsControl";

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

test("a pull request merges only once its checks pass and GitHub can", () => {
  expect(mergeRefusal({ ...clean, pr })).toBeUndefined();
  expect(mergeRefusal({ ...clean, pr: { ...pr, ci: "failure" } })).toBe("Its checks failed");
  expect(mergeRefusal({ ...clean, pr: { ...pr, mergeable: false } })).toBe("GitHub cannot merge it yet");
  expect(mergeRefusal(clean)).toBe("GitHub cannot merge it yet");
});

test("a file opens in the editor by its path where the worktree is", () => {
  expect(editorLink("vscode", "/data/chats/a/greet.sh", 3)).toBe("vscode://file/data/chats/a/greet.sh:3");
  expect(editorLink("cursor", "/data/chats/a")).toBe("cursor://file/data/chats/a");
  expect(editorLink("vscode", "/home/ada/chats/a/greet.sh", 3, "Ubuntu-24.04")).toBe("vscode://vscode-remote/wsl+Ubuntu-24.04/home/ada/chats/a/greet.sh:3");
});
