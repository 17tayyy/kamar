import { Check, Plug, Plus, ScanSearch, TriangleAlert, X } from "lucide-react";
import { useRef, useState } from "react";
import { Button } from "~/components/ui/button";
import { Chip } from "~/components/work/Chip";
import { Input, Segments, Switch, Textarea } from "~/components/work/Form";
import { Markdown } from "~/components/work/Markdown";
import { Box, Field, Kept, OnOff, Section } from "~/components/work/SetField";
import { decideSuggestion } from "~/components/work/SetupSuggestion";
import { StatusIcon } from "~/components/work/Status";
import { Topbar } from "~/components/work/Topbar";
import { act, undoable } from "~/data/act";
import { api, changed, useData } from "~/data/api";
import type { RepoSetting, Settings } from "~/data/work";
import { t, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, navigate } from "~/router";
import { ago, at as clockAt, whyText } from "~/work/format";
import { gateSpec, parseGate, splitPaths } from "~/work/gate";
import { mcpServer, retype, rowOf, secretsOf, type McpRow, type McpServer } from "~/work/mcp";
import { FileProblem } from "./Opt";
import { onSettings, repoPath, useAutosave, type Put, type Saving } from "./save";
import { RepoSecrets } from "./Secrets";

const tabs: { id: string; label: Key }[] = [
  { id: "general", label: "repo.tabGeneral" },
  { id: "agents", label: "repo.tabAgents" },
  { id: "quality", label: "repo.tabQuality" },
  { id: "secrets", label: "secrets.title" },
  { id: "deploy", label: "settings.deploy" },
];

const linearFields: [keyof RepoSetting["linear"], Key][] = [
  ["team", "settings.team"],
  ["project", "settings.project"],
  ["started", "settings.started"],
  ["review", "settings.review"],
];

const lines = (text: string) =>
  text
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);

function SaveState({ state }: { state: Saving }) {
  const failed = state === "failed";
  return (
    <span aria-live="polite" className={cn("inline-flex items-center gap-1.5 text-xs", failed ? "text-destructive-foreground" : "text-muted-foreground")}>
      {failed ? <TriangleAlert className="size-3.5" /> : state !== "saving" && <Check className={cn("size-3.5", state === "saved" && "text-success-foreground")} />}
      {failed ? t("repo.notSaved") : state === "saving" ? t("repo.saving") : state === "saved" ? t("settings.saved") : t("repo.savesItself")}
    </span>
  );
}

function Head({ r }: { r: RepoSetting }) {
  const ships = r.ships_on_merge
    ? t("repo.prodMerge")
    : !r.release.tags && r.release.branch
      ? t("repo.prodBranch", { branch: r.release.branch })
      : t("repo.prodTags", { tags: r.release.tags || "v*" });
  return (
    <div className="mb-4 flex flex-wrap items-center gap-x-4 gap-y-2">
      <div className="min-w-0 flex-1">
        <h1 className="truncate font-medium text-xl">{r.name}</h1>
        <p className="wrap-anywhere text-muted-foreground text-xs">
          {[r.shown, t("repo.branch", { branch: r.base || r.branch || "main" }), t("repo.project", { project: r.project })].join(" · ")}
        </p>
      </div>
      <div className="flex flex-wrap gap-1.5">
        {r.missing && <Chip tone="orange">{t("settings.missing")}</Chip>}
        {r.issues !== "github" && r.linear.team && <Chip tone="purple">Linear {r.linear.team}</Chip>}
        <Chip tone="green">{ships}</Chip>
      </div>
    </div>
  );
}

