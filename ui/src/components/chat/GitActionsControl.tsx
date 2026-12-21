// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { ChevronDownIcon, CloudUploadIcon, ExternalLinkIcon, GitCommitIcon, GitMergeIcon, GitPullRequestIcon, InfoIcon, SquareArrowOutUpRightIcon, XIcon } from "lucide-react";
import { createContext, useEffect, useMemo, useRef, useState } from "react";
import type { OpenChat } from "~/chat/types";
import { Button } from "~/components/ui/button";
import { Menu, MenuItem, MenuPopup, MenuTrigger } from "~/components/ui/menu";
import { Hint } from "~/components/ui/tooltip";
import { toast } from "~/components/Toast";
import { act } from "~/data/act";
import { api, ApiError, seldom, useData } from "~/data/api";
import { t } from "~/i18n";
import { useEscape } from "~/lib/escape";
import { cn } from "~/lib/utils";

// GitView is where the worktree of a conversation stands, as GET /api/chats/{id}/git says.
export interface GitView {
  branch: string;
  head?: string;
  base: string;
  commits: { sha: string; subject: string }[];
  uncommitted: { files: { path: string; additions: number; deletions: number }[]; additions: number; deletions: number; more?: number };
  pushed: boolean;
  up_to_date: boolean;
  folder?: string;
  wsl?: string;
  in_turn: boolean;
  pr: null | {
    repo: string;
    number: number;
    url: string;
    state: string;
    draft: boolean;
    merged: boolean;
    head_sha?: string;
    mergeable?: boolean | null;
    ci: string;
    // waits_until is until when kamar waits for the checks skipped on the draft, once it marked it ready.
    waits_until?: string;
    // error says why kamar could not read it, or all its checks, on GitHub.
    error?: string;
  };
  message: string;
  unread?: string;
  unread_code?: string;
}

type QuickAction = { kind: "commit" | "push" | "pr" | "merge" | "view" | "hint"; label: string; disabled?: string };

// quickActionOf is the one thing to do next with the worktree, as T3 Code's resolveQuickAction picks it.
export function quickActionOf(g: GitView): QuickAction | null {
  if (g.unread) return { kind: "hint", label: t("git.commit"), disabled: t("git.unread", { why: g.unread }) };
  const changes = g.uncommitted.files.length + (g.uncommitted.more || 0) > 0;
  const pr = g.pr;
  if (changes) return { kind: "commit", label: t("git.commit"), disabled: g.in_turn ? t("git.inTurn") : undefined };
  if (opensPr(g)) return { kind: "pr", label: t("git.createPr") };
  if (pr?.merged) return { kind: "view", label: t("git.merged") };
  if (pr && pr.state === "open" && !g.up_to_date) return { kind: "push", label: t("git.push") };
  if (pr?.error) return { kind: "hint", label: t("git.merge"), disabled: t("git.prUnread", { why: pr.error }) };
  if (pr?.waits_until && pr.ci === "pending") return { kind: "hint", label: t("git.merge"), disabled: t("git.ci.readying") };
  if (pr && !mergeRefusal(g)) return { kind: "merge", label: t("git.merge") };
  if (pr) return { kind: "view", label: t("git.viewPr") };
  return null;
}

// opensPr says whether a pull request can be opened of the worktree's branch: it has commits and none open, either
// because it never had one, because the one it had was closed, or because it was merged before the commits it has now.
// While kamar cannot read the one it had, it cannot tell.
export function opensPr(g: GitView): boolean {
  const pr = g.pr;
  if (g.commits.length === 0) return false;
  if (!pr) return true;
  if (!pr.state || pr.state === "open") return false;
  return !pr.merged || (!!g.head && !!pr.head_sha && g.head !== pr.head_sha);
}

// mergeRefusal says why the pull request cannot be merged now, or nothing when it can. A draft can, as kamar marks it
// ready for review first, which may start the checks its repository skips on drafts, and merges it when asked again.
export function mergeRefusal(g: GitView): string | undefined {
  const pr = g.pr;
  if (pr?.error) return t("git.prUnread", { why: pr.error });
  if (!pr || pr.state !== "open" || pr.merged) return t("git.notMergeable");
  if (pr.ci === "pending") return t(pr.waits_until ? "git.ci.readying" : "git.ci.pending");
  if (pr.ci === "failure") return t("git.ci.failure");
  if (pr.mergeable === false) return t("git.notMergeable");
  if (pr.draft) return undefined;
  if (pr.ci === "none") return t("git.ci.none");
  if (pr.ci !== "success") return t("git.notMergeable");
  return undefined;
}

