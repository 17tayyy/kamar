import { Check, Copy } from "lucide-react";
import { useEffect, useState } from "react";
import { api, ApiError } from "../api";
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

// Pair asks kamar for a code and waits for the user to approve it at a terminal.
export function Pair({ onPaired }: { onPaired: () => void }) {
  const [pairing, setPairing] = useState<{ id: string; code: string; approve: string }>();
  const [error, setError] = useState<string>();
  const [copied, setCopied] = useState(false);

  async function start() {
    setError(undefined);
    try {
      setPairing(await api("/pair", { name: deviceName() }));
    } catch (e) {
      setError(e instanceof ApiError ? e.message : t("pair.unreachable"));
    }
  }

  useEffect(() => {
    if (!pairing) return;
    const timer = window.setInterval(async () => {
      try {
        const r = await api<{ state: string }>("/pair/" + pairing.id);
        if (r.state === "paired") {
          window.clearInterval(timer);
          onPaired();
        }
      } catch (e) {
        if (e instanceof ApiError && e.status === 410) {
          window.clearInterval(timer);
          setPairing(undefined);
          setError(t("pair.expired"));
        }
      }
    }, 1500);
    return () => window.clearInterval(timer);
  }, [pairing, onPaired]);

  return (
    <div className="pair">
      <div className="pair-box">
        <img src="/icon.svg" alt="" />
        <h1>{t("pair.title")}</h1>
        <p>{t("pair.lead")}</p>
        {pairing ? (
          <>
            <div className="pair-code">{pairing.code}</div>
            <p style={{ marginBottom: 10, fontSize: 12.5 }}>{t("pair.run")}</p>
            <div className="pair-cmd">
              <code>{pairing.approve}</code>
              <button
                className="btn"
                onClick={() => {
                  navigator.clipboard?.writeText(pairing.approve);
                  setCopied(true);
                }}
              >
                {copied ? <Check size={13} /> : <Copy size={13} />} {copied ? t("pair.copied") : t("pair.copy")}
              </button>
            </div>
            <div className="pair-wait">
              <span className="pulse" style={{ width: 6, height: 6, borderRadius: 3, background: "var(--accent)" }} /> {t("pair.waiting")}
            </div>
          </>
        ) : (
          <button className="btn primary" onClick={start}>
            {t("pair.start")}
          </button>
        )}
        {error && (
          <div className="error" style={{ marginTop: 18 }}>
            {error}
          </div>
        )}
      </div>
    </div>
  );
}