function General({ r, s, put }: { r: RepoSetting; s: Settings; put: Put }) {
  const linear = (change: Partial<RepoSetting["linear"]>) => put((b) => ({ linear: { ...b.linear, ...change } }));
  const release = (change: Partial<RepoSetting["release"]>) => put((b) => ({ release: { ...b.release, ...change } }));
  function remove() {
    navigate("/settings/repos");
    undoable(t("settings.removing", { name: r.name }), () => api("/settings/repos/remove", { source: r.source }), {
      change: onSettings((x) => ({ ...x, repos: x.repos.filter((y) => y.source !== r.source) })),
    });
  }
  return (
    <>
      <Box className="mb-5">
        <Field desc={t("settings.repoProjectDesc")} label={t("settings.repoProject")}>
          <Kept aria-label={t("settings.repoProject")} className="w-56" list="projects" ok={(v) => !!v.trim()} onKeep={(project) => put({ project })} value={r.project} />
          <datalist id="projects">
            {s.projects.map((p) => (
              <option key={p.name} value={p.name} />
            ))}
          </datalist>
        </Field>
        <Field desc={t("settings.baseDesc")} label={t("settings.base")}>
          <Kept aria-label={t("settings.base")} className="w-56" onKeep={(base) => put({ base })} placeholder={r.branch || "main"} value={r.base} />
        </Field>
        <Field desc={t("settings.issuesDesc")} label={t("settings.issues")} wide>
          <Segments
            label={t("settings.issues")}
            onChange={(from) => put({ issues: from === "auto" ? "" : from })}
            options={(["auto", "github", "linear"] as const).map((from) => ({ value: from, label: t(`settings.issues.${from}`) }))}
            value={r.issues || "auto"}
          />
        </Field>
        {r.issues !== "github" && (
          <Field desc={t("settings.linearRepoDesc")} label={t("settings.linear")} wide>
            <div className="grid gap-2 sm:grid-cols-2">
              {linearFields.map(([k, label]) => (
                <Kept aria-label={t(label)} key={k} onKeep={(v) => linear({ [k]: v })} placeholder={t(label)} value={r.linear[k]} />
              ))}
            </div>
          </Field>
        )}
        <OnOff desc={t("repo.fixesDesc")} label={t("repo.fixes")} on={r.fixes !== false} onChange={(fixes) => put({ fixes })} />
        <OnOff
          desc={r.visibility === "public" ? t("repo.publicOnGitHub") : t("repo.publicDesc")}
          label={t("repo.public")}
          on={r.public === true}
          onChange={(on) => put({ public: on })}
        />
        <Field
          desc={r.visibility === "public" ? t("settings.briefsPublic") : r.visibility === "private" ? t("settings.briefsPrivate") : t("settings.briefsUnknown")}
          label={t("settings.briefs")}
          wide
        >
          <Segments
            label={t("settings.briefs")}
            onChange={(b) => put({ briefs: b === "default" ? "" : b })}
            options={(["default", "auto", "ask"] as const).map((b) => ({ value: b, label: t(`settings.briefs.${b}`) }))}
            value={r.briefs || "default"}
          />
        </Field>
        <Field desc={t("settings.releaseDesc")} label={t("settings.release")} wide>
          <div className="grid gap-2 sm:grid-cols-2">
            <Kept aria-label={t("settings.tags")} className="font-mono" onKeep={(tags) => release({ tags })} placeholder={t("settings.tags")} value={r.release.tags} />
            <Kept
              aria-label={t("settings.releaseBranch")}
              className="font-mono"
              onKeep={(branch) => release({ branch })}
              placeholder={t("settings.releaseBranch")}
              value={r.release.branch}
            />
          </div>
        </Field>
        <OnOff desc={t("settings.onMergeDesc")} label={t("settings.onMerge")} on={r.ships_on_merge} onChange={(on_merge) => release({ on_merge })} />
        {!r.ships_on_merge && (
          <OnOff desc={t("settings.releaseNotifyDesc")} label={t("settings.releaseNotify")} on={r.release.notify !== false} onChange={(notify) => release({ notify })} />
        )}
      </Box>
      <Box>
        <Field desc={t("repo.removeDesc")} label={t("settings.removeRepo")}>
          <Button onClick={remove} variant="destructive-outline">
            {t("settings.removeRepo")}
          </Button>
        </Field>
      </Box>
    </>
  );
}

