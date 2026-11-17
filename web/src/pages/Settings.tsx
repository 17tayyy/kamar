import {
  AppWindow,
  Bell,
  ScanSearch,
  BellOff,
  BellRing,
  ChevronLeft,
  ChevronRight,
  CircleDot,
  Cloud,
  FolderGit2,
  FolderKanban,
  KeyRound,
  MessageCircle,
  Mic,
  Monitor,
  Newspaper,
  Plus,
  Smartphone,
  TriangleAlert,
  X,
} from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { api, changed, useData, type Device, type Digest, type Machine, type KeyState, type ProjectSetting, type PushState, type RepoSetting, type Settings as SettingsData, type VoiceSettings } from "../api";
import { Select } from "../components/Select";
import { GitHubMark, RepoChooser } from "../components/RepoChooser";
import { Skeleton } from "../components/Skeleton";
import { later, toast } from "../components/Toast";
import { MachinePicker } from "../components/MachinePicker";
import { Markdown } from "../components/Markdown";
import { decideSuggestion, type Suggestion } from "../components/SetupSuggestion";
import { Topbar } from "../components/Topbar";
import { link, query } from "../router";
import { ago } from "../format";
import { locale, t, tn, type Key } from "../i18n";
import { disable, enable, subscription, support, whileOpen } from "../notify";
import { askWorker, desktop, openOutside, updateDesktop, type DesktopApp, type WorkerState } from "../desktop";

const models = ["", "fable", "opus", "sonnet", "haiku"];
const efforts = ["", "low", "medium", "high", "xhigh", "max"];
const weekdays = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];

function dayName(day: string): string {
  const i = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"].indexOf(day);
  return new Intl.DateTimeFormat(locale, { weekday: "short" }).format(new Date(2024, 0, 7 + i));
}

function when(d: Digest): string {
  if (d.every) return t("settings.digestEvery", { every: d.every });
  if (!d.days?.length || d.days.length === 7) return t("settings.digestDaily", { at: d.at });
  return t("settings.digestDays", { days: d.days.map(dayName).join(", "), at: d.at });
}

// Settings is everything kamar.yaml holds, changed from the app: the repositories, Strange, the digests, Linear and
// the keys, and the devices paired with kamar.
// The settings come in pages, grouped, which a sidebar of their own lists in place of the app's, as Linear does; on
// a phone, the settings are that list, and each page opens on its own.
export const settingsPages: { group: Key; pages: { id: string; label: Key | "Strange" | "Linear"; icon: typeof Bell }[] }[] = [
  {
    group: "settings.groupWorkspace",
    pages: [
      { id: "projects", label: "settings.projects", icon: FolderKanban },
      { id: "repos", label: "settings.repos", icon: FolderGit2 },
    ],
  },
  {
    group: "settings.groupAgents",
    pages: [
      { id: "strange", label: "Strange", icon: MessageCircle },
      { id: "digests", label: "settings.digests", icon: Newspaper },
      { id: "computers", label: "where.computers", icon: Monitor },
    ],
  },
  {
    group: "settings.groupConnections",
    pages: [
      { id: "keys", label: "settings.keys", icon: KeyRound },
      { id: "linear", label: "Linear", icon: CircleDot },
    ],
  },
  {
    group: "settings.groupAccount",
    pages: [
      { id: "notifications", label: "notify.title", icon: Bell },
      { id: "voice", label: "settings.voice", icon: Mic },
      { id: "devices", label: "settings.devices", icon: Smartphone },
      { id: "app", label: "app.title", icon: AppWindow },
    ],
  },
];

const allPages = settingsPages.flatMap((g) => g.pages);

