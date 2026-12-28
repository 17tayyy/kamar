import { ChevronLeft, ChevronRight, ExternalLink, Play, X } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type PointerEvent } from "react";
import { createPortal } from "react-dom";
import { t } from "~/i18n";
import { clamp, keyStep, pinched, released, step, tapped, unzoomed, type Media, type View } from "~/work/viewer";
import { cn } from "~/lib/utils";

// Thumb is a photo or a video of the evidence in a grid: the photo, or the video's first frame with ▶ over it.
export function Thumb({ file, src, className, onOpen }: { file: Media; src: string; className: string; onOpen: () => void }) {
  const video = file.kind === "video";
  return (
    <button className={cn(className)} title={file.name} aria-label={video ? t("viewer.play", { name: file.name }) : file.name} onClick={onOpen}>
      {video ? <video src={src + "#t=0.1"} preload="metadata" muted playsInline tabIndex={-1} aria-hidden /> : <img src={src} alt={file.name} loading="lazy" />}
      {video && (
        <span
          className="absolute top-[50%] left-[50%] grid [place-items:center] w-9 h-9 pl-0.5 rounded-full text-[#fff] [transform:translate(-50%,_-50%)] bg-[rgb(0_0_0_/_0.75)]"
          aria-hidden
        >
          <Play size={16} fill="currentColor" />
        </span>
      )}
    </button>
  );
}

const focusable = 'a[href], button:not([disabled]), video[controls], [tabindex]:not([tabindex="-1"])';

// controlsBar is the height of the bottom of a video where its own controls take the finger, not the viewer.
const controlsBar = 56;

// hold keeps a pointer's moves and its lifting on the stage once it drags, even over the arrows or out of the window; a
// tap is left alone, so that a video's own controls still take it.
function hold(stage: HTMLElement, id: number) {
  try {
    stage.setPointerCapture(id);
  } catch {
    // The pointer lifted already.
  }
}

interface Drag {
  id: number;
  x0: number;
  y0: number;
  t0: number;
  from: View;
  axis?: "x" | "y";
  moved: boolean;
}

interface Pinch {
  d0: number;
  m0: [number, number];
  from: View;
}

