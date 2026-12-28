import { KeyRound, Plus, TriangleAlert, X } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";
import { Chip } from "~/components/work/Chip";
import { Input } from "~/components/work/Form";
import { GitHubMark } from "~/components/work/RepoChooser";
import { Select } from "~/components/work/Select";
import { Box, Field, Row, Section } from "~/components/work/SetField";
import { act, undoable } from "~/data/act";
import { api, changed, useData } from "~/data/api";
import type { ErrorTracker, KeyState, Settings } from "~/data/work";
import { t, type Key } from "~/i18n";
import { desktop, openOutside } from "~/lib/desktop";
import { anchor } from "~/work/options";
import { keep, NumberOpt, SwitchOpt, TextOpt } from "./fields";
import { Advanced, Opt } from "./Opt";
import { onSettings } from "./save";

const keyInfo: Record<string, { title: string; desc: Key; url: string }> = {
  github: { title: "GitHub", desc: "settings.githubDesc", url: "/settings/personal-access-tokens/new" },
  linear: { title: "Linear", desc: "settings.linearKeyDesc", url: "https://linear.app/settings/account/security" },
};

// infoOf describes a key: one of kamar's, or the GitHub token of one owner, named github:<owner>. web is where GitHub is.
function infoOf(name: string, web = "") {
  const owner = name.startsWith("github:") ? name.slice(7) : "";
  if (owner) return { title: "GitHub · " + owner, desc: "settings.githubOwnerDesc" as Key, url: web + keyInfo.github.url };
  return name === "github" ? { ...keyInfo.github, url: web + keyInfo.github.url } : keyInfo[name];
}

// KeyRow is a key kamar keeps: whether it works, and how to give, change or forget it. Its value never comes back.
function KeyRow({ name, k, web, open, onSaved }: { name: string; k: KeyState; web?: string; open?: boolean; onSaved?: () => void }) {
  const info = infoOf(name, web);
  const [editing, setEditing] = useState(!!open);
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit() {
    setBusy(true);
    try {
      await api("/settings/keys", { name, key: value });
      changed();
      toast(t("settings.keySaved", { name: info.title }));
      setEditing(false);
      setValue("");
      onSaved?.();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  const forget = () =>
    undoable(t("settings.keyRemoving", { name: info.title }), () => api("/settings/keys", { name, remove: true }), {
      change: onSettings((s) => ({ ...s, keys: { ...s.keys, [name]: { state: "missing" } } })),
    });
  return (
    <Row
      end={
        <>
          {k.state !== "saved" && k.state !== "missing" && <Chip tone="orange">{t("settings.keyProblem")}</Chip>}
          {!editing && (
            <Button onClick={() => setEditing(true)} variant="outline">
              {k.state === "missing" ? t("settings.keyAdd") : t("settings.keyChange")}
            </Button>
          )}
          {!editing && k.state !== "missing" && (
            <Button onClick={forget} variant="ghost-muted">
              {t("common.remove")}
            </Button>
          )}
        </>
      }
      icon={<KeyRound />}
      sub={k.state === "saved" ? (k.who ? t("settings.keyWho", { who: k.who }) : t("settings.keyOk")) : k.state === "missing" ? t(info.desc) : k.problem}
      title={info.title}
    >
      {editing && (
        <form
          className="mt-3 flex flex-wrap items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            submit();
          }}
        >
          <Input
            aria-label={info.title}
            autoComplete="off"
            autoFocus
            className="min-w-48 flex-1 font-mono text-xs"
            onChange={(e) => setValue(e.target.value)}
            placeholder={t("settings.keyPaste")}
            type="password"
            value={value}
          />
          <Button disabled={busy || !value.trim()} type="submit">
            {busy ? t("settings.keyChecking") : t("settings.save")}
          </Button>
          <Button onClick={() => setEditing(false)} variant="ghost-muted">
            {t("common.cancel")}
          </Button>
          <a className="w-full text-muted-foreground text-xs underline underline-offset-3 hover:text-foreground" href={info.url} rel="noreferrer" target="_blank">
            {t("settings.keyNew", { name: info.title })}
          </a>
        </form>
      )}
    </Row>
  );
}

interface GitHubState {
  connected: boolean;
  login?: string;
  accounts?: string[] | null;
  problem?: string;
}

