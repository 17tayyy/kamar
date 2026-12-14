import { Check, KeyRound, Plug, Plus, ScanSearch, TriangleAlert, X } from "lucide-react";
import { useEffect, useRef, useState, type InputHTMLAttributes, type TextareaHTMLAttributes } from "react";
import { api, changed, useData, type RepoSetting, type Settings as SettingsData } from "../api";
import { Chip } from "../components/Chip";
import { Markdown } from "../components/Markdown";
import { Field, Section } from "../components/SetField";
import { HiddenSecret } from "../components/HiddenSecret";
import { decideSuggestion } from "../components/SetupSuggestion";
import { Skeleton } from "../components/Skeleton";
import { StatusIcon } from "../components/Status";
import { later, toast } from "../components/Toast";
import { Topbar } from "../components/Topbar";
import { ago, whyText } from "../format";
import { hiddenFromAgent } from "../claudeenv";
import { gateSpec, parseGate, splitPaths } from "../gate";
import { t, type Key } from "../i18n";
import { mcpServer, retype, rowOf, secretsOf, type McpRow as McpRowData, type McpServer } from "../mcp";
import { link, navigate } from "../router";

// A repository's settings are a page of their own, in tabs, and every field keeps itself in kamar.yaml as it changes.

const tabs: { id: string; label: Key }[] = [
  { id: "general", label: "repo.tabGeneral" },
  { id: "agents", label: "repo.tabAgents" },
  { id: "quality", label: "repo.tabQuality" },
  { id: "secrets", label: "secrets.title" },
  { id: "deploy", label: "settings.deploy" },
];

// repoKey is how a repository's page is addressed: by its name, or by its source when another one has its name.
export function repoKey(r: RepoSetting, repos: RepoSetting[]): string {
  return repos.filter((x) => x.name === r.name).length > 1 ? r.source : r.name;
}

export function repoPath(r: RepoSetting, repos: RepoSetting[], tab = ""): string {
  return "/settings/repos/" + encodeURIComponent(repoKey(r, repos)) + (tab ? "/" + tab : "");
}

// The body the server takes to change a repository, as it is now.
type RepoBody = Pick<RepoSetting, "source" | "project" | "base" | "gates" | "setup" | "verify" | "linear" | "release" | "briefs" | "automerge" | "automerge_lines"> & {
  automerge_protected: string[];
  ready: boolean;
  fixes: boolean;
  public: boolean;
  deps: string[];
  mcp_servers: McpServer[];
};

function bodyOf(r: RepoSetting): RepoBody {
  return {
    source: r.source,
    project: r.project,
    base: r.base,
    gates: r.gates,
    setup: r.setup || "",
    ready: r.ready !== false,
    fixes: r.fixes !== false,
    public: r.public === true,
    deps: r.deps || [],
    verify: r.verify || "",
    linear: r.linear,
    release: { ...r.release, sections: r.release.sections || [], files: r.release.files || [] },
    briefs: r.briefs || "",
    automerge: r.automerge || "",
    automerge_protected: r.automerge_protected || [],
    automerge_lines: r.automerge_lines || 0,
    mcp_servers: r.mcp_servers || [],
  };
}

type Saving = "" | "saving" | "saved" | "failed";
// Put keeps a change: the fields that change, or how to make them from the repository as it is with the changes
// still on their way, for the ones that build on what is there, such as a list.
type Put = (patch: Partial<RepoBody> | ((b: RepoBody) => Partial<RepoBody>)) => void;

// useAutosave keeps each change of a repository as it comes, one after another, so that a change made while the
// one before is on its way builds on it.
function useAutosave(r: RepoSetting | undefined, onSettings: (s: SettingsData) => void): [Saving, Put] {
  const [state, setState] = useState<Saving>("");
  const cur = useRef<RepoBody>(undefined);
  const pending = useRef(0);
  const queue = useRef(Promise.resolve());
  useEffect(() => {
    if (r && pending.current === 0) cur.current = bodyOf(r);
  }, [r]);
  const put: Put = (patch) => {
    if (!cur.current) return;
    cur.current = { ...cur.current, ...(typeof patch === "function" ? patch(cur.current) : patch) };
    const body = cur.current;
    pending.current++;
    setState("saving");
    queue.current = queue.current.then(async () => {
      try {
        const next = await api<SettingsData>("/settings/repos/update", body);
        pending.current--;
        onSettings(next);
        if (pending.current === 0) setState("saved");
      } catch (e) {
        pending.current--;
        toast((e as Error).message, { kind: "error" });
        setState("failed");
        if (r && pending.current === 0) cur.current = bodyOf(r);
      }
    });
  };
  return [state, put];
}

