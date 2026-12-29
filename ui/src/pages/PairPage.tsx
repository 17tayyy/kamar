import { CircleCheck, Copy, RotateCw, Smartphone } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";
import { Failure } from "~/components/work/Form";
import { useTick } from "~/lib/useTick";
import { api, ApiError } from "~/data/api";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { query } from "~/router";

interface Pairing {
  state?: string;
  id: string;
  code: string;
  approve: string;
  expires: string;
}

// deviceName is what kamar calls this device: the name the desktop app gives in ?app=, or its browser and system.
export function deviceName(ua = navigator.userAgent): string {
  const app = query("app");
  if (app) return app;
  if (/iPad/.test(ua)) return "iPad";
  if (/iPhone/.test(ua)) return "iPhone";
  if (/Android/.test(ua)) return "Android";
  const os = /Windows/.test(ua) ? "Windows" : /Mac/.test(ua) ? "Mac" : /Linux/.test(ua) ? "Linux" : "";
  const browser = /Edg\//.test(ua) ? "Edge" : /Chrome\//.test(ua) ? "Chrome" : /Firefox\//.test(ua) ? "Firefox" : /Safari\//.test(ua) ? "Safari" : "Browser";
  return [browser, os].filter(Boolean).join(" · ");
}

function left(expires: string): string {
  const s = Math.max(0, Math.floor((Date.parse(expires) - Date.now()) / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

function Command({ text }: { text: string }) {
  return (
    <div className="mt-2 flex items-start gap-1 rounded-lg bg-muted py-1.5 ps-3 pe-1.5">
      <code className="wrap-anywhere min-w-0 flex-1 py-0.5 font-mono text-foreground text-xs leading-5">{text}</code>
      <Button
        aria-label={t("common.copy")}
        onClick={() =>
          navigator.clipboard?.writeText(text).then(
            () => toast(t("common.copied")),
            () => {},
          )
        }
        size="icon-sm"
        title={t("common.copy")}
        variant="ghost-muted"
      >
        <Copy />
      </Button>
    </div>
  );
}

// PairPage asks kamar for a code, shows it, and waits for the user to approve it at a terminal. Where kamar already
// knows the user, as behind a login of their own, it pairs the device at once.
export function PairPage({ onPaired }: { onPaired: () => void }) {
  const [pairing, setPairing] = useState<Pairing>();
  const [expired, setExpired] = useState(false);
  const [done, setDone] = useState(false);
  const [failed, setFailed] = useState<string>();
  useTick(!!pairing && !done && !expired);

  const start = useCallback(async () => {
    setFailed(undefined);
    setExpired(false);
    try {
      const p = await api<Pairing>("/pair", { name: deviceName() });
      if (p.state === "paired") setDone(true);
      else setPairing(p);
    } catch (e) {
      setFailed(e instanceof ApiError ? e.message : t("pair.unreachable"));
    }
  }, []);
  useEffect(() => void start(), [start]);

  useEffect(() => {
    if (!pairing || done || expired) return;
    const timer = window.setInterval(async () => {
      if (Date.parse(pairing.expires) < Date.now()) return setExpired(true);
      try {
        if ((await api<{ state: string }>("/pair/" + pairing.id)).state === "paired") setDone(true);
      } catch (e) {
        // kamar no longer has the code; anything else may pass, and is asked again.
        if (e instanceof ApiError && e.status === 410) setExpired(true);
      }
    }, 1_200);
    return () => window.clearInterval(timer);
  }, [pairing, done, expired]);

  useEffect(() => {
    if (!done) return;
    const timer = window.setTimeout(onPaired, 800);
    return () => window.clearTimeout(timer);
  }, [done, onPaired]);

  const Icon = done ? CircleCheck : Smartphone;
  return (
    <main className="flex h-full flex-col items-center justify-center overflow-y-auto px-4 py-8 text-center text-sm">
      <div className="w-full max-w-md">
        <Icon className={cn("mx-auto size-8", done ? "text-success-foreground" : "text-muted-foreground")} strokeWidth={1.5} />
        <h1 className="mt-4 text-balance font-medium text-xl">{done ? t("pair.done") : t("pair.title")}</h1>
        <p className="mx-auto mt-1.5 max-w-[44ch] text-muted-foreground">{done ? t("pair.doneLead") : t("pair.lead")}</p>
        {pairing && !done && (
          <>
            <p className={cn("my-6 font-medium font-mono text-3xl tracking-[0.2em]", expired && "opacity-40")}>{pairing.code}</p>
            <p className="text-muted-foreground">{t("pair.run")}</p>
            <div className="text-start">
              <Command text={pairing.approve} />
            </div>
            <p className="mt-4 text-muted-foreground text-xs">{t("pair.device", { name: deviceName() })}</p>
            <div aria-live="polite" className="mt-1 text-muted-foreground text-xs tabular-nums">
              {expired ? t("pair.expired") : `${t("pair.waiting")} · ${t("pair.expires", { left: left(pairing.expires) })}`}
            </div>
            {expired && (
              <Button className="mt-4" onClick={start} variant="outline">
                <RotateCw /> {t("pair.newCode")}
              </Button>
            )}
          </>
        )}
        {failed && (
          <div className="mt-6 flex flex-col items-center gap-3">
            <Failure>{failed}</Failure>
            <Button onClick={start} variant="outline">
              <RotateCw /> {t("gate.retry")}
            </Button>
          </div>
        )}
      </div>
    </main>
  );
}
