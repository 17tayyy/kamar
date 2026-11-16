import { Box, Cloud, GitBranch, GitPullRequest, Monitor, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, useData, type Machine } from "../api";
import { t } from "../i18n";
import { navigate } from "../router";
import { Keys } from "./Keys";
import { toast } from "./Toast";

// NewTask queues a task by hand, as the user: no proposal, since the user is the one asking.
export function NewTask({ repos, onClose }: { repos: string[]; onClose: () => void }) {
  const [repo, setRepo] = useState(repos[0] || "");
  const [text, setText] = useState("");
  const [pr, setPR] = useState(true);
  const [base, setBase] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: me } = useData<{ machine?: string }>("/me");
  const [where, setWhere] = useState<string>();
  const machine = where ?? me?.machine ?? "";
  const area = useRef<HTMLTextAreaElement>(null);
  useEffect(() => area.current?.focus(), []);

  async function queue(start: boolean) {
    if (!text.trim() || !repo || busy) return;
    setBusy(true);
    setError(undefined);
    try {
      const added = await api<{ id: string }>("/tasks", { repo, task: text, pr, start, machine: machine || "server", ...(base ? { base } : {}) });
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
              <label className="pill on">
                <Box size={13} />
                <select value={repo} onChange={(e) => setRepo(e.target.value)}>
                  {repos.map((r) => (
                    <option key={r}>{r}</option>
                  ))}
                </select>
              </label>
              <label className="pill">
                <GitBranch size={13} />
                <input placeholder={t("task.baseHint")} value={base} onChange={(e) => setBase(e.target.value)} />
              </label>
              {machines && machines.length > 0 && (
                <label className="pill" title={t("where.title")}>
                  {machine ? <Monitor size={13} /> : <Cloud size={13} />}
                  <select value={machine} onChange={(e) => setWhere(e.target.value)}>
                    <option value="">{t("where.server")}</option>
                    {machines.map((m) => (
                      <option key={m.name} value={m.name}>
                        {m.online ? m.name : t("where.off", { name: m.name })}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              <button className={"pill" + (pr ? " on" : "")} onClick={() => setPR(!pr)}>
                <GitPullRequest size={13} color={pr ? "var(--green)" : undefined} />
                {pr ? t("task.wantsPR") : t("task.noPR")}
              </button>
            </div>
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
            <button className="btn" disabled={busy || !text.trim() || !repo} onClick={() => queue(true)} title={t("task.createStartHint")}>
              {t("task.createStart")}
            </button>
            <button className="btn primary" disabled={busy || !text.trim() || !repo} onClick={() => queue(false)}>
              {t("task.create")}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