function SaveState({ state }: { state: Saving }) {
  if (state === "saving") return <span className="rp-saved faint">{t("repo.saving")}</span>;
  if (state === "failed")
    return (
      <span className="rp-saved red">
        <TriangleAlert size={13} /> {t("repo.notSaved")}
      </span>
    );
  if (state === "saved")
    return (
      <span className="rp-saved">
        <Check size={13} className="green" /> {t("settings.saved")}
      </span>
    );
  return (
    <span className="rp-saved faint rp-saved-idle">
      <Check size={13} /> {t("repo.savesItself")}
    </span>
  );
}

// Text is a field that keeps what is typed in it once it is left, or on Enter when it is one line.
function Text({
  value,
  onCommit,
  multiline,
  ...props
}: { value: string; onCommit: (v: string) => void; multiline?: boolean } & Omit<
  InputHTMLAttributes<HTMLInputElement> & TextareaHTMLAttributes<HTMLTextAreaElement>,
  "value" | "onChange"
>) {
  const [v, setV] = useState(value);
  const editing = useRef(false);
  const dropped = useRef(false);
  useEffect(() => {
    if (!editing.current) setV(value);
  }, [value]);
  const common = {
    ...props,
    value: v,
    onFocus: () => (editing.current = true),
    onBlur: () => {
      editing.current = false;
      if (dropped.current) dropped.current = false;
      else if (v !== value) onCommit(v);
    },
  };
  if (multiline)
    return <textarea {...(common as TextareaHTMLAttributes<HTMLTextAreaElement>)} className={"textarea input " + (props.className || "")} onChange={(e) => setV(e.target.value)} />;
  return (
    <input
      {...(common as InputHTMLAttributes<HTMLInputElement>)}
      className={"input " + (props.className || "")}
      onChange={(e) => setV(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === "Enter") e.currentTarget.blur();
        if (e.key === "Escape") {
          setV(value);
          dropped.current = true;
          e.currentTarget.blur();
        }
      }}
    />
  );
}

function lines(text: string) {
  return text
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);
}

// RepoPage is one repository's settings, with its tab open.
export function RepoPage({ s, error, repoKey: key, tab, onSettings }: { s?: SettingsData; error?: string; repoKey: string; tab?: string; onSettings: (s: SettingsData) => void }) {
  const r = s?.repos.find((x) => x.name === key) || s?.repos.find((x) => x.source === key);
  const [saving, put] = useAutosave(r, onSettings);
  const open = tabs.find((x) => x.id === tab) ? tab! : "general";
  const crumbs = [{ to: "/settings", label: t("nav.settings") }, { to: "/settings/repos", label: t("settings.repos") }, r?.name || key];
  return (
    <>
      <Topbar crumbs={crumbs} back="/settings/repos">
        {r && <SaveState state={saving} />}
      </Topbar>
      <div className="scroll">
        <div className="settings page rp">
          {error && <div className="error">{t("common.error", { why: error })}</div>}
          {!s && !error && <Skeleton rows={6} />}
          {s && !r && <div className="faint">{t("repo.unknown", { name: key })}</div>}
          {s && r && (
            <>
              {s.problem && (
                <div className="error" style={{ marginBottom: 20 }}>
                  {t("settings.problem", { why: s.problem })}
                </div>
              )}
              <RepoHead r={r} />
              <nav className="rp-tabs" role="tablist">
                {tabs.map((x) => (
                  <a key={x.id} role="tab" aria-selected={open === x.id} className={open === x.id ? "on" : ""} {...link(repoPath(r, s.repos, x.id === "general" ? "" : x.id))}>
                    {t(x.label)}
                  </a>
                ))}
              </nav>
              <div className="rp-body" key={open}>
                {open === "general" && <General r={r} s={s} put={put} />}
                {open === "agents" && <Agents r={r} s={s} put={put} />}
                {open === "quality" && <Quality r={r} s={s} put={put} />}
                {open === "secrets" && (
                  <Section title={t("secrets.title")} desc={t("secrets.desc")}>
                    <RepoSecrets source={r.source} />
                  </Section>
                )}
                {open === "deploy" && <Deploy r={r} put={put} />}
              </div>
              {open !== "secrets" && <p className="set-file faint">{t("settings.file", { file: s.file })}</p>}
            </>
          )}
        </div>
      </div>
    </>
  );
}

