import { Globe, KeyRound, Plus, X } from "lucide-react";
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
  // hosts are those it goes to, in header: with them the tasks get a marker instead of its value.
  hosts?: string[];
  header?: string;
}

// defaultHeader is the header a secret goes in when none is set, as kamar's DefaultHeader.
const defaultHeader = "Authorization: Bearer";

const hostsIn = (text: string) => text.split(/[\s,]+/).filter(Boolean);

// Where are the boxes of the hosts a secret goes to and its header.
function Where({ hosts, header, onHosts, onHeader }: { hosts: string; header: string; onHosts: (v: string) => void; onHeader: (v: string) => void }) {
  return (
    <>
      <Input
        aria-label={t("secrets.hosts")}
        autoComplete="off"
        className="font-mono sm:flex-1"
        onChange={(e) => onHosts(e.target.value)}
        placeholder={t("secrets.hostsHint")}
        spellCheck={false}
        value={hosts}
      />
      <Input
        aria-label={t("secrets.header", { header: defaultHeader })}
        autoComplete="off"
        className="font-mono sm:w-64"
        onChange={(e) => onHeader(e.target.value)}
        placeholder={defaultHeader}
        spellCheck={false}
        value={header}
      />
    </>
  );
}

// SecretHosts changes the hosts and the header of a secret kamar keeps, without its value.
function SecretHosts({ source, path, secret, onDone }: { source: string; path: string; secret: Secret; onDone: () => void }) {
  const [hosts, setHosts] = useState((secret.hosts || []).join(", "));
  const [header, setHeader] = useState(secret.header || "");
  const [busy, setBusy] = useState(false);
  async function save() {
    if (busy) return;
    setBusy(true);
    const where = { hosts: hostsIn(hosts), header: header.trim() };
    const change = (at: string, list: unknown) => (at === path ? (list as Secret[]).map((x) => (x.name === secret.name ? { ...x, ...where } : x)) : list);
    const run = () => api("/secrets", { repo: source, name: secret.name, ...where });
    if (await act(run, { says: t("secrets.hostsSaved", { name: secret.name }), change })) onDone();
    setBusy(false);
  }
  return (
    <form
      className="flex flex-col gap-2 px-4 pb-3"
      onSubmit={(e) => {
        e.preventDefault();
        save();
      }}
    >
      <div className="flex gap-2 max-sm:flex-col">
        <Where header={header} hosts={hosts} onHeader={setHeader} onHosts={setHosts} />
        <Button disabled={busy} type="submit" variant="outline">
          {t("secrets.hostsSave")}
        </Button>
      </div>
      <p className="text-muted-foreground text-xs">{t("secrets.hostsNote")}</p>
    </form>
  );
}

// RepoSecrets are a repository's secrets by name, with a way to add one, which is never shown again, and to forget
// one.
export function RepoSecrets({ source }: { source: string }) {
  const path = "/secrets?repo=" + encodeURIComponent(source);
  const { data, error } = useData<Secret[]>(path);
  const [name, setName] = useState("");
  const [value, setValue] = useState("");
  const [hosts, setHosts] = useState("");
  const [header, setHeader] = useState("");
  const [open, setOpen] = useState("");
  const [busy, setBusy] = useState(false);

  async function add() {
    if (!name.trim() || !value.trim() || busy) return;
    setBusy(true);
    // The value stays in its box until kamar has it: one it did not take is not to be pasted again.
    // With no hosts it keeps those it had, as a new value for a secret there is.
    const to = hostsIn(hosts);
    const where = to.length ? { hosts: to, header: header.trim() } : {};
    const kept = { ...data?.find((x) => x.name === name.trim()), name: name.trim(), updated: new Date().toISOString(), ...where };
    const run = () => api("/secrets", { repo: source, name: kept.name, value, ...where });
    const change = (at: string, list: unknown) => (at === path ? [...(list as Secret[]).filter((x) => x.name !== kept.name), kept] : list);
    if (await act(run, { says: t("secrets.saved", { name: kept.name }), change })) {
      setName("");
      setValue("");
      setHosts("");
      setHeader("");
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
        <div key={x.name}>
          <div className="flex min-h-11 items-center gap-2.5 px-4 text-sm">
            <KeyRound className="size-3.5 shrink-0 text-muted-foreground" />
            <div className="flex min-w-0 gap-x-2.5 max-sm:flex-col max-sm:py-1.5 sm:items-center">
              <code className="min-w-0 truncate font-mono text-xs">{x.name}</code>
              <span className="min-w-0 text-muted-foreground text-xs sm:truncate">
                {x.hosts?.length ? t("secrets.goesTo", { hosts: x.hosts.join(", "), header: x.header || defaultHeader }) : !hiddenFromAgent(x.name) && t("secrets.anywhere")}
              </span>
            </div>
            {hiddenFromAgent(x.name) && (
              <Chip title={t("secrets.hidden", { name: x.name })} tone="orange">
                {t("secrets.checksOnly")}
              </Chip>
            )}
            <span className="ms-auto shrink-0 text-muted-foreground text-xs">{x.updated && ago(x.updated)}</span>
            <Button
              aria-expanded={open === x.name}
              aria-label={t("secrets.hostsEdit", { name: x.name })}
              onClick={() => setOpen(open === x.name ? "" : x.name)}
              size="icon-sm"
              title={t("secrets.hostsEdit", { name: x.name })}
              variant="ghost-muted"
            >
              <Globe />
            </Button>
            <Button aria-label={t("common.remove") + " " + x.name} onClick={() => forget(x.name)} size="icon-sm" title={t("common.remove")} variant="ghost-muted">
              <X />
            </Button>
          </div>
          {open === x.name && <SecretHosts onDone={() => setOpen("")} path={path} secret={x} source={source} />}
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
        </div>
        <div className="flex gap-2 max-sm:flex-col">
          <Where header={header} hosts={hosts} onHeader={setHeader} onHosts={setHosts} />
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
