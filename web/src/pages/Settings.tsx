import {
  AppWindow,
  Bell,
  BookOpen,
  Bot,
  Bug,
  Gauge,
  Server,
  RefreshCw,
  BellOff,
  BellRing,
  CalendarClock,
  ChevronRight,
  CircleDot,
  Cloud,
  Factory,
  FolderGit2,
  FolderKanban,
  GitMerge,
  Globe,
  KeyRound,
  MessageCircle,
  ListChecks,
  Monitor,
  Moon,
  Plus,
  Search,
  ShieldAlert,
  Smartphone,
  Sun,
  SunMoon,
  TriangleAlert,
  X,
  Copy,
  Pencil,
  RotateCcw,
} from "lucide-react";
import { createContext, Fragment, useContext, useEffect, useState, type ReactNode } from "react";
import {
  api,
  useData,
  type ChatAccount as ChatAccountData,
  type ChatSettings,
  type Device,
  type Guard,
  type Machine,
  type MemoryState,
  type KeyState,
  type LiveChanges,
  type ProjectSetting,
  type ReviewSettings,
  type PushState,
  type ErrorTracker,
  type Schedule,
  type SettingOption,
  type Status,
  type Settings as SettingsData,
  type AgentRun,
} from "../api";
import { Select } from "../components/Select";
import { GitHubMark, RepoChooser } from "../components/RepoChooser";
import { Skeleton } from "../components/Skeleton";
import { later, toast } from "../components/Toast";
import { ChatAccount } from "../components/ChatAccount";
import { MachinePicker } from "../components/MachinePicker";
import { Places } from "../components/Places";
import { contextMenu } from "../components/ContextMenu";
import { Field, Section } from "../components/SetField";
import { serverWork } from "../components/Queue";
import { whenText } from "../components/Schedules";
import { RepoPage, repoPath } from "./Repo";
import { Topbar } from "../components/Topbar";
import { link, navigate, query } from "../router";
import { ago } from "../format";
import { locale, t, tn, type Key } from "../i18n";
import { anchor, defaultOf, search, textOf, type Lang } from "../options";
import { disable, enable, subscription, support, whileOpen } from "../notify";
import { setTheme, themes, useTheme, type Theme } from "../theme";
import { askWorker, desktop, openOutside, updateDesktop, type DesktopApp, type WorkerState } from "../desktop";

// Settings is everything kamar.yaml holds, changed from the app, grouped by what the user wants to do: what the
// factory does on its own, where it works, what it knows, the repositories, the connections, and the user's own.
// The pages have a sidebar of their own in place of the app's, as Linear does, with a search over every setting; on
// a phone, the settings are that list, and each page opens on its own.
type PageLabel = Key | "Linear" | "GitHub";

export const settingsPages: { group: Key; pages: { id: string; label: PageLabel; icon: typeof Bell }[] }[] = [
  {
    group: "settings.groupFactory",
    pages: [
      { id: "factory", label: "settings.pageAlone", icon: Factory },
      { id: "routines", label: "settings.pageRoutines", icon: CalendarClock },
      { id: "automerge", label: "settings.pageAutomerge", icon: GitMerge },
      { id: "agents", label: "nav.agents", icon: Bot },
      { id: "performance", label: "settings.pagePerformance", icon: Gauge },
    ],
  },
  {
    group: "settings.groupWhere",
    pages: [
      { id: "computers", label: "where.computers", icon: Monitor },
      { id: "server", label: "server.title", icon: Server },
      { id: "chat", label: "nav.chat", icon: MessageCircle },
    ],
  },
  {
    group: "settings.groupKnows",
    pages: [{ id: "brain", label: "nav.memory", icon: BookOpen }],
  },
  {
    group: "settings.groupRepos",
    pages: [
      { id: "repos", label: "settings.repos", icon: FolderGit2 },
      { id: "projects", label: "settings.projects", icon: FolderKanban },
    ],
  },
  {
    group: "settings.groupConnections",
    pages: [
      { id: "github", label: "GitHub", icon: KeyRound },
      { id: "linear", label: "Linear", icon: CircleDot },
      { id: "errors", label: "trackers.title", icon: Bug },
    ],
  },
  {
    group: "settings.groupYou",
    pages: [
      { id: "notifications", label: "notify.title", icon: Bell },
      { id: "appearance", label: "theme.title", icon: SunMoon },
      { id: "language", label: "settings.pageLanguage", icon: Globe },
      { id: "inbox", label: "inboxReview.settings", icon: ListChecks },
      { id: "devices", label: "settings.devices", icon: Smartphone },
      { id: "app", label: "app.title", icon: AppWindow },
    ],
  },
];

const allPages = settingsPages.flatMap((g) => g.pages);

// moved are the pages that had another name before, so that links to them still open them.
const moved: Record<string, string> = { keys: "github", review: "inbox" };

export function pageLabel(label: PageLabel): string {
  return label === "Linear" || label === "GitHub" ? label : t(label);
}

const lang: Lang = locale.toLowerCase().startsWith("es") ? "es" : "en";
const words = () => ({ on: t("opt.on"), off: t("opt.off"), none: t("opt.none") });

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

// reveal brings a setting's row into view once its page shows it, opening Advanced when it is there, and marks it a
// moment.
function reveal(key: string, tries = 40) {
  const el = document.getElementById(anchor(key));
  if (!el) {
    if (tries > 0) requestAnimationFrame(() => reveal(key, tries - 1));
    return;
  }
  const fold = el.closest("details");
  if (fold) fold.open = true;
  const row = el.closest(".set-field") || el;
  row.scrollIntoView({ block: "center" });
  row.classList.add("set-flash");
  window.setTimeout(() => row.classList.remove("set-flash"), 1600);
}