// Suggested is what an agent proposed for a repository's setup and checks, or the button that has one propose it.
function Suggested({ r }: { r: RepoSetting }) {
  const sg = r.suggestion;
  const [asked, setAsked] = useState(false);
  async function detect() {
    setAsked(true);
    if (!(await act(() => api("/settings/repos/detect", { source: r.source })))) setAsked(false);
  }
  async function decide(action: "accept" | "dismiss") {
    if (await decideSuggestion(r.source, action)) changed();
  }
  if (sg?.state === "detecting" || (asked && !sg))
    return <p className="mb-5 rounded-xl border bg-card px-4 py-3 text-muted-foreground text-sm">{t("suggest.reading", { repo: r.name })}</p>;
  const ready = sg?.state === "ready";
  return (
    <div className="mb-5 flex flex-wrap items-center gap-x-4 gap-y-3 rounded-xl border bg-card px-4 py-3.5">
      <div className="min-w-60 flex-1 text-sm">
        <p className="font-medium">{ready ? t("suggest.title", { repo: r.name }) : t("repo.proposeTitle", { repo: r.name })}</p>
        <div className="text-muted-foreground text-xs leading-normal">
          {ready ? (
            sg.notes && <Markdown text={sg.notes} />
          ) : sg?.state === "failed" ? (
            <span className="text-destructive-foreground">{t("suggest.failed", { why: whyText(sg.error) })}</span>
          ) : (
            t("suggest.detectHint")
          )}
        </div>
      </div>
      <div className="flex gap-1.5">
        {ready ? (
          <>
            <Button onClick={() => decide("dismiss")} variant="ghost-muted">
              {t("suggest.dismiss")}
            </Button>
            <Button onClick={() => decide("accept")}>{t("suggest.use")}</Button>
          </>
        ) : (
          <Button onClick={detect} variant="outline">
            <ScanSearch /> {t("suggest.detect")}
          </Button>
        )}
      </div>
    </div>
  );
}

function Agents({ r, s, put }: { r: RepoSetting; s: Settings; put: Put }) {
  return (
    <>
      <Suggested r={r} />
      <Box className="mb-8">
        <Field desc={t("settings.setupDesc")} label={t("settings.setup")} wide>
          <Kept
            aria-label={t("settings.setup")}
            className="font-mono"
            multiline
            onKeep={(setup) => put({ setup })}
            placeholder={t("settings.setupHint")}
            rows={3}
            value={r.setup || ""}
          />
        </Field>
        {r.setup && <OnOff desc={t("repo.readyDesc")} label={t("repo.ready")} on={r.ready !== false} onChange={(ready) => put({ ready })} />}
        {r.setup && r.ready !== false && (
          <Field desc={t("repo.depsDesc")} label={t("repo.deps")} wide>
            <Kept
              aria-label={t("repo.deps")}
              className="font-mono"
              multiline
              onKeep={(v) => put({ deps: lines(v) })}
              placeholder={(s.deps || []).join("\n")}
              rows={3}
              value={(r.deps || []).join("\n")}
            />
          </Field>
        )}
        <Field desc={t("settings.verifyDesc")} label={t("settings.verify")} wide>
          <Kept aria-label={t("settings.verify")} multiline onKeep={(verify) => put({ verify })} placeholder={t("settings.verifyHint")} rows={4} value={r.verify || ""} />
        </Field>
      </Box>
      <McpServers put={put} r={r} />
    </>
  );
}

// useLeft keeps a row once the focus leaves it, not when it goes from one of its fields to another.
function useLeft(keep: () => void) {
  const row = useRef<HTMLDivElement>(null);
  return { ref: row, onBlur: (e: React.FocusEvent) => void (!row.current?.contains(e.relatedTarget as Node) && keep()) };
}

const leaveOnEnter = (e: React.KeyboardEvent<HTMLElement>) => e.key === "Enter" && e.currentTarget.blur();