function RepoHead({ r }: { r: RepoSetting }) {
  const branch = r.base || r.branch || "main";
  const prod = r.ships_on_merge
    ? t("repo.prodMerge")
    : r.release.tags
      ? t("repo.prodTags", { tags: r.release.tags })
      : r.release.branch
        ? t("repo.prodBranch", { branch: r.release.branch })
        : t("repo.prodTags", { tags: "v*" });
  return (
    <div className="rp-head">
      <span className="rp-mark" aria-hidden="true">
        {r.name[0]?.toUpperCase()}
      </span>
      <div className="rp-title">
        <h1>{r.name}</h1>
        <div className="rp-meta">{[r.shown, t("repo.branch", { branch }), t("repo.project", { project: r.project })].join(" · ")}</div>
      </div>
      <div className="rp-chips">
        {r.missing && (
          <span className="tag warn">
            <TriangleAlert size={12} /> {t("settings.missing")}
          </span>
        )}
        {r.linear.team && <Chip tone="purple">Linear {r.linear.team}</Chip>}
        <Chip tone="green">{prod}</Chip>
      </div>
    </div>
  );
}

function General({ r, s, put }: { r: RepoSetting; s: SettingsData; put: Put }) {
  const projects = s.projects.map((p) => p.name);
  const setLinear = (change: Partial<RepoSetting["linear"]>) => put((b) => ({ linear: { ...b.linear, ...change } }));
  const setRelease = (change: Partial<RepoSetting["release"]>) => put((b) => ({ release: { ...b.release, ...change } }));
  function remove() {
    navigate("/settings/repos");
    later(t("settings.removing", { name: r.name }), async () => {
      await api("/settings/repos/remove", { source: r.source });
      changed();
      return true;
    });
  }
  return (
    <>
      <div className="boxed set-fields">
        <Field label={t("settings.repoProject")} desc={t("settings.repoProjectDesc")}>
          <Text value={r.project} list={"projects-" + r.name} onCommit={(project) => project.trim() && put({ project })} />
          <datalist id={"projects-" + r.name}>
            {projects.map((p) => (
              <option key={p} value={p} />
            ))}
          </datalist>
        </Field>
        <Field label={t("settings.base")} desc={t("settings.baseDesc")}>
          <Text value={r.base} placeholder={r.branch || "main"} onCommit={(base) => put({ base })} />
        </Field>
        <Field label={t("settings.linear")} desc={t("settings.linearRepoDesc")} wide>
          <div className="grid2">
            <Text placeholder={t("settings.team")} value={r.linear.team} onCommit={(team) => setLinear({ team })} />
            <Text placeholder={t("settings.project")} value={r.linear.project} onCommit={(project) => setLinear({ project })} />
            <Text placeholder={t("settings.started")} value={r.linear.started} onCommit={(started) => setLinear({ started })} />
            <Text placeholder={t("settings.review")} value={r.linear.review} onCommit={(review) => setLinear({ review })} />
          </div>
        </Field>
        <Field label={t("repo.fixes")} desc={t("repo.fixesDesc")}>
          <input type="checkbox" className="check" checked={r.fixes !== false} onChange={(e) => put({ fixes: e.target.checked })} />
        </Field>
        <Field label={t("repo.public")} desc={r.visibility === "public" ? t("repo.publicOnGitHub") : t("repo.publicDesc")}>
          <input type="checkbox" className="check" checked={r.public === true} onChange={(e) => put({ public: e.target.checked })} />
        </Field>
        <Field
          label={t("settings.briefs")}
          desc={r.visibility === "public" ? t("settings.briefsPublic") : r.visibility === "private" ? t("settings.briefsPrivate") : t("settings.briefsUnknown")}
          wide
        >
          <div className="seg wrap">
            {(["", "auto", "ask"] as const).map((b) => (
              <button key={b} className={(r.briefs || "") === b ? "on" : ""} onClick={() => b !== (r.briefs || "") && put({ briefs: b })}>
                {t(("settings.briefs." + (b || "default")) as Key)}
              </button>
            ))}
          </div>
        </Field>
        <Field label={t("settings.release")} desc={t("settings.releaseDesc")} wide>
          <div className="grid2">
            <Text className="mono" placeholder={t("settings.tags")} value={r.release.tags} onCommit={(tags) => setRelease({ tags })} />
            <Text className="mono" placeholder={t("settings.releaseBranch")} value={r.release.branch} onCommit={(branch) => setRelease({ branch })} />
          </div>
        </Field>
        <Field label={t("settings.onMerge")} desc={t("settings.onMergeDesc")}>
          <input type="checkbox" className="check" checked={r.ships_on_merge} onChange={(e) => setRelease({ on_merge: e.target.checked })} />
        </Field>
        {!r.ships_on_merge && (
          <Field label={t("settings.releaseNotify")} desc={t("settings.releaseNotifyDesc")}>
            <input type="checkbox" className="check" checked={r.release.notify !== false} onChange={(e) => setRelease({ notify: e.target.checked })} />
          </Field>
        )}
      </div>
      <div className="boxed set-fields rp-remove">
        <Field label={t("settings.removeRepo")} desc={t("repo.removeDesc")}>
          <button className="btn quiet danger" onClick={remove}>
            {t("settings.removeRepo")}
          </button>
        </Field>
      </div>
    </>
  );
}