// SettingsSearch finds settings and pages by their words; picking one opens its page at it.
function SettingsSearch({ q, setQ, onPick }: { q: string; setQ: (q: string) => void; onPick?: () => void }) {
  const { data: options } = useData<SettingOption[]>("/settings/options");
  const found = search(
    options || [],
    allPages.map((p) => ({ id: p.id, label: pageLabel(p.label) })),
    q,
    lang,
  );
  const go = (page: string, key?: string) => {
    navigate("/settings/" + page + (key ? "#" + anchor(key) : ""));
    if (key) reveal(key);
    setQ("");
    onPick?.();
  };
  const pageOf = (id: string) => allPages.find((p) => p.id === id);
  return (
    <>
      <label className="set-search">
        <Search size={14} className="faint" />
        <input
          type="search"
          value={q}
          placeholder={t("settings.search")}
          aria-label={t("settings.search")}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") setQ("");
            if (e.key === "Enter" && found.options[0]) go(found.options[0].page, found.options[0].key);
            else if (e.key === "Enter" && found.pages[0]) go(found.pages[0]);
          }}
        />
      </label>
      {q.trim() && (
        <div className="set-found" role="list">
          {found.pages.map((id) => {
            const p = pageOf(id)!;
            return (
              <a key={"page-" + id} role="listitem" className="set-hit" {...link("/settings/" + id)} onClick={(e) => (e.preventDefault(), go(id))}>
                <span className="set-hit-title">
                  <p.icon size={13} className="faint" /> {pageLabel(p.label)}
                </span>
              </a>
            );
          })}
          {found.options.slice(0, 40).map((o) => {
            const p = pageOf(o.page);
            return (
              <a key={o.key} role="listitem" className="set-hit" href={"/settings/" + o.page + "#" + anchor(o.key)} onClick={(e) => (e.preventDefault(), go(o.page, o.key))}>
                <span className="set-hit-title">{textOf(o, lang).label}</span>
                <span className="set-hit-sub">
                  {p ? pageLabel(p.label) : o.page}
                  {o.advanced && " · " + t("settings.advanced")}
                  {" · "}
                  {textOf(o, lang).desc}
                </span>
              </a>
            );
          })}
          {options && !found.options.length && !found.pages.length && <div className="set-found-none faint">{t("settings.searchNone")}</div>}
        </div>
      )}
    </>
  );
}

// SettingsNav is the sidebar of the settings: the search, and their pages by group.
export function SettingsNav({ page }: { page?: string }) {
  const [q, setQ] = useState("");
  const id = moved[page || ""] || page;
  const current = allPages.some((p) => p.id === id) ? id : allPages[0].id;
  return (
    <>
      <div className="set-side-title">{t("nav.settings")}</div>
      <SettingsSearch q={q} setQ={setQ} />
      {!q.trim() && (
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
      )}
    </>
  );
}

