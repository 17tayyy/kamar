import { Select } from "~/components/work/Select";
import { MachinePicker, useHome } from "~/components/work/MachinePicker";
import { Box, GitBranch, GitPullRequest, ListOrdered, X, Zap } from "lucide-react";
import { useEffect, useRef, useState, useSyncExternalStore, type MouseEvent } from "react";
import { type Overlap, sayOverlaps } from "~/data/act";
import { api, useData } from "~/data/api";
import type { Machine, TaskLine } from "~/data/work";
import { t } from "~/i18n";
import { link, navigate } from "~/router";
import { Keys } from "~/components/work/Keys";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";
import { useEscape } from "~/lib/escape";
import { cn } from "~/lib/utils";

let shown = false;
const watchers = new Set<() => void>();
const show = (to: boolean) => {
  shown = to;
  watchers.forEach((w) => w());
};

export const openNewTask = () => show(true);

// NewTask is the dialog openNewTask opens, mounted once in the app.
export function NewTask({ repos }: { repos: string[] }) {
  const open = useSyncExternalStore(
    (w) => {
      watchers.add(w);
      return () => watchers.delete(w);
    },
    () => shown,
  );
  return open ? <Dialog onClose={() => show(false)} repos={repos} /> : null;
}

// Dialog queues a task by hand, as the user: no proposal, since the user is the one asking.
function Dialog({ repos, onClose }: { repos: string[]; onClose: () => void }) {
  const [repo, setRepo] = useState(repos[0] || "");
  const [text, setText] = useState("");
  const [pr, setPR] = useState(true);
  const [base, setBase] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: me } = useData<{ github?: boolean }>("/me");
  // Without GitHub there is nowhere to open a pull request: the change stays in its branch.
  const noGitHub = me?.github === false;
  const toGitHub: { href: string; onClick?: (e: MouseEvent) => void } = link("/settings/github");
  const wantsPR = pr && !noGitHub;
  const [where, setWhere] = useState<string>();
  const [auto, setAuto] = useState(false);
  const [after, setAfter] = useState("");
  const { data: others } = useData<TaskLine[]>("/tasks?limit=100");
  const before = (others || []).filter((x) => !["cancelled", "failed", "not_done"].includes(x.state));
  const home = useHome(repo);
  const machine = where ?? home;
  const area = useRef<HTMLTextAreaElement>(null);
  useEffect(() => area.current?.focus(), []);

  async function queue(start: boolean) {
    // Until /me says whether kamar reaches GitHub, the task cannot say whether it wants a pull request.
    if (!text.trim() || !repo || busy || !me) return;
    setBusy(true);
    setError(undefined);
    try {
      const added = await api<{ id: string; state: string; overlaps?: Overlap[] }>("/tasks", {
        repo,
        task: text,
        pr: wantsPR,
        start,
        machine: machine || "server",
        start_mode: auto ? "auto" : "manual",
        ...(after ? { after: [after] } : {}),
        ...(base ? { base } : {}),
      });
      toast(start ? t("toast.taskQueued") : t("toast.taskBacklog"), { sub: text.split("\n")[0] });
      sayOverlaps(added);
      onClose();
      navigate("/tasks/" + added.id);
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }

  useEscape(onClose);

  return (
    <div
      className="dialog-backdrop fixed inset-0 z-[110] flex items-start justify-center overflow-y-auto px-4 pt-[12vh] pb-4"
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <div className="dialog-glass flex w-full max-w-xl flex-col rounded-xl border text-sm" role="dialog" aria-label={t("task.new")}>
        <div className="flex items-center gap-2 px-4 pt-3.5 pb-1 text-sm">
          <span>Kamar</span>
          <span className="text-muted-foreground">›</span>
          <span className="font-medium">{t("task.new")}</span>
          <Button variant="ghost-muted" size="icon-sm" className="ms-auto" onClick={onClose} aria-label={t("common.close")}>
            <X size={15} />
          </Button>
        </div>
        {repos.length === 0 ? (
          <div className="flex flex-col gap-3 px-4 py-2 text-muted-foreground">{t("task.noRepos")}</div>
        ) : (
          <>
            <div className="flex flex-col gap-3 px-4 py-2">
              <textarea
                ref={area}
                className="w-full min-h-18 resize-y rounded-lg border border-input bg-popover px-3 py-2 text-sm leading-normal outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
                placeholder={t("task.whatHint")}
                value={text}
                onChange={(e) => setText(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) queue(e.shiftKey);
                }}
              />
            </div>
            <div className="flex flex-wrap gap-1.5 px-4 pt-0 pb-3">
              <Select
                className="disabled:cursor-default disabled:opacity-60 inline-flex items-center gap-1.5 h-6.5 px-[9px] py-0 border-0 rounded-md bg-accent/60 text-muted-foreground text-xs font-medium hover:bg-accent hover:text-foreground hover:[transition-duration:0s] [&_input]:border-0 [&_input]:bg-transparent [&_input]:text-foreground [&_input]:text-xs [&_input]:w-37.5 max-md:min-w-0"
                icon={<Box size={13} />}
                value={repo}
                onChange={setRepo}
                label={t("prop.repo")}
                options={repos.map((r) => ({ value: r, label: r }))}
              />
              <label className="disabled:cursor-default disabled:opacity-60 inline-flex items-center gap-1.5 h-6.5 px-[9px] py-0 border-0 rounded-md bg-accent/60 text-muted-foreground text-xs font-medium hover:bg-accent hover:text-foreground hover:[transition-duration:0s] [&_input]:border-0 [&_input]:bg-transparent [&_input]:text-foreground [&_input]:text-xs [&_input]:w-37.5 max-md:min-w-0">
                <GitBranch size={13} />
                <input placeholder={t("task.baseHint")} value={base} onChange={(e) => setBase(e.target.value)} />
              </label>
              {machines && machines.length > 0 && <MachinePicker value={machine} onChange={setWhere} repo={repo} />}
              <button
                className={cn(
                  "disabled:cursor-default disabled:opacity-60 inline-flex items-center gap-1.5 h-6.5 px-[9px] py-0 border-0 rounded-md bg-accent/60 text-muted-foreground text-xs font-medium hover:bg-accent hover:text-foreground hover:[transition-duration:0s] [&_input]:border-0 [&_input]:bg-transparent [&_input]:text-foreground [&_input]:text-xs [&_input]:w-37.5 max-md:min-w-0",
                  wantsPR && "text-foreground",
                )}
                disabled={noGitHub}
                onClick={() => setPR(!pr)}
                title={noGitHub ? t("task.prNeedsGitHub") : undefined}
              >
                <GitPullRequest size={13} color={wantsPR ? "var(--success-foreground)" : undefined} />
                {wantsPR ? t("task.wantsPR") : t("task.noPR")}
              </button>
              <button
                className={cn(
                  "disabled:cursor-default disabled:opacity-60 inline-flex items-center gap-1.5 h-6.5 px-[9px] py-0 border-0 rounded-md bg-accent/60 text-muted-foreground text-xs font-medium hover:bg-accent hover:text-foreground hover:[transition-duration:0s] [&_input]:border-0 [&_input]:bg-transparent [&_input]:text-foreground [&_input]:text-xs [&_input]:w-37.5 max-md:min-w-0",
                  auto && "text-foreground",
                )}
                onClick={() => setAuto(!auto)}
                title={t("start.autoHint")}
              >
                <Zap size={13} color={auto ? "var(--success-foreground)" : undefined} />
                {auto ? t("start.auto") : t("start.manual")}
              </button>
              {before.length > 0 && (
                <Select
                  className={cn(
                    "disabled:cursor-default disabled:opacity-60 inline-flex items-center gap-1.5 h-6.5 px-[9px] py-0 border-0 rounded-md bg-accent/60 text-muted-foreground text-xs font-medium hover:bg-accent hover:text-foreground hover:[transition-duration:0s] [&_input]:border-0 [&_input]:bg-transparent [&_input]:text-foreground [&_input]:text-xs [&_input]:w-37.5 max-md:min-w-0",
                    after && "text-foreground",
                  )}
                  icon={<ListOrdered size={13} />}
                  value={after}
                  onChange={setAfter}
                  label={t("start.after")}
                  options={[{ value: "", label: t("start.afterNoneShort") }, ...before.map((x) => ({ value: x.id, label: t("start.afterChip", { ids: x.id }) + " · " + x.task }))]}
                />
              )}
            </div>
            {noGitHub && (
              <div className="px-4 pt-0 pb-3 text-muted-foreground text-xs [&_a]:text-muted-foreground [&_a]:underline">
                {t("task.prNeedsGitHub")}{" "}
                <a
                  {...toGitHub}
                  onClick={(e) => {
                    toGitHub.onClick?.(e);
                    onClose();
                  }}
                >
                  {t("task.connectGitHub")}
                </a>
              </div>
            )}
            {error && (
              <div style={{ padding: "0 16px 12px" }}>
                <div className="rounded-lg border border-destructive/24 bg-destructive/6 px-3 py-2 text-destructive-foreground text-sm wrap-anywhere">{error}</div>
              </div>
            )}
          </>
        )}
        <div className="flex flex-wrap items-center gap-2 border-t px-4 py-3">
          <span className="flex items-center gap-1.5 text-muted-foreground text-xs">
            <Keys k={["Mod", "↵"]} /> {t("task.create")}
          </span>
          <div className="ms-auto flex items-center gap-2">
            <Button variant="ghost-muted" onClick={onClose}>
              {t("common.cancel")}
            </Button>
            <Button variant="outline" disabled={busy || !me || !text.trim() || !repo} onClick={() => queue(true)} title={t("task.createStartHint")}>
              {t("task.createStart")}
            </Button>
            <Button disabled={busy || !me || !text.trim() || !repo} onClick={() => queue(false)}>
              {t("task.create")}
            </Button>
          </div>
        </div>
      </div>
    </div>
  );
}
