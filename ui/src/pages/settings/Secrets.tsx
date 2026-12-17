import { KeyRound, Plus, X } from "lucide-react";
import { useState } from "react";
import { Button } from "~/components/ui/button";
import { Chip } from "~/components/work/Chip";
import { Failure, Input } from "~/components/work/Form";
import { HiddenSecret } from "~/components/work/HiddenSecret";
import { Select } from "~/components/work/Select";
import { Box, Section } from "~/components/work/SetField";
import { Skeleton } from "~/components/work/Skeleton";
import { act, undoable } from "~/data/act";
import { api, useData } from "~/data/api";
import type { Settings } from "~/data/work";
import { t } from "~/i18n";
import { navigate, query } from "~/router";
import { hiddenFromAgent } from "~/work/claudeenv";
import { ago } from "~/work/format";

interface Secret {
  name: string;
  updated: string;
}

// RepoSecrets are a repository's secrets by name, with a way to add one, which is never shown again, and to forget
// one.
export function RepoSecrets({ source }: { source: string }) {
  const path = "/secrets?repo=" + encodeURIComponent(source);
  const { data, error } = useData<Secret[]>(path);
  const [name, setName] = useState("");
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);

  async function add() {
    if (!name.trim() || !value.trim() || busy) return;
    setBusy(true);
    // The value stays in its box until kamar has it: one it did not take is not to be pasted again.
    const kept = { name: name.trim(), updated: new Date().toISOString() };
    const run = () => api("/secrets", { repo: source, name: kept.name, value });
    const change = (at: string, list: unknown) => (at === path ? [...(list as Secret[]).filter((x) => x.name !== kept.name), kept] : list);
    if (await act(run, { says: t("secrets.saved", { name: kept.name }), change })) {
      setName("");
      setValue("");
    }
    setBusy(false);
  }

  const forget = (name: string) =>
    undoable(t("secrets.removing", { name }), () => api("/secrets", { repo: source, name, delete: true }), {
      change: (at, list) => (at === path ? (list as Secret[]).filter((x) => x.name !== name) : list),
    });

  return (
    <Box>
      {error && !data && (
        <div className="p-3">
          <Failure>{t("common.error", { why: error })}</Failure>
        </div>
      )}
      {!data && !error && <Skeleton rows={2} />}
      {data?.length === 0 && <p className="px-4 py-3 text-muted-foreground text-sm">{t("secrets.none")}</p>}
      {data?.map((x) => (
        <div className="flex min-h-11 items-center gap-2.5 px-4 text-sm" key={x.name}>
          <KeyRound className="size-3.5 shrink-0 text-muted-foreground" />
          <code className="min-w-0 truncate font-mono text-xs">{x.name}</code>
          <span aria-hidden="true" className="text-muted-foreground max-sm:hidden">
            ••••••••
          </span>
          {hiddenFromAgent(x.name) && (
            <Chip title={t("secrets.hidden", { name: x.name })} tone="orange">
              {t("secrets.checksOnly")}
            </Chip>
          )}
          <span className="ms-auto shrink-0 text-muted-foreground text-xs">{x.updated && ago(x.updated)}</span>
          <Button aria-label={t("common.remove") + " " + x.name} onClick={() => forget(x.name)} size="icon-sm" title={t("common.remove")} variant="ghost-muted">
            <X />
          </Button>
        </div>
      ))}
      <form
        className="flex flex-col gap-2 p-3"
        onSubmit={(e) => {
          e.preventDefault();
          add();
        }}
      >
        <div className="flex gap-2 max-sm:flex-col">
          <Input
            aria-label={t("secrets.name")}
            autoComplete="off"
            className="font-mono sm:flex-1"
            onChange={(e) => setName(e.target.value.toUpperCase().replace(/[^A-Z0-9_]/g, "_"))}
            placeholder={t("secrets.name")}
            spellCheck={false}
            value={name}
          />
          <Input
            aria-label={t("secrets.value")}
            autoComplete="new-password"
            className="font-mono sm:flex-1"
            onChange={(e) => setValue(e.target.value)}
            placeholder={t("secrets.value")}
            type="password"
            value={value}
          />
          <Button disabled={busy || !name.trim() || !value.trim()} type="submit" variant="outline">
            <Plus /> {t("secrets.add")}
          </Button>
        </div>
        <HiddenSecret name={name.trim()} onRename={setName} />
      </form>
    </Box>
  );
}

// Secrets is the page of the secrets: those of one repository, the one chosen.
export function Secrets({ s }: { s: Settings }) {
  const chosen = s.repos.find((r) => r.source === query("repo")) || s.repos[0];
  return (
    <Section
      action={
        s.repos.length > 1 && (
          <Select
            align="right"
            label={t("sched.f.repo")}
            onChange={(source) => navigate("/settings/secrets?repo=" + encodeURIComponent(source), true)}
            options={s.repos.map((r) => ({ value: r.source, label: r.name }))}
            value={chosen?.source || ""}
          />
        )
      }
      desc={t("secrets.desc")}
      title={t("secrets.title")}
    >
      {chosen ? <RepoSecrets key={chosen.source} source={chosen.source} /> : <p className="text-muted-foreground text-sm">{t("secrets.noRepos")}</p>}
    </Section>
  );
}
