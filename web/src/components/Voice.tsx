import { useEffect, useRef, useState } from "react";
import { signedOut, useLive } from "../api";
import { t } from "../i18n";
import { toast } from "./Toast";

export type RecorderState = "idle" | "starting" | "recording" | "transcribing";

const formats = ["audio/webm;codecs=opus", "audio/webm", "audio/mp4", "audio/ogg;codecs=opus"];

// useRecorder records from the microphone and has kamar write down what was said: start, then stop to transcribe it,
// or cancel to drop it. level is how loud it hears, from 0 to 1, for the meter. When one of the user's computers
// transcribes, the recording goes to it in pieces as it is made, and onPartial hears what was said so far as it
// changes, null once it is dropped; onText hears what was said in the end.
export function useRecorder(onText: (text: string) => void, onPartial?: (text: string | null) => void) {
  const [state, setState] = useState<RecorderState>("idle");
  const [level, setLevel] = useState(0);
  const [since, setSince] = useState(0);
  const live = useRef<{ rec?: MediaRecorder; stream?: MediaStream; audio?: AudioContext; raf?: number; cancelled?: boolean; stopWanted?: boolean }>({});
  const stateRef = useRef<RecorderState>("idle");
  const textRef = useRef(onText);
  textRef.current = onText;
  const partialRef = useRef(onPartial);
  partialRef.current = onPartial;
  const session = useRef<string | null>(null);
  const set = (s: RecorderState) => {
    stateRef.current = s;
    setState(s);
  };
  useLive((e) => {
    if (e.type !== "voice" || stateRef.current === "idle") return;
    const d = e.data as { session?: string; text?: string };
    if (d.session && d.session === session.current && typeof d.text === "string") partialRef.current?.(d.text);
  });

  function release() {
    const l = live.current;
    if (l.raf) cancelAnimationFrame(l.raf);
    l.stream?.getTracks().forEach((tr) => tr.stop());
    l.audio?.close().catch(() => {});
    live.current = {};
    setLevel(0);
  }
  useEffect(() => release, []);

  function said(text: string | undefined) {
    if (text) textRef.current(text);
    else {
      partialRef.current?.(null);
      toast(t("voice.nothing"), { kind: "info" });
    }
  }

  // whole sends the recording in one piece, as when nobody writes it down as it goes.
  async function whole(blob: Blob) {
    const res = await fetch("/api/transcribe", { method: "POST", headers: { "Content-Type": blob.type }, body: blob, credentials: "same-origin", redirect: "manual" });
    if (signedOut(res)) return;
    const data = await res.json().catch(() => ({}));
    if (res.status === 503 && data.code === "voice_off") {
      partialRef.current?.(null);
      toast(t("voice.off"), { kind: "info", sub: t("voice.offSub") });
      return;
    }
    if (!res.ok) throw new Error(data.error || res.statusText);
    said(data.text);
  }

  async function start() {
    if (stateRef.current !== "idle") return;
    set("starting");
    let stream: MediaStream;
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true } });
    } catch {
      toast(t("voice.noMic"), { kind: "error", sub: t("voice.noMicSub") });
      set("idle");
      return;
    }
    const mimeType = formats.find((f) => typeof MediaRecorder !== "undefined" && MediaRecorder.isTypeSupported(f));
    const rec = new MediaRecorder(stream, mimeType ? { mimeType } : undefined);
    const kind = rec.mimeType || mimeType || "audio/webm";
    // The recording starts at once; its pieces wait for the session, which the server opens meanwhile.
    const opened: Promise<string | null> = fetch("/api/voice/live", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ type: kind }),
      credentials: "same-origin",
      redirect: "manual",
    })
      .then(async (res) => {
        const data = await res.json().catch(() => ({}));
        if (res.status === 503 && data.code === "voice_off") {
          toast(t("voice.off"), { kind: "info", sub: t("voice.offSub") });
          cancel();
          return null;
        }
        return res.ok && data.session ? (data.session as string) : null;
      })
      .catch(() => null);
    opened.then((id) => (session.current = id));
    let uploads: Promise<unknown> = Promise.resolve();
    const chunks: Blob[] = [];
    const began = Date.now();
    rec.ondataavailable = (e) => {
      if (e.data.size === 0) return;
      chunks.push(e.data);
      const piece = e.data;
      uploads = uploads.then(async () => {
        const id = await opened;
        if (id) await fetch(`/api/voice/live/${id}/audio`, { method: "POST", headers: { "Content-Type": kind }, body: piece, credentials: "same-origin" }).catch(() => {});
      });
    };
    rec.onstop = async () => {
      const cancelled = live.current.cancelled;
      release();
      const id = await opened;
      const end = (body: object) =>
        fetch(`/api/voice/live/${id}/end`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), credentials: "same-origin" });
      if (cancelled || Date.now() - began < 400 || chunks.length === 0) {
        if (id) end({ cancel: true }).catch(() => {});
        session.current = null;
        partialRef.current?.(null);
        set("idle");
        return;
      }
      set("transcribing");
      try {
        let done = false;
        if (id) {
          await uploads;
          const res = await end({}).catch(() => null);
          if (res && signedOut(res)) return;
          const data = res ? await res.json().catch(() => ({})) : {};
          if (res?.ok) {
            said(data.text);
            done = true;
          }
        }
        if (!done) await whole(new Blob(chunks, { type: kind }));
      } catch (e) {
        partialRef.current?.(null);
        toast((e as Error).message, { kind: "error" });
      } finally {
        session.current = null;
        set("idle");
      }
    };
    live.current = { rec, stream };
    try {
      const audio = new AudioContext();
      const analyser = audio.createAnalyser();
      analyser.fftSize = 512;
      audio.createMediaStreamSource(stream).connect(analyser);
      const buf = new Uint8Array(analyser.fftSize);
      const tick = () => {
        analyser.getByteTimeDomainData(buf);
        let sum = 0;
        for (const v of buf) sum += ((v - 128) / 128) ** 2;
        setLevel(Math.min(1, Math.sqrt(sum / buf.length) * 7));
        live.current.raf = requestAnimationFrame(tick);
      };
      live.current.audio = audio;
      tick();
    } catch {
      /* the meter is a nicety */
    }
    rec.start(1000);
    setSince(began);
    set("recording");
    if (live.current.stopWanted) rec.stop();
  }

  function stop() {
    const l = live.current;
    if (stateRef.current === "starting") l.stopWanted = true;
    if (l.rec && l.rec.state === "recording") l.rec.stop();
  }

  function cancel() {
    live.current.cancelled = true;
    stop();
  }

  return { state, level, since, start, stop, cancel, busy: state !== "idle" };
}

