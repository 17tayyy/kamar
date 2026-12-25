import { ChevronRight, Monitor, RefreshCw, Server as ServerIcon, TriangleAlert } from "lucide-react";
import { useState } from "react";
import { Button } from "~/components/ui/button";
import { Chip } from "~/components/work/Chip";
import { Input } from "~/components/work/Form";
import { Select } from "~/components/work/Select";
import { Box, Field, Kept, Row, Section } from "~/components/work/SetField";
import { act } from "~/data/act";
import { api, seldom, useData } from "~/data/api";
import type { ProjectSetting, ReviewSettings, ServerUpdate, Settings } from "~/data/work";
import { t, tn, type Key } from "~/i18n";
import { desktop, updateDesktop, type DesktopApp } from "~/lib/desktop";
import { cn } from "~/lib/utils";
import { ago } from "~/work/format";
import { keep, NumberOpt, SwitchOpt, TextOpt } from "./fields";
import { Advanced, Opt } from "./Opt";

const initial = (name: string) => (
  <span aria-hidden="true" className="flex size-6 shrink-0 items-center justify-center rounded-md bg-muted font-medium text-muted-foreground text-xs">
    {name[0]?.toUpperCase()}
  </span>
);

// Projects are the names the repositories go under, with who signs the commits of each.
export function Projects({ s }: { s: Settings }) {
  const [open, setOpen] = useState("");
  return (
    <Section desc={t("settings.projectsDesc")} title={t("settings.projects")}>
      <Box>
        {s.projects.length === 0 && <p className="px-4 py-3 text-muted-foreground text-sm">{t("settings.projectsNone")}</p>}
        {s.projects.map((p) => (
          <div key={p.name}>
            <button
              aria-expanded={open === p.name}
              className="block w-full cursor-pointer text-start outline-none hover:bg-accent/50 focus-visible:bg-accent"
              onClick={() => setOpen(open === p.name ? "" : p.name)}
              type="button"
            >
              <Row
                end={
                  <>
                    {p.author && <Chip>{p.author.replace(/\s*<.*$/, "")}</Chip>}
                    <ChevronRight className={cn("size-3.5 text-muted-foreground transition-transform", open === p.name && "rotate-90")} />
                  </>
                }
                icon={initial(p.name)}
                sub={p.repos.join(", ")}
                title={p.name}
              />
            </button>
            {open === p.name && <ProjectEditor onClose={() => setOpen("")} p={p} />}
          </div>
        ))}
      </Box>
      <p className="mt-2.5 text-muted-foreground text-xs">{t("settings.file", { file: s.file })}</p>
    </Section>
  );
}

function ProjectEditor({ p, onClose }: { p: ProjectSetting; onClose: () => void }) {
  const [name, setName] = useState(p.name);
  const [author, setAuthor] = useState(p.author);
  const [busy, setBusy] = useState(false);
  async function submit() {
    setBusy(true);
    const took = await act(() => api("/settings/projects", { name: p.name, rename: name.trim() === p.name ? "" : name.trim(), author }), { says: t("settings.saved") });
    setBusy(false);
    if (took) onClose();
  }
  return (
    <form
      className="border-t bg-muted/40"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <Field label={t("settings.projectName")}>
        <Input aria-label={t("settings.projectName")} autoFocus className="w-64 max-sm:w-full" onChange={(e) => setName(e.target.value)} value={name} />
      </Field>
      <Field desc={t("settings.projectAuthorDesc")} label={t("settings.projectAuthor")} wide>
        <Input aria-label={t("settings.projectAuthor")} onChange={(e) => setAuthor(e.target.value)} placeholder={t("settings.projectAuthorHint")} value={author} />
      </Field>
      <div className="flex justify-end gap-1.5 px-4 pb-3.5">
        <Button onClick={onClose} variant="ghost-muted">
          {t("common.cancel")}
        </Button>
        <Button disabled={busy || !name.trim()} type="submit">
          {t("settings.save")}
        </Button>
      </div>
    </form>
  );
}

// waitsFor is what runs on kamar's server, which an update waits for, in words.
export function waitsFor(here: ServerUpdate["here"]): string {
  const parts = Object.entries(here || {})
    .filter(([, n]) => n > 0)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([kind, n]) => {
      const key = ("update.here." + kind) as Key;
      return t(key) === key ? `${n} ${kind}` : tn(key, n);
    });
  return parts.length ? parts.join(", ") : t("update.here.nothing");
}

