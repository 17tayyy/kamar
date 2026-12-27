import { useEffect, useRef, useState, type FocusEvent, type KeyboardEvent } from "react";
import { modelName, models } from "~/components/chat/ModelPicker";
import { Select, type SelectOption } from "~/components/work/Select";
import type { SettingNow } from "~/data/settingsWindow";
import { t, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import { dayName } from "~/work/schedules";
import { Switch } from "./AutoBits";
import { choices, focus } from "./look";
import { refuse, saveSetting } from "./settingsSave";
import { wordsOf } from "./settingsRows";
import { field } from "./WorkParts";

interface WrittenProps {
  label: string;
  value: string;
  // save gets what was written, and what the field said when the user began.
  save: (text: string, had: string) => void;
  // done runs as the field is left, with something written in it or not.
  done?: () => void;
  // lines makes it a text of several lines, as tall as so many, or as six.
  lines?: boolean | number;
  type?: "text" | "time";
  mode?: "numeric" | "decimal";
  placeholder?: string;
  list?: string;
  className?: string;
}

// Written is a text that is kept as its field is left, and as the window closes with it half written. Escape leaves it as it
// was. What comes from kamar meanwhile does not take the place of what is being written.
export function Written({ label, value, save, done, lines, type = "text", mode, placeholder, list, className }: WrittenProps) {
  const [typed, setTyped] = useState<string>();
  // had is what the field said when the user began to write.
  const now = useRef({ typed: undefined as string | undefined, had: value, save });
  now.current.save = save;
  const write = (text?: string) => {
    if (now.current.typed === undefined) now.current.had = value;
    now.current.typed = text;
    setTyped(text);
  };
  const keep = () => {
    const { typed, had, save } = now.current;
    now.current.typed = undefined;
    if (typed !== undefined && typed !== had) save(typed, had);
  };
  useEffect(() => keep, []);
  const box = useRef<HTMLInputElement & HTMLTextAreaElement>(null);
  useEffect(() => {
    if (done) box.current?.focus();
  }, []);
  const props = {
    "aria-label": label,
    autoComplete: "off",
    className: cn(field, "h-8 px-2.25 py-0 phone:h-app-touch", className),
    "data-passing": "",
    onBlur: (e: FocusEvent<HTMLElement>) => {
      const wrote = now.current.typed !== undefined;
      keep();
      setTyped(undefined);
      // Going to another window to copy the name leaves the field as it is.
      if (wrote || document.activeElement !== e.currentTarget) done?.();
    },
    onChange: (e: { target: { value: string } }) => write(e.target.value),
    onKeyDown: (e: KeyboardEvent<HTMLElement>) => {
      if (e.nativeEvent.isComposing) return;
      if (e.key === "Enter" && !lines) {
        // What is asked as it is left takes the focus, and the same Enter would answer it.
        e.preventDefault();
        e.currentTarget.blur();
      }
      if (e.key !== "Escape") return;
      // Only the field is left: the window stays for the next one.
      e.preventDefault();
      e.stopPropagation();
      now.current.typed = undefined;
      setTyped(undefined);
      e.currentTarget.blur();
      done?.();
    },
    placeholder,
    spellCheck: false,
    value: typed ?? value,
  };
  return lines ? <textarea {...props} ref={box} rows={lines === true ? 6 : lines} /> : <input {...props} inputMode={mode} list={list} ref={box} type={type} />;
}

export const picks =
  "max-w-80 phone:max-w-full h-8 rounded-app-row border-app-line bg-app-card px-2.25 text-app shadow-none before:hidden hover:bg-app-hov phone:h-app-touch phone:text-sm";

const named = (key: string, value: string) => (t(key as Key) === key ? value : t(key as Key));

// choiceName is how one of the values of a setting is said.
export function choiceName(key: string, value: string): string {
  if (key === "pull_decisions.mode") return named("pd.mode." + value, value);
  if (key === "notify.release.day") return value === "off" ? t("notify.releaseNever") : dayName(value, "long");
  if (key === "pull_decisions.kinds") return named("pd.kind." + value, value);
  if (/^agents\..+\.effort$/.test(key)) return named("effort." + value, value);
  return key === "chat.permission" ? named("chat.mode." + value, value) : value;
}

// valueName is how the list of a setting says one of its values.
export const valueName = (s: SettingNow, value: string) => (isModel(s) && value ? modelName(value) : choiceName(s.key, value));

const isModel = (s: SettingNow) => s.form === "model" || s.key === "strange.model";
const other = " other";

function Model({ s, label }: { s: SettingNow; label: string }) {
  const [writing, setWriting] = useState(false);
  // toWrite keeps the list from taking the focus back as it closes, when it leaves its place to a field.
  const toWrite = useRef(false);
  const value = String(s.value ?? "");
  if (writing)
    return (
      <Written
        className="w-52 font-mono"
        done={() => {
          toWrite.current = false;
          setWriting(false);
        }}
        label={label}
        placeholder={t("set.model")}
        save={(text) => void (text.trim() !== value && saveSetting(s, text.trim()))}
        value={value}
      />
    );
  const usual = [...new Set([String(s.default ?? ""), ...models, value])];
  const options: SelectOption[] = usual.map((m) => ({ value: m, label: m ? modelName(m) : t("opt.none") }));
  return (
    <Select
      align="right"
      className={picks}
      popup={choices}
      label={label}
      finalFocus={() => !toWrite.current}
      onChange={(m) => {
        toWrite.current = m === other;
        if (toWrite.current) setWriting(true);
        else if (m !== value) void saveSetting(s, m);
      }}
      options={[...options, { value: other, label: t("set.other") }]}
      value={value}
    />
  );
}

function Kinds({ s, label }: { s: SettingNow; label: string }) {
  const now = (s.value as string[] | null) ?? [];
  return (
    <div aria-label={label} className="flex flex-wrap gap-1" role="group">
      {s.options!.map((o) => (
        <button
          aria-pressed={now.includes(o)}
          className={cn(
            "h-7.5 cursor-pointer rounded-app-row border border-app-line px-2.5 font-medium text-app-mut text-app-sm hover:text-app-fg aria-pressed:border-app-primary aria-pressed:bg-app-primary aria-pressed:text-app-primary-fg phone:h-app-touch phone:px-3.5",
            focus,
          )}
          key={o}
          onClick={() => void saveSetting(s, now.includes(o) ? now.filter((x) => x !== o) : s.options!.filter((x) => x === o || now.includes(x)))}
          type="button"
        >
          {choiceName(s.key, o)}
        </button>
      ))}
    </div>
  );
}

function NumberField({ s, label }: { s: SettingNow; label: string }) {
  const { unit } = wordsOf(s);
  const shown = s.percent ? Math.round(Number(s.value) * 100) : Number(s.value ?? 0);
  const save = (text: string) => {
    const n = Number(text.trim().replace(",", "."));
    if (!text.trim() || !Number.isFinite(n)) return refuse(s, t(s.whole || s.percent ? "set.no.type.whole" : "set.no.type.number"));
    if (n !== shown) void saveSetting(s, s.percent ? n / 100 : n);
  };
  return (
    <span className="flex items-center gap-2">
      <Written className="w-19 text-end tabular-nums" label={label} mode={s.whole ? "numeric" : "decimal"} save={save} value={String(shown)} />
      {unit && <span className="text-app-mut">{unit}</span>}
    </span>
  );
}

// hints are what a field says while it is empty.
const hints: Record<string, (s: SettingNow) => string | undefined> = {
  "notify.contact": (s) => wordsOf(s).default,
  "github.label": () => "kamar",
  "linear.label": () => "kamar",
};

// isLong says a text needs the width of the row, as an address does.
const isLong = (s: SettingNow) => ["contact", "https", "site"].includes(s.form ?? "") || s.key === "notify.desktop.command";

const zones = () => (Intl as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.("timeZone") || [];

function TextField({ s, label }: { s: SettingNow; label: string }) {
  const value = String(s.value ?? "");
  const save = (text: string) => void (text.trim() !== value && saveSetting(s, text.trim()));
  if (s.type === "time") return <Written className="w-auto min-w-24 tabular-nums" label={label} save={save} type="time" value={value.padStart(5, "0")} />;
  if (s.type === "duration")
    return <Written className="w-24 text-end tabular-nums" label={label} placeholder={String(s.default || wordsOf(s).default || "")} save={save} value={value} />;
  if (s.form !== "zone") return <Written className={isLong(s) ? "w-full" : "w-52"} label={label} placeholder={hints[s.key]?.(s)} save={save} value={value} />;
  return (
    <>
      <Written className="w-52" label={label} list="set-zones" placeholder={Intl.DateTimeFormat().resolvedOptions().timeZone} save={save} value={value} />
      <datalist id="set-zones">
        {zones().map((z) => (
          <option key={z} value={z} />
        ))}
      </datalist>
    </>
  );
}

// isWide says a setting takes the whole width, under its name.
export const isWide = (s?: SettingNow) => !!s && ((s.type === "list" && !s.options) || (s.type === "text" && isLong(s)));

// Control is what changes a setting, by what its value is.
export function Control({ s }: { s: SettingNow }) {
  const { label } = wordsOf(s);
  if (s.type === "yes_no") return <Switch label={label} on={s.value === true} set={(on) => void saveSetting(s, on)} />;
  if (s.type === "number") return <NumberField label={label} s={s} />;
  if (isModel(s)) return <Model label={label} s={s} />;
  if (s.type === "one_of") {
    const options = (s.options ?? []).map((o) => ({ value: o, label: choiceName(s.key, o) }));
    return (
      <Select
        align="right"
        className={picks}
        popup={choices}
        label={label}
        onChange={(v) => v !== s.value && void saveSetting(s, v)}
        options={options}
        value={String(s.value ?? "")}
      />
    );
  }
  if (s.type !== "list") return <TextField label={label} s={s} />;
  if (s.options) return <Kinds label={label} s={s} />;
  const lines = (text: string) =>
    text
      .split("\n")
      .map((l) => l.trim())
      .filter(Boolean);
  return (
    <Written
      className="h-auto py-2 font-mono text-app-sm phone:h-auto"
      label={label}
      lines
      save={(text) => void saveSetting(s, lines(text))}
      value={((s.value as string[] | null) ?? []).join("\n")}
    />
  );
}