// McpServers are the MCP servers the agents of the repository's tasks may use, each kept as its row is left.
function McpServers({ r, put }: { r: RepoSetting; put: Put }) {
  const [adding, setAdding] = useState(false);
  const { data: secrets } = useData<{ name: string }[]>("/secrets?repo=" + encodeURIComponent(r.source));
  const have = secrets?.map((x) => x.name);
  const servers = r.mcp_servers || [];
  const keep = (name: string, next: McpServer | null) => put((b) => ({ mcp_servers: b.mcp_servers.flatMap((x) => (x.name === name ? (next ?? []) : x)) }));
  return (
    <Section
      action={
        <Button onClick={() => setAdding(true)} variant="outline">
          <Plus /> {t("repo.add")}
        </Button>
      }
      desc={t("mcp.desc")}
      title={t("mcp.title")}
    >
      <Box>
        {servers.map((m) => (
          <Mcp have={have} key={m.name} onChange={(next) => keep(m.name, next)} server={m} />
        ))}
        {adding && (
          <Mcp
            have={have}
            onChange={(next) => {
              setAdding(false);
              if (next) put((b) => ({ mcp_servers: [...b.mcp_servers, next] }));
            }}
          />
        )}
        {servers.length === 0 && !adding && <p className="px-4 py-3 text-muted-foreground text-sm">{t("mcp.none")}</p>}
      </Box>
    </Section>
  );
}

function Mcp({ server, have, onChange }: { server?: McpServer; have?: string[]; onChange: (s: McpServer | null) => void }) {
  const [row, setRow] = useState(() => rowOf(server));
  const set = (change: Partial<McpRow>) => setRow((x) => ({ ...x, ...change }));
  const now = mcpServer(row);
  const left = useLeft(() => (!server || JSON.stringify(now) !== JSON.stringify(mcpServer(rowOf(server)))) && onChange(now));
  const missing = have && now ? secretsOf(now).filter((s) => !have.includes(s)) : [];
  const http = row.type === "http";
  return (
    <div className="flex flex-col gap-2.5 px-4 py-3.5" {...left}>
      <div className="flex flex-wrap items-center gap-2">
        <Plug className="size-3.5 shrink-0 text-muted-foreground" />
        <Input
          aria-label={t("mcp.name")}
          autoFocus={!server}
          className="w-36"
          onChange={(e) => set({ name: e.target.value })}
          onKeyDown={leaveOnEnter}
          placeholder="errors"
          spellCheck={false}
          value={row.name}
        />
        <Segments
          label={t("mcp.type")}
          onChange={(type) => setRow((x) => retype(x, type))}
          options={[
            { value: "http", label: "HTTP" },
            { value: "stdio", label: "stdio" },
          ]}
          value={row.type}
        />
        <Input
          aria-label={http ? t("mcp.url") : t("mcp.command")}
          className="min-w-48 flex-1 font-mono"
          onChange={(e) => set({ target: e.target.value })}
          onKeyDown={leaveOnEnter}
          placeholder={http ? "https://errors.example.com/mcp" : "npx"}
          spellCheck={false}
          value={row.target}
        />
        <Button aria-label={t("common.remove") + " " + row.name} onClick={() => onChange(null)} size="icon-sm" title={t("common.remove")} variant="ghost-muted">
          <X />
        </Button>
      </div>
      {!http && (
        <label className="flex flex-col gap-1 text-muted-foreground text-xs">
          {t("mcp.args")}
          <Input
            className="font-mono text-foreground"
            onChange={(e) => set({ args: e.target.value })}
            placeholder="-y some-mcp-server --read-only"
            spellCheck={false}
            value={row.args}
          />
        </label>
      )}
      <label className="flex flex-col gap-1 text-muted-foreground text-xs">
        {http ? t("mcp.headers") : t("mcp.env")}
        <Textarea
          className="min-h-0 font-mono text-foreground"
          onChange={(e) => set({ pairs: e.target.value })}
          placeholder={http ? "Authorization: Bearer ${ERRORS_TOKEN}" : "API_KEY=${DOCS_KEY}"}
          rows={2}
          spellCheck={false}
          value={row.pairs}
        />
      </label>
      <p className={cn("text-xs leading-normal", missing.length ? "text-warning-foreground" : "text-muted-foreground")}>
        {missing.length ? t("mcp.missing", { names: missing.join(", ") }) : t("mcp.secretsHint", { ref: "${NAME}", example: "Bearer ${ERRORS_TOKEN}" })}
      </p>
    </div>
  );
}

