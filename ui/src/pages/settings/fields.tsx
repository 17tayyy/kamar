import { Switch } from "~/components/work/Form";
import { Kept } from "~/components/work/SetField";
import { act } from "~/data/act";
import { api } from "~/data/api";
import type { Settings } from "~/data/work";
import { textOf } from "~/work/options";
import { lang, Opt, useOptions } from "./Opt";
import { onSettings } from "./save";

export type Body = Partial<Record<keyof Settings, unknown>>;

const plainObject = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

// merged is the settings with a change, as kamar will say they are: it keeps what a block of them does not name.
export function merged(s: Settings, body: Body): Settings {
  const next: Record<string, unknown> = { ...s };
  for (const [key, value] of Object.entries(body)) next[key] = plainObject(value) && plainObject(next[key]) ? { ...(next[key] as object), ...value } : value;
  return next as unknown as Settings;
}

// keep changes kamar's own settings: what changes shows at once, and goes back when kamar does not take it.
export function keep(body: Body): Promise<boolean> {
  return act(() => api("/settings", body), { change: onSettings((s) => merged(s, body)) });
}

function useLabel(k: string): string {
  const o = useOptions()?.find((x) => x.key === k);
  return o ? textOf(o, lang).label : k;
}

export function SwitchOpt({ k, on, set, disabled }: { k: string; on: boolean; set: (on: boolean) => void; disabled?: boolean }) {
  return (
    <Opt k={k}>
      <Switch disabled={disabled} label={useLabel(k)} on={on} onChange={set} />
    </Opt>
  );
}

// NumberOpt is a setting the user types a number for, kept between lo and hi, whole unless whole is false.
export function NumberOpt(p: { k: string; now: number; lo: number; hi: number; step?: number; whole?: boolean; disabled?: boolean; set: (n: number) => void }) {
  return (
    <Opt k={p.k}>
      <Kept
        aria-label={useLabel(p.k)}
        className="w-24 tabular-nums"
        disabled={p.disabled}
        max={p.hi}
        min={p.lo}
        onKeep={(v) => {
          if (!v.trim() || Number.isNaN(Number(v))) return;
          const n = Math.min(Math.max(p.whole === false ? Number(v) : Math.round(Number(v)), p.lo), p.hi);
          if (n !== p.now) p.set(n);
        }}
        step={p.step}
        type="number"
        value={String(p.now)}
      />
    </Opt>
  );
}

// TextOpt is a setting the user writes, kept when ok takes it; a wide one goes below its name, for long values.
export function TextOpt(p: {
  k: string;
  now: string;
  type?: string;
  placeholder?: string;
  mono?: boolean;
  wide?: boolean;
  disabled?: boolean;
  ok?: (v: string) => boolean;
  set: (v: string) => void;
}) {
  return (
    <Opt k={p.k} wide={p.wide}>
      <Kept
        aria-label={useLabel(p.k)}
        className={(p.wide ? "" : p.type === "time" ? "w-auto" : "w-44") + (p.mono ? " font-mono text-xs" : "")}
        disabled={p.disabled}
        ok={(v) => !p.ok || p.ok(v.trim())}
        onKeep={(v) => v.trim() !== p.now && p.set(v.trim())}
        placeholder={p.placeholder}
        type={p.type}
        value={p.now}
      />
    </Opt>
  );
}