// SettingsMenu is the settings on a phone: the search, and their pages to open one.
function SettingsMenu() {
  const [q, setQ] = useState("");
  return (
    <div className="set-menu">
      <div className="set-menu-search">
        <SettingsSearch q={q} setQ={setQ} />
      </div>
      {!q.trim() &&
        settingsPages.map((g) => (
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

// Options are kamar's own settings, what each changes and its default, for the fields of the page to say so.
const Options = createContext<SettingOption[] | undefined>(undefined);

// Opt is the field of one of kamar's own settings: its name, what touching it changes and its default, from kamar,
// in the language of the app. also are the keys of the settings the same control changes too, for the search to find.
function Opt({ k, children, wide, also }: { k: string; children: ReactNode; wide?: boolean; also?: string[] }) {
  const o = useContext(Options)?.find((x) => x.key === k);
  const text = o && textOf(o, lang);
  return (
    <Field id={anchor(k)} label={text?.label || k} desc={text?.desc} note={o && t("opt.default", { value: defaultOf(o, lang, words()) })} wide={wide}>
      {children}
      {also?.map((a) => (
        <span key={a} id={anchor(a)} className="set-anchor" />
      ))}
    </Field>
  );
}

// Advanced folds the settings of a page that few people touch.
function Advanced({ n, children }: { n: number; children: ReactNode }) {
  return (
    <details className="set-advanced">
      <summary>
        <ChevronRight size={14} className="chev" />
        <span className="set-advanced-title">{t("settings.advanced")}</span>
        <span className="faint">{tn("settings.advancedN", n)}</span>
      </summary>
      <div className="boxed set-fields">{children}</div>
    </details>
  );
}

// Settings shows one page of the settings, or one repository's own page.
export function Settings({ page, repo, tab }: { page?: string; repo?: string; tab?: string }) {
  const { data, error } = useData<SettingsData>("/settings");
  const { data: options } = useData<SettingOption[]>("/settings/options");
  const [local, setLocal] = useState<SettingsData>();
  const phone = usePhone();
  useEffect(() => setLocal(undefined), [data]);
  const s = local ?? data;
  const id = moved[page || ""] || page;
  const known = allPages.find((p) => p.id === id);
  const shown = known || (phone ? undefined : allPages[0]);
  useEffect(() => {
    if (page && moved[page]) navigate("/settings/" + moved[page] + location.hash, true);
  }, [page]);
  useEffect(() => {
    const key = options?.find((o) => anchor(o.key) === location.hash.slice(1))?.key;
    if (s && key) reveal(key);
  }, [!!s, !!options, shown?.id]);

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
      case "factory":
        body = <AloneSection s={s} save={save} />;
        break;
      case "routines":
        body = <RoutinesSection />;
        break;
      case "automerge":
        body = <AutoMergeSection s={s} />;
        break;
      case "projects":
        body = <Projects s={s} save={save} />;
        break;
      case "repos":
        body = <Repos s={s} onAdded={setLocal} />;
        break;
      case "computers":
        body = <Machines s={s} save={save} />;
        break;
      case "github":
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
      case "inbox":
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
      case "language":
        body = <LanguageSection s={s} save={save} />;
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
        body = <BrainSection s={s} save={save} />;
        break;
    }
  return (
    <Options.Provider value={options}>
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
    </Options.Provider>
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
  const hook = n.webhook ?? { url: "", secret: "" };
  const desk = n.desktop ?? { on: false, command: "" };
  const [secret, setSecret] = useState("");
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
      <h3 className="set-sub" id={anchor("notify.off")}>
        {t("notify.what")}
      </h3>
      <div className="boxed set-fields">
        {n.kinds.map((k) => (
          <Field key={k} label={t(("notify.kind." + k) as Key)} desc={t(("notify.kind." + k + "Desc") as Key)}>
            <input type="checkbox" className="check" checked={!n.off.includes(k)} onChange={(e) => put({ off: e.target.checked ? n.off.filter((x) => x !== k) : [...n.off, k] })} />
          </Field>
        ))}
        <Opt k="notify.summary">
          <span className="release-weekly">
            <input
              type="checkbox"
              className="check"
              checked={summaryOn}
              aria-label={t("notify.summary")}
              onChange={(e) => put({ summary: e.target.checked ? summaryAt : "off" })}
            />
            <input
              type="time"
              className="input summary-time"
              value={summaryAt}
              disabled={!summaryOn}
              aria-label={t("notify.summaryAt")}
              onChange={(e) => setSummaryAt(e.target.value)}
              onBlur={() => summaryAt && summaryAt !== (n.summary || "09:00") && put({ summary: summaryAt })}
              onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
            />
          </span>
        </Opt>
        <ReleaseNotifyFields n={n} put={put} />
      </div>
      <p className="set-zone faint">{t("settings.zoneIs", { zone: s.strange.zone || Intl.DateTimeFormat().resolvedOptions().timeZone })}</p>
      <h3 className="set-sub" id={anchor("notify.webhook.url")}>
        {t("notify.channels")}
      </h3>
      <div className="boxed set-fields">
        <TextOpt
          k="notify.webhook.url"
          now={hook.url}
          mono
          full
          placeholder="https://"
          ok={(v) => v === "" || /^https?:\/\//.test(v)}
          set={(url) => put({ webhook: { url, secret: "" } })}
        />
        <Opt k="notify.desktop.on">
          <input type="checkbox" className="check" checked={desk.on} aria-label={t("notify.desktop")} onChange={(e) => put({ desktop: { ...desk, on: e.target.checked } })} />
        </Opt>
      </div>
      <Advanced n={3}>
        <Opt k="notify.webhook.secret">
          <span className="release-weekly">
            <input
              className="input mono"
              type="password"
              value={secret}
              placeholder={hook.signed ? "••••••••" : ""}
              aria-label={t("notify.secret")}
              onChange={(e) => setSecret(e.target.value)}
              onBlur={() => {
                const v = secret.trim();
                setSecret("");
                if (v) put({ webhook: { url: hook.url, secret: v } });
              }}
              onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
            />
            {hook.signed && (
              <button className="btn" onClick={() => put({ webhook: { url: hook.url, secret: "", remove_secret: true } })}>
                {t("notify.secretRemove")}
              </button>
            )}
          </span>
        </Opt>
        <TextOpt k="notify.desktop.command" now={desk.command} mono full set={(command) => put({ desktop: { ...desk, command } })} />
        <Opt k="notify.contact" wide>
          <input
            className="input mono"
            value={contact}
            placeholder={n.default_contact}
            onChange={(e) => setContact(e.target.value)}
            onBlur={() => contact !== n.contact && put({ contact })}
            onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
          />
        </Opt>
      </Advanced>
    </Section>
  );
}

const weekDays = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];

// ReleaseNotifyFields are when kamar tells about the next releases: the day and time of each week, and how many pull
// requests or days without deploying it waits for before telling once; idle while the releases' notices are off.
function ReleaseNotifyFields({ n, put }: { n: SettingsData["notify"]; put: (next: Partial<SettingsData["notify"]>) => void }) {
  const r = n.release;
  const off = n.off.includes("releases");
  const [at, setAt] = useState(r.at);
  useEffect(() => setAt(r.at), [r.at]);
  const set = (change: Partial<typeof r>) => put({ release: { ...r, ...change } });
  const day = (d: string) => new Date(2024, 0, 1 + weekDays.indexOf(d)).toLocaleDateString(locale, { weekday: "long" });
  return (
    <>
      <Opt k="notify.release.day" also={["notify.release.at"]}>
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
      </Opt>
      <NumberOpt k="notify.release.pulls" now={r.pulls} lo={0} hi={999} disabled={off} set={(pulls) => set({ pulls })} />
      <NumberOpt k="notify.release.days" now={r.days} lo={0} hi={999} disabled={off} set={(days) => set({ days })} />
    </>
  );
}

function LinearSection({ s, save }: { s: SettingsData; save: Save }) {
  const [label, setLabel] = useState(s.linear.label);
  useEffect(() => setLabel(s.linear.label), [s.linear.label]);
  const put = (change: Partial<SettingsData["linear"]>) => save("/settings", { linear: { ...s.linear, ...change } }, t("settings.saved"));
  return (
    <Section title="Linear" desc={t("settings.linearDesc")}>
      <div className="boxed" style={{ marginBottom: 10 }}>
        <KeyRow name="linear" k={s.keys.linear || { state: "missing" }} save={save} />
      </div>
      <div className="boxed set-fields">
        <Opt k="linear.label">
          <input
            className="input"
            value={label}
            placeholder="kamar"
            onChange={(e) => setLabel(e.target.value)}
            onBlur={() => label !== s.linear.label && put({ label })}
            onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
          />
        </Opt>
        <Opt k="linear.every">
          <Select
            value={s.linear.every}
            onChange={(every) => put({ every })}
            align="right"
            label={t("settings.lookEvery")}
            options={["", "1m", "5m", "15m", "30m"].map((x) => ({ value: x, label: x ? t("settings.digestEvery", { every: x }) : t("settings.everyDefault") }))}
          />
        </Opt>
        <Opt k="linear.plan">
          <input type="checkbox" className="check" checked={s.linear.plan} onChange={(e) => put({ plan: e.target.checked })} />
        </Opt>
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
      <span id={anchor("error_trackers")} className="set-anchor" />
      {list.length === 0 && <div className="boxed tracker-none">{t("trackers.none")}</div>}
      {list.map((tr, i) => (
        <div className="boxed set-fields tracker-box" key={i}>
          <Field label={t("trackers.f.kind")}>
            <Select
              value={tr.kind || ""}
              onChange={(v) => put(i, { kind: v || undefined })}
              label={t("trackers.f.kind")}
              options={["", ...s.tracker_kinds].map((k) => ({ value: k, label: t(("trackers.kind." + (k || "auto")) as "trackers.kind.auto") }))}
            />
          </Field>
          {trackerFields.map((f) => (
            <Field key={f.key} label={t(f.label)}>
              <input
                className="input"
                value={tr[f.key] || ""}
                placeholder={f.key === "name" ? t("trackers.f.nameHint") : f.key === "query" && tr.kind === "other" ? t("trackers.f.queryNone") : f.hint}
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
  const { data: me } = useData<{ github?: boolean }>("/me");
  return (
    <Section title="GitHub" desc={t("settings.githubPageDesc")}>
      {me?.github === false && (
        <div className="banner">
          <TriangleAlert size={14} /> {t("gh.off")}
        </div>
      )}
      <div className="boxed">
        <GitHubConnect />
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
            {k.state === "saved" ? (k.who ? t("settings.keyWho", { who: k.who }) : t("settings.keyOk")) : k.state === "missing" ? t(info.desc as any) : k.problem}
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
            <button className="btn quiet" onClick={() => later(t("settings.keyRemoving", { name: info.title }), () => save("/settings/keys", { name, remove: true }))}>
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
      {state.enabled && error && (
        <div className="error" style={{ margin: "0 14px 12px" }}>
          {error}
        </div>
      )}
    </div>
  );
}

// ReviewSection is how the review of the inbox puts alike things together, and how much of the inbox it reads.
function ReviewSection({ review, save }: { review: ReviewSettings; save: Save }) {
  const fields: { key: keyof ReviewSettings; min: number; max: number }[] = [
    { key: "batch", min: 2, max: 20 },
    { key: "small_lines", min: 1, max: 5000 },
    { key: "max", min: 1, max: 150 },
    { key: "notices", min: 1, max: 100 },
  ];
  return (
    <Section title={t("inboxReview.settings")} desc={t("inboxReview.settingsDesc")}>
      <div className="boxed set-fields">
        {fields.map((f) => (
          <NumberOpt
            key={f.key}
            k={"inbox_review." + f.key}
            now={review[f.key]}
            lo={f.min}
            hi={f.max}
            set={(n) => save("/settings", { inbox_review: { ...review, [f.key]: n } }, t("settings.saved"))}
          />
        ))}
      </div>
    </Section>
  );
}

// LiveFields are how the Changes of a running task follow it: whether they do, how often, and with how much diff.
function LiveFields({ live, save }: { live: LiveChanges; save: Save }) {
  const put = (next: LiveChanges) => save("/settings", { live_changes: next }, t("settings.saved"));
  return (
    <>
      <Opt k="live_changes.on">
        <input type="checkbox" className="check" checked={live.on} onChange={(e) => put({ ...live, on: e.target.checked })} />
      </Opt>
      <NumberOpt k="live_changes.every" now={live.every} lo={2} hi={300} disabled={!live.on} set={(every) => put({ ...live, every })} />
      <NumberOpt k="live_changes.max_mb" now={live.max_mb} lo={1} hi={16} disabled={!live.on} set={(max_mb) => put({ ...live, max_mb })} />
    </>
  );
}

// BrainSection is what kamar learns and how it keeps the brain, first what each switch is for, since they read alike:
// tasks propose notes, a reviewer keeps them, kamar checks the notes against what they cite, the librarian tidies
// the shelves each day, and each message of the user brings the notes it is about.
function BrainSection({ s, save }: { s: SettingsData; save: Save }) {
  const put = (body: Partial<Record<keyof SettingsData, unknown>>) => save("/settings", body, t("settings.saved"));
  const brain = s.brain;
  const lib = s.librarian;
  const notes = s.prompt_notes;
  const use = s.note_use;
  const steps: { key: string; title: Key; desc: Key }[] = [
    { key: "learn", title: "settings.brainLearn", desc: "settings.brainLearnDesc" },
    { key: "review_notes", title: "settings.brainKeep", desc: "settings.brainKeepDesc" },
    { key: "brain.on", title: "settings.brainCheck", desc: "settings.brainCheckDesc" },
    { key: "librarian.on", title: "settings.brainLibrarian", desc: "settings.brainLibrarianDesc" },
    { key: "prompt_notes.on", title: "settings.brainPrompt", desc: "settings.brainPromptDesc" },
  ];
  return (
    <Section title={t("nav.memory")} desc={t("settings.brainDesc")}>
      <div className="boxed set-how">
        <div className="set-how-title">{t("settings.brainHow")}</div>
        <ol>
          {steps.map((x) => (
            <li key={x.key}>
              <a href={"#" + anchor(x.key)} onClick={(e) => (e.preventDefault(), reveal(x.key))}>
                {t(x.title)}
              </a>
              <span className="faint"> · {t(x.desc)}</span>
            </li>
          ))}
        </ol>
      </div>
      <h3 className="set-sub">{t("settings.brainFromTasks")}</h3>
      <div className="boxed set-fields">
        <Opt k="learn">
          <input type="checkbox" className="check" checked={s.learn} onChange={(e) => put({ learn: e.target.checked })} />
        </Opt>
        <NumberOpt k="learn_notes" now={s.learn_notes} lo={1} hi={10} disabled={!s.learn} set={(n) => put({ learn_notes: n })} />
        <Opt k="review_notes">
          <input type="checkbox" className="check" checked={s.review_notes} disabled={!s.learn} onChange={(e) => put({ review_notes: e.target.checked })} />
        </Opt>
      </div>
      <h3 className="set-sub">{t("settings.brainKeeping")}</h3>
      <div className="boxed set-fields">
        <Opt k="brain.on">
          <input type="checkbox" className="check" checked={brain.on} onChange={(e) => put({ brain: { ...brain, on: e.target.checked } })} />
        </Opt>
        <NumberOpt k="brain.fixes_per_day" now={brain.fixes_per_day} lo={1} hi={50} disabled={!brain.on} set={(n) => put({ brain: { ...brain, fixes_per_day: n } })} />
        <Opt k="librarian.on">
          <input type="checkbox" className="check" checked={lib.on} aria-label={t("settings.librarian")} onChange={(e) => put({ librarian: { ...lib, on: e.target.checked } })} />
        </Opt>
        <TextOpt k="librarian.at" type="time" now={lib.at} disabled={!lib.on} ok={(v) => /^\d\d:\d\d$/.test(v)} set={(at) => put({ librarian: { ...lib, at } })} />
      </div>
      <h3 className="set-sub">{t("settings.brainSessions")}</h3>
      <div className="boxed set-fields">
        <Opt k="prompt_notes.on">
          <input type="checkbox" className="check" checked={notes.on} onChange={(e) => put({ prompt_notes: { ...notes, on: e.target.checked } })} />
        </Opt>
        <NumberOpt k="prompt_notes.max" now={notes.max} lo={1} hi={10} disabled={!notes.on} set={(n) => put({ prompt_notes: { ...notes, max: n } })} />
      </div>
      <Advanced n={14}>
        <NumberOpt k="brain.index_kb" now={brain.index_kb} lo={2} hi={24} set={(n) => put({ brain: { ...brain, index_kb: n } })} />
        <NumberOpt k="brain.most_read" now={brain.most_read} lo={1} hi={100} set={(n) => put({ brain: { ...brain, most_read: n } })} />
        <NumberOpt k="librarian.notes_per_day" now={lib.notes_per_day} lo={1} hi={200} set={(n) => put({ librarian: { ...lib, notes_per_day: n } })} />
        <NumberOpt k="librarian.idle_weeks" now={lib.idle_weeks} lo={2} hi={104} set={(n) => put({ librarian: { ...lib, idle_weeks: n } })} />
        <NumberOpt k="prompt_notes.min_score" now={notes.min_score} lo={2} hi={50} step={0.5} whole={false} set={(n) => put({ prompt_notes: { ...notes, min_score: n } })} />
        <NumberOpt
          k="prompt_notes.best_share"
          now={Math.round(notes.best_share * 100)}
          lo={10}
          hi={100}
          step={5}
          set={(n) => put({ prompt_notes: { ...notes, best_share: n / 100 } })}
        />
        <Opt k="note_use.search_off">
          <input type="checkbox" className="check" checked={use.search_off} onChange={(e) => put({ note_use: { ...use, search_off: e.target.checked } })} />
        </Opt>
        <NumberOpt
          k="note_use.search_weight"
          now={Math.round(use.search_weight * 100)}
          lo={1}
          hi={50}
          disabled={use.search_off}
          set={(n) => put({ note_use: { ...use, search_weight: n / 100 } })}
        />
        <NumberOpt k="note_use.unused_weeks" now={use.unused_weeks} lo={1} hi={52} set={(n) => put({ note_use: { ...use, unused_weeks: n } })} />
        <NumberOpt k="note_use.repeat_score" now={use.repeat_score} lo={10} hi={500} step={5} set={(n) => put({ note_use: { ...use, repeat_score: n } })} />
        <NumberOpt k="note_use.half_life_weeks" now={use.half_life_weeks} lo={1} hi={104} set={(n) => put({ note_use: { ...use, half_life_weeks: n } })} />
        <NumberOpt k="note_use.ignored_after" now={use.ignored_after} lo={1} hi={100} set={(n) => put({ note_use: { ...use, ignored_after: n } })} />
      </Advanced>
    </Section>
  );
}

// NumberOpt is a setting the user types a number for, kept between lo and hi, whole unless whole is false, saved
// once they leave the field.
function NumberOpt(p: { k: string; now: number; lo: number; hi: number; step?: number; whole?: boolean; disabled?: boolean; set: (n: number) => void }) {
  const [draft, setDraft] = useState<string>();
  return (
    <Opt k={p.k}>
      <input
        className="input live-number"
        type="number"
        min={p.lo}
        max={p.hi}
        step={p.step}
        disabled={p.disabled}
        value={draft ?? String(p.now)}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          const typed = draft === undefined || draft.trim() === "" ? NaN : Number(draft);
          setDraft(undefined);
          if (Number.isNaN(typed)) return;
          const n = Math.min(Math.max(p.whole === false ? typed : Math.round(typed), p.lo), p.hi);
          if (n !== p.now) p.set(n);
        }}
        onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
      />
    </Opt>
  );
}

// TextOpt is a setting the user writes, saved once they leave the field when ok takes it; a full one takes the width
// of its control, for values longer than a number.
function TextOpt(p: {
  k: string;
  now: string;
  type?: string;
  placeholder?: string;
  mono?: boolean;
  full?: boolean;
  disabled?: boolean;
  ok?: (v: string) => boolean;
  set: (v: string) => void;
}) {
  const [draft, setDraft] = useState<string>();
  return (
    <Opt k={p.k}>
      <input
        className={"input" + (p.type === "time" ? " summary-time" : p.full ? "" : " live-number") + (p.mono ? " mono" : "")}
        type={p.type}
        value={draft ?? p.now}
        placeholder={p.placeholder}
        disabled={p.disabled}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          const v = (draft ?? p.now).trim();
          setDraft(undefined);
          if (v !== p.now && (!p.ok || p.ok(v))) p.set(v);
        }}
        onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
      />
    </Opt>
  );
}

// AloneSection is what the factory does on its own: the switch, whether it pulls the manual tasks too, whether the
// issues of Linear come in automatic, where an automatic task goes while its computer is off, whether agents fix the
// CI of their pull requests, which decisions it asks about, and the share of the plan past which it starts nothing.
function AloneSection({ s, save }: { s: SettingsData; save: Save }) {
  const a = s.autostart;
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: status } = useData<Status>("/status");
  const put = (next: Partial<typeof a>) => save("/settings", { autostart: { ...a, ...next } }, t("settings.saved"));
  const others = (machines || []).filter((m) => m.slots > 0 || m.updating);
  const decide = s.pull_decisions;
  const plan = status?.plan;
  const cap = (p?: number) => (p ? p + " %" : t("settings.planNever"));
  return (
    <>
      <Section title={t("factory.title")} desc={t("factory.settingsDesc")}>
        <div className="boxed set-fields">
          <Opt k="autostart.on">
            <input type="checkbox" className="check" checked={a.on} onChange={(e) => put({ on: e.target.checked })} />
          </Opt>
          <Opt k="autostart.manual">
            <input type="checkbox" className="check" checked={a.manual} disabled={!a.on} onChange={(e) => put({ manual: e.target.checked })} />
          </Opt>
          <Opt k="autostart.linear">
            <input type="checkbox" className="check" checked={a.linear} onChange={(e) => put({ linear: e.target.checked })} />
          </Opt>
          <Opt k="autostart.fallback">
            <Select
              value={a.fallback}
              onChange={(v) => put({ fallback: v })}
              label={t("factory.fallback")}
              options={[{ value: "", label: t("factory.fallbackNone") }, { value: "server", label: t("start.server") }, ...others.map((m) => ({ value: m.name, label: m.name }))]}
            />
          </Opt>
        </div>
        <AgentRuns s={s} save={save} />
      </Section>
      <Section title={t("settings.onItsOwn")} desc={t("settings.onItsOwnDesc")}>
        <div className="boxed set-fields">
          <Opt k="ci_fix">
            <input type="checkbox" className="check" checked={s.ci_fix} onChange={(e) => save("/settings", { ci_fix: e.target.checked }, t("settings.saved"))} />
          </Opt>
          <NumberOpt k="rounds" now={s.rounds} lo={1} hi={10} set={(n) => save("/settings", { rounds: n }, t("settings.saved"))} />
          <NumberOpt k="brief_wait" now={s.brief_wait} lo={1} hi={1440} set={(n) => save("/settings", { brief_wait: n }, t("settings.saved"))} />
          <NumberOpt k="briefs_per_day" now={s.briefs_per_day} lo={1} hi={50} set={(n) => save("/settings", { briefs_per_day: n }, t("settings.saved"))} />
          <Opt k="pull_decisions.on">
            <input
              type="checkbox"
              className="check"
              checked={decide.on}
              onChange={(e) => save("/settings", { pull_decisions: { ...decide, on: e.target.checked } }, t("settings.saved"))}
            />
          </Opt>
          <Opt k="pull_decisions.kinds">
            <span className="set-kinds">
              {(decide.all || ["product", "design", "technical"]).map((k) => {
                const on = decide.kinds.includes(k);
                return (
                  <label key={k} className="set-kind">
                    <input
                      type="checkbox"
                      className="check"
                      checked={on}
                      disabled={!decide.on || (on && decide.kinds.length === 1)}
                      onChange={() =>
                        save("/settings", { pull_decisions: { on: true, kinds: on ? decide.kinds.filter((x) => x !== k) : [...decide.kinds, k] } }, t("settings.saved"))
                      }
                    />
                    {t(("pd.kind." + k) as Key)}
                  </label>
                );
              })}
            </span>
          </Opt>
        </div>
      </Section>
      <Section title={t("settings.planCaps")} desc={t("settings.planCapsDesc")}>
        <div className="boxed set-fields">
          <Field label={t("settings.planFive")}>
            <span className="tag">{plan ? cap(plan.five_hour_pause_percent) : "…"}</span>
          </Field>
          <Field label={t("settings.planWeek")}>
            <span className="tag">{plan ? cap(plan.week_pause_percent) : "…"}</span>
          </Field>
        </div>
      </Section>
    </>
  );
}

// agentNames are kamar's agents, in the order of kamar.yaml's agents block, and efforts what Claude Code takes.
const agentNames = ["plan", "task", "trial", "reviewer", "learn", "notes", "librarian", "fix_notes", "briefs", "strange"];
const efforts = ["low", "medium", "high", "xhigh", "max"];

// AgentRuns is the model and effort each of kamar's agents runs with, folded under Advanced.
function AgentRuns({ s, save }: { s: SettingsData; save: Save }) {
  const put = (name: string, next: Partial<AgentRun>) => save("/settings", { agents: { ...s.agents, [name]: { ...s.agents[name], ...next } } }, t("settings.saved"));
  return (
    <Advanced n={agentNames.length * 2}>
      {agentNames.map((name) => {
        const run = s.agents?.[name] || { model: "", effort: "" };
        return (
          <Fragment key={name}>
            <TextOpt k={`agents.${name}.model`} now={run.model} mono full ok={(v) => v !== "" && !/\s/.test(v)} set={(model) => put(name, { model })} />
            <Opt k={`agents.${name}.effort`}>
              <Select value={run.effort} onChange={(effort) => put(name, { effort })} label={name} options={efforts.map((e) => ({ value: e, label: e }))} />
            </Opt>
          </Fragment>
        );
      })}
    </Advanced>
  );
}

// RoutinesSection is what the factory does on a schedule or when something happens: the scheduled tasks and the
// guards, each with whether it is on, which Work keeps and edits.
function RoutinesSection() {
  const { data: list } = useData<Schedule[]>("/schedules");
  const { data: guards } = useData<Guard[]>("/guards");
  const open = (q: string) => link("/tasks?tab=schedules" + q);
  const state = (on: boolean) => <span className={"tag" + (on ? "" : " faint")}>{on ? t("opt.on") : t("opt.off")}</span>;
  return (
    <>
      <Section
        title={t("sched.title")}
        desc={t("settings.schedulesDesc")}
        action={
          <a className="btn" {...open("&schedule=new")}>
            <Plus size={14} /> {t("sched.newSchedule")}
          </a>
        }
      >
        <div className="boxed">
          {!list && <Skeleton rows={1} />}
          {list?.length === 0 && <div className="row tall faint">{t("settings.schedulesNone")}</div>}
          {list?.map((x) => (
            <a key={x.id} className="row tall hoverable" {...open("&schedule=" + encodeURIComponent(x.id))}>
              <CalendarClock size={15} className="lead faint" />
              <span className="lines">
                <span className="title">{x.name}</span>
                <span className="sub">
                  {x.repo} · {whenText(x.when)}
                </span>
              </span>
              <span className="end">
                {state(x.on)}
                <ChevronRight size={14} className="faint" />
              </span>
            </a>
          ))}
        </div>
      </Section>
      <Section
        title={t("guard.title")}
        desc={t("settings.guardsDesc")}
        action={
          <a className="btn" {...open("&guard=new")}>
            <Plus size={14} /> {t("sched.newGuard")}
          </a>
        }
      >
        <div className="boxed">
          {!guards && <Skeleton rows={1} />}
          {guards?.length === 0 && <div className="row tall faint">{t("settings.guardsNone")}</div>}
          {guards?.map((g) => (
            <a key={g.id} className="row tall hoverable" {...open("&guard=" + encodeURIComponent(g.id))}>
              <ShieldAlert size={15} className="lead faint" />
              <span className="lines">
                <span className="title">{g.name}</span>
                <span className="sub">{g.repos.length ? g.repos.join(", ") : t("guard.when.everyRepo")}</span>
              </span>
              <span className="end">
                {state(g.on)}
                <ChevronRight size={14} className="faint" />
              </span>
            </a>
          ))}
        </div>
      </Section>
    </>
  );
}

// AutoMergeSection is which repositories have kamar merge the pull requests of their tasks on its own, each set on
// its repository's page.
function AutoMergeSection({ s }: { s: SettingsData }) {
  return (
    <Section title={t("settings.pageAutomerge")} desc={t("settings.automergeDesc", { lines: s.automerge.lines })}>
      <div className="boxed">
        {s.repos.length === 0 && <div className="row tall faint">{t("settings.automergeNone")}</div>}
        {s.repos.map((r) => (
          <a key={r.source} className="row tall hoverable" {...link(repoPath(r, s.repos, "quality"))}>
            <GitMerge size={15} className="lead faint" />
            <span className="lines">
              <span className="title">{r.name}</span>
              <span className="sub">{r.automerge === "safe" ? t("settings.automergeOn", { lines: r.automerge_lines || s.automerge.lines }) : t("settings.automergeOff")}</span>
            </span>
            <span className="end">
              <span className={"tag" + (r.automerge === "safe" ? "" : " faint")}>{r.automerge === "safe" ? t("opt.on") : t("opt.off")}</span>
              <ChevronRight size={14} className="faint" />
            </span>
          </a>
        ))}
      </div>
    </Section>
  );
}

function Machines({ s, save }: { s: SettingsData; save: Save }) {
  const { data } = useData<Machine[]>("/machines");
  const { data: server } = useData<{ memory: MemoryState; chats?: ChatAccountData }>("/machines/server");
  return (
    <Section title={t("where.computers")} desc={t("where.computersDesc")}>
      <div className="boxed set-fields" style={{ marginBottom: 10 }}>
        <Opt k="machine">
          <MachinePicker value={s.machine} align="right" onChange={(m) => save("/settings", { machine: m || "server" }, t("settings.saved"))} />
        </Opt>
        <TextOpt k="memory" now={s.memory || ""} placeholder="4G" mono ok={(v) => v === "" || memoryOK(v)} set={(v) => save("/settings", { memory: v }, t("settings.saved"))} />
        {server?.memory.problem && <MemoryProblem m={server.memory} who={t("mem.theServer")} />}
        <TextOpt
          k="chat.claude_config"
          now={s.chat.claude_config || ""}
          placeholder="~/.claude-chats"
          mono
          full
          ok={(v) => v === "" || /^[~/]/.test(v)}
          set={(v) => save("/settings", { chat: { ...s.chat, claude_config: v } }, t("settings.saved"))}
        />
        {server?.chats?.takes && <ChatAccount name="" who={t("mem.theServer")} a={server.chats} />}
      </div>
      {desktop && <ThisComputer machines={data} />}
      <div className="boxed">
        {!data && <Skeleton rows={1} />}
        {data?.map((m) => (
          <MachineRow key={m.name} m={m} />
        ))}
        <ConnectOther />
      </div>
      <Places repos={s.repos} />
      <Advanced n={2}>
        <NumberOpt k="ready_every" now={s.ready_every} lo={1} hi={1440} set={(n) => save("/settings", { ready_every: n }, t("settings.saved"))} />
        <NumberOpt k="oom_score_adj" now={s.oom_score_adj} lo={0} hi={1000} step={50} set={(n) => save("/settings", { oom_score_adj: n }, t("settings.saved"))} />
      </Advanced>
    </Section>
  );
}

// memoryOK says whether v is an amount of memory kamar takes, such as 10G or 512M: at least 512M.
function memoryOK(v: string): boolean {
  const m = /^(\d+(?:\.\d+)?)\s*([KMGT]?)B?$/i.exec(v.trim());
  if (!m) return false;
  const bytes = Number(m[1]) * 1024 ** " KMGT".indexOf((m[2] || " ").toUpperCase());
  return bytes >= 512 * 1024 ** 2;
}

// MachineRow is one of the user's computers: whether it is on, what it runs, how its tasks are held to a memory
// limit, why they are not when they cannot be, and, for one that runs tasks, its slots and memory to change, which its
// kamar worker takes with no restart.
function MachineRow({ m }: { m: Machine }) {
  const [open, setOpen] = useState(false);
  const [slots, setSlots] = useState("");
  const [memory, setMemory] = useState("");
  const [busy, setBusy] = useState(false);
  const runs = m.worker || m.slots > 0 || !!m.settings;
  const limit = m.memory?.limit;
  function edit() {
    setSlots(String(m.settings?.slots || m.slots || 1));
    setMemory(m.settings ? m.settings.memory : limit || "");
    setOpen(true);
  }
  const n = Number(slots);
  const ok = Number.isInteger(n) && n >= 1 && n <= 32 && (memory.trim() === "" || memoryOK(memory));
  async function forget() {
    try {
      await api("/machines/settings/forget", { name: m.name });
      toast(t("mem.forgotten", { name: m.name }));
      setOpen(false);
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }
  async function store() {
    setBusy(true);
    try {
      await api("/machines/settings", { name: m.name, slots: n, memory: memory.trim() });
      toast(t("mem.saved", { name: m.name }));
      setOpen(false);
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <div
      className="row tall machine-row"
      {...contextMenu(
        runs
          ? (close) => (
              <>
                <button
                  role="menuitem"
                  onClick={() => {
                    close();
                    edit();
                  }}
                >
                  <Pencil size={13} /> {t("mem.editMenu")}
                </button>
                {m.settings && (
                  <button
                    role="menuitem"
                    onClick={() => {
                      close();
                      forget();
                    }}
                  >
                    <RotateCcw size={13} /> {t("mem.forget")}
                  </button>
                )}
              </>
            )
          : null,
      )}
    >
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
          {m.memory && " · " + (limit ? t("mem.limit", { limit }) : t("mem.none"))}
        </span>
        {m.memory?.problem && <MemoryProblem m={m.memory} who={m.name} />}
        {runs && m.chats && <ChatAccount name={m.name} who={m.name} a={m.chats} online={m.online} />}
        {open && (
          <span className="machine-form">
            <label className="machine-field">
              <span className="faint">{t("mem.slots")}</span>
              <input className="input live-number" type="number" min={1} max={32} value={slots} onChange={(e) => setSlots(e.target.value)} />
            </label>
            <label className="machine-field">
              <span className="faint">{t("mem.memory")}</span>
              <input
                className="input live-number mono"
                value={memory}
                placeholder={t("mem.noLimit")}
                onChange={(e) => setMemory(e.target.value)}
                onKeyDown={(e) => e.key === "Enter" && ok && store()}
              />
            </label>
            <button className="btn primary" disabled={busy || !ok} onClick={store}>
              {t("mem.save")}
            </button>
            <button className="btn" onClick={() => setOpen(false)}>
              {t("mem.cancel")}
            </button>
            {m.settings && (
              <button className="btn" onClick={forget}>
                {t("mem.forget")}
              </button>
            )}
          </span>
        )}
        {open && <span className="sub wrap">{t("mem.formNote")}</span>}
      </span>
      {runs && !open && (
        <span className="end">
          <button className="btn" onClick={edit}>
            {t("mem.edit")}
          </button>
        </span>
      )}
    </div>
  );
}

// MemoryProblem says why the tasks of a computer, or of kamar's server, run with no memory limit, and how to fix it.
function MemoryProblem({ m, who }: { m: MemoryState; who: string }) {
  const p = m.problem;
  if (!p) return null;
  const command = p.kind === "manager" ? "sudo loginctl enable-linger " + (p.user || "$USER") : p.kind === "systemd" ? "systemctl --user status kamar.slice" : "";
  return (
    <span className="mem-problem">
      <TriangleAlert size={14} />
      <span className="lines">
        <b>{t(("mem.problem." + p.kind) as Key, { who, limit: m.limit || "" })}</b>
        <span>{t(("mem.fix." + p.kind) as Key)}</span>
        {command && (
          <span className="connect-command">
            <code className="mono">{command}</code>
            <button
              className="icon-btn"
              title={t("task.resumeCopy")}
              aria-label={t("task.resumeCopy")}
              onClick={() =>
                navigator.clipboard?.writeText(command).then(
                  () => toast(t("task.resumeCopied")),
                  () => {},
                )
              }
            >
              <Copy size={13} />
            </button>
          </span>
        )}
        {p.detail && <span className="faint mono mem-detail">{p.detail}</span>}
      </span>
    </span>
  );
}

// ConnectOther gives the command that connects another computer of the user's, such as a Mac, to paste in its
// terminal: it installs kamar there, connects it and brings kamar's plugin for Claude Code.
function ConnectOther() {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [command, setCommand] = useState("");
  // withAccess says the command carries the Access key of the user's computers, behind Cloudflare Access.
  const [withAccess, setWithAccess] = useState(false);
  async function create() {
    setBusy(true);
    try {
      const got = await api<{ command: string; access?: boolean }>("/machines/join", { name: name.trim() });
      setCommand(got.command);
      setWithAccess(!!got.access);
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
              onClick={() =>
                navigator.clipboard?.writeText(command).then(
                  () => toast(t("task.resumeCopied")),
                  () => {},
                )
              }
            >
              <Copy size={13} />
            </button>
          </span>
        )}
        {command && <span className="sub wrap faint">{t(withAccess ? "where.connectNoteAccess" : "where.connectNote")}</span>}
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
  const put = (next: Partial<ChatSettings>) => save("/settings", { chat: { ...chat, ...next } }, t("settings.saved"));
  const modeName = (m: string) => {
    const key = ("chat.mode." + m) as Key;
    return t(key) === key ? m : t(key);
  };
  return (
    <Section title={t("nav.chat")} desc={t("chat.settings.desc")}>
      <div className="boxed set-fields">
        <NumberOpt k="chat.server_slots" now={chat.server_slots} lo={0} hi={32} set={(n) => put({ server_slots: n === 0 ? -1 : n })} />
        <Opt k="chat.permission">
          <Select value={chat.permission} onChange={(m) => put({ permission: m })} options={chat.modes.map((m) => ({ value: m, label: modeName(m) }))} />
        </Opt>
        <TextOpt k="chat.idle" now={chat.idle} set={(idle) => idle && put({ idle })} />
        <NumberOpt k="chat.attach_mb" now={chat.attach_mb} lo={1} hi={40} set={(n) => put({ attach_mb: n })} />
        <Opt k="chat.dictation">
          <input type="checkbox" className="check" checked={chat.dictation} onChange={(e) => put({ dictation: e.target.checked })} />
        </Opt>
      </div>
    </Section>
  );
}

// ServerSection is the version kamar's server runs and how its updates of itself went, which kamar.yaml turns on.
function ServerSection({ s, save }: { s: SettingsData; save: Save }) {
  const u = s.update;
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
        <TextOpt k="update.max_hold" now={u.max_hold} set={(v) => v && save("/settings", { update: { max_hold: v } }, t("settings.saved"))} />
        {u.machine_hold !== undefined && (
          <TextOpt k="update.machine_hold" now={u.machine_hold} set={(v) => v && save("/settings", { update: { machine_hold: v } }, t("settings.saved"))} />
        )}
      </div>
    </Section>
  );
}

// DesktopSection offers the desktop app for Windows that this kamar carries, and says whether the one this page runs
// in is up to date; the app updates itself from here.
function DesktopSection() {
  const { data, error } = useData<DesktopApp>("/app/windows");
  // Without the app, the page says so and why rather than stay blank: built without it, as the server's 404 says, or
  // whatever else its server answered.
  if (error && !data)
    return (
      <Section title={t("app.title")} desc={t("app.desc")}>
        <div className="boxed">
          <div className="row tall">
            <Monitor size={15} className="lead faint" />
            <span className="lines">
              <span className="title">{t("app.none")}</span>
              <span className="sub wrap">{error.includes("without the desktop app") ? t("app.notBuilt") : t("app.noneWhy", { why: error })}</span>
            </span>
          </div>
        </div>
      </Section>
    );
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

// DiffSection is how the changes of a task or a pull request show: which files come folded or closed, and whether a
// running task's follow it live. Few touch them, so they come folded.
function DiffSection({ s, save }: { s: SettingsData; save: Save }) {
  const [gen, setGen] = useState<string>();
  const commitGen = () => {
    setGen(undefined);
    if (gen === undefined) return;
    const next = gen
      .split("\n")
      .map((g) => g.trim())
      .filter(Boolean);
    if (next.join("\n") !== s.generated.join("\n")) save("/settings", { generated: next }, t("settings.saved"));
  };
  return (
    <Section title={t("diff.title")} desc={t("diff.desc")}>
      <Advanced n={5}>
        <NumberOpt k="fold_lines" now={s.fold_lines} lo={0} hi={100000} set={(n) => save("/settings", { fold_lines: n }, t("settings.saved"))} />
        <Opt k="generated" wide>
          <textarea
            className="input mono set-generated"
            rows={6}
            spellCheck={false}
            value={gen ?? s.generated.join("\n")}
            aria-label={t("diff.generated")}
            onChange={(e) => setGen(e.target.value)}
            onBlur={commitGen}
          />
        </Opt>
        <LiveFields live={s.live_changes} save={save} />
      </Advanced>
    </Section>
  );
}

// LanguageSection is the language kamar writes in for the user, and the time zone of the times they set.
function LanguageSection({ s, save }: { s: SettingsData; save: Save }) {
  const put = (change: Partial<SettingsData["strange"]>) => save("/settings", { strange: { ...s.strange, ...change } }, t("settings.saved"));
  const zones = (Intl as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.("timeZone") || [];
  return (
    <Section title={t("settings.pageLanguage")} desc={t("settings.languageDesc")}>
      <div className="boxed set-fields">
        <TextOpt k="strange.language" now={s.strange.language} placeholder="español" set={(language) => put({ language })} />
        <Opt k="strange.zone">
          <ZoneField now={s.strange.zone} zones={zones} set={(zone) => put({ zone })} />
        </Opt>
      </div>
    </Section>
  );
}

function ZoneField({ now, zones, set }: { now: string; zones: string[]; set: (zone: string) => void }) {
  const [draft, setDraft] = useState<string>();
  return (
    <>
      <input
        className="input"
        list="set-zones"
        value={draft ?? now}
        placeholder={Intl.DateTimeFormat().resolvedOptions().timeZone}
        aria-label={t("settings.zone")}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          const v = (draft ?? now).trim();
          setDraft(undefined);
          if (v !== now) set(v);
        }}
        onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
      />
      <datalist id="set-zones">
        {zones.map((z) => (
          <option key={z} value={z} />
        ))}
      </datalist>
    </>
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
