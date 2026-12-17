import { ChevronDown, FolderGit2, GitBranch } from "lucide-react";
import { useRef, useState } from "react";
import type { Command } from "~/chat/commands";
import type { Sending } from "~/chat/types";
import { Composer, type ComposerHandle } from "~/components/chat/Composer";
import { DropArea } from "~/components/chat/DropArea";
import { ModelPicker } from "~/components/chat/ModelPicker";
import { Button } from "~/components/ui/button";
import { Menu, MenuPopup, MenuRadioGroup, MenuRadioItem, MenuTrigger } from "~/components/ui/menu";
import { Hint } from "~/components/ui/tooltip";
import { api, seldom, useLive } from "~/data/api";
import type { Chat, Repo } from "~/data/types";
import { t } from "~/i18n";
import { newChatKey, store, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { navigate } from "~/router";

export interface Choice {
  repo: string;
  worktree: boolean;
  model: string;
  effort: string;
}

// choiceOf is what the user chose for their last new conversation, as far as it can still be.
export function choiceOf(kept: string, repos: Repo[]): Choice {
  let was: Partial<Choice> | null = null;
  try {
    was = JSON.parse(kept || "{}");
  } catch {
    // What another version kept starts again.
  }
  const text = (v: unknown) => (typeof v === "string" ? v : "");
  const repo = repos.some((r) => r.source === was?.repo) ? text(was?.repo) : "";
  return { repo, worktree: was?.worktree === true, model: text(was?.model), effort: text(was?.effort) };
}

// isFolder says a repository is a folder on the computer: only there may a conversation work without a worktree.
const isFolder = (source: string) => /^(\/|[A-Za-z]:[\\/])/.test(source);

// NewChat starts a conversation with Claude: where it works, with which model, and the first message.
export function NewChat({ repos }: { repos: Repo[] }) {
  const choice = choiceOf(useStored(newChatKey), repos);
  const choose = (change: Partial<Choice>) => store(newChatKey, JSON.stringify({ ...choice, ...change }));
  const composer = useRef<ComposerHandle>(null);
  const [failed, setFailed] = useState("");
  const { data: commands } = useLive<Command[]>("/chats/commands?repo=" + encodeURIComponent(choice.repo), seldom);
  const always = !!choice.repo && !isFolder(choice.repo);
  const worktree = !!choice.repo && (always || choice.worktree);

  const start = async (text: string, files: Sending[]) => {
    setFailed("");
    try {
      const chat = await api<Chat>("/chats", { repo: choice.repo, worktree, model: choice.model, effort: choice.effort, text, files });
      navigate("/chat/" + encodeURIComponent(chat.id));
      return true;
    } catch (e) {
      setFailed(t("new.failed", { why: (e as Error).message }));
      return false;
    }
  };

  return (
    <DropArea className="flex min-h-0 flex-1 flex-col justify-center" onFiles={(files) => composer.current?.attach(files)}>
      <div className="mx-auto w-full max-w-3xl px-5 pb-[12vh] max-md:px-3">
        <h1 className="mb-5 text-center font-semibold text-xl">{t("new.title")}</h1>
        {failed && (
          <p className="pb-2 text-destructive-foreground text-xs" role="alert">
            {failed}
          </p>
        )}
        <Composer
          commands={commands || []}
          draft="new"
          history={[]}
          onSend={start}
          placeholder={t("chat.placeholderNew")}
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
              <ModelPicker effort={choice.effort} model={choice.model} onPick={choose} />
            </>
          }
        />
      </div>
    </DropArea>
  );
}