function Agents({ r, s, put }: { r: RepoSetting; s: SettingsData; put: Put }) {
  return (
    <>
      <RepoSuggestion r={r} />
      <div className="boxed set-fields">
        <Field label={t("settings.setup")} desc={t("settings.setupDesc")} wide>
          <Text multiline className="mono" rows={3} value={r.setup || ""} placeholder={t("settings.setupHint")} onCommit={(setup) => put({ setup })} />
        </Field>
        {r.setup && (
          <>
            <Field label={t("repo.ready")} desc={t("repo.readyDesc")}>
              <input type="checkbox" className="check" checked={r.ready !== false} onChange={(e) => put({ ready: e.target.checked })} />
            </Field>
            {r.ready !== false && (
              <Field label={t("repo.deps")} desc={t("repo.depsDesc")} wide>
                <Text multiline rows={3} className="mono" placeholder={(s.deps || []).join("\n")} value={(r.deps || []).join("\n")} onCommit={(v) => put({ deps: lines(v) })} />
              </Field>
            )}
          </>
        )}
        <Field label={t("settings.verify")} desc={t("settings.verifyDesc")} wide>
          <Text multiline rows={4} value={r.verify || ""} placeholder={t("settings.verifyHint")} onCommit={(verify) => put({ verify })} />
        </Field>
      </div>
      <McpServers r={r} put={put} />
    </>
  );
}

// McpServers are the MCP servers the agents of the repository's tasks may use, one row each, kept as each row is left.
function McpServers({ r, put }: { r: RepoSetting; put: Put }) {
  const [adding, setAdding] = useState(false);
  const { data: secrets } = useData<{ name: string }[]>("/secrets?repo=" + encodeURIComponent(r.source));
  const have = secrets?.map((x) => x.name);
  const servers = r.mcp_servers || [];
  const setServers = (change: (all: McpServer[]) => McpServer[]) => put((b) => ({ mcp_servers: change(b.mcp_servers) }));
  // byName finds a row's server in the servers as they are with the changes still on their way.
  const byName = (all: McpServer[], name: string, i: number) => (all[i]?.name === name ? i : all.findIndex((x) => x.name === name));
  return (
    <Section
      title={t("mcp.title")}
      desc={t("mcp.desc")}
      action={
        <button className="btn" onClick={() => setAdding(true)}>
          <Plus size={14} /> {t("repo.add")}
        </button>
      }
    >
      <div className="boxed rp-mcps">
        {servers.map((m, i) => (
          <McpRow
            key={i + ":" + m.name}
            server={m}
            have={have}
            onChange={(next) =>
              setServers((all) => {
                const j = byName(all, m.name, i);
                if (j < 0) return all;
                return next ? all.map((x, k) => (k === j ? next : x)) : all.filter((_, k) => k !== j);
              })
            }
          />
        ))}
        {adding && (
          <McpRow
            fresh
            have={have}
            onChange={(next) => {
              setAdding(false);
              if (next) setServers((all) => [...all, next]);
            }}
          />
        )}
        {servers.length === 0 && !adding && <div className="rp-gates-none faint">{t("mcp.none")}</div>}
      </div>
    </Section>
  );
}

