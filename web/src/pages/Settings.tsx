import {
  AppWindow,
  Bell,
  BookOpen,
  Bug,
  Server,
  RefreshCw,
  BellOff,
  BellRing,
  ChevronRight,
  CircleDot,
  Cloud,
  FolderGit2,
  FolderKanban,
  KeyRound,
  MessageCircle,
  ListChecks,
  Monitor,
  Moon,
  Plus,
  Smartphone,
  Sun,
  SunMoon,
  TriangleAlert,
  X,
  Copy,
} from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { api, useData, type ChatSettings, type Device, type Machine, type KeyState, type LiveChanges, type ProjectSetting, type PromptNotes, type NoteUseSettings, type LibrarianSettings, type ReviewSettings, type PushState, type ErrorTracker, type Settings as SettingsData } from "../api";
import { Select } from "../components/Select";
import { GitHubMark, RepoChooser } from "../components/RepoChooser";
import { Skeleton } from "../components/Skeleton";
import { later, toast } from "../components/Toast";
import { MachinePicker } from "../components/MachinePicker";
import { Field, Section } from "../components/SetField";
import { serverWork } from "../components/Queue";
import { RepoPage, repoPath } from "./Repo";
import { Topbar } from "../components/Topbar";
import { link, navigate, query } from "../router";
import { ago } from "../format";
import { locale, t, tn, type Key } from "../i18n";
import { disable, enable, subscription, support, whileOpen } from "../notify";
import { setTheme, themes, useTheme, type Theme } from "../theme";
import { askWorker, desktop, openOutside, updateDesktop, type DesktopApp, type WorkerState } from "../desktop";

// Settings is everything kamar.yaml holds, changed from the app: the repositories, the computers, Linear and the
// keys, and the devices paired with kamar.
// The settings come in pages, grouped, which a sidebar of their own lists in place of the app's, as Linear does; on
// a phone, the settings are that list, and each page opens on its own.
export const settingsPages: { group: Key; pages: { id: string; label: Key | "Linear"; icon: typeof Bell }[] }[] = [
  {
    group: "settings.groupWorkspace",
    pages: [
      { id: "projects", label: "settings.projects", icon: FolderKanban },
      { id: "repos", label: "settings.repos", icon: FolderGit2 },
      { id: "review", label: "inboxReview.settings", icon: ListChecks },
    ],
  },
  {
    group: "settings.groupAgents",
    pages: [
      { id: "computers", label: "where.computers", icon: Monitor },
      { id: "chat", label: "nav.chat", icon: MessageCircle },
      { id: "brain", label: "nav.memory", icon: BookOpen },
      { id: "server", label: "server.title", icon: Server },
    ],
  },
  {
    group: "settings.groupConnections",
    pages: [
      { id: "keys", label: "settings.keys", icon: KeyRound },
      { id: "linear", label: "Linear", icon: CircleDot },
      { id: "errors", label: "trackers.title", icon: Bug },
    ],
  },
  {
    group: "settings.groupAccount",
    pages: [
      { id: "appearance", label: "theme.title", icon: SunMoon },
      { id: "notifications", label: "notify.title", icon: Bell },
      { id: "devices", label: "settings.devices", icon: Smartphone },
      { id: "app", label: "app.title", icon: AppWindow },
    ],
  },
];

const allPages = settingsPages.flatMap((g) => g.pages);

export function pageLabel(label: Key | "Linear"): string {
  return label === "Linear" ? label : t(label);
}

// usePhone says whether the screen is a phone's, where the app shows a tab bar and no sidebar.
export function usePhone(): boolean {
  const query = "(max-width: 820px)";
  const [phone, setPhone] = useState(() => matchMedia(query).matches);
  useEffect(() => {
    const mq = matchMedia(query);
    const on = () => setPhone(mq.matches);
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, []);
  return phone;
}

// SettingsNav is the sidebar of the settings: their pages, by group.
export function SettingsNav({ page }: { page?: string }) {
  const current = allPages.some((p) => p.id === page) ? page : allPages[0].id;
  return (
    <>
      <div className="set-side-title">{t("nav.settings")}</div>
      <div className="set-nav">
        {settingsPages.map((g) => (
          <div key={g.group}>
            <div className="side-label">{t(g.group)}</div>
            {g.pages.map((p) => (
              <a key={p.id} className={"nav" + (current === p.id ? " on" : "")} {...link("/settings/" + p.id)}>
                <p.icon size={15} />
                {pageLabel(p.label)}
              </a>
            ))}
          </div>
        ))}
      </div>
    </>
  );
}

// SettingsMenu is the settings on a phone: their pages, to open one.
function SettingsMenu() {
  return (
    <div className="set-menu">
      {settingsPages.map((g) => (
        <section key={g.group} className="set-section">
          <div className="set-head">
            <div>
              <h2>{t(g.group)}</h2>
            </div>
          </div>
          <div className="boxed">
            {g.pages.map((p) => (
              <a key={p.id} className="row tall" {...link("/settings/" + p.id)}>
                <p.icon size={15} className="lead faint" />
                <span className="lines">
                  <span className="title">{pageLabel(p.label)}</span>
                </span>
                <span className="end">
                  <ChevronRight size={15} className="faint" />
                </span>
              </a>
            ))}
          </div>
        </section>
      ))}
    </div>
  );
}

// Settings shows one page of the settings, or one repository's own page.
export function Settings({ page, repo, tab }: { page?: string; repo?: string; tab?: string }) {
  const { data, error } = useData<SettingsData>("/settings");
  const [local, setLocal] = useState<SettingsData>();
  const phone = usePhone();
  useEffect(() => setLocal(undefined), [data]);
  const s = local ?? data;
  const known = allPages.find((p) => p.id === page);
  const shown = known || (phone ? undefined : allPages[0]);

  async function save(path: string, body: unknown, done?: string): Promise<boolean> {
    try {
      setLocal(await api<SettingsData>(path, body));
      if (done) toast(done);
      return true;
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
      return false;
    }
  }

  if (page === "repos" && repo) return <RepoPage s={s} error={error} repoKey={repo} tab={tab} onSettings={setLocal} />;

  if (!shown)
    return (
      <>
        <Topbar crumbs={[t("nav.settings")]} />
        <div className="scroll">
          <div className="settings">
            <h1 className="set-title">{t("nav.settings")}</h1>
            <SettingsMenu />
          </div>
        </div>
      </>
    );

  let body: ReactNode = null;
  if (s)
    switch (shown.id) {
      case "projects":
        body = <Projects s={s} save={save} />;
        break;
      case "repos":
        body = <Repos s={s} onAdded={setLocal} />;
        break;
      case "computers":
        body = (
          <>
            <AloneSection s={s} save={save} />
            <Machines s={s} save={save} />
          </>
        );
        break;
      case "keys":
        body = <Keys s={s} save={save} />;
        break;
      case "linear":
        body = <LinearSection s={s} save={save} />;
        break;
      case "errors":
        body = <TrackersSection s={s} save={save} />;
        break;
      case "notifications":
        body = <NotifySection s={s} save={save} />;
        break;
      case "review":
        body = <ReviewSection review={s.inbox_review} save={save} />;
        break;
      case "appearance":
        body = (
          <>
            <Appearance />
            <DiffSection s={s} save={save} />
          </>
        );
        break;
      case "devices":
        body = <Devices />;
        break;
      case "app":
        body = <DesktopSection />;
        break;
      case "server":
        body = <ServerSection s={s} save={save} />;
        break;
      case "chat":
        body = <ChatSection chat={s.chat} save={save} />;
        break;
      case "brain":
        body = (
          <Section title={t("nav.memory")} desc={t("settings.brainDesc")}>
            <div className="boxed set-fields">
              <PromptNotesFields notes={s.prompt_notes} save={save} />
              <NoteUseFields use={s.note_use} save={save} />
            </div>
            <div className="set-sub">{t("settings.librarian")}</div>
            <div className="boxed set-fields">
              <LibrarianFields lib={s.librarian} save={save} />
            </div>
          </Section>
        );
        break;
    }
  return (
    <>
      <Topbar crumbs={[{ to: "/settings", label: t("nav.settings") }, pageLabel(shown.label)]} back="/settings" />
      <div className="scroll" key={shown.id}>
        <div className="settings page">
          {error && <div className="error">{t("common.error", { why: error })}</div>}
          {!s && !error && <Skeleton rows={6} />}
          {s && (
            <>
              {s.problem && (
                <div className="error" style={{ marginBottom: 20 }}>
                  {t("settings.problem", { why: s.problem })}
                </div>
              )}
              {body}
              {(shown.id === "projects" || shown.id === "repos") && <p className="set-file faint">{t("settings.file", { file: s.file })}</p>}
            </>
          )}
        </div>
      </div>
    </>
  );
}

type Save = (path: string, body: unknown, done?: string) => Promise<boolean>;

function Projects({ s, save }: { s: SettingsData; save: Save }) {
  const [open, setOpen] = useState("");
  if (s.projects.length === 0) return null;
  return (
    <Section title={t("settings.projects")} desc={t("settings.projectsDesc")}>
      <div className="boxed">
        {s.projects.map((p) => (
          <div key={p.name} className={"set-repo" + (open === p.name ? " open" : "")}>
            <button className="row hoverable set-repo-row" onClick={() => setOpen(open === p.name ? "" : p.name)}>
              <span className="project-mark big">{p.name[0].toUpperCase()}</span>
              <span className="lines">
                <span className="title">{p.name}</span>
                <span className="sub">{p.repos.join(", ")}</span>
              </span>
              <span className="end">
                {p.author && <span className="tag">{p.author.replace(/\s*<.*$/, "")}</span>}
                <ChevronRight size={14} className="faint chev" />
              </span>
            </button>
            {open === p.name && <ProjectEditor p={p} save={save} onClose={() => setOpen("")} />}
          </div>
        ))}
      </div>
    </Section>
  );
}

function ProjectEditor({ p, save, onClose }: { p: ProjectSetting; save: Save; onClose: () => void }) {
  const [name, setName] = useState(p.name);
  const [author, setAuthor] = useState(p.author);
  const [busy, setBusy] = useState(false);
  async function submit() {
    setBusy(true);
    const ok = await save("/settings/projects", { name: p.name, rename: name.trim() === p.name ? "" : name.trim(), author }, t("settings.saved"));
    setBusy(false);
    if (ok) onClose();
  }
  return (
    <div className="repo-editor">
      <Field label={t("settings.projectName")}>
        <input className="input" value={name} onChange={(e) => setName(e.target.value)} autoFocus />
      </Field>
      <Field label={t("settings.projectAuthor")} desc={t("settings.projectAuthorDesc")} wide>
        <input className="input" value={author} placeholder={t("settings.projectAuthorHint")} onChange={(e) => setAuthor(e.target.value)} />
      </Field>
      <div className="repo-editor-foot">
        <div className="right">
          <button className="btn quiet" onClick={onClose}>
            {t("common.cancel")}
          </button>
          <button className="btn primary" disabled={busy || !name.trim()} onClick={submit}>
            {t("settings.save")}
          </button>
        </div>
      </div>
    </div>
  );
}

function Repos({ s, onAdded }: { s: SettingsData; onAdded: (s: SettingsData) => void }) {
  const [adding, setAdding] = useState(false);
  // ?open= opens a repository's page, as links from before it had one do.
  useEffect(() => {
    const r = s.repos.find((x) => x.source === query("open"));
    if (r) navigate(repoPath(r, s.repos), true);
  }, [s.repos]);
  return (
    <Section
      title={t("settings.repos")}
      desc={t("settings.reposDesc")}
      action={
        <button className="btn" onClick={() => setAdding(true)}>
          <Plus size={14} /> {t("settings.addRepos")}
        </button>
      }
    >
      {s.repos.length === 0 ? (
        <div className="boxed">
          <RepoChooser compact onAdded={onAdded} />
        </div>
      ) : (
        <div className="boxed">
          {s.repos.map((r) => (
            <div key={r.source} className="set-repo">
              <a className="row hoverable set-repo-row" {...link(repoPath(r, s.repos))}>
                {r.local ? <FolderGit2 size={15} className="faint" /> : <Cloud size={15} className="faint" />}
                <span className="lines">
                  <span className="title">{r.name}</span>
                  <span className="sub">
                    {r.shown}
                    {r.github && r.local && <span className="faint"> · {r.github}</span>}
                  </span>
                </span>
                <span className="end">
                  {r.missing && (
                    <span className="tag warn">
                      <TriangleAlert size={12} /> {t("settings.missing")}
                    </span>
                  )}
                  {r.suggestion?.state === "ready" && <span className="tag tint blue">{t("suggest.tag")}</span>}
                  {r.automerge === "safe" && <span className="tag">{t("repo.automerge")}</span>}
                  {r.linear.team && <span className="tag">Linear {r.linear.team}</span>}
                  <span className="tag">{r.gates.length ? tn("settings.gatesN", r.gates.length) : t("settings.noGates")}</span>
                  <ChevronRight size={14} className="faint chev" />
                </span>
              </a>
            </div>
          ))}
        </div>
      )}
      {adding && (
        <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && setAdding(false)} onKeyDown={(e) => e.key === "Escape" && setAdding(false)}>
          <div className="dialog wide" role="dialog" aria-label={t("settings.addRepos")}>
            <div className="dialog-head">
              <span>{t("nav.settings")}</span>
              <span className="faint">›</span>
              <span style={{ color: "var(--text)" }}>{t("settings.addRepos")}</span>
              <button className="icon-btn close" onClick={() => setAdding(false)} aria-label={t("common.close")}>
                <X size={15} />
              </button>
            </div>
            <RepoChooser
              onAdded={(next) => {
                onAdded(next);
                setAdding(false);
              }}
            />
          </div>
        </div>
      )}
    </Section>
  );
}

