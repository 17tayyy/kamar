import { ChevronRight, Cloud, FolderGit2, Plus, TriangleAlert, X } from "lucide-react";
import { useEffect, useState } from "react";
import { Button } from "~/components/ui/button";
import { Chip } from "~/components/work/Chip";
import { RepoChooser } from "~/components/work/RepoChooser";
import { Box, Section } from "~/components/work/SetField";
import { changed } from "~/data/api";
import type { Settings } from "~/data/work";
import { t, tn } from "~/i18n";
import { useEscape } from "~/lib/escape";
import { link, navigate, query } from "~/router";
import { repoPath } from "./save";

function AddRepos({ onClose }: { onClose: () => void }) {
  useEscape(onClose);
  return (
    <div
      className="dialog-backdrop fixed inset-0 z-[110] flex items-start justify-center overflow-y-auto px-4 pt-[10vh] pb-4 max-md:pt-4"
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <div aria-label={t("settings.addRepos")} className="dialog-glass flex w-[min(640px,100%)] flex-col rounded-xl border text-sm" role="dialog">
        <div className="flex items-center gap-2 px-4 pt-3.5 pb-1">
          <h2 className="font-medium">{t("settings.addRepos")}</h2>
          <Button aria-label={t("common.close")} className="ms-auto" onClick={onClose} size="icon-sm" variant="ghost-muted">
            <X />
          </Button>
        </div>
        <RepoChooser
          onAdded={() => {
            changed();
            onClose();
          }}
        />
      </div>
    </div>
  );
}

// Repos are the repositories kamar works on, each with its page, and how to add more.
export function Repos({ s }: { s: Settings }) {
  const [adding, setAdding] = useState(false);
  // ?open= opens a repository's page by its source.
  useEffect(() => {
    const r = s.repos.find((x) => x.source === query("open"));
    if (r) navigate(repoPath(r, s.repos), true);
  }, [s.repos]);
  return (
    <Section
      action={
        s.repos.length > 0 && (
          <Button onClick={() => setAdding(true)} variant="outline">
            <Plus /> {t("settings.addRepos")}
          </Button>
        )
      }
      desc={t("settings.reposDesc")}
      title={t("settings.repos")}
    >
      <Box>
        {s.repos.length === 0 && <RepoChooser onAdded={changed} />}
        {s.repos.map((r) => (
          <a
            className="flex items-center gap-3 px-4 py-3 outline-none hover:bg-accent/50 focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
            key={r.source}
            {...link(repoPath(r, s.repos))}
          >
            {r.local ? <FolderGit2 className="size-4 shrink-0 text-muted-foreground" /> : <Cloud className="size-4 shrink-0 text-muted-foreground" />}
            <span className="flex min-w-0 flex-1 gap-x-3 gap-y-1 max-sm:flex-col sm:items-center">
              <span className="min-w-0 flex-1">
                <span className="block truncate font-medium text-sm">{r.name}</span>
                <span className="block truncate text-muted-foreground text-xs">
                  {r.shown}
                  {r.github && r.local && " · " + r.github}
                </span>
              </span>
              <span className="flex flex-wrap items-center gap-1.5">
                {r.missing && (
                  <Chip tone="orange">
                    <TriangleAlert className="inline size-3" /> {t("settings.missing")}
                  </Chip>
                )}
                {r.suggestion?.state === "ready" && <Chip tone="blue">{t("suggest.tag")}</Chip>}
                {r.automerge === "safe" && <Chip tone="green">{t("repo.automerge")}</Chip>}
                {r.issues !== "github" && r.linear.team && <Chip tone="purple">Linear {r.linear.team}</Chip>}
                <Chip>{r.gates.length ? tn("settings.gatesN", r.gates.length) : t("settings.noGates")}</Chip>
              </span>
            </span>
            <ChevronRight className="size-3.5 shrink-0 text-muted-foreground" />
          </a>
        ))}
      </Box>
      <p className="wrap-anywhere mt-3 text-muted-foreground text-xs">{t("settings.file", { file: s.file })}</p>
      {adding && <AddRepos onClose={() => setAdding(false)} />}
    </Section>
  );
}