function McpRow({ server, fresh, have, onChange }: { server?: McpServer; fresh?: boolean; have?: string[]; onChange: (s: McpServer | null) => void }) {
  const [row, setRow] = useState(() => rowOf(server));
  const set = (change: Partial<McpRowData>) => setRow((x) => ({ ...x, ...change }));
  const box = useRef<HTMLDivElement>(null);
  const now = mcpServer(row);
  const { name, type, target, args, pairs } = row;
  function leave(e: React.FocusEvent) {
    // A change keeps once the row is left, not when going from one of its fields to another.
    if (box.current?.contains(e.relatedTarget as Node)) return;
    if (fresh || JSON.stringify(now) !== JSON.stringify(mcpServer(rowOf(server)))) onChange(now);
  }
  const missing = have && now ? secretsOf(now).filter((s) => !have.includes(s)) : [];
  return (
    <div className="rp-mcp" ref={box} onBlur={leave}>
      <div className="rp-mcp-top">
        <Plug size={14} className="faint" />
        <input
          className="rp-cell"
          value={name}
          placeholder="errors"
          aria-label={t("mcp.name")}
          spellCheck={false}
          autoFocus={fresh}
          onChange={(e) => set({ name: e.target.value })}
          onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
        />
        <div className="seg" role="radiogroup" aria-label={t("mcp.type")}>
          {(["http", "stdio"] as const).map((x) => (
            <button key={x} role="radio" aria-checked={type === x} className={type === x ? "on" : ""} onClick={() => setRow((r) => retype(r, x))}>
              {x === "http" ? "HTTP" : "stdio"}
            </button>
          ))}
        </div>
        <input
          className="rp-cell mono"
          value={target}
          placeholder={type === "http" ? "https://errors.example.com/mcp" : "npx"}
          aria-label={type === "http" ? t("mcp.url") : t("mcp.command")}
          spellCheck={false}
          onChange={(e) => set({ target: e.target.value })}
          onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
        />
        <button className="icon-btn rp-gate-x" onClick={() => onChange(null)} title={t("common.remove")} aria-label={t("common.remove")}>
          <X size={13} />
        </button>
      </div>
      <div className="rp-mcp-more">
        {type === "stdio" && (
          <label>
            <span className="faint">{t("mcp.args")}</span>
            <input className="input mono" value={args} placeholder="-y some-mcp-server --read-only" spellCheck={false} onChange={(e) => set({ args: e.target.value })} />
          </label>
        )}
        <label>
          <span className="faint">{type === "http" ? t("mcp.headers") : t("mcp.env")}</span>
          <textarea
            className="textarea input mono"
            rows={2}
            value={pairs}
            placeholder={type === "http" ? "Authorization: Bearer ${ERRORS_TOKEN}" : "API_KEY=${DOCS_KEY}"}
            spellCheck={false}
            onChange={(e) => set({ pairs: e.target.value })}
          />
        </label>
        <div className="faint rp-mcp-hint">
          {missing.length > 0 ? (
            <span className="tag warn">
              <TriangleAlert size={12} /> {t("mcp.missing", { names: missing.join(", ") })}
            </span>
          ) : (
            t("mcp.secretsHint", { ref: "${NAME}", example: "Bearer ${ERRORS_TOKEN}" })
          )}
        </div>
      </div>
    </div>
  );
}