function NotifySection({ s, save }: { s: SettingsData; save: Save }) {
  const n = s.notify;
  const { data: push, reload } = useData<PushState>("/push");
  const [sub, setSub] = useState<PushSubscription | null>();
  const [busy, setBusy] = useState(false);
  const [contact, setContact] = useState(n.contact);
  const summaryOn = n.summary !== "off";
  const [summaryAt, setSummaryAt] = useState(summaryOn && n.summary ? n.summary : "09:00");
  const [, redraw] = useState(0);
  useEffect(() => setContact(n.contact), [n.contact]);
  useEffect(() => {
    if (n.summary !== "off") setSummaryAt(n.summary || "09:00");
  }, [n.summary]);
  useEffect(() => {
    subscription().then(setSub, () => setSub(null));
  }, []);
  const can = support();
  const registered = sub ? push?.subscriptions.find((x) => x.endpoint === sub.endpoint) : undefined;
  const mode = registered ? "push" : whileOpen() ? "open" : "off";
  const blocked = "Notification" in window && Notification.permission === "denied";
  const put = (next: Partial<SettingsData["notify"]>) => save("/settings", { notify: { off: n.off, contact: n.contact, summary: n.summary, release: n.release, ...next } });

  async function act(f: () => Promise<void>) {
    setBusy(true);
    try {
      await f();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
      setSub(await subscription().catch(() => null));
      reload();
      redraw((x) => x + 1);
    }
  }
  const turnOn = () =>
    act(async () => {
      const got = await enable(push!.key!);
      toast(got === "push" ? t("notify.enabledPush") : t("notify.enabledOpen"));
    });
  const turnOff = () =>
    act(async () => {
      await disable();
      toast(t("notify.disabled"));
    });
  const test = () =>
    act(async () => {
      await api("/push/test", {});
      toast(t("notify.tested"));
    });

  let title = t("notify.off");
  let sub2: ReactNode = t("notify.offSub");
  let actions: ReactNode = null;
  if (!n.ready || push?.ready === false) sub2 = t("notify.noKeys");
  else if (mode === "push" && registered) {
    title = t("notify.onPush");
    sub2 = registered.error ? (
      <span className="red">{t("notify.failed", { why: registered.error })}</span>
    ) : (
      [t("notify.via", { service: registered.service }), registered.sent && t("notify.lastSent", { when: ago(registered.sent) })].filter(Boolean).join(" · ")
    );
    actions = (
      <>
        <button className="btn" disabled={busy} onClick={test}>
          <BellRing size={14} /> {t("notify.test")}
        </button>
        <button className="btn quiet" disabled={busy} onClick={turnOff}>
          {t("notify.disable")}
        </button>
      </>
    );
  } else if (mode === "open") {
    title = t("notify.onOpen");
    sub2 = t("notify.onOpenSub");
    actions = (
      <button className="btn quiet" disabled={busy} onClick={turnOff}>
        {t("notify.disable")}
      </button>
    );
  } else if (blocked) sub2 = t("notify.blocked");
  else if (can === "install" || can === "insecure" || can === "none") sub2 = t(("notify." + can) as Key);
  else
    actions = (
      <button className="btn primary" disabled={busy || !push?.key} onClick={turnOn}>
        <Bell size={14} /> {t("notify.enable")}
      </button>
    );

  return (
    <Section title={t("notify.title")} desc={t("notify.desc")}>
      <div className="boxed">
        <div className="row tall">
          {mode === "off" ? <BellOff size={15} className="lead faint" /> : <Bell size={15} className="lead" />}
          <span className="lines">
            <span className="title">
              {title}
              <span className="tag here">{t("notify.here")}</span>
            </span>
            <span className="sub wrap">{sub2}</span>
          </span>
          {actions && <span className="end">{actions}</span>}
        </div>
      </div>
      <h3 className="set-sub">{t("notify.what")}</h3>
      <div className="boxed set-fields">
        {n.kinds.map((k) => (
          <Field key={k} label={t(("notify.kind." + k) as Key)} desc={t(("notify.kind." + k + "Desc") as Key)}>
            <input
              type="checkbox"
              className="check"
              checked={!n.off.includes(k)}
              onChange={(e) => put({ off: e.target.checked ? n.off.filter((x) => x !== k) : [...n.off, k] })}
            />
          </Field>
        ))}
        <Field label={t("notify.summary")} desc={t("notify.summaryDesc")}>
          <input type="checkbox" className="check" checked={summaryOn} onChange={(e) => put({ summary: e.target.checked ? summaryAt : "off" })} />
        </Field>
        {summaryOn && (
          <Field label={t("notify.summaryAt")} desc={t("notify.summaryAtDesc", { zone: s.strange.zone || Intl.DateTimeFormat().resolvedOptions().timeZone })}>
            <input
              type="time"
              className="input summary-time"
              value={summaryAt}
              aria-label={t("notify.summaryAt")}
              onChange={(e) => setSummaryAt(e.target.value)}
              onBlur={() => summaryAt && summaryAt !== (n.summary || "09:00") && put({ summary: summaryAt })}
              onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
            />
          </Field>
        )}
        {!n.off.includes("releases") && <ReleaseNotifyFields n={n} zone={s.strange.zone} put={put} />}
        <Field label={t("notify.contact")} desc={t("notify.contactDesc", { fallback: n.default_contact })} wide>
          <input
            className="input mono"
            value={contact}
            placeholder={n.default_contact}
            onChange={(e) => setContact(e.target.value)}
            onBlur={() => contact !== n.contact && put({ contact })}
            onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
          />
        </Field>
      </div>
    </Section>
  );
}

