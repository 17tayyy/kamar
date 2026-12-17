import { KeyRound, Lock } from "lucide-react";
import { useState } from "react";
import { api, changed } from "~/data/api";
import { whyText } from "~/work/format";
import { HiddenSecret } from "~/components/work/HiddenSecret";
import { t } from "~/i18n";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";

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
    <div className="flex flex-col gap-2 w-full">
      <div className="flex items-start gap-[9px] text-sm">
        <KeyRound size={15} className="flex-none mt-0.5 text-warning-foreground" />
        <div>
          <div>
            {t("secret.asks")} <code>{name}</code>
          </div>
          {why && <div className="text-muted-foreground">{whyText(why)}</div>}
        </div>
      </div>
      <div className="flex gap-1.5 max-[640px]:flex-wrap">
        <input
          className="h-8 w-full min-w-0 rounded-lg border border-input bg-popover px-2.5 outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32 font-mono text-[0.92em]"
          type="password"
          autoComplete="off"
          spellCheck={false}
          value={value}
          placeholder={t("secret.placeholder")}
          onChange={(e) => setValue(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && save()}
        />
        <Button disabled={busy || !value.trim()} onClick={save}>
          <Lock size={13} /> {t("secret.save")}
        </Button>
      </div>
      <HiddenSecret name={name} />
      <div className="text-muted-foreground text-xs leading-[1.45]">{t("secret.note")}</div>
    </div>
  );
}
