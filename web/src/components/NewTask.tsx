import { Select } from "./Select";
import { MachinePicker, useHome } from "./MachinePicker";
import { Box, GitBranch, GitPullRequest, ListOrdered, X, Zap } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, useData, type Machine, type TaskLine } from "../api";
import { t } from "../i18n";
import { navigate } from "../router";
import { Keys } from "./Keys";
import { toast } from "./Toast";

// NewTask queues a task by hand, as the user: no proposal, since the user is the one asking.
export function NewTask({ repos, onClose, initial = "" }: { repos: string[]; onClose: () => void; initial?: string }) {
  const [repo, setRepo] = useState(repos[0] || "");
  const [text, setText] = useState(initial);
  const [pr, setPR] = useState(true);
  const [base, setBase] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: me } = useData<{ machine?: string; github?: boolean }>("/me");
  // Without GitHub there is nowhere to open a pull request: the change stays in its branch.
  const noGitHub = me?.github === false;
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
      const added = await api<{ id: string }>("/tasks", {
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
      onClose();
      navigate("/tasks/" + added.id);
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }

  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()} onKeyDown={(e) => e.key === "Escape" && onClose()}>
      <div className="dialog" role="dialog" aria-label={t("task.new")}>
        <div className="dialog-head">
          <span>Kamar</span>
          <span className="faint">›</span>
          <span style={{ color: "var(--text)" }}>{t("task.new")}</span>
          <button className="icon-btn close" onClick={onClose} aria-label={t("common.close")}>
            <X size={15} />
          </button>
        </div>
        {repos.length === 0 ? (
          <div className="dialog-body muted">{t("task.noRepos")}</div>
        ) : (
          <>
            <div className="dialog-body">
              <textarea
                ref={area}
                className="big"
                placeholder={t("task.whatHint")}
                value={text}
                onChange={(e) => setText(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) queue(e.shiftKey);
                }}
              />
            </div>
            <div className="dialog-props">
              <Select className="pill on" icon={<Box size={13} />} value={repo} onChange={setRepo} label={t("prop.repo")} options={repos.map((r) => ({ value: r, label: r }))} />
              <label className="pill">
                <GitBranch size={13} />
                <input placeholder={t("task.baseHint")} value={base} onChange={(e) => setBase(e.target.value)} />
              </label>
              {machines && machines.length > 0 && <MachinePicker value={machine} onChange={setWhere} repo={repo} />}
              <button className={"pill" + (wantsPR ? " on" : "")} disabled={noGitHub} onClick={() => setPR(!pr)} title={noGitHub ? t("task.prNeedsGitHub") : undefined}>
                <GitPullRequest size={13} color={wantsPR ? "var(--green)" : undefined} />
                {wantsPR ? t("task.wantsPR") : t("task.noPR")}
              </button>
              <button className={"pill" + (auto ? " on" : "")} onClick={() => setAuto(!auto)} title={t("start.autoHint")}>
                <Zap size={13} color={auto ? "var(--green)" : undefined} />
                {auto ? t("start.auto") : t("start.manual")}
              </button>
              {before.length > 0 && (
                <Select
                  className={"pill" + (after ? " on" : "")}
                  icon={<ListOrdered size={13} />}
                  value={after}
                  onChange={setAfter}
                  label={t("start.after")}
                  options={[{ value: "", label: t("start.afterNoneShort") }, ...before.map((x) => ({ value: x.id, label: t("start.afterChip", { ids: x.id }) + " · " + x.task }))]}
                />
              )}
            </div>
            {noGitHub && (
              <div className="new-task-note">
                {t("task.prNeedsGitHub")}{" "}
                <a href="/settings/github" onClick={onClose}>
                  {t("task.connectGitHub")}
                </a>
              </div>
            )}
            {error && (
              <div style={{ padding: "0 16px 12px" }}>
                <div className="error">{error}</div>
              </div>
            )}
          </>
        )}
        <div className="dialog-foot">
          <span className="hint">
            <Keys k={["Mod", "↵"]} /> {t("task.create")}
          </span>
          <div className="right">
            <button className="btn quiet" onClick={onClose}>
              {t("common.cancel")}
            </button>
            <button className="btn" disabled={busy || !me || !text.trim() || !repo} onClick={() => queue(true)} title={t("task.createStartHint")}>
              {t("task.createStart")}
            </button>
            <button className="btn primary" disabled={busy || !me || !text.trim() || !repo} onClick={() => queue(false)}>
              {t("task.create")}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