const weekDays = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];

// ReleaseNotifyFields are when kamar tells about the next releases: the day and time of each week, and how many pull
// requests or days without deploying it waits for before telling once.
function ReleaseNotifyFields({ n, zone, put }: { n: SettingsData["notify"]; zone: string; put: (next: Partial<SettingsData["notify"]>) => void }) {
  const r = n.release;
  const [at, setAt] = useState(r.at);
  const [draft, setDraft] = useState<{ pulls?: string; days?: string }>({});
  useEffect(() => setAt(r.at), [r.at]);
  const set = (change: Partial<typeof r>) => put({ release: { ...r, ...change } });
  const day = (d: string) => new Date(2024, 0, 1 + weekDays.indexOf(d)).toLocaleDateString(locale, { weekday: "long" });
  const number = (key: "pulls" | "days", label: Key, desc: Key) => (
    <Field label={t(label)} desc={t(desc)}>
      <input
        className="input live-number"
        type="number"
        min={0}
        max={999}
        value={draft[key] ?? String(r[key])}
        aria-label={t(label)}
        onChange={(e) => setDraft((d) => ({ ...d, [key]: e.target.value }))}
        onBlur={() => {
          const v = Math.min(Math.max(parseInt(draft[key] ?? "", 10) || 0, 0), 999);
          setDraft((d) => ({ ...d, [key]: undefined }));
          if (v !== r[key]) set({ [key]: v });
        }}
        onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
      />
    </Field>
  );
  return (
    <>
      <Field label={t("notify.releaseWeekly")} desc={t("notify.releaseWeeklyDesc", { zone: zone || Intl.DateTimeFormat().resolvedOptions().timeZone })}>
        <span className="release-weekly">
          <Select
            value={r.day}
            onChange={(d) => d !== r.day && set({ day: d })}
            align="right"
            label={t("notify.releaseWeekly")}
            options={[...weekDays.map((d) => ({ value: d, label: day(d) })), { value: "off", label: t("notify.releaseNever") }]}
          />
          {r.day !== "off" && (
            <input
              type="time"
              className="input summary-time"
              value={at}
              aria-label={t("notify.releaseAt")}
              onChange={(e) => setAt(e.target.value)}
              onBlur={() => at && at !== r.at && set({ at })}
              onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
            />
          )}
        </span>
      </Field>
      {number("pulls", "notify.releasePulls", "notify.releasePullsDesc")}
      {number("days", "notify.releaseDays", "notify.releaseDaysDesc")}
    </>
  );
}