// explained is the error of a git action, told in the user's language when kamar says why it refused it.
function explained(e: unknown, branch: string, base: string): unknown {
  if (!(e instanceof ApiError)) return e;
  const code = e.data.code;
  if (code === "other_branch") return new Error(t("git.refused.otherBranch", { branch }));
  if (code === "other_upstream") return new Error(t("git.refused.otherUpstream"));
  if (code === "rebase_failed") return new Error(t("git.refused.rebase", { base, why: e.message }));
  if (code === "no_checks") return new Error(t("git.ci.none"));
  return e;
}

const editors = [
  { id: "vscode", name: "VS Code" },
  { id: "cursor", name: "Cursor" },
] as const;

const editorKey = "kamar.editor";

// preferredEditor is the editor the user last opened a worktree in, VS Code until they pick one.
export function preferredEditor(): string {
  const was = typeof localStorage === "undefined" ? null : localStorage.getItem(editorKey);
  return editors.some((e) => e.id === was) ? was! : "vscode";
}

// useEditorLink is how a file of a conversation's worktree opens in the user's editor, when the worktree is on one of
// their computers; on kamar's server, or before kamar says where the worktree is, there is none.
export function useEditorLink(chat: Pick<OpenChat, "id" | "machine" | "worktree" | "lost">): EditorLink | undefined {
  const { data: git } = useData<GitView>(chat.worktree && !chat.lost ? `/chats/${chat.id}/git` : null, seldom);
  const folder = chat.machine ? git?.folder : undefined;
  const wsl = git?.wsl;
  return (
    useMemo(
      () => folder && ((path: string, line?: number) => editorLink(preferredEditor(), folder.replace(/\/$/, "") + "/" + path.replace(/^\//, ""), line, wsl)),
      [folder, wsl],
    ) || undefined
  );
}

type EditorLink = (path: string, line?: number) => string;

// EditorLinkCtx is useEditorLink of the conversation on screen, for its thread.
export const EditorLinkCtx = createContext<EditorLink | undefined>(undefined);

// editorLink is the address that opens path in the editor, on the computer the browser is on; through WSL when the
// path is in the distribution wsl. Each part of the path is encoded, so that a name such as notes#1.md stays whole.
export const editorLink = (editor: string, path: string, line?: number, wsl?: string) =>
  `${editor}://${wsl ? "vscode-remote/wsl+" + encodeURIComponent(wsl) : "file"}${path.startsWith("/") ? "" : "/"}${path
    .split("/")
    .map(encodeURIComponent)
    .join("/")}${line ? ":" + line : ""}`;

function GitActionItemIcon({ kind, className = "size-3.5" }: { kind: QuickAction["kind"]; className?: string }) {
  if (kind === "commit") return <GitCommitIcon className={className} />;
  if (kind === "push") return <CloudUploadIcon className={className} />;
  if (kind === "merge") return <GitMergeIcon className={className} />;
  if (kind === "hint") return <InfoIcon className={className} />;
  return <GitPullRequestIcon className={className} />;
}

// GitActionsControl commits a conversation's worktree, pushes it and opens its draft pull request, merges that once its
// checks pass, and opens the worktree in an editor, from the header of the conversation.
export function GitActionsControl({ chat }: { chat: OpenChat }) {
  const { data: git, reload } = useData<GitView>(chat.worktree && !chat.lost ? `/chats/${chat.id}/git` : null, seldom);
  const [dialog, setDialog] = useState<"commit" | "merge" | null>(null);
  const [busy, setBusy] = useState(false);
  const running = !!chat.running;
  const was = useRef(running);
  useEffect(() => {
    if (was.current && !running) reload();
    was.current = running;
  }, [running, reload]);
  // Once kamar stops waiting for the checks of a pull request it marked ready, it may merge.
  const waits = git?.pr?.waits_until;
  useEffect(() => {
    if (!waits) return;
    const left = Date.parse(waits) - Date.now();
    const timer = setTimeout(reload, Math.max(left, 0) + 1_000);
    return () => clearTimeout(timer);
  }, [waits, reload]);
  if (!git?.uncommitted) return null;
  const quick = quickActionOf(git);
  const pr = git.pr;
  const run = (path: string, says: string, body: unknown = {}) => {
    setBusy(true);
    const ask = async () => {
      const done = await api<{ ready?: boolean }>(`/chats/${chat.id}/${path}`, body).catch((e: unknown) => {
        throw explained(e, `kamar/chat-${chat.id}`, git.base);
      });
      if (done.ready && pr) toast(t("git.readied", { n: pr.number }), { kind: "info" });
    };
    void act(ask, { says }).then(() => {
      setBusy(false);
      reload();
    });
  };
  const doQuick = (kind: QuickAction["kind"]) => {
    if (kind === "commit") setDialog("commit");
    else if (kind === "merge") setDialog("merge");
    else if (kind === "pr" || kind === "push") run("pr", t("git.pushing"));
    else if (kind === "view" && pr) window.open(pr.url, "_blank", "noopener");
  };
  const changes = git.uncommitted.files.length + (git.uncommitted.more || 0) > 0;
  const refusal = mergeRefusal(git);
  const onServer = !chat.machine;
  return (
    <div aria-label={t("git.actions")} className="flex items-center" data-slot="git-actions" role="group">
      {quick && (
        <Hint label={quick.disabled || quick.label}>
          <Button
            aria-disabled={!!quick.disabled || busy}
            className="rounded-e-none"
            data-quick={quick.kind}
            onClick={() => !quick.disabled && !busy && doQuick(quick.kind)}
            size="sm"
            variant="ghost-muted"
          >
            <GitActionItemIcon kind={quick.kind} />
            <span>{quick.label}</span>
          </Button>
        </Hint>
      )}
      {quick && <span aria-hidden="true" className="h-4 w-px bg-border" />}
      <Menu>
        <Hint label={t("git.options")}>
          <MenuTrigger
            render={
              <Button aria-label={t("git.options")} className={cn(quick && "rounded-s-none")} disabled={busy} size="icon-sm" variant="ghost-muted">
                <ChevronDownIcon aria-hidden="true" className="size-3.5" />
              </Button>
            }
          />
        </Hint>
        <MenuPopup align="end">
          <MenuItem disabled={!changes || git.in_turn} onClick={() => setDialog("commit")}>
            <GitCommitIcon />
            {t("git.commit")}
          </MenuItem>
          <MenuItem disabled={!pr || pr.state !== "open" || git.up_to_date} onClick={() => run("pr", t("git.pushing"))}>
            <CloudUploadIcon />
            {t("git.push")}
          </MenuItem>
          <MenuItem disabled={!opensPr(git)} onClick={() => run("pr", t("git.pushing"))}>
            <GitPullRequestIcon />
            {t("git.createPr")}
          </MenuItem>
          <MenuItem disabled={!!refusal} onClick={() => setDialog("merge")} title={refusal}>
            <GitMergeIcon />
            {t("git.merge")}
          </MenuItem>
          {pr && (
            <MenuItem render={<a href={pr.url} rel="noreferrer" target="_blank" />}>
              <ExternalLinkIcon />
              {t("git.viewPr")} #{pr.number}
            </MenuItem>
          )}
          {editors.map((e) => (
            <MenuItem
              disabled={onServer || !git.folder}
              key={e.id}
              onClick={() => localStorage.setItem(editorKey, e.id)}
              render={onServer || !git.folder ? undefined : <a data-editor={e.id} href={editorLink(e.id, git.folder, undefined, git.wsl)} />}
              title={onServer ? t("git.onServer") : t("git.onComputer", { machine: chat.machine || "" })}
            >
              <SquareArrowOutUpRightIcon />
              {t("git.openInEditor", { editor: e.name })}
            </MenuItem>
          ))}
          {onServer && <p className="px-2 py-1 text-muted-foreground text-xs">{t("git.onServer")}</p>}
        </MenuPopup>
      </Menu>
      {dialog === "commit" && (
        <CommitDialog
          git={git}
          onClose={() => setDialog(null)}
          onCommit={(message) => {
            setDialog(null);
            run("commit", t("git.committing"), { message });
          }}
        />
      )}
      {dialog === "merge" && pr && (
        <MergeDialog
          base={git.base}
          draft={pr.draft}
          number={pr.number}
          onClose={() => setDialog(null)}
          onMerge={() => {
            setDialog(null);
            run("merge", t("git.merging"));
          }}
        />
      )}
    </div>
  );
}

function DialogFrame({ title, description, onClose, children }: { title: string; description: string; onClose: () => void; children: React.ReactNode }) {
  useEscape(onClose);
  return (
    <div
      className="dialog-backdrop fixed inset-0 z-[110] flex items-start justify-center overflow-y-auto px-4 pt-[12vh] pb-4"
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <div aria-label={title} className="dialog-glass flex w-[min(480px,_100%)] max-w-xl flex-col rounded-2xl border text-sm" role="dialog">
        <div className="flex items-start gap-2 px-6 pt-6 pb-3">
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <h2 className="font-semibold text-lg leading-none">{title}</h2>
            <p className="text-muted-foreground text-sm">{description}</p>
          </div>
          <Button aria-label={t("common.close")} onClick={onClose} size="icon-sm" variant="ghost-muted">
            <XIcon />
          </Button>
        </div>
        {children}
      </div>
    </div>
  );
}

function CommitDialog({ git, onClose, onCommit }: { git: GitView; onClose: () => void; onCommit: (message: string) => void }) {
  const [message, setMessage] = useState(git.message);
  const field = useRef<HTMLTextAreaElement>(null);
  useEffect(() => field.current?.focus(), []);
  const files = git.uncommitted.files;
  return (
    <DialogFrame description={t("git.commitWhat")} onClose={onClose} title={t("git.commitTitle")}>
      <div className="flex flex-col gap-4 px-6 pb-4">
        <div className="space-y-3 rounded-xl bg-zinc-25 p-3 text-sm ring-1 ring-black/5 dark:bg-white/[0.035] dark:ring-white/5">
          <div className="grid grid-cols-[auto_1fr] items-center gap-x-2 gap-y-1">
            <span className="text-muted-foreground">{t("git.branch")}</span>
            <span className="min-w-0 font-medium wrap-anywhere">
              {git.branch}
              <span aria-hidden="true" className="text-muted-foreground">
                {" → "}
              </span>
              {git.base}
            </span>
            <span className="text-muted-foreground">{t("git.files")}</span>
            <span className="flex items-center gap-1 font-mono text-xs tabular-nums">
              <span className="text-success-foreground">+{git.uncommitted.additions}</span>
              <span aria-hidden="true" className="text-muted-foreground">
                /
              </span>
              <span className="text-destructive-foreground">-{git.uncommitted.deletions}</span>
            </span>
          </div>
          <ul className="max-h-40 space-y-0.5 overflow-y-auto">
            {files.map((f) => (
              <li className="flex items-center gap-2 font-mono text-xs" key={f.path}>
                <span className="min-w-0 flex-1 truncate">{f.path}</span>
                <span className="shrink-0 text-success-foreground tabular-nums">+{f.additions}</span>
                <span className="shrink-0 text-destructive-foreground tabular-nums">-{f.deletions}</span>
              </li>
            ))}
            {(git.uncommitted.more || 0) > 0 && <li className="text-muted-foreground text-xs">{t("chat.moreFiles", { n: git.uncommitted.more || 0 })}</li>}
          </ul>
        </div>
        <label className="space-y-1">
          <span className="block font-medium text-sm">{t("git.message")}</span>
          <textarea
            className="w-full min-h-18 resize-y rounded-lg border border-input bg-popover px-3 py-2 text-sm leading-normal outline-none placeholder:text-muted-foreground focus-visible:border-ring dark:bg-input/32"
            dir="auto"
            onChange={(e) => setMessage(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && message.trim()) {
                e.preventDefault();
                onCommit(message.trim());
              }
            }}
            ref={field}
            value={message}
          />
        </label>
      </div>
      <div className="flex items-center justify-end gap-2 px-6 pb-6">
        <Button onClick={onClose} size="sm" variant="outline">
          {t("git.cancel")}
        </Button>
        <Button data-action="commit" disabled={!message.trim()} onClick={() => onCommit(message.trim())} size="sm">
          {t("git.commit")}
        </Button>
      </div>
    </DialogFrame>
  );
}

function MergeDialog({ number, base, draft, onClose, onMerge }: { number: number; base: string; draft: boolean; onClose: () => void; onMerge: () => void }) {
  return (
    <DialogFrame description={draft ? t("git.readyWhat", { base }) : t("git.mergeWhat", { base })} onClose={onClose} title={t("git.mergeTitle", { n: number })}>
      <div className="flex items-center justify-end gap-2 px-6 pb-6">
        <Button onClick={onClose} size="sm" variant="outline">
          {t("git.cancel")}
        </Button>
        <Button autoFocus data-action="merge" onClick={onMerge} size="sm">
          <GitMergeIcon />
          {draft ? t("git.markReady") : t("git.merge")}
        </Button>
      </div>
    </DialogFrame>
  );
}
