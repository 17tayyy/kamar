import { ExternalLink, MessageCircle } from "lucide-react";
import { useState } from "react";
import { api, changed, type ChatAccount as Account } from "../api";
import { t } from "../i18n";
import { toast } from "./Toast";

// ChatAccount is the Claude account the conversations of a computer, or of kamar's server when it has no name, run
// with: whose it is, a button that signs in to it step by step, and, for a computer, the folder it is kept in.
export function ChatAccount({ name, who, a, online = true }: { name: string; who: string; a: Account; online?: boolean }) {
  const [busy, setBusy] = useState(false);
  const [code, setCode] = useState("");
  const [folder, setFolder] = useState<string>();
  const login = a.login;
  const ready = a.takes && online;

  async function run(call: () => Promise<unknown>) {
    setBusy(true);
    try {
      await call();
      changed();
      return true;
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
      return false;
    } finally {
      setBusy(false);
    }
  }
  const sign = (what: "start" | "code" | "cancel") => run(() => api("/machines/chats/login", { name, do: what, code: what === "code" ? code.trim() : undefined }));
  async function keep(next: string | null) {
    if (await run(() => api("/machines/chats", { name, folder: next }))) {
      setFolder(undefined);
      toast(t("settings.saved"));
    }
  }
  async function give() {
    if (await sign("code")) setCode("");
  }

  const now = !a.folder ? t("acct.same") : a.signed_in ? t("acct.as", { who: a.email || t("acct.someone") }) : a.problem ? t("acct.broken") : t("acct.nobody");
  return (
    <span className="chat-account" data-chat-account={name || "server"}>
      <span className="chat-account-line">
        <MessageCircle size={14} className="faint" />
        <span className="chat-account-now">
          {now}
          {a.folder && <span className="faint mono">{a.folder}</span>}
        </span>
        {!login && folder === undefined && (
          <>
            {name && a.takes && (
              <button className="btn quiet" disabled={busy} onClick={() => setFolder(a.named ?? a.folder ?? "")}>
                {t("acct.folder")}
              </button>
            )}
            <button
              className="btn"
              disabled={busy || !ready}
              title={!online ? t("acct.off", { who }) : !a.takes ? t("acct.old", { who }) : undefined}
              onClick={() => sign("start")}
            >
              {a.signed_in && a.folder ? t("acct.change") : t("acct.connect")}
            </button>
          </>
        )}
      </span>
      {a.problem && <span className="sub wrap">{a.problem}</span>}
      {folder !== undefined && (
        <span className="machine-form">
          <label className="machine-field">
            <span className="faint">{t("acct.folderLabel")}</span>
            <input
              className="input mono"
              value={folder}
              placeholder={t("acct.folderNone")}
              onChange={(e) => setFolder(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && keep(folder.trim())}
            />
          </label>
          <button className="btn primary" disabled={busy} onClick={() => keep(folder.trim())}>
            {t("mem.save")}
          </button>
          <button className="btn" onClick={() => setFolder(undefined)}>
            {t("mem.cancel")}
          </button>
          {a.named !== undefined && (
            <button className="btn" disabled={busy} onClick={() => keep(null)}>
              {t("mem.forget")}
            </button>
          )}
          <span className="sub wrap">{t("acct.folderNote")}</span>
        </span>
      )}
      {login && (
        <span className="mem-problem" role="status">
          <span className="lines">
            <b>{t(`acct.${login.stage}`, { who })}</b>
            {login.stage === "code" && login.url?.startsWith("https://") && (
              <>
                <span>{t("acct.codeHow")}</span>
                <span className="chat-account-steps">
                  <a className="btn primary" href={login.url} target="_blank" rel="noreferrer">
                    {t("acct.open")} <ExternalLink size={13} />
                  </a>
                  <input
                    className="input mono"
                    aria-label={t("acct.paste")}
                    placeholder={t("acct.paste")}
                    autoComplete="off"
                    value={code}
                    onChange={(e) => setCode(e.target.value)}
                    onKeyDown={(e) => e.key === "Enter" && code.trim() && give()}
                  />
                  <button className="btn" disabled={busy || !code.trim()} onClick={give}>
                    {t("acct.finish")}
                  </button>
                </span>
              </>
            )}
            {login.stage === "failed" && login.error && <span className="faint">{login.error}</span>}
            <span className="chat-account-steps">
              {login.stage === "failed" && (
                <button className="btn" disabled={busy || !ready} onClick={() => sign("start")}>
                  {t("acct.again")}
                </button>
              )}
              <button className="btn quiet" disabled={busy} onClick={() => sign("cancel")}>
                {login.stage === "failed" ? t("acct.close") : t("mem.cancel")}
              </button>
            </span>
          </span>
        </span>
      )}
    </span>
  );
}
