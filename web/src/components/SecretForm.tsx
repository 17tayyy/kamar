import { KeyRound, Lock } from "lucide-react";
import { useState } from "react";
import { api, changed } from "../api";
import { whyText } from "../format";
import { HiddenSecret } from "./HiddenSecret";
import { t } from "../i18n";
import { toast } from "./Toast";

// SecretForm is where the user gives an agent the secret it asked for: the value goes to kamar's vault, sealed, and
// reaches the agent in its environment, never in what it reads; kamar hides it in every log.
export function SecretForm({ name, why, path, onDone }: { name: string; why?: string; path: string; onDone?: () => void }) {
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  async function save() {
    if (!value.trim() || busy) return;
    setBusy(true);
    try {
      await api(path, { name, value });
      setValue("");
      changed();
      toast(t("secret.saved", { name }));
      onDone?.();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="secret-form">
      <div className="secret-ask">
        <KeyRound size={15} className="secret-icon" />
        <div>
          <div>
            {t("secret.asks")} <code>{name}</code>
          </div>
          {why && <div className="faint">{whyText(why)}</div>}
        </div>
      </div>
      <div className="secret-row">
        <input
          className="input mono"
          type="password"
          autoComplete="off"
          spellCheck={false}
          value={value}
          placeholder={t("secret.placeholder")}
          onChange={(e) => setValue(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && save()}
        />
        <button className="btn primary" disabled={busy || !value.trim()} onClick={save}>
          <Lock size={13} /> {t("secret.save")}
        </button>
      </div>
      <HiddenSecret name={name} />
      <div className="faint secret-note">{t("secret.note")}</div>
    </div>
  );
}