function Deploy({ r, put }: { r: RepoSetting; put: Put }) {
  const setRelease = (change: Partial<RepoSetting["release"]>) => put((b) => ({ release: { ...b.release, ...change } }));
  return (
    <Section title={t("settings.deploy")} desc={t("settings.deployDesc")}>
      <div className="boxed set-fields">
        <Field label={t("repo.deploySections")} desc={t("repo.deploySectionsDesc")} wide>
          <Text multiline rows={3} placeholder={t("settings.deploySections")} value={(r.release.sections || []).join("\n")} onCommit={(v) => setRelease({ sections: lines(v) })} />
        </Field>
        <Field label={t("repo.deployFiles")} desc={t("repo.deployFilesDesc")} wide>
          <Text
            multiline
            rows={3}
            className="mono"
            placeholder={t("settings.deployFiles")}
            value={(r.release.files || []).join("\n")}
            onCommit={(v) => setRelease({ files: lines(v) })}
          />
        </Field>
      </div>
    </Section>
  );
}

// at finds a gate shown at i in the gates as they are with the changes still on their way, by its spec, which a
// change before it may have moved; when it is no longer there, the gates stay as they are.
function at(gates: string[], spec: string, i: number, change: (j: number) => string[]): string[] {
  const j = gates[i] === spec ? i : gates.indexOf(spec);
  return j < 0 ? gates : change(j);
}

function Quality({ r, s, put }: { r: RepoSetting; s: SettingsData; put: Put }) {
  const [adding, setAdding] = useState(false);
  const setGates = (change: (gates: string[]) => string[]) => put((b) => ({ gates: change(b.gates) }));
  return (
    <>
      <Section
        title={t("settings.gates")}
        desc={t("repo.gatesDesc")}
        action={
          <button className="btn" onClick={() => setAdding(true)}>
            <Plus size={14} /> {t("repo.add")}
          </button>
        }
      >
        <div className="boxed rp-gates">
          <div className="rp-gate rp-gate-head">
            <span />
            <span>{t("repo.gateName")}</span>
            <span>{t("repo.gateCommand")}</span>
            <span title={t("repo.gatePathsHint")}>{t("repo.gatePaths")}</span>
            <span className="rp-gate-last">{t("repo.gateLast")}</span>
            <span />
          </div>
          {r.gates.map((g, i) => (
            <GateRow
              key={i + ":" + g}
              spec={g}
              last={r.last?.[parseGate(g).name]}
              onChange={(spec) => setGates((gates) => at(gates, g, i, (j) => gates.map((x, k) => (k === j ? spec : x)).filter(Boolean)))}
              onRemove={() => setGates((gates) => at(gates, g, i, (j) => gates.filter((_, k) => k !== j)))}
            />
          ))}
          {adding && (
            <GateRow
              spec=""
              fresh
              onChange={(spec) => {
                setAdding(false);
                if (spec) setGates((gates) => [...gates, spec]);
              }}
              onRemove={() => setAdding(false)}
            />
          )}
          {r.gates.length === 0 && !adding && <div className="rp-gates-none faint">{t("repo.noGates")}</div>}
        </div>
        {(r.suggest || []).length > 0 && (
          <div className="gate-add rp-suggest">
            <span className="faint">{t("settings.suggested")}</span>
            {(r.suggest || []).map((g) => (
              <button key={g} className="chip suggest" onClick={() => setGates((gates) => (gates.includes(g) ? gates : [...gates, g]))}>
                <Plus size={12} /> <span className="mono">{g}</span>
              </button>
            ))}
          </div>
        )}
      </Section>
      <AutoMerge r={r} s={s} put={put} />
    </>
  );
}

