import { Check, Copy, RotateCw } from "lucide-react";
import { useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { useTick } from "../components/TaskRow";
import { t } from "../i18n";

function deviceName(): string {
  const app = new URLSearchParams(location.search).get("app");
  if (app) return app;
  const ua = navigator.userAgent;
  if (/iPhone|iPad/.test(ua)) return /iPad/.test(ua) ? "iPad" : "iPhone";
  if (/Android/.test(ua)) return "Android";
  const os = /Windows/.test(ua) ? "Windows" : /Mac/.test(ua) ? "Mac" : /Linux/.test(ua) ? "Linux" : "";
  const browser = /Edg\//.test(ua) ? "Edge" : /Chrome\//.test(ua) ? "Chrome" : /Firefox\//.test(ua) ? "Firefox" : /Safari\//.test(ua) ? "Safari" : "Browser";
  return [browser, os].filter(Boolean).join(" · ");
}

// Portal is Kamar's mark at large: its broken ring turns slowly while it waits, and closes into a check once paired.
function Portal({ state }: { state: "idle" | "waiting" | "done" }) {
  const c = 2 * Math.PI * 22;
  return (
    <svg className={"portal " + state} width="64" height="64" viewBox="0 0 64 64" aria-hidden="true">
      <g className="spin-group">
        <circle className="ring" cx="32" cy="32" r="22" strokeDasharray={state === "done" ? `${c} 0` : `${c * 0.78} ${c * 0.22}`} transform="rotate(-60 32 32)" />
      </g>
      <circle className="dot" cx="32" cy="32" r="6" />
      <path className="check" d="M22.5 32.5l6.5 6.5 12.5-13" />
    </svg>
  );
}

function left(expires?: string): string {
  if (!expires) return "";
  const s = Math.max(0, Math.floor((new Date(expires).getTime() - Date.now()) / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

// Pair asks kamar for a code, shows it, and waits for the user to approve it at a terminal; then it enters. Behind
// Cloudflare Access, kamar knows the user already and pairs the device at once.
export function Pair({ onPaired }: { onPaired: () => void }) {
  const [pairing, setPairing] = useState<{ id: string; code: string; approve: string; expires: string }>();
  const [error, setError] = useState<string>();
  const [expired, setExpired] = useState(false);
  const [copied, setCopied] = useState(false);
  const [done, setDone] = useState(false);
  useTick(!!pairing && !done);

  async function start() {
    setError(undefined);
    setExpired(false);
    setCopied(false);
    try {
      const p = await api<{ state?: string; id: string; code: string; approve: string; expires: string }>("/pair", { name: deviceName() });
      if (p.state === "paired") {
        setDone(true);
        window.setTimeout(onPaired, 600);
        return;
      }
      setPairing(p);
    } catch (e) {
      setError(e instanceof ApiError ? e.message : t("pair.unreachable"));
    }
  }

  useEffect(() => {
    start();
  }, []);

  useEffect(() => {
    if (!pairing || done) return;
    const timer = window.setInterval(async () => {
      if (new Date(pairing.expires).getTime() < Date.now()) {
        window.clearInterval(timer);
        setExpired(true);
        return;
      }
      try {
        const r = await api<{ state: string }>("/pair/" + pairing.id);
        if (r.state === "paired") {
          window.clearInterval(timer);
          setDone(true);
          window.setTimeout(onPaired, 1100);
        }
      } catch (e) {
        if (e instanceof ApiError && e.status === 410) {
          window.clearInterval(timer);
          setExpired(true);
        }
      }
    }, 1200);
    return () => window.clearInterval(timer);
  }, [pairing, done, onPaired]);

  function copy() {
    if (!pairing) return;
    navigator.clipboard?.writeText(pairing.approve);
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1600);
  }

  const cells = pairing ? pairing.code.replace("-", "").split("") : [];
  return (
    <div className="pair">
      <div className={"pair-box" + (done ? " leaving" : "")} style={done ? { animationDelay: "800ms" } : undefined}>
        <Portal state={done ? "done" : pairing && !expired ? "waiting" : "idle"} />
        <h1>{done ? t("pair.done") : t("pair.title")}</h1>
        <p>{done ? t("pair.doneLead") : t("pair.lead")}</p>
        {pairing && !done && (
          <>
            <div className={"code-cells"} onClick={copy} title={t("pair.copy")} style={expired ? { opacity: 0.35 } : undefined}>
              {cells.map((ch, i) => (
                <span key={pairing.code + i} style={{ display: "contents" }}>
                  {i === 4 && <span className="dash" />}
                  <span className="cell" style={{ animationDelay: `${i * 25}ms` }}>
                    {ch}
                  </span>
                </span>
              ))}
            </div>
            <div className="cmd">
              <span className="prompt">$</span>
              <code>{pairing.approve}</code>
              <button className="btn" onClick={copy}>
                {copied ? <Check size={13} color="var(--green)" /> : <Copy size={13} />} {copied ? t("pair.copied") : t("pair.copy")}
              </button>
            </div>
            <div className="pair-device">{t("pair.device", { name: deviceName() })}</div>
            <div className="pair-status" aria-live="polite">
              {expired ? (
                <>
                  <span className="beacon off" /> {t("pair.expired")}
                  <button className="btn" onClick={start}>
                    <RotateCw size={13} /> {t("pair.newCode")}
                  </button>
                </>
              ) : (
                <>
                  <span className="beacon" /> {t("pair.waiting")} <span className="expires">· {t("pair.expires", { left: left(pairing.expires) })}</span>
                </>
              )}
            </div>
          </>
        )}
        {done && (
          <div className="pair-status">
            <span className="beacon ok" /> {t("pair.entering")}
          </div>
        )}
        {error && (
          <>
            <div className="error" style={{ marginTop: 18 }}>
              {error}
            </div>
            <button className="btn start" style={{ marginTop: 14 }} onClick={start}>
              <RotateCw size={13} /> {t("common.retry")}
            </button>
          </>
        )}
      </div>
    </div>
  );
}