function Quality({ r, s, put }: { r: RepoSetting; s: Settings; put: Put }) {
  const [adding, setAdding] = useState(false);
  // A gate is found by what it says, as a change before may have moved it.
  const keep = (spec: string, next: string) => put((b) => ({ gates: b.gates.flatMap((g) => (g === spec ? next || [] : g)) }));
  return (
    <>
      <Section
        action={
          <Button onClick={() => setAdding(true)} variant="outline">
            <Plus /> {t("repo.add")}
          </Button>
        }
        desc={t("repo.gatesDesc")}
        title={t("settings.gates")}
      >
        <Box>
          {r.gates.map((g) => (
            <Gate key={g} last={r.last?.[parseGate(g).name]} onChange={(next) => keep(g, next)} spec={g} />
          ))}
          {adding && (
            <Gate
              onChange={(spec) => {
                setAdding(false);
                if (spec) put((b) => ({ gates: [...b.gates, spec] }));
              }}
              spec=""
            />
          )}
          {r.gates.length === 0 && !adding && <p className="px-4 py-3 text-muted-foreground text-sm">{t("repo.noGates")}</p>}
        </Box>
        {!!r.suggest?.length && (
          <div className="mt-2.5 flex flex-wrap items-center gap-1.5 text-muted-foreground text-xs">
            {t("settings.suggested")}
            {r.suggest.map((g) => (
              <Button className="max-w-full font-mono" key={g} onClick={() => put((b) => ({ gates: b.gates.includes(g) ? b.gates : [...b.gates, g] }))} size="sm" variant="outline">
                <Plus /> <span className="truncate">{g}</span>
              </Button>
            ))}
          </div>
        )}
      </Section>
      <AutoMerge put={put} r={r} s={s} />
    </>
  );
}

function Gate({ spec, last, onChange }: { spec: string; last?: NonNullable<RepoSetting["last"]>[string]; onChange: (spec: string) => void }) {
  const g = parseGate(spec);
  const [name, setName] = useState(g.bare ? "" : g.name);
  const [command, setCommand] = useState(g.command);
  const [paths, setPaths] = useState(g.paths.join(", "));
  const left = useLeft(() => {
    const next = command.trim() ? gateSpec(name, command, splitPaths(paths)) : "";
    if (!spec || next !== spec) onChange(next);
  });
  const said = last && (last.ok ? (last.flaky ? t("repo.gateFlaky") : t("repo.gatePassed")) : t("repo.gateFailed")) + " · " + ago(last.at);
  return (
    <div className="px-4 py-3" {...left}>
      <div className="flex flex-wrap items-center gap-2">
        <StatusIcon state={last ? (last.ok ? "done" : "failed") : "queued"} />
        <Input
          aria-label={t("repo.gateName")}
          autoFocus={!spec}
          className="w-28"
          onChange={(e) => setName(e.target.value)}
          onKeyDown={leaveOnEnter}
          placeholder={g.bare && spec ? g.name : "test"}
          spellCheck={false}
          value={name}
        />
        <Input
          aria-label={t("repo.gateCommand")}
          className="min-w-48 flex-[2] font-mono"
          onChange={(e) => setCommand(e.target.value)}
          onKeyDown={leaveOnEnter}
          placeholder="go test ./..."
          spellCheck={false}
          value={command}
        />
        <Input
          aria-label={t("repo.gatePaths")}
          className="min-w-36 flex-1 font-mono"
          onChange={(e) => setPaths(e.target.value)}
          onKeyDown={leaveOnEnter}
          placeholder={t("repo.gatePathsAll")}
          spellCheck={false}
          title={t("repo.gatePathsHint")}
          value={paths}
        />
        <Button aria-label={t("common.remove") + " " + (name || g.name)} onClick={() => onChange("")} size="icon-sm" title={t("common.remove")} variant="ghost-muted">
          <X />
        </Button>
      </div>
      <p className="mt-1.5 ps-5.5 text-muted-foreground text-xs">
        {last ? (
          <a className="hover:text-foreground hover:underline" {...link("/tasks/" + last.task)} title={clockAt(last.at)}>
            {said}
          </a>
        ) : (
          t("repo.gateNever")
        )}
      </p>
    </div>
  );
}