// Viewer shows a round's photos and videos one at a time over the page, from start: arrows, ← and → to pass, Esc or ✕
// to close; on a touch screen a swipe sideways passes, one down closes and a pinch zooms a photo.
export function Viewer({ items, start, url, onClose }: { items: Media[]; start: number; url: (name: string) => string; onClose: () => void }) {
  const [i, setI] = useState(start);
  const [view, setView] = useState<View>(unzoomed);
  const [shift, setShift] = useState<[number, number]>([0, 0]);
  const [live, setLive] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const stage = useRef<HTMLDivElement>(null);
  const media = useRef<HTMLImageElement & HTMLVideoElement>(null);
  const pointers = useRef(new Map<number, [number, number]>());
  const drag = useRef<Drag>(undefined);
  const pinch = useRef<Pinch>(undefined);
  const lastTap = useRef<{ at: number; x: number; y: number }>(undefined);
  const autoplay = useRef(true);
  const file = items[i];
  const n = items.length;

  const go = (by: number) => {
    const next = step(i, by, n);
    if (next === i) return;
    autoplay.current = false;
    setI(next);
    setView(unzoomed);
    setShift([0, 0]);
  };

  useLayoutEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    const html = document.documentElement;
    const before = [html.style.overflow, document.body.style.overflow];
    html.style.overflow = "hidden";
    document.body.style.overflow = "hidden";
    root.current?.querySelector<HTMLElement>("[data-close]")?.focus();
    return () => {
      [html.style.overflow, document.body.style.overflow] = before;
      opener?.focus?.({ preventScroll: true });
    };
  }, []);

  useEffect(() => {
    for (const j of [i - 1, i + 1]) if (items[j]?.kind === "image") new Image().src = url(items[j].name);
  }, [i]); // eslint-disable-line react-hooks/exhaustive-deps

  if (!file) return null;

  // centre is p from the stage's centre.
  const centre = (x: number, y: number): [number, number] => {
    const r = stage.current!.getBoundingClientRect();
    return [x - r.left - r.width / 2, y - r.top - r.height / 2];
  };
  const fit = (v: View) => {
    const m = media.current;
    const s = stage.current;
    return m && s ? clamp(v, m.offsetWidth, m.offsetHeight, s.clientWidth, s.clientHeight) : unzoomed;
  };

  function onKey(e: KeyboardEvent) {
    e.stopPropagation();
    const by = keyStep(e.key);
    if (by && !e.metaKey && !e.ctrlKey && !e.altKey) {
      e.preventDefault();
      go(by);
    } else if (e.key === "Escape") {
      e.preventDefault();
      onClose();
    } else if (e.key === "Tab") {
      const all = [...root.current!.querySelectorAll<HTMLElement>(focusable)];
      const first = all[0];
      const last = all[all.length - 1];
      if (!first) return;
      if (e.shiftKey && (document.activeElement === first || document.activeElement === root.current)) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && document.activeElement === last) {
        e.preventDefault();
        first.focus();
      }
    }
  }

  function onDown(e: PointerEvent<HTMLDivElement>) {
    if (e.pointerType === "mouse" && e.button !== 0) return;
    const target = e.target as HTMLElement;
    if (target.closest("button, a")) return;
    if (target instanceof HTMLVideoElement && e.clientY > target.getBoundingClientRect().bottom - controlsBar) return;
    pointers.current.set(e.pointerId, [e.clientX, e.clientY]);
    if (pointers.current.size === 1) {
      drag.current = { id: e.pointerId, x0: e.clientX, y0: e.clientY, t0: e.timeStamp, from: view, moved: false };
      pinch.current = undefined;
    } else if (pointers.current.size === 2 && file.kind === "image") {
      const [a, b] = [...pointers.current.values()];
      drag.current = undefined;
      setShift([0, 0]);
      pinch.current = { d0: Math.hypot(a[0] - b[0], a[1] - b[1]), m0: centre((a[0] + b[0]) / 2, (a[1] + b[1]) / 2), from: view };
      for (const id of pointers.current.keys()) hold(e.currentTarget, id);
    }
    setLive(true);
  }

  function onMove(e: PointerEvent<HTMLDivElement>) {
    if (!pointers.current.has(e.pointerId)) return;
    pointers.current.set(e.pointerId, [e.clientX, e.clientY]);
    const p = pinch.current;
    if (p && pointers.current.size >= 2) {
      const [a, b] = [...pointers.current.values()];
      const d = Math.hypot(a[0] - b[0], a[1] - b[1]);
      setView(fit(pinched(p.from, p.d0, p.m0, d, centre((a[0] + b[0]) / 2, (a[1] + b[1]) / 2))));
      return;
    }
    const g = drag.current;
    if (!g || g.id !== e.pointerId) return;
    const dx = e.clientX - g.x0;
    const dy = e.clientY - g.y0;
    if (!g.moved && Math.hypot(dx, dy) < 6) return;
    g.moved = true;
    hold(e.currentTarget, e.pointerId);
    if (g.from.scale > 1) {
      setView(fit({ ...g.from, x: g.from.x + dx, y: g.from.y + dy }));
      return;
    }
    g.axis ??= Math.abs(dx) >= Math.abs(dy) ? "x" : "y";
    setShift(g.axis === "x" ? [dx, 0] : [0, Math.max(dy, 0)]);
  }

  function onUp(e: PointerEvent<HTMLDivElement>) {
    if (!pointers.current.delete(e.pointerId)) return;
    const g = drag.current;
    if (pinch.current) {
      if (pointers.current.size === 0) {
        pinch.current = undefined;
        setLive(false);
        if (view.scale <= 1.02) setView(unzoomed);
      } else {
        const [id, [x, y]] = [...pointers.current.entries()][0];
        drag.current = { id, x0: x, y0: y, t0: e.timeStamp, from: view, moved: true };
        pinch.current = undefined;
      }
      return;
    }
    setLive(false);
    drag.current = undefined;
    if (!g || g.id !== e.pointerId) return;
    const dx = e.clientX - g.x0;
    const dy = e.clientY - g.y0;
    if (!g.moved) {
      setShift([0, 0]);
      const tap = { at: e.timeStamp, x: e.clientX, y: e.clientY };
      const prev = lastTap.current;
      if (file.kind === "image" && prev && tap.at - prev.at < 320 && Math.hypot(tap.x - prev.x, tap.y - prev.y) < 30) {
        lastTap.current = undefined;
        setView(fit(tapped(view, centre(tap.x, tap.y))));
      } else {
        lastTap.current = tap;
        if (e.pointerType === "mouse" && !(e.target as Element).closest("img, video")) onClose();
      }
      return;
    }
    if (g.from.scale > 1) return;
    const what = released(g.axis === "x" ? dx : 0, g.axis === "y" ? dy : 0, e.timeStamp - g.t0, stage.current?.clientWidth || window.innerWidth);
    if (what === "close") return onClose();
    setShift([0, 0]);
    if (what === "next") go(1);
    else if (what === "prev") go(-1);
  }

  const zoomed = view.scale > 1;
  const transform = zoomed ? `translate3d(${view.x}px, ${view.y}px, 0) scale(${view.scale})` : `translate3d(${shift[0]}px, ${shift[1]}px, 0)`;
  const fade = shift[1] > 0 ? Math.max(0.3, 1 - shift[1] / 400) : 1;
  const src = url(file.name);

  return createPortal(
    <div
      ref={root}
      className="fixed inset-0 touch-none overscroll-contain outline-none flex justify-center overflow-y-auto px-4 z-[65] flex-col items-stretch pr-[env(safe-area-inset-right)] pl-[env(safe-area-inset-left)] pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)] bg-[rgb(8_8_10_/_calc(0.94_*_var(--vw-fade,_1)))] text-[#f4f4f5] select-none max-md:bg-[rgb(8_8_10_/_var(--vw-fade,_1))]"
      role="dialog"
      aria-modal="true"
      aria-label={t("viewer.title")}
      tabIndex={-1}
      onKeyDown={onKey}
      onClick={(e) => e.target === e.currentTarget && onClose()}
      style={{ "--vw-fade": fade } as CSSProperties}
    >
      <div className="flex items-center gap-2 h-13 pr-2.5 pl-4 py-0 flex-none max-md:pr-1 max-md:pl-3.5 max-md:py-0">
        <div className="flex items-baseline gap-2.5 min-w-0 flex-1 text-app" aria-live="polite">
          <span className="flex-none tabular-nums font-medium">
            {i + 1} / {n}
          </span>
          <span className="overflow-hidden text-[rgb(244_244_245_/_0.62)] text-ellipsis whitespace-nowrap font-mono text-[0.92em]" title={file.name}>
            {file.name}
          </span>
        </div>
        <a
          className="inline-flex items-center gap-1.5 h-8 px-2.5 py-0 rounded-app-row text-[rgb(244_244_245_/_0.82)] text-app-sm no-underline hover:bg-[rgb(255_255_255_/_0.1)] hover:text-[#fff] focus-visible:[outline-offset:1px] max-md:[&_span]:hidden max-md:w-10 max-md:h-10 max-md:justify-center max-md:p-0"
          href={src}
          target="_blank"
          rel="noreferrer"
          title={t("viewer.original")}
          aria-label={t("viewer.original")}
        >
          <ExternalLink size={15} />
          <span>{t("viewer.original")}</span>
        </a>
        <button
          className="inline-grid [place-items:center] w-9 h-9 flex-none p-0 border-0 rounded-app-row bg-transparent text-[rgb(244_244_245_/_0.82)] hover:enabled:bg-[rgb(255_255_255_/_0.1)] hover:enabled:text-[#fff] focus-visible:[outline-offset:1px] max-md:w-10 max-md:h-10"
          data-close
          aria-label={t("common.close")}
          title={t("common.close")}
          onClick={onClose}
        >
          <X size={18} />
        </button>
      </div>
      <div
        ref={stage}
        className={cn("relative min-h-0 flex-1 mx-16 mt-0 mb-6 overflow-hidden [cursor:zoom-out] max-md:mx-0 max-md:mt-0 max-md:mb-3", live && "[&_*]:transition-none")}
        onPointerDown={onDown}
        onPointerMove={onMove}
        onPointerUp={onUp}
        onPointerCancel={onUp}
      >
        <div
          className="flex items-center justify-center w-full h-full [&_img]:block [&_img]:max-w-full [&_img]:max-h-full [&_img]:rounded-app-badge [&_img]:cursor-default max-md:[&_img]:rounded-none"
          key={file.name}
          style={{ transform }}
        >
          {file.kind === "video" ? (
            <video ref={media} src={src} controls playsInline preload="metadata" autoPlay={autoplay.current} />
          ) : (
            <img ref={media} src={src} alt={file.name} draggable={false} />
          )}
        </div>
      </div>
      {n > 1 && (
        <>
          <button
            className="inline-grid [place-items:center] flex-none p-0 border-0 text-[rgb(244_244_245_/_0.82)] hover:enabled:bg-[rgb(255_255_255_/_0.1)] hover:enabled:text-[#fff] focus-visible:[outline-offset:1px] absolute top-[50%] w-11 h-11 rounded-full bg-[rgb(255_255_255_/_0.08)] [transform:translateY(-50%)] disabled:opacity-0 disabled:pointer-events-none max-md:w-9 max-md:h-9 max-md:bg-[rgb(0_0_0_/_0.4)] left-[max(12px,_env(safe-area-inset-left))] max-md:left-[max(6px,_env(safe-area-inset-left))]"
            aria-label={t("viewer.prev")}
            title={t("viewer.prev")}
            disabled={i === 0}
            onClick={() => go(-1)}
          >
            <ChevronLeft size={22} />
          </button>
          <button
            className="inline-grid [place-items:center] flex-none p-0 text-[rgb(244_244_245_/_0.82)] hover:enabled:bg-[rgb(255_255_255_/_0.1)] hover:enabled:text-[#fff] focus-visible:[outline-offset:1px] absolute top-[50%] w-11 h-11 rounded-full [transform:translateY(-50%)] disabled:opacity-0 disabled:pointer-events-none max-md:w-9 max-md:h-9 max-md:bg-[rgb(0_0_0_/_0.4)] border-0 bg-[rgb(255_255_255_/_0.08)] right-[max(12px,_env(safe-area-inset-right))] max-md:right-[max(6px,_env(safe-area-inset-right))]"
            aria-label={t("viewer.next")}
            title={t("viewer.next")}
            disabled={i === n - 1}
            onClick={() => go(1)}
          >
            <ChevronRight size={22} />
          </button>
        </>
      )}
    </div>,
    document.body,
  );
}