// Listening shows that kamar hears the user: a meter of how loud, the time, and how to finish.
export function Listening({ level, since, state, held }: { level: number; since: number; state: RecorderState; held: boolean }) {
  const [, tick] = useState(0);
  useEffect(() => {
    const timer = window.setInterval(() => tick((n) => n + 1), 250);
    return () => window.clearInterval(timer);
  }, []);
  const secs = since ? Math.floor((Date.now() - since) / 1000) : 0;
  const bars = [0.55, 0.8, 1, 0.8, 0.55];
  return (
    <div className={"listening" + (state === "transcribing" ? " writing" : "")} aria-live="polite">
      {state === "transcribing" ? (
        <>
          <span className="spinner" />
          <span>{t("voice.writing")}</span>
        </>
      ) : (
        <>
          <span className="rec-dot" />
          <span className="meter">
            {bars.map((b, i) => (
              <i key={i} style={{ transform: `scaleY(${0.18 + Math.min(1, level * b * 1.6) * 0.82})` }} />
            ))}
          </span>
          <span>{held ? t("voice.release") : t("voice.tapToEnd")}</span>
          <span className="time">
            {Math.floor(secs / 60)}:{String(secs % 60).padStart(2, "0")}
          </span>
          <span className="esc">
            <kbd>Esc</kbd> {t("voice.cancel")}
          </span>
        </>
      )}
    </div>
  );
}