export function pageLabel(label: Key | "Strange" | "Linear"): string {
  return label === "Strange" || label === "Linear" ? label : t(label);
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

// SettingsNav is the sidebar of the settings: back to where the user was, and the settings' pages.
export function SettingsNav({ page, back }: { page?: string; back: string }) {
  const current = allPages.some((p) => p.id === page) ? page : allPages[0].id;
  return (
    <>
      <a className="project-btn head set-back" {...link(back)}>
        <ChevronLeft size={16} />
        <span>{t("nav.settings")}</span>
      </a>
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

export function Settings({ page }: { page?: string }) {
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
        body = <Repos s={s} save={save} onAdded={setLocal} />;
        break;
      case "strange":
        body = <StrangeSection s={s} save={save} />;
        break;
      case "digests":
        body = <Digests s={s} save={save} />;
        break;
      case "computers":
        body = <Machines s={s} save={save} />;
        break;
      case "keys":
        body = <Keys s={s} save={save} />;
        break;
      case "linear":
        body = <LinearSection s={s} save={save} />;
        break;
      case "notifications":
        body = <NotifySection s={s} save={save} />;
        break;
      case "voice":
        body = <VoiceSection s={s} save={save} />;
        break;
      case "devices":
        body = <Devices />;
        break;
      case "app":
        body = <DesktopSection />;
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

function Section({ title, desc, action, children }: { title: string; desc?: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="set-section">
      <div className="set-head">
        <div>
          <h2>{title}</h2>
          {desc && <p>{desc}</p>}
        </div>
        {action}
      </div>
      {children}
    </section>
  );
}

function Field({ label, desc, children, wide }: { label: string; desc?: string; children: ReactNode; wide?: boolean }) {
  return (
    <div className={"set-field" + (wide ? " wide" : "")}>
      <div className="set-label">
        <div>{label}</div>
        {desc && <div className="faint">{desc}</div>}
      </div>
      <div className="set-control">{children}</div>
    </div>
  );
}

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

function Repos({ s, save, onAdded }: { s: SettingsData; save: Save; onAdded: (s: SettingsData) => void }) {
  // ?open= opens a repository's settings, as a proposal's Adjust does.
  const [open, setOpen] = useState(() => query("open") || "");
  const [adding, setAdding] = useState(false);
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
            <div key={r.source} className={"set-repo" + (open === r.source ? " open" : "")}>
              <button className="row hoverable set-repo-row" onClick={() => setOpen(open === r.source ? "" : r.source)}>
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
                  {r.linear.team && <span className="tag">Linear {r.linear.team}</span>}
                  <span className="tag">{r.gates.length ? tn("settings.gatesN", r.gates.length) : t("settings.noGates")}</span>
                  <ChevronRight size={14} className="faint chev" />
                </span>
              </button>
              {open === r.source && <RepoEditor r={r} projects={s.projects.map((p) => p.name)} save={save} onClose={() => setOpen("")} />}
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

// RepoSecrets are a repository's secrets by name, with a way to add one, which is never shown again, and to forget
// one.
function RepoSecrets({ source }: { source: string }) {
  const { data, reload } = useData<{ name: string; updated: string }[]>("/secrets?repo=" + encodeURIComponent(source));
  const [name, setName] = useState("");
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  async function add() {
    if (!name.trim() || !value.trim() || busy) return;
    setBusy(true);
    try {
      await api("/secrets", { repo: source, name: name.trim().toUpperCase(), value });
      setName("");
      setValue("");
      reload();
      toast(t("settings.saved"));
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  async function forget(n: string) {
    try {
      await api("/secrets", { repo: source, name: n, delete: true });
      reload();
      toast(t("secrets.deleted", { name: n }));
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }
  return (
    <div className="secrets">
      {data && data.length === 0 && <div className="faint secrets-none">{t("secrets.none")}</div>}
      {data?.map((x) => (
        <div className="secret-line" key={x.name}>
          <KeyRound size={13} className="faint" />
          <code>{x.name}</code>
          <span className="faint">••••••••</span>
          <button className="icon-btn" onClick={() => forget(x.name)} title={t("common.remove")} aria-label={t("common.remove")}>
            <X size={13} />
          </button>
        </div>
      ))}
      <div className="secret-add">
        <input className="input mono" value={name} placeholder={t("secrets.name")} spellCheck={false} onChange={(e) => setName(e.target.value.toUpperCase().replace(/[^A-Z0-9_]/g, "_"))} />
        <input className="input mono" type="password" autoComplete="off" value={value} placeholder={t("secrets.value")} onChange={(e) => setValue(e.target.value)} onKeyDown={(e) => e.key === "Enter" && add()} />
        <button className="btn" disabled={busy || !name.trim() || !value.trim()} onClick={add}>
          <Plus size={13} /> {t("secrets.add")}
        </button>
      </div>
    </div>
  );
}

// RepoSuggestion is what an agent proposed for a repository's setup and checks, in its settings, or the button that
// has one propose it.
function RepoSuggestion({ r, onUse }: { r: RepoSetting; onUse: (s: Suggestion) => void }) {
  const sg = r.suggestion;
  const [asked, setAsked] = useState(false);
  async function detect() {
    setAsked(true);
    try {
      await api("/settings/repos/detect", { source: r.source });
      changed();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
      setAsked(false);
    }
  }
  if (sg?.state === "detecting" || (asked && !sg))
    return <div className="repo-suggest faint">{t("suggest.reading", { repo: r.name })}</div>;
  if (sg?.state === "ready")
    return (
      <div className="repo-suggest ready">
        <div>
          <b>{t("suggest.title", { repo: r.name })}</b>
          {sg.notes && (
            <div className="faint repo-suggest-notes">
              <Markdown text={sg.notes} />
            </div>
          )}
        </div>
        <div className="repo-suggest-acts">
          <button className="btn quiet" onClick={() => decideSuggestion(r.source, "dismiss")}>
            {t("suggest.dismiss")}
          </button>
          <button className="btn primary" onClick={() => onUse(sg)}>
            {t("suggest.use")}
          </button>
        </div>
      </div>
    );
  return (
    <div className="repo-suggest">
      {sg?.state === "failed" && <div className="error-text">{t("suggest.failed", { why: sg.error || "" })}</div>}
      <button className="btn quiet" onClick={detect} title={t("suggest.detectHint")}>
        <ScanSearch size={13} /> {t("suggest.detect")}
      </button>
    </div>
  );
}

function RepoEditor({ r, projects, save, onClose }: { r: RepoSetting; projects: string[]; save: Save; onClose: () => void }) {
  const [project, setProject] = useState(r.project);
  const [base, setBase] = useState(r.base);
  const [gates, setGates] = useState<string[]>(r.gates.length ? r.gates : []);
  const [linear, setLinear] = useState(r.linear);
  const [release, setRelease] = useState(r.release);
  const [briefs, setBriefs] = useState(r.briefs || "");
  const [setup, setSetup] = useState(r.setup || "");
  const [busy, setBusy] = useState(false);
  const suggest = (r.suggest || []).filter((g) => !gates.includes(g));

  async function submit() {
    setBusy(true);
    const ok = await save("/settings/repos/update", { source: r.source, project, base, gates, setup, linear, release, briefs }, t("settings.saved"));
    setBusy(false);
    if (ok) onClose();
  }
  function remove() {
    onClose();
    later(t("settings.removing", { name: r.name }), () => save("/settings/repos/remove", { source: r.source }));
  }

  return (
    <div className="repo-editor">
      <Field label={t("settings.repoProject")} desc={t("settings.repoProjectDesc")}>
        <input className="input" list={"projects-" + r.name} value={project} onChange={(e) => setProject(e.target.value)} />
        <datalist id={"projects-" + r.name}>
          {projects.map((p) => (
            <option key={p} value={p} />
          ))}
        </datalist>
      </Field>
      <Field label={t("settings.base")} desc={t("settings.baseDesc")}>
        <input className="input" value={base} placeholder={r.branch || "main"} onChange={(e) => setBase(e.target.value)} />
      </Field>
      <RepoSuggestion
        r={r}
        onUse={(sg) => {
          setSetup(sg.setup || "");
          setGates((sg.gates || []).map((g) => g.name + "= " + g.command));
        }}
      />
      <Field label={t("settings.setup")} desc={t("settings.setupDesc")} wide>
        <textarea className="textarea input mono" rows={3} value={setup} placeholder={t("settings.setupHint")} onChange={(e) => setSetup(e.target.value)} />
      </Field>
      <Field label={t("secrets.title")} desc={t("secrets.desc")} wide>
        <RepoSecrets source={r.source} />
      </Field>
      <Field label={t("settings.gates")} desc={t("settings.gatesDesc")} wide>
        <div className="gates">
          {gates.map((g, i) => (
            <div className="gate" key={i}>
              <input
                className="input mono"
                value={g}
                placeholder="test=go test ./..."
                onChange={(e) => setGates(gates.map((x, j) => (j === i ? e.target.value : x)))}
              />
              <button className="icon-btn" onClick={() => setGates(gates.filter((_, j) => j !== i))} aria-label={t("common.remove")}>
                <X size={14} />
              </button>
            </div>
          ))}
          <div className="gate-add">
            <button className="btn quiet" onClick={() => setGates([...gates, ""])}>
              <Plus size={14} /> {t("settings.addGate")}
            </button>
            {suggest.map((g) => (
              <button key={g} className="chip suggest" onClick={() => setGates([...gates, g])} title={t("settings.suggested")}>
                <Plus size={12} /> <span className="mono">{g.replace(/^[\w-]+=/, "")}</span>
              </button>
            ))}
          </div>
        </div>
      </Field>
      <Field label={t("settings.linear")} desc={t("settings.linearRepoDesc")} wide>
        <div className="grid2">
          <input className="input" placeholder={t("settings.team")} value={linear.team} onChange={(e) => setLinear({ ...linear, team: e.target.value })} />
          <input className="input" placeholder={t("settings.project")} value={linear.project} onChange={(e) => setLinear({ ...linear, project: e.target.value })} />
          <input className="input" placeholder={t("settings.started")} value={linear.started} onChange={(e) => setLinear({ ...linear, started: e.target.value })} />
          <input className="input" placeholder={t("settings.review")} value={linear.review} onChange={(e) => setLinear({ ...linear, review: e.target.value })} />
        </div>
      </Field>
      <Field
        label={t("settings.briefs")}
        desc={r.visibility === "public" ? t("settings.briefsPublic") : r.visibility === "private" ? t("settings.briefsPrivate") : t("settings.briefsUnknown")}
        wide
      >
        <div className="seg wrap">
          {(["", "auto", "ask"] as const).map((b) => (
            <button key={b} className={briefs === b ? "on" : ""} onClick={() => setBriefs(b)}>
              {t(("settings.briefs." + (b || "default")) as any)}
            </button>
          ))}
        </div>
      </Field>
      <Field label={t("settings.release")} desc={t("settings.releaseDesc")} wide>
        <div className="grid2">
          <input className="input mono" placeholder={t("settings.tags")} value={release.tags} onChange={(e) => setRelease({ ...release, tags: e.target.value })} />
          <input className="input mono" placeholder={t("settings.releaseBranch")} value={release.branch} onChange={(e) => setRelease({ ...release, branch: e.target.value })} />
        </div>
      </Field>
      <div className="repo-editor-foot">
        <button className="btn quiet danger" onClick={remove}>
          {t("settings.removeRepo")}
        </button>
        <div className="right">
          <button className="btn quiet" onClick={onClose}>
            {t("common.cancel")}
          </button>
          <button className="btn primary" disabled={busy} onClick={submit}>
            {t("settings.save")}
          </button>
        </div>
      </div>
    </div>
  );
}

function StrangeSection({ s, save }: { s: SettingsData; save: Save }) {
  const [language, setLanguage] = useState(s.strange.language);
  useEffect(() => setLanguage(s.strange.language), [s.strange.language]);
  const put = (change: Partial<SettingsData["strange"]>) => save("/settings", { strange: { ...s.strange, ...change } }, t("settings.saved"));
  return (
    <Section title="Strange" desc={t("settings.strangeDesc")}>
      <div className="boxed set-fields">
        <Field label={t("model.title")} desc={t("settings.modelDesc")} wide>
          <div className="seg wrap">
            {models.map((m) => (
              <button key={m} className={s.strange.model === m ? "on" : ""} onClick={() => put({ model: m })} title={m ? t(("model." + m) as any) : t("model.defaultCode")}>
                {m ? m[0].toUpperCase() + m.slice(1) : t("model.default")}
              </button>
            ))}
          </div>
        </Field>
        <Field label={t("model.effort")}>
          <Select value={s.strange.effort} onChange={(effort) => put({ effort })} align="right" options={efforts.map((x) => ({ value: x, label: t(("effort." + (x || "default")) as any) }))} />
        </Field>
        <Field label={t("settings.language")} desc={t("settings.languageDesc")}>
          <input
            className="input"
            value={language}
            placeholder={t("settings.languageHint")}
            onChange={(e) => setLanguage(e.target.value)}
            onBlur={() => language !== s.strange.language && put({ language })}
            onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
          />
        </Field>
        <Field label={t("settings.zone")} desc={t("settings.zoneDesc")}>
          <Select
            value={s.strange.zone || ""}
            onChange={(zone) => put({ zone })}
            align="right"
            options={[{ value: "", label: t("settings.zoneServer") }, ...zones(s.strange.zone).map((z) => ({ value: z, label: z.replaceAll("_", " ") }))]}
          />
        </Field>
      </div>
    </Section>
  );
}

// zones are the time zones the browser knows, with the one kamar has even when it does not.
function zones(have?: string): string[] {
  let all: string[] = [];
  try {
    all = (Intl as unknown as { supportedValuesOf(k: string): string[] }).supportedValuesOf("timeZone");
  } catch {
    all = [];
  }
  return have && !all.includes(have) ? [have, ...all] : all;
}

const blank: Digest = { name: "", ask: "", at: "09:00", days: ["mon", "tue", "wed", "thu", "fri"], every: "" };

function Digests({ s, save }: { s: SettingsData; save: Save }) {
  const [editing, setEditing] = useState<number | "new" | null>(null);
  async function put(list: Digest[]) {
    const ok = await save("/settings", { digests: list }, t("settings.saved"));
    if (ok) setEditing(null);
  }
  return (
    <Section
      title={t("settings.digests")}
      desc={t("settings.digestsDesc")}
      action={
        editing !== "new" && (
          <button className="btn" onClick={() => setEditing("new")}>
            <Plus size={14} /> {t("settings.addDigest")}
          </button>
        )
      }
    >
      {(s.digests.length > 0 || editing === "new") && (
        <div className="boxed">
          {s.digests.map((d, i) =>
            editing === i ? (
              <DigestEditor
                key={d.name}
                d={d}
                onCancel={() => setEditing(null)}
                onSave={(nd) => put(s.digests.map((x, j) => (j === i ? nd : x)))}
                onRemove={() => {
                  setEditing(null);
                  later(t("settings.removingDigest", { name: d.name }), () => save("/settings", { digests: s.digests.filter((_, j) => j !== i) }));
                }}
              />
            ) : (
              <button key={d.name} className="row hoverable tall set-digest" onClick={() => setEditing(i)}>
                <span className="lines">
                  <span className="title">{d.name}</span>
                  <span className="sub">{d.ask || t("settings.digestAll")}</span>
                </span>
                <span className="end">
                  <span className="tag">{when(d)}</span>
                </span>
              </button>
            ),
          )}
          {editing === "new" && <DigestEditor d={blank} onCancel={() => setEditing(null)} onSave={(nd) => put([...s.digests, nd])} />}
        </div>
      )}
      {s.digests.length === 0 && editing !== "new" && <div className="boxed calm faint">{t("settings.noDigests")}</div>}
    </Section>
  );
}

function DigestEditor({ d, onSave, onCancel, onRemove }: { d: Digest; onSave: (d: Digest) => void; onCancel: () => void; onRemove?: () => void }) {
  const [v, setV] = useState<Digest>({ ...d, days: d.days || [] });
  const timed = !v.every;
  const days = v.days || [];
  return (
    <div className="repo-editor">
      <Field label={t("settings.digestName")}>
        <input className="input" value={v.name} placeholder={t("settings.digestNameHint")} onChange={(e) => setV({ ...v, name: e.target.value })} autoFocus />
      </Field>
      <Field label={t("settings.digestAsk")} desc={t("settings.digestAskDesc")} wide>
        <textarea className="textarea" rows={2} value={v.ask} placeholder={t("settings.digestAll")} onChange={(e) => setV({ ...v, ask: e.target.value })} />
      </Field>
      <Field label={t("settings.digestWhen")} wide>
        <div className="digest-when">
          <div className="seg">
            <button className={timed ? "on" : ""} onClick={() => setV({ ...v, every: "", at: v.at || "09:00" })}>
              {t("settings.atTime")}
            </button>
            <button className={!timed ? "on" : ""} onClick={() => setV({ ...v, every: v.every || "4h", at: "", days: [] })}>
              {t("settings.everyWhile")}
            </button>
          </div>
          {timed ? (
            <>
              <input type="time" className="input time" value={v.at} onChange={(e) => setV({ ...v, at: e.target.value })} />
              <div className="days">
                {weekdays.map((w) => (
                  <button
                    key={w}
                    className={"day" + (days.includes(w) ? " on" : "")}
                    onClick={() => setV({ ...v, days: days.includes(w) ? days.filter((x) => x !== w) : [...days, w] })}
                  >
                    {dayName(w)}
                  </button>
                ))}
              </div>
            </>
          ) : (
            <Select value={v.every} onChange={(every) => setV({ ...v, every })} options={["30m", "1h", "2h", "4h", "8h", "12h", "24h"].map((x) => ({ value: x, label: t("settings.digestEvery", { every: x }) }))} />
          )}
        </div>
      </Field>
      <div className="repo-editor-foot">
        {onRemove && (
          <button className="btn quiet danger" onClick={onRemove}>
            {t("common.remove")}
          </button>
        )}
        <div className="right">
          <button className="btn quiet" onClick={onCancel}>
            {t("common.cancel")}
          </button>
          <button className="btn primary" disabled={!v.name.trim()} onClick={() => onSave({ ...v, days: v.every ? [] : days })}>
            {t("settings.save")}
          </button>
        </div>
      </div>
    </div>
  );
}

function VoiceSection({ s, save }: { s: SettingsData; save: Save }) {
  const [v, setV] = useState<VoiceSettings>(s.voice);
  const [own, setOwn] = useState(!!s.voice.url);
  const { data: machines } = useData<Machine[]>("/machines");
  useEffect(() => setV(s.voice), [s.voice]);
  const put = (next: VoiceSettings) => save("/settings", { voice: next }, t("settings.saved"));
  const blur = (key: keyof VoiceSettings) => () => v[key] !== s.voice[key] && put(v);
  const enter = (e: React.KeyboardEvent<HTMLInputElement>) => e.key === "Enter" && e.currentTarget.blur();
  const by = machines?.find((m) => m.voice);
  return (
    <Section title={t("settings.voice")} desc={t("settings.voiceDesc")}>
      <div className="boxed">
        <div className="row tall">
          <Mic size={15} className={"lead " + (s.keys.deepgram?.state === "saved" || s.voice.url || by ? "ok" : "faint")} />
          <span className="lines">
            <span className="title">{t("voice.who")}</span>
            <span className="sub wrap">
              {s.keys.deepgram?.state === "saved"
                ? t("voice.byDeepgram")
                : s.voice.url
                  ? t("voice.byServer", { url: s.voice.url })
                  : by
                    ? t("voice.byComputer", { name: by.name })
                    : t("voice.byNobody")}
            </span>
          </span>
        </div>
      </div>
      <div className="boxed set-fields" style={{ marginTop: 10 }}>
        <Field label={t("settings.voiceLanguage")} desc={t("settings.voiceLanguageDesc")}>
          <input className="input" value={v.language} placeholder="es" onChange={(e) => setV({ ...v, language: e.target.value })} onBlur={blur("language")} onKeyDown={enter} />
        </Field>
        <Field label={t("settings.voiceSend")} desc={t("settings.voiceSendDesc")}>
          <input type="checkbox" className="check" checked={s.voice.send} onChange={(e) => put({ ...s.voice, send: e.target.checked })} />
        </Field>
      </div>
      {own ? (
        <div className="boxed set-fields" style={{ marginTop: 10 }}>
          <Field label={t("settings.voiceUrl")} desc={t("voice.advancedDesc")} wide>
            <input className="input mono" value={v.url} placeholder={s.voice_local.url} onChange={(e) => setV({ ...v, url: e.target.value })} onBlur={blur("url")} onKeyDown={enter} />
          </Field>
          <Field label={t("settings.voiceCommand")} desc={t("settings.voiceCommandDesc")} wide>
            <input className="input mono" value={v.command} onChange={(e) => setV({ ...v, command: e.target.value })} onBlur={blur("command")} onKeyDown={enter} />
          </Field>
        </div>
      ) : (
        <div className="boxed" style={{ marginTop: 10 }}>
          <div className="row tall">
            <Cloud size={15} className="lead faint" />
            <span className="lines">
              <span className="title">{t("voice.advanced")}</span>
              <span className="sub wrap">{t("voice.advancedDesc")}</span>
            </span>
            <span className="end">
              <button className="btn quiet" onClick={() => setOwn(true)}>
                {t("gh.show")}
              </button>
            </span>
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
  const [, redraw] = useState(0);
  useEffect(() => setContact(n.contact), [n.contact]);
  useEffect(() => {
    subscription().then(setSub, () => setSub(null));
  }, []);
  const can = support();
  const registered = sub ? push?.subscriptions.find((x) => x.endpoint === sub.endpoint) : undefined;
  const mode = registered ? "push" : whileOpen() ? "open" : "off";
  const blocked = "Notification" in window && Notification.permission === "denied";
  const put = (next: Partial<SettingsData["notify"]>) => save("/settings", { notify: { off: n.off, contact: n.contact, ...next } });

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

const keyInfo: Record<string, { title: string; desc: string; url: string }> = {
  github: { title: "GitHub", desc: "settings.githubDesc", url: "https://github.com/settings/personal-access-tokens/new" },
  linear: { title: "Linear", desc: "settings.linearKeyDesc", url: "https://linear.app/settings/account/security" },
  deepgram: { title: "Deepgram", desc: "settings.deepgramDesc", url: "https://console.deepgram.com/" },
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
        <KeyRow name="deepgram" k={s.keys.deepgram || { state: "missing" }} save={save} />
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
  async function disable() {
    setBusy(true);
    try {
      const r = await askWorker({ action: "disable" });
      setState(r.state);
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
              ? online
                ? t("where.thisWorking", { name: state.machine })
                : state.problem || t("where.thisStarting", { name: state.machine })
              : t("where.thisDesc")}
          </span>
        </span>
        {state.enabled && (
          <span className="end">
            <button className="btn quiet" disabled={busy} onClick={disable}>
              {t("where.thisOff")}
            </button>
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
      {state.enabled && error && <div className="error" style={{ margin: "0 14px 12px" }}>{error}</div>}
    </div>
  );
}

function Machines({ s, save }: { s: SettingsData; save: Save }) {
  const { data } = useData<Machine[]>("/machines");
  const command = "kamar worker connect " + location.origin;
  return (
    <Section title={t("where.computers")} desc={t("where.computersDesc")}>
      <div className="boxed set-fields" style={{ marginBottom: 10 }}>
        <Field label={t("settings.learn")} desc={t("settings.learnDesc")}>
          <input type="checkbox" className="check" checked={s.learn} onChange={(e) => save("/settings", { learn: e.target.checked }, t("settings.saved"))} />
        </Field>
        <Field label={t("settings.ciFix")} desc={t("settings.ciFixDesc")}>
          <input type="checkbox" className="check" checked={s.ci_fix} onChange={(e) => save("/settings", { ci_fix: e.target.checked }, t("settings.saved"))} />
        </Field>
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
                {m.online ? t("where.on", { slots: m.slots }) : t("where.offSince", { when: m.seen ? ago(m.seen) : "" })}
                {m.running > 0 && " · " + tn("where.running", m.running)}
                {m.waiting > 0 && " · " + tn("where.waiting", m.waiting)}
                {m.voice && " · " + t("where.voiceTag")}
              </span>
            </span>
            {(m.voice || m.voice_off) && (
              <span className="end">
                <button
                  className="btn quiet"
                  onClick={() =>
                    api("/machines/voice", { name: m.name, on: !!m.voice_off })
                      .then(() => toast(t("settings.saved")))
                      .catch((e: Error) => toast(e.message, { kind: "error" }))
                  }
                >
                  {m.voice_off ? t("where.voiceOn") : t("where.voiceOff")}
                </button>
              </span>
            )}
          </div>
        ))}
        {!desktop && (
          <div className="row tall">
            <Plus size={15} className="lead faint" />
            <span className="lines">
              <span className="title">{t("where.connect")}</span>
              <span className="sub wrap">
                {t("where.connectHow")} <code className="mono">{command}</code>
              </span>
            </span>
          </div>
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