function AutoMerge({ r, s, put }: { r: RepoSetting; s: Settings; put: Put }) {
  const on = r.automerge === "safe";
  const pathsOf = (own?: string[] | null) => (own?.length ? own : s.automerge.protected);
  const paths = pathsOf(r.automerge_protected);
  const [adding, setAdding] = useState(false);
  const [path, setPath] = useState("");
  function add() {
    const p = path.trim();
    setAdding(false);
    setPath("");
    if (p) put((b) => ({ automerge_protected: [...new Set([...pathsOf(b.automerge_protected), p])] }));
  }
  const fixed: Key[] = ["repo.amReview", "repo.amChecks", "repo.amProofs", "repo.amBrief"];
  const tick = <Check className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" />;
  return (
    <Section desc={t("repo.automergeDesc")} title={t("repo.automerge")}>
      <Box>
        <div className="flex flex-wrap items-center gap-3 px-4 py-3.5">
          <Switch label={t("repo.automerge")} on={on} onChange={(v) => put({ automerge: v ? "safe" : "" })} />
          <div className="min-w-48 flex-1">
            <p className="font-medium text-sm">{on ? t("repo.amOn", { name: r.name }) : t("repo.amOff", { name: r.name })}</p>
            <p className="text-muted-foreground text-xs">{on ? t("repo.amOnSub") : t("repo.amOffSub")}</p>
          </div>
          {r.gates.length === 0 && <Chip tone="orange">{t("repo.amNoGates")}</Chip>}
        </div>
        <ul className="flex flex-col gap-2.5 px-4 py-3.5 text-sm [&>li]:flex [&>li]:items-start [&>li]:gap-2.5">
          {fixed.map((k) => (
            <li key={k}>
              {tick}
              {t(k)}
            </li>
          ))}
          <li>
            {tick}
            <span className="flex flex-wrap items-center gap-2">
              {t("repo.amUpTo")}
              <Kept
                aria-label={t("repo.amLines")}
                className="h-7 w-20"
                min={1}
                ok={(v) => Math.round(Number(v)) > 0}
                onKeep={(v) => put({ automerge_lines: Math.round(Number(v)) })}
                type="number"
                value={String(r.automerge_lines || s.automerge.lines)}
              />
              {t("repo.amLines")}
            </span>
          </li>
          <li>
            {tick}
            <span className="flex min-w-0 flex-wrap items-center gap-1.5">
              {t("repo.amWithout")}
              {paths.map((p) => (
                <span className="inline-flex h-6 max-w-full items-center gap-1 rounded-md bg-muted px-2 font-mono text-xs" key={p}>
                  <span className="truncate">{p}</span>
                  {paths.length > 1 && (
                    <button
                      aria-label={t("common.remove") + " " + p}
                      className="relative cursor-pointer text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:after:absolute pointer-coarse:after:-inset-3"
                      onClick={() => put((b) => ({ automerge_protected: pathsOf(b.automerge_protected).filter((x) => x !== p) }))}
                      type="button"
                    >
                      <X className="size-3" />
                    </button>
                  )}
                </span>
              ))}
              {adding ? (
                <Input
                  aria-label={t("repo.amAddPath")}
                  autoFocus
                  className="h-7 w-44 font-mono text-xs"
                  onBlur={add}
                  onChange={(e) => setPath(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") add();
                    if (e.key === "Escape") {
                      setPath("");
                      setAdding(false);
                    }
                  }}
                  placeholder="backend/scripts/**"
                  spellCheck={false}
                  value={path}
                />
              ) : (
                <Button aria-label={t("repo.amAddPath")} onClick={() => setAdding(true)} size="icon-xs" title={t("repo.amAddPath")} variant="outline">
                  <Plus />
                </Button>
              )}
            </span>
          </li>
        </ul>
      </Box>
    </Section>
  );
}