function GateRow({
  spec,
  last,
  fresh,
  onChange,
  onRemove,
}: {
  spec: string;
  last?: NonNullable<RepoSetting["last"]>[string];
  fresh?: boolean;
  onChange: (spec: string) => void;
  onRemove: () => void;
}) {
  const g = parseGate(spec);
  const [name, setName] = useState(g.bare ? "" : g.name);
  const [command, setCommand] = useState(g.command);
  const [paths, setPaths] = useState(g.paths.join(", "));
  const row = useRef<HTMLDivElement>(null);
  function leave(e: React.FocusEvent) {
    // A change keeps once the row is left, not when going from one of its cells to another.
    if (row.current?.contains(e.relatedTarget as Node)) return;
    const next = command.trim() ? gateSpec(name, command, splitPaths(paths)) : "";
    if (fresh || next !== spec) onChange(next);
  }
  return (
    <div className="rp-gate" ref={row} onBlur={leave}>
      <span className="rp-gate-icon">{last ? <StatusIcon state={last.ok ? "done" : "failed"} /> : <StatusIcon state="queued" />}</span>
      <input
        className="rp-cell"
        value={name}
        placeholder={g.bare ? g.name : "test"}
        aria-label={t("repo.gateName")}
        spellCheck={false}
        autoFocus={fresh}
        onChange={(e) => setName(e.target.value)}
        onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
      />
      <input
        className="rp-cell mono"
        value={command}
        placeholder="go test ./..."
        aria-label={t("repo.gateCommand")}
        spellCheck={false}
        onChange={(e) => setCommand(e.target.value)}
        onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
      />
      <input
        className="rp-cell mono rp-gate-paths"
        value={paths}
        placeholder={t("repo.gatePathsAll")}
        title={t("repo.gatePathsHint")}
        aria-label={t("repo.gatePaths")}
        spellCheck={false}
        onChange={(e) => setPaths(e.target.value)}
        onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
      />
      <span className="rp-gate-last faint">
        {last ? (
          <a {...link("/tasks/" + last.task)} title={new Date(last.at).toLocaleString()}>
            {(last.ok ? (last.flaky ? t("repo.gateFlaky") : t("repo.gatePassed")) : t("repo.gateFailed")) + " · " + ago(last.at)}
          </a>
        ) : (
          t("repo.gateNever")
        )}
      </span>
      <button className="icon-btn rp-gate-x" onClick={onRemove} title={t("common.remove")} aria-label={t("common.remove")}>
        <X size={13} />
      </button>
    </div>
  );
}