// ServerVersion is the version kamar's server runs and how its updates of itself went, which kamar.yaml turns on.
export function ServerVersion({ s }: { s: Settings }) {
  const u = s.update;
  if (!u) return <p className="text-muted-foreground text-sm">{t("server.none")}</p>;
  return (
    <Section desc={t("server.desc")} title={t("server.title")}>
      <Box className="mb-3">
        <Row
          icon={<ServerIcon />}
          sub={!u.on ? t("server.off") : u.channel === "releases" ? t("server.onReleases", { repo: u.repo }) : t("server.on", { repo: u.repo, branch: u.branch })}
          title={t("server.version", { version: u.version })}
        />
        {u.waiting && (
          <Row
            icon={<RefreshCw />}
            sub={[
              t("server.waitsFor", { what: waitsFor(u.here) }),
              u.waiting_since && t("server.waitingSince", { when: ago(u.waiting_since) }),
              u.holding_since && t("update.holding", { when: ago(u.holding_since) }),
            ]
              .filter(Boolean)
              .join(" · ")}
            title={t("server.waiting", { version: u.waiting })}
          />
        )}
        {u.installed && (
          <Row
            icon={<RefreshCw />}
            sub={[t("server.installedFrom", { version: u.from || "?", when: u.installed_at ? ago(u.installed_at) : "" }), u.trying && t("server.trying", { version: u.trying })]
              .filter(Boolean)
              .join(" · ")}
            title={t("server.installed", { version: u.installed })}
          />
        )}
        {u.problem && <Row icon={<TriangleAlert />} sub={[u.problem, u.problem_at && ago(u.problem_at)].filter(Boolean).join(" · ")} title={t("server.problem")} />}
        {!!u.failed?.length && <Row icon={<RefreshCw />} title={t("server.failed", { versions: u.failed.join(", ") })} />}
      </Box>
      <Box>
        <TextOpt k="update.max_hold" now={u.max_hold} ok={(v) => !!v} set={(max_hold) => keep({ update: { max_hold } })} />
        {u.machine_hold !== undefined && <TextOpt k="update.machine_hold" now={u.machine_hold} ok={(v) => !!v} set={(machine_hold) => keep({ update: { machine_hold } })} />}
      </Box>
    </Section>
  );
}

// ChatRuns is how the conversations with Claude Code run: where, how, and what a message may carry.
export function ChatRuns({ s }: { s: Settings }) {
  const chat = s.chat;
  const put = (next: Partial<typeof chat>) => keep({ chat: { ...chat, ...next } });
  const modeName = (m: string) => {
    const key = ("chat.mode." + m) as Key;
    return t(key) === key ? m : t(key);
  };
  return (
    <Section desc={t("chat.settings.desc")} title={t("nav.chat")}>
      <Box>
        <NumberOpt hi={32} k="chat.server_slots" lo={0} now={Math.max(0, chat.server_slots)} set={(n) => put({ server_slots: n === 0 ? -1 : n })} />
        <Opt k="chat.permission">
          <Select
            align="right"
            label={t("nav.chat")}
            onChange={(permission) => put({ permission })}
            options={chat.modes.map((m) => ({ value: m, label: modeName(m) }))}
            value={chat.permission}
          />
        </Opt>
        <TextOpt k="chat.idle" now={chat.idle} ok={(v) => !!v} set={(idle) => put({ idle })} />
        <NumberOpt hi={40} k="chat.attach_mb" lo={1} now={chat.attach_mb} set={(attach_mb) => put({ attach_mb })} />
        <SwitchOpt k="chat.dictation" on={chat.dictation} set={(dictation) => put({ dictation })} />
      </Box>
    </Section>
  );
}