// Connect connects GitHub without a token: kamar registers an app of the user's own on GitHub, which they install on
// their account and organizations in the browser, and acts as them through it.
function Connect() {
  const { data } = useData<GitHubState>("/github");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const q = new URLSearchParams(location.search);
    if (q.get("github") !== "connected") return;
    toast(t("gh.done"));
    q.delete("github");
    history.replaceState(history.state, "", location.pathname + (q.size ? "?" + q : "") + location.hash);
  }, []);
  async function connect() {
    setBusy(true);
    try {
      const r = await api<{ url: string }>("/github/connect", { origin: location.origin, back: location.pathname });
      if (desktop) {
        openOutside(r.url);
        toast(t("gh.opened"), { sub: t("gh.openedSub") });
      } else location.assign(r.url);
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  const accounts = data?.accounts || [];
  const says = !data
    ? "…"
    : data.connected
      ? [t("gh.connected", { login: data.login || "" }), accounts.length ? t("gh.on", { accounts: accounts.join(", ") }) : t("gh.nowhere"), data.problem]
          .filter(Boolean)
          .join(" · ")
      : t("gh.desc");
  return (
    <Row
      className="[&>div]:max-sm:flex-wrap"
      end={
        data && (
          <>
            {data.problem && <Chip tone="orange">{t("settings.keyProblem")}</Chip>}
            <Button disabled={busy} onClick={connect} variant={data.connected ? "outline" : "default"}>
              {!data.connected ? t("gh.connect") : data.problem ? t("gh.again") : t("gh.add")}
            </Button>
            {data.connected && (
              <Button onClick={() => undoable(t("gh.disconnecting"), () => api("/github/disconnect", {}))} variant="ghost-muted">
                {t("gh.disconnect")}
              </Button>
            )}
          </>
        )
      }
      icon={<GitHubMark />}
      sub={says}
      title="GitHub"
    />
  );
}

export function GitHub({ s }: { s: Settings }) {
  const owners = Object.keys(s.keys)
    .filter((n) => n.startsWith("github:") && s.keys[n].state !== "missing")
    .sort();
  const [tokens, setTokens] = useState(false);
  const [adding, setAdding] = useState(false);
  const [owner, setOwner] = useState("");
  const anyToken = owners.length > 0 || (s.keys.github && s.keys.github.state !== "missing");
  const { data: me } = useData<{ github?: boolean }>("/me");
  const host = s.github.web.replace(/^https?:\/\//, "");
  return (
    <Section desc={t("settings.githubPageDesc")} title="GitHub">
      {me?.github === false && (
        <p className="mb-3 flex items-center gap-2 rounded-lg bg-warning/8 px-3 py-2 text-warning-foreground text-xs" role="status">
          <TriangleAlert className="size-3.5 shrink-0" /> {t("gh.off")}
        </p>
      )}
      <Box className="mb-3">
        <TextOpt k="github.web" mono now={s.github.web} set={(web) => keep({ github: { ...s.github, web } })} wide />
      </Box>
      <Box>
        <Connect />
      </Box>
      <Box className="mt-3">
        {!anyToken && !tokens ? (
          <Row
            end={
              <Button onClick={() => setTokens(true)} variant="ghost-muted">
                {t("gh.show")}
              </Button>
            }
            icon={<KeyRound />}
            sub={t("gh.tokensDesc")}
            title={t("gh.tokens")}
          />
        ) : (
          <>
            <KeyRow k={s.keys.github || { state: "missing" }} name="github" web={s.github.web} />
            {owners.map((name) => (
              <KeyRow k={s.keys[name]} key={name} name={name} web={s.github.web} />
            ))}
            <Row
              end={
                <Button onClick={() => setAdding(!adding)} variant={adding ? "ghost-muted" : "outline"}>
                  {adding ? t("common.cancel") : t("settings.keyAdd")}
                </Button>
              }
              icon={<Plus />}
              sub={t(adding ? "settings.githubOwnerHint" : "settings.githubOwnerWhy")}
              title={t("settings.githubOwnerAdd")}
            >
              {adding && (
                <Input
                  aria-label={t("settings.githubOwner", { host })}
                  autoFocus
                  className="mt-3"
                  onChange={(e) => setOwner(e.target.value.trim())}
                  placeholder={t("settings.githubOwner", { host })}
                  value={owner}
                />
              )}
            </Row>
            {adding && /^[A-Za-z0-9][A-Za-z0-9-]{0,38}$/.test(owner) && (
              <KeyRow
                k={{ state: "missing" }}
                key={owner}
                name={"github:" + owner.toLowerCase()}
                onSaved={() => {
                  setAdding(false);
                  setOwner("");
                }}
                open
                web={s.github.web}
              />
            )}
          </>
        )}
      </Box>
      <Box className="mt-3">
        <NumberOpt hi={90} k="github_token_notice" lo={1} now={s.github_token_notice} set={(github_token_notice) => keep({ github_token_notice })} />
      </Box>
      <Advanced n={1}>
        <TextOpt k="github.api" mono now={s.github.api} set={(api) => keep({ github: { ...s.github, api } })} wide />
      </Advanced>
    </Section>
  );
}

export function Linear({ s }: { s: Settings }) {
  return (
    <Section desc={t("settings.linearDesc")} title="Linear">
      <Box className="mb-3">
        <KeyRow k={s.keys.linear || { state: "missing" }} name="linear" />
      </Box>
      <Box>
        <TextOpt k="linear.label" now={s.linear.label} placeholder="kamar" set={(label) => keep({ linear: { ...s.linear, label } })} />
        <Opt k="linear.every">
          <Select
            align="right"
            label={t("settings.lookEvery")}
            onChange={(every) => keep({ linear: { ...s.linear, every } })}
            options={["", "1m", "5m", "15m", "30m"].map((x) => ({ value: x, label: x ? t("settings.digestEvery", { every: x }) : t("settings.everyDefault") }))}
            value={s.linear.every}
          />
        </Opt>
        <SwitchOpt k="linear.plan" on={s.linear.plan} set={(plan) => keep({ linear: { ...s.linear, plan } })} />
      </Box>
    </Section>
  );
}

const trackerFields: { key: keyof ErrorTracker; label: Key; hint?: string }[] = [
  { key: "name", label: "trackers.f.name" },
  { key: "url", label: "trackers.f.url", hint: "https://errors.example.com" },
  { key: "token", label: "trackers.f.token", hint: "ERRORS_TOKEN" },
  { key: "project", label: "trackers.f.project" },
  { key: "environment", label: "trackers.f.environment", hint: "production" },
  { key: "query", label: "trackers.f.query", hint: "is:unresolved" },
  { key: "every", label: "trackers.f.every", hint: "5m" },
];

// Trackers are where the guards of new errors read them: each tracker's address, the secret with its token and what it
// reads. They are saved together, once written.
export function Trackers({ s }: { s: Settings }) {
  const kept = JSON.stringify(s.error_trackers);
  const [list, setList] = useState<ErrorTracker[]>(s.error_trackers);
  useEffect(() => setList(JSON.parse(kept)), [kept]);
  const put = (i: number, change: Partial<ErrorTracker>) => setList((l) => l.map((x, j) => (j === i ? { ...x, ...change } : x)));
  return (
    <Section
      action={
        <Button onClick={() => setList((l) => [...l, { name: "", url: "", token: "" }])} variant="outline">
          <Plus /> {t("trackers.add")}
        </Button>
      }
      desc={t("trackers.desc")}
      title={t("trackers.title")}
    >
      <div className="space-y-3 rounded-xl" id={anchor("error_trackers")}>
        {list.length === 0 && <p className="rounded-xl border border-dashed px-4 py-6 text-center text-muted-foreground text-sm">{t("trackers.none")}</p>}
        {list.map((tr, i) => (
          <Box key={i}>
            <Field label={t("trackers.f.kind")}>
              <Select
                align="right"
                label={t("trackers.f.kind")}
                onChange={(v) => put(i, { kind: v || undefined })}
                options={["", ...s.tracker_kinds].map((k) => ({ value: k, label: t(("trackers.kind." + (k || "auto")) as Key) }))}
                value={tr.kind || ""}
              />
            </Field>
            {trackerFields.map((f) => (
              <Field key={f.key} label={t(f.label)}>
                <Input
                  aria-label={t(f.label)}
                  className="w-64 max-sm:w-full"
                  onChange={(e) => put(i, { [f.key]: e.target.value })}
                  placeholder={f.key === "name" ? t("trackers.f.nameHint") : f.key === "query" && tr.kind === "other" ? t("trackers.f.queryNone") : f.hint}
                  spellCheck={false}
                  value={tr[f.key] || ""}
                />
              </Field>
            ))}
            <div className="flex justify-end px-4 py-2.5">
              <Button onClick={() => setList((l) => l.filter((_, j) => j !== i))} variant="destructive-ghost">
                <X /> {t("trackers.remove")}
              </Button>
            </div>
          </Box>
        ))}
      </div>
      {JSON.stringify(list) !== kept && (
        <div className="mt-3 flex justify-end">
          <Button onClick={() => act(() => api("/settings", { error_trackers: list }), { says: t("settings.saved") })}>{t("trackers.save")}</Button>
        </div>
      )}
    </Section>
  );
}