function AutoMerge({ r, s, put }: { r: RepoSetting; s: SettingsData; put: Put }) {
  const on = r.automerge === "safe";
  const paths = r.automerge_protected?.length ? r.automerge_protected : s.automerge.protected;
  const protectedOf = (b: RepoBody) => (b.automerge_protected.length ? b.automerge_protected : s.automerge.protected);
  const max = r.automerge_lines || s.automerge.lines;
  const [adding, setAdding] = useState(false);
  const [path, setPath] = useState("");
  function addPath() {
    const p = path.trim();
    setAdding(false);
    setPath("");
    if (p) put((b) => (protectedOf(b).includes(p) ? {} : { automerge_protected: [...protectedOf(b), p] }));
  }
  const fixed: Key[] = ["repo.amReview", "repo.amChecks", "repo.amProofs", "repo.amBrief"];
  return (
    <Section title={t("repo.automerge")} desc={t("repo.automergeDesc")}>
      <div className="boxed rp-am">
        <div className="rp-am-top">
          <button
            role="switch"
            aria-checked={on}
            aria-label={t("repo.automerge")}
            className={"rp-switch" + (on ? " on" : "")}
            onClick={() => put((b) => ({ automerge: b.automerge === "safe" ? "" : "safe" }))}
          >
            <span />
          </button>
          <div className="rp-am-what">
            <div className="rp-am-title">{on ? t("repo.amOn", { name: r.name }) : t("repo.amOff", { name: r.name })}</div>
            <div className="faint">{on ? t("repo.amOnSub") : t("repo.amOffSub")}</div>
          </div>
          {r.gates.length === 0 && (
            <span className="tag warn">
              <TriangleAlert size={12} /> {t("repo.amNoGates")}
            </span>
          )}
        </div>
        <div className="rp-am-conds">
          {fixed.map((k) => (
            <div key={k} className="rp-am-cond">
              <Check size={14} className="faint" />
              <span className="rp-am-text">{t(k)}</span>
            </div>
          ))}
          <div className="rp-am-cond">
            <Check size={14} className="faint" />
            <span>{t("repo.amUpTo")}</span>
            <Text
              className="rp-am-lines"
              type="number"
              min={1}
              value={String(max)}
              aria-label={t("repo.amLines")}
              onCommit={(v) => {
                const n = Math.round(Number(v));
                if (n > 0) put({ automerge_lines: n });
              }}
            />
            <span>{t("repo.amLines")}</span>
          </div>
          <div className="rp-am-cond">
            <Check size={14} className="faint" />
            <span>{t("repo.amWithout")}</span>
            <span className="rp-paths">
              {paths.map((p) => (
                <span key={p} className="rp-path mono">
                  {p}
                  {paths.length > 1 && (
                    <button
                      onClick={() => put((b) => ({ automerge_protected: protectedOf(b).filter((x) => x !== p) }))}
                      aria-label={t("common.remove") + " " + p}
                      title={t("common.remove")}
                    >
                      <X size={11} />
                    </button>
                  )}
                </span>
              ))}
              {adding ? (
                <input
                  className="rp-path-input mono"
                  autoFocus
                  value={path}
                  placeholder="backend/scripts/**"
                  spellCheck={false}
                  onChange={(e) => setPath(e.target.value)}
                  onBlur={addPath}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") addPath();
                    if (e.key === "Escape") {
                      setPath("");
                      setAdding(false);
                    }
                  }}
                />
              ) : (
                <button className="rp-path add mono" onClick={() => setAdding(true)} title={t("repo.amAddPath")} aria-label={t("repo.amAddPath")}>
                  <Plus size={11} /> {t("repo.amPath")}
                </button>
              )}
            </span>
          </div>
        </div>
      </div>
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
    <div className="boxed secrets rp-secrets">
      {data && data.length === 0 && <div className="faint secrets-none">{t("secrets.none")}</div>}
      {data?.map((x) => (
        <div className="secret-line" key={x.name}>
          <KeyRound size={13} className="faint" />
          <code>{x.name}</code>
          <span className="faint">••••••••</span>
          {hiddenFromAgent(x.name) && (
            <span className="rp-secret-hidden" title={t("secrets.hidden", { name: x.name })}>
              {t("secrets.checksOnly")}
            </span>
          )}
          {x.updated && <span className="faint rp-secret-when">{ago(x.updated)}</span>}
          <button className="icon-btn" onClick={() => forget(x.name)} title={t("common.remove")} aria-label={t("common.remove")}>
            <X size={13} />
          </button>
        </div>
      ))}
      <div className="secret-add">
        <input
          className="input mono"
          value={name}
          placeholder={t("secrets.name")}
          spellCheck={false}
          onChange={(e) => setName(e.target.value.toUpperCase().replace(/[^A-Z0-9_]/g, "_"))}
        />
        <input
          className="input mono"
          type="password"
          autoComplete="off"
          value={value}
          placeholder={t("secrets.value")}
          onChange={(e) => setValue(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && add()}
        />
        <button className="btn" disabled={busy || !name.trim() || !value.trim()} onClick={add}>
          <Plus size={13} /> {t("secrets.add")}
        </button>
      </div>
      <HiddenSecret name={name.trim()} onRename={setName} />
    </div>
  );
}

// RepoSuggestion is what an agent proposed for a repository's setup and checks, or the button that has one propose
// it. Using it keeps it at once; each field can be changed after.
function RepoSuggestion({ r }: { r: RepoSetting }) {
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
  let body;
  if (sg?.state === "detecting" || (asked && !sg)) body = <div className="faint">{t("suggest.reading", { repo: r.name })}</div>;
  else if (sg?.state === "ready")
    body = (
      <>
        <div className="rp-suggest-what">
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
          <button className="btn primary" onClick={() => decideSuggestion(r.source, "accept")}>
            {t("suggest.use")}
          </button>
        </div>
      </>
    );
  else
    body = (
      <>
        <div className="rp-suggest-what">
          <b>{t("repo.proposeTitle", { repo: r.name })}</b>
          <div className="faint">{sg?.state === "failed" ? <span className="red">{t("suggest.failed", { why: whyText(sg.error) })}</span> : t("suggest.detectHint")}</div>
        </div>
        <div className="repo-suggest-acts">
          <button className="btn" onClick={detect}>
            <ScanSearch size={13} /> {t("suggest.detect")}
          </button>
        </div>
      </>
    );
  return <div className="boxed rp-suggest-box">{body}</div>;
}
