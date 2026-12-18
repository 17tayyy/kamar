import { ChevronDown, FileText, FolderGit2, GitBranch, LoaderCircle } from "lucide-react";
import { useEffect, useRef } from "react";
import type { Command } from "~/chat/commands";
import { change, forget, useBox, type Going } from "~/chat/outbox";
import { addStart, changeStart, dropStart, useStarts, type Choice } from "~/chat/starts";
import type { Sending } from "~/chat/types";
import { Composer, type ComposerHandle } from "~/components/chat/Composer";
import { DropArea } from "~/components/chat/DropArea";
import { AgentModelPicker, ModelPicker, ProviderPicker, providers } from "~/components/chat/ModelPicker";
import { Button } from "~/components/ui/button";
import { Menu, MenuPopup, MenuRadioGroup, MenuRadioItem, MenuTrigger } from "~/components/ui/menu";
import { Hint } from "~/components/ui/tooltip";
import { api, seldom, useLive } from "~/data/api";
import type { Chat, Repo } from "~/data/types";
import { t } from "~/i18n";
import { newChatKey, store, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { navigate, path } from "~/router";
import { NotFound } from "./Message";

// choiceOf is what the user chose for a new conversation, as it was kept, as far as it can still be.
export function choiceOf(kept: string, repos: Repo[]): Choice {
  let was: Partial<Choice> | null = null;
  try {
    was = JSON.parse(kept || "{}");
  } catch {
    // What another version kept starts again.
  }
  const text = (v: unknown) => (typeof v === "string" ? v : "");
  const repo = repos.some((r) => r.source === was?.repo) ? text(was?.repo) : "";
  const provider = text(was?.provider) in providers ? text(was?.provider) : "";
  return { repo, worktree: was?.worktree === true, provider, model: text(was?.model), effort: text(was?.effort) };
}

const newDraft = "new";

// isFolder says a repository is a folder on the computer: only there may a conversation work without a worktree.
const isFolder = (source: string) => /^(\/|[A-Za-z]:[\\/])/.test(source);

// NewChat starts a conversation with Claude: where it works, with which model, and the first message. Each one that
// starts has a page of its own from then on, until it is a conversation: the one of id, which shows the message while it
// starts, and has it again to send when it did not.
export function NewChat({ repos, id }: { repos: Repo[]; id?: string }) {
  const last = useStored(newChatKey);
  const start = useStarts().find((s) => s.id === id);
  const choice = choiceOf(start ? JSON.stringify(start.choice) : last, repos);
  const choose = (change: Partial<Choice>) => (id ? changeStart(id, change) : store(newChatKey, JSON.stringify({ ...choice, ...change })));
  const composer = useRef<ComposerHandle>(null);
  const draft = id || newDraft;
  const { going, failed, seen } = useBox(draft);
  useEffect(() => {
    if (failed && !seen) change(draft, { seen: true });
  }, [draft, failed, seen]);
  const { data: commands } = useLive<Command[]>(
    "/chats/commands?repo=" + encodeURIComponent(choice.repo) + (choice.provider ? "&provider=" + encodeURIComponent(choice.provider) : ""),
    seldom,
  );
  const always = !!choice.repo && !isFolder(choice.repo);
  const worktree = !!choice.repo && (always || choice.worktree);

  const own = (title: string) => {
    const id = addStart(title, choice);
    navigate("/chat/" + id);
    return id;
  };
  const begin = async (text: string, files: Sending[], from: string) => {
    const chat = await api<Chat>("/chats", {
      repo: choice.repo,
      worktree,
      provider: choice.provider || undefined,
      model: choice.model,
      effort: choice.provider ? "" : choice.effort,
      text,
      files,
    }).catch((e: Error) => {
      throw new Error(t("new.failed", { why: e.message }));
    });
    // The user may have gone elsewhere while it started, and finds it in the sidebar.
    if (path() === "/chat/" + from) navigate("/chat/" + encodeURIComponent(chat.id), true);
    dropStart(from);
  };
  const discard = () => {
    navigate("/chat", true);
    dropStart(draft);
    forget(draft);
  };

  if (id && !start) return <NotFound />;
  if (going) return <Starting clones={always} going={going} />;
  return (
    <DropArea className="flex min-h-0 flex-1 flex-col justify-center" onFiles={(files) => composer.current?.attach(files)}>
      <div className="mx-auto w-full max-w-3xl px-5 pb-[12vh] max-md:px-3">
        <h1 className="mb-5 text-center font-semibold text-xl">{t("new.title")}</h1>
        {start && !failed && <p className="pb-2 text-warning-foreground text-xs">{t("new.unknown")}</p>}
        <Composer
          agent={providers[choice.provider] || undefined}
          commands={commands || []}
          draft={draft}
          history={[]}
          onSend={begin}
          own={id ? undefined : own}
          placeholder={choice.provider ? t("chat.placeholderAgent", { agent: providers[choice.provider] }) : t("chat.placeholder")}
          ref={composer}
          tools={
            <>
              <Menu>
                <MenuTrigger aria-label={t("new.repo")} render={<Button className="min-w-0 gap-1.5" size="sm" variant="ghost-muted" />}>
                  <FolderGit2 className="size-3.5" />
                  <span className="max-w-40 truncate">{repos.find((r) => r.source === choice.repo)?.repo || t("new.noRepo")}</span>
                  <ChevronDown className="size-3.5" />
                </MenuTrigger>
                <MenuPopup>
                  <MenuRadioGroup onValueChange={(repo: string) => choose({ repo })} value={choice.repo}>
                    <MenuRadioItem value="">{t("new.noRepo")}</MenuRadioItem>
                    {repos
                      .filter((r) => r.source)
                      .map((r) => (
                        <MenuRadioItem key={r.source} value={r.source}>
                          {r.repo}
                        </MenuRadioItem>
                      ))}
                  </MenuRadioGroup>
                </MenuPopup>
              </Menu>
              {choice.repo && (
                <Hint label={t(always ? "new.worktreeAlways" : "new.worktreeHint")}>
                  <Button
                    aria-disabled={always}
                    aria-pressed={worktree}
                    className={cn("gap-1.5", worktree && "bg-accent text-foreground")}
                    onClick={() => !always && choose({ worktree: !worktree })}
                    size="sm"
                    variant="ghost-muted"
                  >
                    <GitBranch className="size-3.5" />
                    {t("new.worktree")}
                  </Button>
                </Hint>
              )}
              <ProviderPicker onPick={(provider) => choose({ provider, model: "" })} provider={choice.provider} />
              {choice.provider ? (
                <AgentModelPicker model={choice.model} onPick={(model) => choose({ model })} provider={choice.provider} />
              ) : (
                <ModelPicker effort={choice.effort} model={choice.model} onPick={choose} />
              )}
            </>
          }
        />
        {start && (
          <div className="flex justify-end pt-2">
            <Button onClick={discard} size="sm" variant="ghost-muted">
              {t("new.discard")}
            </Button>
          </div>
        )}
      </div>
    </DropArea>
  );
}

// Starting is the first message of a conversation while kamar starts it.
function Starting({ going, clones }: { going: Going; clones: boolean }) {
  return (
    <div className="mx-auto flex w-full max-w-3xl flex-1 flex-col gap-5 px-5 py-6 max-md:px-3" data-slot="starting">
      <div className="flex flex-col items-end gap-1.5 opacity-70">
        {going.files.map((f) => (
          <span className="flex h-8 max-w-full items-center gap-2 rounded-lg border px-2.5 text-xs" key={f.id}>
            <FileText className="size-4 shrink-0 text-muted-foreground" />
            <span className="truncate">{f.name}</span>
          </span>
        ))}
        {going.text && <p className="max-w-[85%] whitespace-pre-wrap break-words rounded-2xl bg-accent px-4 py-2.5 text-sm leading-6">{going.text}</p>}
      </div>
      <p className="flex items-center gap-2 text-muted-foreground text-sm" role="status">
        <LoaderCircle className="size-3.5 shrink-0 motion-safe:animate-spin" />
        {t(clones ? "new.startingClone" : "new.starting")}
      </p>
    </div>
  );
}