function LinearSection({ s, save }: { s: SettingsData; save: Save }) {
  const [label, setLabel] = useState(s.linear.label);
  useEffect(() => setLabel(s.linear.label), [s.linear.label]);
  const put = (change: Partial<SettingsData["linear"]>) => save("/settings", { linear: { ...s.linear, ...change } }, t("settings.saved"));
  return (
    <Section title="Linear" desc={t("settings.linearDesc")}>
      <div className="boxed set-fields">
        <Field label={t("settings.label")} desc={t("settings.labelDesc")}>
          <input
            className="input"
            value={label}
            placeholder="kamar"
            onChange={(e) => setLabel(e.target.value)}
            onBlur={() => label !== s.linear.label && put({ label })}
            onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
          />
        </Field>
        <Field label={t("settings.lookEvery")}>
          <Select
            value={s.linear.every}
            onChange={(every) => put({ every })}
            align="right"
            options={["", "1m", "5m", "15m", "30m"].map((x) => ({ value: x, label: x ? t("settings.digestEvery", { every: x }) : t("settings.everyDefault") }))}
          />
        </Field>
      </div>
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

// TrackersSection is where the guards of new errors read them: each error tracker's address, the secret with its token,
// and what it reads.
function TrackersSection({ s, save }: { s: SettingsData; save: Save }) {
  const [list, setList] = useState<ErrorTracker[]>(s.error_trackers);
  useEffect(() => setList(s.error_trackers), [s.error_trackers]);
  const dirty = JSON.stringify(list) !== JSON.stringify(s.error_trackers);
  const put = (i: number, change: Partial<ErrorTracker>) => setList((l) => l.map((x, j) => (j === i ? { ...x, ...change } : x)));
  return (
    <Section
      title={t("trackers.title")}
      desc={t("trackers.desc")}
      action={
        <button className="btn" onClick={() => setList((l) => [...l, { name: "", url: "", token: "" }])}>
          <Plus size={14} /> {t("trackers.add")}
        </button>
      }
    >
      {list.length === 0 && <div className="boxed tracker-none">{t("trackers.none")}</div>}
      {list.map((tr, i) => (
        <div className="boxed set-fields tracker-box" key={i}>
          {trackerFields.map((f) => (
            <Field key={f.key} label={t(f.label)}>
              <input
                className="input"
                value={tr[f.key] || ""}
                placeholder={f.key === "name" ? t("trackers.f.nameHint") : f.hint}
                aria-label={t(f.label)}
                onChange={(e) => put(i, { [f.key]: e.target.value })}
              />
            </Field>
          ))}
          <div className="tracker-foot">
            <button className="btn quiet danger" onClick={() => setList((l) => l.filter((_, j) => j !== i))}>
              <X size={13} /> {t("trackers.remove")}
            </button>
          </div>
        </div>
      ))}
      {dirty && (
        <div className="tracker-save">
          <button className="btn primary" onClick={() => save("/settings", { error_trackers: list }, t("settings.saved"))}>
            {t("trackers.save")}
          </button>
        </div>
      )}
    </Section>
  );
}

const keyInfo: Record<string, { title: string; desc: string; url: string }> = {
  github: { title: "GitHub", desc: "settings.githubDesc", url: "https://github.com/settings/personal-access-tokens/new" },
  linear: { title: "Linear", desc: "settings.linearKeyDesc", url: "https://linear.app/settings/account/security" },
};

// infoOf describes a key: one of kamar's, or the GitHub token of one owner, named github:<owner>.
function infoOf(name: string) {
  const owner = name.startsWith("github:") ? name.slice(7) : "";
  if (owner) return { title: "GitHub · " + owner, desc: "settings.githubOwnerDesc", url: keyInfo.github.url };
  return keyInfo[name];
}

interface GitHubState {
  app: boolean;
  connected: boolean;
  login?: string;
  accounts?: string[] | null;
  problem?: string;
}

// GitHubConnect connects GitHub without a token: kamar registers an app of the user's own on GitHub, which they
// install on their account and organizations in the browser, and it acts as them through it.
function GitHubConnect() {
  const { data } = useData<GitHubState>("/github");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const q = new URLSearchParams(location.search);
    if (q.get("github") === "connected") {
      toast(t("gh.done"));
      q.delete("github");
      history.replaceState(history.state, "", location.pathname + (q.size ? "?" + q : ""));
    }
  }, []);
  async function connect() {
    setBusy(true);
    try {
      const r = await api<{ url: string }>("/github/connect", { origin: location.origin });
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
  return (
    <div className="row tall">
      <span className="lead">
        <GitHubMark />
      </span>
      <span className="lines">
        <span className="title">GitHub</span>
        <span className="sub wrap">
          {!data
            ? "…"
            : data.connected
              ? t("gh.connected", { login: data.login || "" }) +
                " · " +
                (accounts.length ? t("gh.on", { accounts: accounts.join(", ") }) : t("gh.nowhere")) +
                (data.problem ? " · " + data.problem : "")
              : t("gh.desc")}
        </span>
      </span>
      <span className="end">
        {data?.problem && (
          <span className="tag warn">
            <TriangleAlert size={12} /> {t("settings.keyProblem")}
          </span>
        )}
        {data && !data.connected && (
          <button className="btn primary" disabled={busy} onClick={connect}>
            {t("gh.connect")}
          </button>
        )}
        {data?.connected && (
          <>
            <button className="btn" disabled={busy} onClick={connect}>
              {data.problem ? t("gh.again") : t("gh.add")}
            </button>
            <button className="btn quiet" onClick={() => later(t("gh.disconnecting"), () => api("/github/disconnect", {}).then(() => true))}>
              {t("gh.disconnect")}
            </button>
          </>
        )}
      </span>
    </div>
  );
}

function Keys({ s, save }: { s: SettingsData; save: Save }) {
  const owners = Object.keys(s.keys)
    .filter((n) => n.startsWith("github:"))
    .sort();
  const [adding, setAdding] = useState(false);
  const [owner, setOwner] = useState("");
  const anyToken = owners.length > 0 || (s.keys.github && s.keys.github.state !== "missing");
  const [tokens, setTokens] = useState(false);
  return (
    <Section title={t("settings.keys")} desc={t("settings.keysDesc")}>
      <div className="boxed">
        <GitHubConnect />
        <KeyRow name="linear" k={s.keys.linear || { state: "missing" }} save={save} />
      </div>
      {!anyToken && !tokens ? (
        <div className="boxed" style={{ marginTop: 10 }}>
          <div className="row tall">
            <KeyRound size={15} className="lead faint" />
            <span className="lines">
              <span className="title">{t("gh.tokens")}</span>
              <span className="sub wrap">{t("gh.tokensDesc")}</span>
            </span>
            <span className="end">
              <button className="btn quiet" onClick={() => setTokens(true)}>
                {t("gh.show")}
              </button>
            </span>
          </div>
        </div>
      ) : (
        <div className="boxed" style={{ marginTop: 10 }}>
          <KeyRow name="github" k={s.keys.github || { state: "missing" }} save={save} />
          {owners.map((name) => (
            <KeyRow key={name} name={name} k={s.keys[name]} save={save} />
          ))}
          {adding ? (
            <div className="key-row">
              <div className="row tall">
                <KeyRound size={15} className="lead faint" />
                <span className="lines">
                  <span className="title">{t("settings.githubOwnerAdd")}</span>
                  <span className="sub wrap">{t("settings.githubOwnerHint")}</span>
                </span>
              </div>
              <div className="key-form">
                <input className="input" autoFocus placeholder={t("settings.githubOwner")} value={owner} onChange={(e) => setOwner(e.target.value.trim())} />
                <button type="button" className="btn quiet" onClick={() => setAdding(false)}>
                  {t("common.cancel")}
                </button>
              </div>
              {/^[A-Za-z0-9][A-Za-z0-9-]{0,38}$/.test(owner) && (
                <KeyRow
                  name={"github:" + owner.toLowerCase()}
                  k={{ state: "missing" }}
                  save={async (path, body, done) => {
                    const ok = await save(path, body, done);
                    if (ok) {
                      setAdding(false);
                      setOwner("");
                    }
                    return ok;
                  }}
                  open
                />
              )}
            </div>
          ) : (
            <div className="row tall">
              <Plus size={15} className="lead faint" />
              <span className="lines">
                <span className="title">{t("settings.githubOwnerAdd")}</span>
                <span className="sub wrap">{t("settings.githubOwnerWhy")}</span>
              </span>
              <span className="end">
                <button className="btn" onClick={() => setAdding(true)}>
                  {t("settings.keyAdd")}
                </button>
              </span>
            </div>
          )}
        </div>
      )}
    </Section>
  );
}

function KeyRow({ name, k, save, open }: { name: string; k: KeyState; save: Save; open?: boolean }) {
  const info = infoOf(name);
  const [editing, setEditing] = useState(!!open);
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit() {
    setBusy(true);
    const ok = await save("/settings/keys", { name, key: value }, t("settings.keySaved", { name: info.title }));
    setBusy(false);
    if (ok) {
      setEditing(false);
      setValue("");
    }
  }
  return (
    <div className="key-row">
      <div className="row tall">
        <KeyRound size={15} className={"lead " + (k.state === "saved" ? "ok" : "faint")} />
        <span className="lines">
          <span className="title">{info.title}</span>
          <span className="sub wrap">
            {k.state === "saved"
              ? k.who
                ? t("settings.keyWho", { who: k.who })
                : t("settings.keyOk")
              : k.state === "missing"
                ? t(info.desc as any)
                : k.problem}
          </span>
        </span>
        <span className="end">
          {k.state !== "saved" && k.state !== "missing" && (
            <span className="tag warn">
              <TriangleAlert size={12} /> {t("settings.keyProblem")}
            </span>
          )}
          {!editing && (
            <button className="btn" onClick={() => setEditing(true)}>
              {k.state === "missing" ? t("settings.keyAdd") : t("settings.keyChange")}
            </button>
          )}
          {!editing && k.state !== "missing" && (
            <button
              className="btn quiet"
              onClick={() => later(t("settings.keyRemoving", { name: info.title }), () => save("/settings/keys", { name, remove: true }))}
            >
              {t("common.remove")}
            </button>
          )}
        </span>
      </div>
      {editing && (
        <form
          className="key-form"
          onSubmit={(e) => {
            e.preventDefault();
            submit();
          }}
        >
          <input
            className="input mono"
            type="password"
            autoComplete="off"
            autoFocus
            value={value}
            placeholder={t("settings.keyPaste")}
            onChange={(e) => setValue(e.target.value)}
          />
          <button className="btn primary" disabled={busy || !value.trim()}>
            {busy ? t("settings.keyChecking") : t("settings.save")}
          </button>
          <button type="button" className="btn quiet" onClick={() => setEditing(false)}>
            {t("common.cancel")}
          </button>
          <a className="link key-new" href={info.url} target="_blank" rel="noreferrer">
            {t("settings.keyNew", { name: info.title })}
          </a>
        </form>
      )}
    </div>
  );
}

// Machines are the user's computers that run tasks for kamar, and where new tasks go: kamar's server, which is
// always on, or one of them, which runs them while it is on.
// ThisComputer, in the desktop app, has the computer it runs on run tasks for kamar: kamar connects it, and the app
// keeps kamar worker running in WSL. The Access service token's secret stays on the computer.
function ThisComputer({ machines }: { machines?: Machine[] }) {
  const { data: me } = useData<{ access?: boolean; accessKept?: boolean }>("/me");
  const [state, setState] = useState<WorkerState>();
  const [name, setName] = useState("");
  const [slots, setSlots] = useState(3);
  const [accessId, setAccessId] = useState("");
  const [accessSecret, setAccessSecret] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [asked, setAsked] = useState(0);
  // cancels is how many tasks stopping kamar worker here would cancel, once the app said so; -1 when it cannot say.
  const [cancels, setCancels] = useState(0);
  useEffect(() => {
    setError(undefined);
    askWorker({ action: "status" }, 4000)
      .then((r) => {
        setState(r.state);
        setName((n) => n || r.state.machine || r.state.hostname);
      })
      .catch((e) => setError((e as Error).message));
  }, [asked]);
  async function enable() {
    setBusy(true);
    setError(undefined);
    try {
      const got = await api<{ token: string; access_id?: string; access_secret?: string }>("/machines/connect", { name: name.trim() });
      const id = accessId.trim() || got.access_id || "";
      const secret = accessSecret.trim() || got.access_secret || "";
      const r = await askWorker({ action: "enable", server: location.origin, token: got.token, machine: name.trim(), slots, accessId: id, accessSecret: secret });
      setState(r.state);
      if (r.error) setError(r.error);
      else {
        setAccessSecret("");
        toast(t("where.thisOn"), { sub: name.trim() });
      }
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function disable(force = false) {
    setBusy(true);
    setError(undefined);
    try {
      // Stopping waits for kamar worker to record its tasks cancelled.
      const r = await askWorker({ action: "disable", force }, 45000);
      setState(r.state);
      setCancels(r.state.tasks || 0);
      if (r.error && !r.state.tasks) setError(r.error);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  if (!state)
    return (
      <div className="boxed this-computer">
        <div className="row tall">
          <Monitor size={15} className="lead faint" />
          <span className="lines">
            <span className="title">{t("where.this")}</span>
            <span className="sub wrap">{error || t("where.thisAsking")}</span>
          </span>
          {error && (
            <span className="end">
              <button className="btn quiet" onClick={() => setAsked(asked + 1)}>
                {t("common.retry")}
              </button>
            </span>
          )}
        </div>
      </div>
    );
  const online = machines?.find((m) => m.name === state.machine)?.online;
  return (
    <div className="boxed this-computer">
      <div className="row tall">
        <Monitor size={15} className="lead faint" />
        <span className="lines">
          <span className="title">
            {t("where.this")}
            {state.enabled && <span className={"dot " + (online ? "on" : "off")} aria-hidden="true" />}
          </span>
          <span className="sub wrap">
            {state.enabled
              ? state.updating
                ? state.updateWaits && state.updateWaits > 0
                  ? tn("where.thisUpdating", state.updateWaits)
                  : state.updateWaits
                    ? t("where.thisUpdatingSome")
                    : t("app.updating")
                : online
                  ? t("where.thisWorking", { name: state.machine })
                  : state.problem || t("where.thisStarting", { name: state.machine })
              : t("where.thisDesc")}
          </span>
        </span>
        {state.enabled && (
          <span className="end">
            {cancels !== 0 ? (
              <>
                <button className="btn quiet" disabled={busy} onClick={() => setCancels(0)}>
                  {t("common.cancel")}
                </button>
                <button className="btn danger" disabled={busy} onClick={() => disable(true)}>
                  {cancels < 0 ? t("where.thisOffAnywaySome") : tn("where.thisOffAnyway", cancels)}
                </button>
              </>
            ) : (
              <button className="btn quiet" disabled={busy} onClick={() => disable()}>
                {t("where.thisOff")}
              </button>
            )}
          </span>
        )}
      </div>
      {!state.enabled && (
        <div className="this-form">
          <Field label={t("where.thisName")} desc={t("where.thisNameDesc")}>
            <input className="input" value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label={t("where.thisSlots")} desc={t("where.thisSlotsDesc")}>
            <input className="input" type="number" min={1} max={16} value={slots} onChange={(e) => setSlots(Number(e.target.value) || 1)} />
          </Field>
          {me?.access && !me.accessKept && (
            <Field label={t("where.thisAccess")} desc={t("where.thisAccessDesc")} wide>
              <div className="grid2">
                <input className="input mono" placeholder="Client ID" value={accessId} onChange={(e) => setAccessId(e.target.value)} />
                <input className="input mono" type="password" placeholder="Client Secret" value={accessSecret} onChange={(e) => setAccessSecret(e.target.value)} />
              </div>
            </Field>
          )}
          {error && <div className="error">{error}</div>}
          <div className="this-foot">
            <button className="btn primary" disabled={busy || !name.trim() || (!!me?.access && !me.accessKept && (!accessId.trim() || !accessSecret.trim()))} onClick={enable}>
              {t("where.thisOn")}
            </button>
          </div>
        </div>
      )}
      {state.enabled && cancels !== 0 && (
        <div className="error" style={{ margin: "0 14px 12px" }}>
          {cancels < 0 ? t("where.thisBusySome") : tn("where.thisBusy", cancels)}
        </div>
      )}
      {state.enabled && error && <div className="error" style={{ margin: "0 14px 12px" }}>{error}</div>}
    </div>
  );
}

// ReviewSection is how the review of the inbox puts alike things together, and how much of the inbox it reads.
function ReviewSection({ review, save }: { review: ReviewSettings; save: Save }) {
  const [draft, setDraft] = useState<Partial<Record<keyof ReviewSettings, string>>>({});
  const fields: { key: keyof ReviewSettings; label: Key; desc: Key; min: number; max: number }[] = [
    { key: "batch", label: "inboxReview.batch", desc: "inboxReview.batchDesc", min: 2, max: 20 },
    { key: "small_lines", label: "inboxReview.small", desc: "inboxReview.smallDesc", min: 1, max: 5000 },
    { key: "max", label: "inboxReview.max", desc: "inboxReview.maxDesc", min: 1, max: 150 },
    { key: "notices", label: "inboxReview.notices", desc: "inboxReview.noticesDesc", min: 1, max: 100 },
  ];
  return (
    <Section title={t("inboxReview.settings")} desc={t("inboxReview.settingsDesc")}>
      <div className="boxed set-fields">
        {fields.map((f) => (
          <Field key={f.key} label={t(f.label)} desc={t(f.desc)}>
            <input
              className="input live-number"
              type="number"
              min={f.min}
              max={f.max}
              value={draft[f.key] ?? String(review[f.key])}
              onChange={(e) => setDraft((d) => ({ ...d, [f.key]: e.target.value }))}
              onBlur={() => {
                const n = Math.min(Math.max(parseInt(draft[f.key] ?? "", 10) || review[f.key], f.min), f.max);
                setDraft((d) => ({ ...d, [f.key]: undefined }));
                if (n !== review[f.key]) save("/settings", { inbox_review: { ...review, [f.key]: n } }, t("settings.saved"));
              }}
            />
          </Field>
        ))}
      </div>
    </Section>
  );
}

// LiveFields are how the Changes of a running task follow it: whether they do, how often, and with how much diff.
function LiveFields({ live, save }: { live: LiveChanges; save: Save }) {
  const [every, setEvery] = useState<string>();
  const [mb, setMB] = useState<string>();
  const put = (next: LiveChanges) => save("/settings", { live_changes: next }, t("settings.saved"));
  const number = (draft: string | undefined, now: number, lo: number, hi: number) => Math.min(Math.max(parseInt(draft ?? "", 10) || now, lo), hi);
  return (
    <>
      <Field label={t("settings.live")} desc={t("settings.liveDesc")}>
        <input type="checkbox" className="check" checked={live.on} onChange={(e) => put({ ...live, on: e.target.checked })} />
      </Field>
      {live.on && (
        <>
          <Field label={t("settings.liveEvery")} desc={t("settings.liveEveryDesc")}>
            <input
              className="input live-number"
              type="number"
              min={2}
              max={300}
              value={every ?? String(live.every)}
              onChange={(e) => setEvery(e.target.value)}
              onBlur={() => {
                const n = number(every, live.every, 2, 300);
                setEvery(undefined);
                if (n !== live.every) put({ ...live, every: n });
              }}
            />
          </Field>
          <Field label={t("settings.liveMax")} desc={t("settings.liveMaxDesc")}>
            <input
              className="input live-number"
              type="number"
              min={1}
              max={16}
              value={mb ?? String(live.max_mb)}
              onChange={(e) => setMB(e.target.value)}
              onBlur={() => {
                const n = number(mb, live.max_mb, 1, 16);
                setMB(undefined);
                if (n !== live.max_mb) put({ ...live, max_mb: n });
              }}
            />
          </Field>
        </>
      )}
    </>
  );
}

// PromptNotesFields are whether each message of the user in a Claude Code session brings the notes that have to do
// with it, how many at most, from what score and how close to the best one.
function PromptNotesFields({ notes, save }: { notes: PromptNotes; save: Save }) {
  const [most, setMost] = useState<string>();
  const [score, setScore] = useState<string>();
  const [share, setShare] = useState<string>();
  const percent = Math.round(notes.best_share * 100);
  const put = (next: PromptNotes) => save("/settings", { prompt_notes: next }, t("settings.saved"));
  const number = (draft: string | undefined, now: number, lo: number, hi: number) => Math.min(Math.max(Number(draft ?? "") || now, lo), hi);
  return (
    <>
      <Field label={t("settings.promptNotes")} desc={t("settings.promptNotesDesc")}>
        <input type="checkbox" className="check" checked={notes.on} onChange={(e) => put({ ...notes, on: e.target.checked })} />
      </Field>
      {notes.on && (
        <>
          <Field label={t("settings.promptNotesMax")} desc={t("settings.promptNotesMaxDesc")}>
            <input
              className="input live-number"
              type="number"
              min={1}
              max={10}
              value={most ?? String(notes.max)}
              onChange={(e) => setMost(e.target.value)}
              onBlur={() => {
                const n = Math.round(number(most, notes.max, 1, 10));
                setMost(undefined);
                if (n !== notes.max) put({ ...notes, max: n });
              }}
            />
          </Field>
          <Field label={t("settings.promptNotesScore")} desc={t("settings.promptNotesScoreDesc")}>
            <input
              className="input live-number"
              type="number"
              min={2}
              max={50}
              step={0.5}
              value={score ?? String(notes.min_score)}
              onChange={(e) => setScore(e.target.value)}
              onBlur={() => {
                const n = number(score, notes.min_score, 2, 50);
                setScore(undefined);
                if (n !== notes.min_score) put({ ...notes, min_score: n });
              }}
            />
          </Field>
          <Field label={t("settings.promptNotesShare")} desc={t("settings.promptNotesShareDesc")}>
            <input
              className="input live-number"
              type="number"
              min={10}
              max={100}
              step={5}
              value={share ?? String(percent)}
              onChange={(e) => setShare(e.target.value)}
              onBlur={() => {
                const n = Math.round(number(share, percent, 10, 100));
                setShare(undefined);
                if (n !== percent) put({ ...notes, best_share: n / 100 });
              }}
            />
          </Field>
        </>
      )}
    </>
  );
}

// NoteUseFields are how Trust measures whether the notes of the brain serve: after how many weeks without a task that
// received it a note counts as unused, from what score a finding of the reviewer repeats a note, after how many weeks a
// note's marks weigh half, whether and how much the search moves a note by its utility, and after how many tasks a note
// nobody used counts as ignored.
function NoteUseFields({ use, save }: { use: NoteUseSettings; save: Save }) {
  const put = (next: NoteUseSettings) => save("/settings", { note_use: next }, t("settings.saved"));
  return (
    <>
      <NumberField label={t("settings.noteUseWeeks")} desc={t("settings.noteUseWeeksDesc")} now={use.unused_weeks} lo={1} hi={52}
        set={(n) => put({ ...use, unused_weeks: n })} />
      <NumberField label={t("settings.noteUseScore")} desc={t("settings.noteUseScoreDesc")} now={use.repeat_score} lo={10} hi={500} step={5}
        set={(n) => put({ ...use, repeat_score: n })} />
      <NumberField label={t("settings.noteUseHalfLife")} desc={t("settings.noteUseHalfLifeDesc")} now={use.half_life_weeks} lo={1} hi={104}
        set={(n) => put({ ...use, half_life_weeks: n })} />
      <NumberField label={t("settings.noteUseIgnored")} desc={t("settings.noteUseIgnoredDesc")} now={use.ignored_after} lo={1} hi={100}
        set={(n) => put({ ...use, ignored_after: n })} />
      <Field label={t("settings.noteUseSearch")} desc={t("settings.noteUseSearchDesc")}>
        <input type="checkbox" className="check" checked={!use.search_off} onChange={(e) => put({ ...use, search_off: !e.target.checked })} />
      </Field>
      {!use.search_off && (
        <NumberField label={t("settings.noteUseWeight")} desc={t("settings.noteUseWeightDesc")} now={Math.round(use.search_weight * 100)} lo={1} hi={50}
          set={(n) => put({ ...use, search_weight: n / 100 })} />
      )}
    </>
  );
}

// LibrarianFields are how the librarian keeps the brain each day: whether it runs, at what time, how many notes its
// agents look at on each shelf, and after how many weeks unused it archives a note.
function LibrarianFields({ lib, save }: { lib: LibrarianSettings; save: Save }) {
  const put = (next: LibrarianSettings) => save("/settings", { librarian: next }, t("settings.saved"));
  const [at, setAt] = useState<string>();
  return (
    <>
      <Field label={t("settings.librarian")} desc={t("settings.librarianDesc")}>
        <input type="checkbox" className="check" checked={lib.on} aria-label={t("settings.librarian")} onChange={(e) => put({ ...lib, on: e.target.checked })} />
      </Field>
      {lib.on && (
        <>
          <Field label={t("settings.librarianAt")} desc={t("settings.librarianAtDesc")}>
            <input
              className="input live-number"
              type="time"
              value={at ?? lib.at}
              aria-label={t("settings.librarianAt")}
              onChange={(e) => setAt(e.target.value)}
              onBlur={() => {
                const next = at;
                setAt(undefined);
                if (next && /^\d\d:\d\d$/.test(next) && next !== lib.at) put({ ...lib, at: next });
              }}
            />
          </Field>
          <NumberField label={t("settings.librarianNotes")} desc={t("settings.librarianNotesDesc")} now={lib.notes_per_day} lo={1} hi={200}
            set={(n) => put({ ...lib, notes_per_day: n })} />
          <NumberField label={t("settings.librarianIdle")} desc={t("settings.librarianIdleDesc")} now={lib.idle_weeks} lo={2} hi={104}
            set={(n) => put({ ...lib, idle_weeks: n })} />
        </>
      )}
    </>
  );
}

// NumberField is a number the user types, kept between lo and hi, whole unless step says otherwise, saved once they
// leave the field.
function NumberField(p: { label: string; desc: string; now: number; lo: number; hi: number; step?: number; set: (n: number) => void }) {
  const [draft, setDraft] = useState<string>();
  return (
    <Field label={p.label} desc={p.desc}>
      <input
        className="input live-number"
        type="number"
        min={p.lo}
        max={p.hi}
        step={p.step}
        value={draft ?? String(p.now)}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          const n = Math.round(Math.min(Math.max(Number(draft ?? "") || p.now, p.lo), p.hi));
          setDraft(undefined);
          if (n !== p.now) p.set(n);
        }}
      />
    </Field>
  );
}

// AloneSection is whether the factory works alone: the switch, whether it pulls the manual tasks too, whether the
// issues of Linear come in automatic, and where an automatic task goes while its computer is off.
function AloneSection({ s, save }: { s: SettingsData; save: Save }) {
  const a = s.autostart;
  const { data: machines } = useData<Machine[]>("/machines");
  const put = (next: Partial<typeof a>) => save("/settings", { autostart: { ...a, ...next } }, t("settings.saved"));
  const others = (machines || []).filter((m) => m.slots > 0 || m.updating);
  return (
    <Section title={t("factory.title")} desc={t("factory.settingsDesc")}>
      <div className="boxed set-fields" style={{ marginBottom: 18 }}>
        <Field label={t("factory.switch")} desc={t("factory.switchDesc")}>
          <input type="checkbox" className="check" checked={a.on} onChange={(e) => put({ on: e.target.checked })} />
        </Field>
        <Field label={t("factory.manual")} desc={t("factory.manualDesc")}>
          <input type="checkbox" className="check" checked={a.manual} onChange={(e) => put({ manual: e.target.checked })} />
        </Field>
        <Field label={t("factory.linear")} desc={t("factory.linearDesc")}>
          <input type="checkbox" className="check" checked={a.linear} onChange={(e) => put({ linear: e.target.checked })} />
        </Field>
        <Field label={t("factory.fallback")} desc={t("factory.fallbackDesc")}>
          <Select
            value={a.fallback}
            onChange={(v) => put({ fallback: v })}
            label={t("factory.fallback")}
            options={[
              { value: "", label: t("factory.fallbackNone") },
              { value: "server", label: t("start.server") },
              ...others.map((m) => ({ value: m.name, label: m.name })),
            ]}
          />
        </Field>
      </div>
    </Section>
  );
}

// LearnNotes is the most notes a task proposes from what it learned.
function LearnNotes({ most, save }: { most: number; save: Save }) {
  const [draft, setDraft] = useState<string>();
  return (
    <Field label={t("settings.learnNotes")} desc={t("settings.learnNotesDesc")}>
      <input
        className="input live-number"
        type="number"
        min={1}
        max={10}
        value={draft ?? String(most)}
        aria-label={t("settings.learnNotes")}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          const n = Math.min(Math.max(parseInt(draft ?? "", 10) || most, 1), 10);
          setDraft(undefined);
          if (n !== most) save("/settings", { learn_notes: n }, t("settings.saved"));
        }}
      />
    </Field>
  );
}

// ReadyEvery is how often a free computer brings up to date the worktrees it keeps ready, in minutes.
function ReadyEvery({ minutes, save }: { minutes: number; save: Save }) {
  const [draft, setDraft] = useState<string>();
  return (
    <Field label={t("settings.readyEvery")} desc={t("settings.readyEveryDesc")}>
      <input
        className="input live-number"
        type="number"
        min={1}
        max={1440}
        value={draft ?? String(minutes)}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          const n = Math.min(Math.max(parseInt(draft ?? "", 10) || minutes, 1), 1440);
          setDraft(undefined);
          if (n !== minutes) save("/settings", { ready_every: n }, t("settings.saved"));
        }}
      />
    </Field>
  );
}

