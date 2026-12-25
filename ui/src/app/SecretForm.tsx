import { useEffect, useRef, useState, type ReactNode } from "react";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { focus, mainButton, plainButton } from "./look";
import { field } from "./WorkParts";

interface SecretFormProps {
  label: string;
  hint?: string;
  // plain is one the user may read as they write it.
  plain?: boolean;
  // before is what is written first, which has the focus.
  before?: ReactNode;
  children?: ReactNode;
  ready?: boolean;
  save: (value: string) => Promise<boolean>;
  close: () => void;
}

// SecretForm is where a key is written. What is written stays in it alone, also when kamar does not take it: nothing keeps
// it on the device.
export function SecretForm({ label, hint, plain, before, children, ready = true, save, close }: SecretFormProps) {
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  // Left while kamar was checking what it had, its answer does not close the one opened since.
  const open = useRef(false);
  useEffect(() => {
    open.current = true;
    return () => void (open.current = false);
  }, []);
  return (
    <form
      className="flex w-full flex-wrap items-center gap-2"
      onKeyDown={(e) => {
        if (e.key !== "Escape") return;
        e.preventDefault();
        e.stopPropagation();
        close();
      }}
      onSubmit={async (e) => {
        e.preventDefault();
        if (busy || !ready || !value.trim()) return;
        setBusy(true);
        const took = await save(value.trim());
        setBusy(false);
        if (took && open.current) close();
      }}
    >
      {before}
      <input
        aria-label={label}
        autoComplete="off"
        autoFocus={!before}
        className={cn(field, "h-8 min-w-48 flex-1 px-2.25 py-0 font-mono text-app-sm phone:h-app-touch")}
        onChange={(e) => setValue(e.target.value)}
        placeholder={hint}
        spellCheck={false}
        type={plain ? "text" : "password"}
        value={value}
      />
      <button className={cn(mainButton, focus)} data-save="" disabled={busy || !ready || !value.trim()} type="submit">
        {busy ? t("settings.keyChecking") : t("settings.save")}
      </button>
      <button className={cn(plainButton, focus)} onClick={close} type="button">
        {t("common.cancel")}
      </button>
      {children}
    </form>
  );
}