// Language is the one kamar writes in for the user, and the time zone of the times they set.
export function Language({ s }: { s: Settings }) {
  const zones = (Intl as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.("timeZone") || [];
  return (
    <Section desc={t("settings.languageDesc")} title={t("settings.pageLanguage")}>
      <Box>
        <TextOpt k="strange.language" now={s.strange.language} placeholder="español" set={(language) => keep({ strange: { ...s.strange, language } })} />
        <Opt k="strange.zone">
          <Kept
            aria-label={t("settings.zone")}
            className="w-52"
            list="set-zones"
            onKeep={(v) => keep({ strange: { ...s.strange, zone: v.trim() } })}
            placeholder={Intl.DateTimeFormat().resolvedOptions().timeZone}
            value={s.strange.zone}
          />
          <datalist id="set-zones">
            {zones.map((z) => (
              <option key={z} value={z} />
            ))}
          </datalist>
        </Opt>
      </Box>
    </Section>
  );
}

const reviewFields: { key: keyof ReviewSettings; lo: number; hi: number }[] = [
  { key: "batch", lo: 2, hi: 20 },
  { key: "small_lines", lo: 1, hi: 5000 },
  { key: "max", lo: 1, hi: 150 },
  { key: "notices", lo: 1, hi: 100 },
];

// InboxReview is how the review of Now puts alike things together, and how much of it it reads.
export function InboxReview({ s }: { s: Settings }) {
  return (
    <Section desc={t("inboxReview.settingsDesc")} title={t("inboxReview.settings")}>
      <Box>
        {reviewFields.map((f) => (
          <NumberOpt
            hi={f.hi}
            k={"inbox_review." + f.key}
            key={f.key}
            lo={f.lo}
            now={s.inbox_review[f.key]}
            set={(n) => keep({ inbox_review: { ...s.inbox_review, [f.key]: n } })}
          />
        ))}
      </Box>
    </Section>
  );
}

// Diffs is how the changes of a task or a pull request show: which files come folded or closed, and whether those of
// a running task follow it.
export function Diffs({ s }: { s: Settings }) {
  const live = s.live_changes;
  const put = (next: Partial<typeof live>) => keep({ live_changes: { ...live, ...next } });
  return (
    <Section desc={t("diff.desc")} title={t("diff.title")}>
      <Advanced n={5}>
        <NumberOpt hi={100000} k="fold_lines" lo={0} now={s.fold_lines} set={(fold_lines) => keep({ fold_lines })} />
        <Opt k="generated" wide>
          <Kept
            aria-label={t("diff.generated")}
            className="font-mono text-xs"
            multiline
            onKeep={(v) =>
              keep({
                generated: v
                  .split("\n")
                  .map((g) => g.trim())
                  .filter(Boolean),
              })
            }
            rows={6}
            value={s.generated.join("\n")}
          />
        </Opt>
        <SwitchOpt k="live_changes.on" on={live.on} set={(on) => put({ on })} />
        <NumberOpt disabled={!live.on} hi={300} k="live_changes.every" lo={2} now={live.every} set={(every) => put({ every })} />
        <NumberOpt disabled={!live.on} hi={16} k="live_changes.max_mb" lo={1} now={live.max_mb} set={(max_mb) => put({ max_mb })} />
      </Advanced>
    </Section>
  );
}

// WindowsApp offers the desktop app this kamar carries, and says whether the one this page runs in is up to date.
export function WindowsApp() {
  const { data, error } = useData<DesktopApp>("/app/windows", seldom);
  const behind = desktop && data && desktop.version !== data.version && desktop.version !== "dev";
  return (
    <Section desc={t("app.desc")} title={t("app.title")}>
      <Box>
        {error && !data ? (
          // The server says so when it was built without the app.
          <Row icon={<Monitor />} sub={error.includes("without the desktop app") ? t("app.notBuilt") : t("app.noneWhy", { why: error })} title={t("app.none")} />
        ) : (
          <Row
            end={
              behind ? (
                <Button onClick={() => updateDesktop(true)} variant="outline">
                  {t("app.updateNow")}
                </Button>
              ) : (
                !desktop && (
                  <Button render={<a download="Kamar.exe" href="/api/app/windows/download" />} variant="outline">
                    {t("app.download")}
                  </Button>
                )
              )
            }
            icon={<Monitor />}
            sub={[data && t("app.version", { version: data.version }), desktop && (behind ? t("app.behind", { version: desktop.version }) : t("app.current"))]
              .filter(Boolean)
              .join(" · ")}
            title={t("app.windows")}
          />
        )}
      </Box>
      {!desktop && data && <p className="mt-2.5 text-muted-foreground text-xs">{t("app.installHint")}</p>}
    </Section>
  );
}