function Machines({ s, save }: { s: SettingsData; save: Save }) {
  const { data } = useData<Machine[]>("/machines");
  return (
    <Section title={t("where.computers")} desc={t("where.computersDesc")}>
      <div className="boxed set-fields" style={{ marginBottom: 10 }}>
        <Field label={t("settings.learn")} desc={t("settings.learnDesc")}>
          <input type="checkbox" className="check" checked={s.learn} onChange={(e) => save("/settings", { learn: e.target.checked }, t("settings.saved"))} />
        </Field>
        {s.learn && <LearnNotes most={s.learn_notes} save={save} />}
        {s.learn && (
          <Field label={t("settings.reviewNotes")} desc={t("settings.reviewNotesDesc")}>
            <input
              type="checkbox"
              className="check"
              checked={s.review_notes}
              onChange={(e) => save("/settings", { review_notes: e.target.checked }, t("settings.saved"))}
            />
          </Field>
        )}
        <Field label={t("settings.ciFix")} desc={t("settings.ciFixDesc")}>
          <input type="checkbox" className="check" checked={s.ci_fix} onChange={(e) => save("/settings", { ci_fix: e.target.checked }, t("settings.saved"))} />
        </Field>
        <Field label={t("settings.pullDecisions")} desc={t("settings.pullDecisionsDesc")}>
          <input
            type="checkbox"
            className="check"
            checked={s.pull_decisions.on}
            onChange={(e) => save("/settings", { pull_decisions: { ...s.pull_decisions, on: e.target.checked } }, t("settings.saved"))}
          />
        </Field>
        {s.pull_decisions.on && (
          <Field label={t("settings.pullDecisionsKinds")} desc={t("settings.pullDecisionsKindsDesc")}>
            <span className="set-kinds">
              {(s.pull_decisions.all || ["product", "design", "technical"]).map((k) => {
                const on = s.pull_decisions.kinds.includes(k);
                return (
                  <label key={k} className="set-kind">
                    <input
                      type="checkbox"
                      className="check"
                      checked={on}
                      disabled={on && s.pull_decisions.kinds.length === 1}
                      onChange={() =>
                        save("/settings", { pull_decisions: { on: true, kinds: on ? s.pull_decisions.kinds.filter((x) => x !== k) : [...s.pull_decisions.kinds, k] } }, t("settings.saved"))
                      }
                    />
                    {t(("pd.kind." + k) as Key)}
                  </label>
                );
              })}
            </span>
          </Field>
        )}
        <LiveFields live={s.live_changes} save={save} />
        <ReadyEvery minutes={s.ready_every} save={save} />
        {data && data.length > 0 && (
          <Field label={t("where.default")} desc={t("where.defaultDesc")}>
            <MachinePicker value={s.machine} align="right" onChange={(m) => save("/settings", { machine: m || "server" }, t("settings.saved"))} />
          </Field>
        )}
      </div>
      {desktop && <ThisComputer machines={data} />}
      <div className="boxed">
        {!data && <Skeleton rows={1} />}
        {data?.map((m) => (
          <div className="row tall" key={m.name}>
            <Monitor size={15} className="lead faint" />
            <span className="lines">
              <span className="title">
                {m.name}
                <span className={"dot " + (m.online ? "on" : "off")} aria-hidden="true" />
              </span>
              <span className="sub">
                {m.updating
                  ? t("where.updating")
                  : m.slots === 0
                    ? t("where.noTasks", { when: m.seen ? ago(m.seen) : "" })
                    : m.online
                      ? t("where.on", { slots: m.slots })
                      : t("where.offSince", { when: m.seen ? ago(m.seen) : "" })}
                {m.running > 0 && " · " + tn("where.running", m.running)}
                {m.waiting > 0 && " · " + tn("where.waiting", m.waiting)}
              </span>
            </span>
          </div>
        ))}
        <ConnectOther />
      </div>
    </Section>
  );
}