function Deploy({ r, put }: { r: RepoSetting; put: Put }) {
  const release = (change: Partial<RepoSetting["release"]>) => put((b) => ({ release: { ...b.release, ...change } }));
  return (
    <Section desc={t("settings.deployDesc")} title={t("settings.deploy")}>
      <Box>
        <Field desc={t("repo.deploySectionsDesc")} label={t("repo.deploySections")} wide>
          <Kept
            aria-label={t("repo.deploySections")}
            multiline
            onKeep={(v) => release({ sections: lines(v) })}
            placeholder={t("settings.deploySections")}
            rows={3}
            value={(r.release.sections || []).join("\n")}
          />
        </Field>
        <Field desc={t("repo.deployFilesDesc")} label={t("repo.deployFiles")} wide>
          <Kept
            aria-label={t("repo.deployFiles")}
            className="font-mono"
            multiline
            onKeep={(v) => release({ files: lines(v) })}
            placeholder={t("settings.deployFiles")}
            rows={3}
            value={(r.release.files || []).join("\n")}
          />
        </Field>
      </Box>
    </Section>
  );
}

// RepoPage is one repository's settings, with its tab open; every field keeps itself as it changes.
export function RepoPage({ r, s, tab }: { r: RepoSetting; s: Settings; tab?: string }) {
  const [saving, put] = useAutosave(r.source);
  const open = tabs.find((x) => x.id === tab)?.id || "general";
  return (
    <>
      <Topbar back="/settings/repos" crumbs={[{ to: "/settings", label: t("nav.settings") }, { to: "/settings/repos", label: t("settings.repos") }, r.name]}>
        {open !== "secrets" && <SaveState state={saving} />}
      </Topbar>
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-3xl px-6 py-6 max-md:px-4">
          <FileProblem s={s} />
          <Head r={r} />
          <nav className="mb-5 flex gap-0.5 overflow-x-auto border-b pb-2 [scrollbar-width:none]">
            {tabs.map((x) => (
              <a
                aria-current={open === x.id ? "page" : undefined}
                className="flex h-7 shrink-0 items-center rounded-md px-2.5 text-muted-foreground text-sm outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset aria-[current=page]:bg-accent aria-[current=page]:font-medium aria-[current=page]:text-foreground"
                key={x.id}
                {...link(repoPath(r, s.repos, x.id === "general" ? "" : x.id))}
              >
                {t(x.label)}
              </a>
            ))}
          </nav>
          {open === "general" && <General put={put} r={r} s={s} />}
          {open === "agents" && <Agents put={put} r={r} s={s} />}
          {open === "quality" && <Quality put={put} r={r} s={s} />}
          {open === "secrets" && (
            <Section desc={t("secrets.desc")} title={t("secrets.title")}>
              <RepoSecrets source={r.source} />
            </Section>
          )}
          {open === "deploy" && <Deploy put={put} r={r} />}
          {open !== "secrets" && <p className="wrap-anywhere mt-3 text-muted-foreground text-xs">{t("settings.file", { file: s.file })}</p>}
        </div>
      </div>
    </>
  );
}