// ConnectOther gives the command that connects another computer of the user's, such as a Mac, to paste in its
// terminal: it installs kamar there, connects it and brings kamar's plugin for Claude Code.
function ConnectOther() {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [command, setCommand] = useState("");
  async function create() {
    setBusy(true);
    try {
      const got = await api<{ command: string }>("/machines/join", { name: name.trim() });
      setCommand(got.command);
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="row tall connect-other">
      <Plus size={15} className="lead faint" />
      <span className="lines">
        <span className="title">{t("where.connectOther")}</span>
        <span className="sub wrap">{t("where.connectOtherDesc")}</span>
        {open && !command && (
          <span className="connect-form">
            <input
              className="input"
              autoFocus
              value={name}
              placeholder={t("where.connectName")}
              onChange={(e) => setName(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && name.trim() && create()}
            />
            <button className="btn primary" disabled={busy || !name.trim()} onClick={create}>
              {t("where.connectCreate")}
            </button>
          </span>
        )}
        {command && (
          <span className="connect-command">
            <code className="mono">{command}</code>
            <button
              className="icon-btn"
              title={t("task.resumeCopy")}
              aria-label={t("task.resumeCopy")}
              onClick={() => navigator.clipboard?.writeText(command).then(() => toast(t("task.resumeCopied")), () => {})}
            >
              <Copy size={13} />
            </button>
          </span>
        )}
        {command && <span className="sub wrap faint">{t("where.connectNote")}</span>}
      </span>
      {!open && (
        <span className="end">
          <button className="btn" onClick={() => setOpen(true)}>
            {t("where.connectStart")}
          </button>
        </span>
      )}
    </div>
  );
}

// ChatSection is how the conversations with Claude Code run: where, how, and what a message may carry.
function ChatSection({ chat, save }: { chat: ChatSettings; save: Save }) {
  const [draft, setDraft] = useState<Partial<Record<"server_slots" | "idle" | "attach_mb", string>>>({});
  const put = (next: Partial<ChatSettings>) => save("/settings", { chat: { ...chat, ...next } }, t("settings.saved"));
  const number = (k: "server_slots" | "attach_mb", lo: number, hi: number) => (
    <input
      className="input live-number"
      type="number"
      min={lo}
      max={hi}
      value={draft[k] ?? String(chat[k])}
      onChange={(e) => setDraft({ ...draft, [k]: e.target.value })}
      onBlur={() => {
        const n = Math.min(Math.max(parseInt(draft[k] ?? "", 10), lo), hi);
        setDraft({ ...draft, [k]: undefined });
        if (!Number.isNaN(n) && n !== chat[k]) put(k === "server_slots" && n === 0 ? { server_slots: -1 } : { [k]: n });
      }}
    />
  );
  const modeName = (m: string) => {
    const key = ("chat.mode." + m) as Key;
    return t(key) === key ? m : t(key);
  };
  return (
    <Section title={t("nav.chat")} desc={t("chat.settings.desc")}>
      <div className="boxed set-fields">
        <Field label={t("chat.settings.slots")} desc={t("chat.settings.slotsDesc")}>
          {number("server_slots", 0, 32)}
        </Field>
        <Field label={t("chat.settings.permission")} desc={t("chat.settings.permissionDesc")}>
          <Select value={chat.permission} onChange={(m) => put({ permission: m })} options={chat.modes.map((m) => ({ value: m, label: modeName(m) }))} />
        </Field>
        <Field label={t("chat.settings.idle")} desc={t("chat.settings.idleDesc")}>
          <input
            className="input live-number"
            value={draft.idle ?? chat.idle}
            onChange={(e) => setDraft({ ...draft, idle: e.target.value })}
            onBlur={() => {
              const v = (draft.idle ?? chat.idle).trim();
              setDraft({ ...draft, idle: undefined });
              if (v && v !== chat.idle) put({ idle: v });
            }}
          />
        </Field>
        <Field label={t("chat.settings.attach")} desc={t("chat.settings.attachDesc")}>
          {number("attach_mb", 1, 40)}
        </Field>
        <Field label={t("chat.settings.dictation")} desc={t("chat.settings.dictationDesc")}>
          <input type="checkbox" className="check" checked={chat.dictation} onChange={(e) => put({ dictation: e.target.checked })} />
        </Field>
      </div>
    </Section>
  );
}

// ServerSection is the version kamar's server runs and how its updates of itself went, which kamar.yaml turns on.
function ServerSection({ s, save }: { s: SettingsData; save: Save }) {
  const u = s.update;
  const [hold, setHold] = useState<string>();
  const [machineHold, setMachineHold] = useState<string>();
  if (!u) return null;
  return (
    <Section title={t("server.title")} desc={t("server.desc")}>
      <div className="boxed">
        <div className="row tall">
          <Server size={15} className="lead faint" />
          <span className="lines">
            <span className="title">{t("server.version", { version: u.version })}</span>
            <span className="sub wrap">{u.on ? t("server.on", { repo: u.repo, branch: u.branch }) : t("server.off")}</span>
          </span>
        </div>
        {u.waiting && (
          <div className="row tall">
            <RefreshCw size={15} className="lead faint" />
            <span className="lines">
              <span className="title">{t("server.waiting", { version: u.waiting })}</span>
              <span className="sub wrap">
                {t("server.waitsFor", { what: serverWork(u.here) })}
                {u.waiting_since && " · " + t("server.waitingSince", { when: ago(u.waiting_since) })}
                {u.holding_since && " · " + t("update.holding", { when: ago(u.holding_since) })}
              </span>
            </span>
          </div>
        )}
        {u.installed && (
          <div className="row tall">
            <RefreshCw size={15} className="lead faint" />
            <span className="lines">
              <span className="title">{t("server.installed", { version: u.installed })}</span>
              <span className="sub wrap">
                {t("server.installedFrom", { version: u.from || "?", when: u.installed_at ? ago(u.installed_at) : "" })}
                {u.trying && " · " + t("server.trying", { version: u.trying })}
              </span>
            </span>
          </div>
        )}
        {u.problem && (
          <div className="row tall">
            <TriangleAlert size={15} className="lead faint" />
            <span className="lines">
              <span className="title">{t("server.problem")}</span>
              <span className="sub wrap">
                {u.problem}
                {u.problem_at && " · " + ago(u.problem_at)}
              </span>
            </span>
          </div>
        )}
        {u.failed && u.failed.length > 0 && (
          <div className="row tall">
            <RefreshCw size={15} className="lead faint" />
            <span className="lines">
              <span className="sub wrap">{t("server.failed", { versions: u.failed.join(", ") })}</span>
            </span>
          </div>
        )}
      </div>
      <div className="boxed set-fields">
        <Field label={t("server.maxHold")} desc={t("server.maxHoldDesc")}>
          <input
            className="input live-number"
            value={hold ?? u.max_hold}
            onChange={(e) => setHold(e.target.value)}
            onBlur={() => {
              const v = (hold ?? u.max_hold).trim();
              setHold(undefined);
              if (v && v !== u.max_hold) save("/settings", { update: { max_hold: v } }, t("settings.saved"));
            }}
          />
        </Field>
        {u.machine_hold !== undefined && (
          <Field label={t("server.machineHold")} desc={t("server.machineHoldDesc")}>
            <input
              className="input live-number"
              value={machineHold ?? u.machine_hold}
              onChange={(e) => setMachineHold(e.target.value)}
              onBlur={() => {
                const v = (machineHold ?? u.machine_hold ?? "").trim();
                setMachineHold(undefined);
                if (v && v !== u.machine_hold) save("/settings", { update: { machine_hold: v } }, t("settings.saved"));
              }}
            />
          </Field>
        )}
      </div>
    </Section>
  );
}

// DesktopSection offers the desktop app for Windows that this kamar carries, and says whether the one this page runs
// in is up to date; the app updates itself from here.
function DesktopSection() {
  const { data, error } = useData<DesktopApp>("/app/windows");
  if (error && !data) return null;
  const behind = desktop && data && desktop.version !== data.version && desktop.version !== "dev";
  return (
    <Section title={t("app.title")} desc={t("app.desc")}>
      <div className="boxed">
        <div className="row tall">
          <Monitor size={15} className="lead faint" />
          <span className="lines">
            <span className="title">{t("app.windows")}</span>
            <span className="sub wrap">
              {data ? t("app.version", { version: data.version }) : ""}
              {desktop && " · " + (behind ? t("app.behind", { version: desktop.version }) : t("app.current"))}
            </span>
          </span>
          <span className="end">
            {behind ? (
              <button className="btn" onClick={() => updateDesktop(true)}>
                {t("app.updateNow")}
              </button>
            ) : (
              !desktop && (
                <a className="btn" href="/api/app/windows/download" download="Kamar.exe">
                  {t("app.download")}
                </a>
              )
            )}
          </span>
        </div>
        {!desktop && <p className="set-sub faint">{t("app.installHint")}</p>}
      </div>
    </Section>
  );
}

const themeIcons: Record<Theme, typeof Bell> = { system: Monitor, light: Sun, dark: Moon };

// Appearance chooses the theme of this device, which kamar keeps in the browser and not on the server.
function Appearance() {
  const chosen = useTheme();
  return (
    <Section title={t("theme.title")} desc={t("theme.desc")}>
      <div className="boxed set-fields">
        <Field label={t("theme.label")} desc={t("theme.labelDesc")}>
          <div className="seg" role="radiogroup" aria-label={t("theme.label")}>
            {themes.map((th) => {
              const Icon = themeIcons[th];
              return (
                <button key={th} role="radio" aria-checked={chosen === th} className={chosen === th ? "on" : ""} onClick={() => setTheme(th)}>
                  <Icon size={13} /> {t(("theme." + th) as Key)}
                </button>
              );
            })}
          </div>
        </Field>
      </div>
    </Section>
  );
}

function DiffSection({ s, save }: { s: SettingsData; save: Save }) {
  const [lines, setLines] = useState<string>();
  const [gen, setGen] = useState<string>();
  const commitGen = () => {
    setGen(undefined);
    if (gen === undefined) return;
    const next = gen.split("\n").map((g) => g.trim()).filter(Boolean);
    if (next.join("\n") !== s.generated.join("\n")) save("/settings", { generated: next }, t("settings.saved"));
  };
  const commit = () => {
    const n = Math.round(Number(lines));
    setLines(undefined);
    if (lines !== undefined && lines.trim() !== "" && n >= 0 && n !== s.fold_lines) save("/settings", { fold_lines: n }, t("settings.saved"));
  };
  return (
    <Section title={t("diff.title")} desc={t("diff.desc")}>
      <div className="boxed set-fields">
        <Field label={t("diff.fold")} desc={t("diff.foldDesc")}>
          <input
            className="input set-fold-lines"
            type="number"
            min={0}
            value={lines ?? String(s.fold_lines)}
            aria-label={t("diff.fold")}
            onChange={(e) => setLines(e.target.value)}
            onBlur={commit}
            onKeyDown={(e) => e.key === "Enter" && commit()}
          />
        </Field>
        <Field label={t("diff.generated")} desc={t("diff.generatedDesc")}>
          <textarea
            className="input mono set-generated"
            rows={6}
            spellCheck={false}
            value={gen ?? s.generated.join("\n")}
            aria-label={t("diff.generated")}
            onChange={(e) => setGen(e.target.value)}
            onBlur={commitGen}
          />
        </Field>
      </div>
    </Section>
  );
}

function Devices() {
  const { data, reload } = useData<Device[]>("/devices");
  return (
    <Section title={t("settings.devices")} desc={t("settings.devicesDesc")}>
      <div className="boxed">
        {!data && <Skeleton rows={2} />}
        {data?.map((d) => {
          const phone = /iphone|ipad|android|phone/i.test(d.name);
          return (
            <div className="row tall" key={d.id}>
              {phone ? <Smartphone size={15} className="lead faint" /> : <Monitor size={15} className="lead faint" />}
              <span className="lines">
                <span className="title">
                  {d.name}
                  {d.this && <span className="tag here">{t("settings.thisDevice")}</span>}
                  {d.notified && (
                    <span className="faint" title={t("notify.takes")} aria-label={t("notify.takes")}>
                      <Bell size={12} />
                    </span>
                  )}
                </span>
                <span className="sub">{t("settings.deviceWhen", { paired: ago(d.paired), seen: ago(d.seen && !d.seen.startsWith("0001") ? d.seen : d.paired) })}</span>
              </span>
              {!d.this ? (
                <span className="end">
                  <button
                    className="btn quiet"
                    onClick={() =>
                      later(t("settings.unpairing", { name: d.name }), async () => {
                        await api("/devices/" + d.id + "/remove", {});
                        reload();
                      })
                    }
                  >
                    {t("settings.unpair")}
                  </button>
                </span>
              ) : (
                <span className="end">
                  <button
                    className="btn quiet danger"
                    onClick={() =>
                      later(t("settings.signingOut"), async () => {
                        await api("/unpair", {});
                        location.assign("/");
                      })
                    }
                  >
                    {t("settings.signOut")}
                  </button>
                </span>
              )}
            </div>
          );
        })}
      </div>
    </Section>
  );
}
