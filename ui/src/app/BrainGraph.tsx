import { Maximize, Minus, Plus } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type PointerEvent, type ReactNode } from "react";
import { cardAsked, kindOf, nameOf, type BrainVault, type Kind } from "~/data/brainPage";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { usePhone } from "~/work/phone";
import { GraphView, laidOf, shapeOf } from "./graphView";
import { focus, iconButton, rise } from "./look";

interface Props {
  vault: BrainVault;
  // only are the types that are on, about the only folder that is seen, and found what a search found, by its paths.
  only?: Kind[];
  about?: string;
  found?: string[];
  open?: string;
  openNote: (path: string) => void;
  // children go over its foot, at the left.
  children?: ReactNode;
}

const calm = () => matchMedia("(prefers-reduced-motion: reduce)").matches;

// BrainGraph is the brain as a graph, on a canvas: each note a point of the color of its type, larger the more links it
// has. It is dragged, brought nearer and farther, and a note pressed opens. Who cannot see it has the same in the folders.
export function BrainGraph({ vault, only, about, found, open, openNote, children }: Props) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const view = useRef<GraphView>(undefined);
  const [ready, setReady] = useState(false);
  const [over, setOver] = useState(-1);
  const phone = usePhone();
  const foot = useRef<HTMLDivElement>(null);
  const zoom = useRef<HTMLDivElement>(null);
  // It is laid out for all the room the folders leave, also beside a note, so that it is right once the note closes. While a
  // note has the whole page there is no room to read, and it stays as it was.
  const shape = useRef(1);
  const wide = () => {
    const side = canvas.current!.closest<HTMLElement>("[data-graph-side]");
    const room = side?.offsetParent ?? side?.parentElement;
    const folders = phone ? 0 : (room?.querySelector<HTMLElement>("[data-vault-side]")?.offsetWidth ?? 0);
    return (shape.current = shapeOf((room?.clientWidth ?? 0) - folders, (room?.clientHeight ?? 0) - (foot.current?.offsetHeight ?? 0), shape.current));
  };
  // measure tells the view the room it has and what is over it.
  const measure = () => {
    const [now, over] = [view.current!, zoom.current!];
    now.low = foot.current?.offsetHeight ?? 0;
    const at = canvas.current!.getBoundingClientRect();
    now.foot = [...(foot.current?.querySelectorAll("button") ?? [])].map((b) => {
      const r = b.getBoundingClientRect();
      return [r.left - at.left, r.top - at.top, r.right - at.left, r.bottom - at.top];
    });
    now.corner = { w: canvas.current!.offsetWidth - over.offsetLeft, h: over.offsetTop + over.offsetHeight };
    now.measure();
  };
  // turned counts the times the room took another shape.
  const [turned, setTurned] = useState(0);
  const resized = useRef(() => {});
  resized.current = () => {
    if (!canvas.current!.getBoundingClientRect().width) return;
    const now = view.current!;
    measure();
    now.fit();
    if (!now.suits(wide())) setTurned((n) => n + 1);
  };
  const notes = useMemo(() => vault.items.map((x) => ({ path: x.path, name: nameOf(x), title: x.title, kind: kindOf(x.kind), folder: x.in[0] })), [vault]);
  const places = useMemo(() => new Map(notes.map((n, i) => [n.path, i])), [notes]);
  const at = places.get(open ?? "") ?? -1;
  const on = only?.join();
  const look = useMemo(() => {
    const folder = about ? vault.cards.findIndex((c) => cardAsked(c) === about) : -1;
    const shown = vault.items.map((x, i) => i === at || ((!only || only.includes(kindOf(x.kind))) && (folder < 0 || x.in.includes(folder))));
    return { shows: (i: number) => shown[i], n: shown.filter(Boolean).length, found: found && new Set(found.flatMap((p) => places.get(p) ?? [])), open: at };
  }, [vault, on, about, found, at, places]);

  useEffect(() => {
    const el = canvas.current!;
    const now = new GraphView(el, calm, () => setReady(true));
    view.current = now;
    const theme = new MutationObserver(() => now.paint());
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    const sizes = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(() => resized.current());
    sizes?.observe(el);
    // The page may not scroll or grow with the wheel over the graph, which React's own listener could not stop.
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      const box = el.getBoundingClientRect();
      now.zoom(Math.exp(-e.deltaY * (e.ctrlKey ? 0.01 : 0.0016)), e.clientX - box.left, e.clientY - box.top);
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => {
      theme.disconnect();
      sizes?.disconnect();
      el.removeEventListener("wheel", wheel);
      now.end();
    };
  }, []);
  useEffect(() => {
    const now = view.current!;
    now.set(look);
    measure();
    now.show(laidOf(notes, vault.links, wide()));
  }, [look, notes, vault.links, turned]);
  // Another note, or none, moves what is looked at: from where it was to the note, in the room there is now.
  const opened = notes[at]?.path;
  const aimed = useRef(opened);
  useEffect(() => {
    if (aimed.current === opened) return;
    aimed.current = opened;
    view.current!.aim();
  }, [opened]);

  const held = useRef(new Map<number, { x: number; y: number }>());
  const moved = useRef(0);
  const point = (e: PointerEvent) => {
    const box = canvas.current!.getBoundingClientRect();
    return [e.clientX - box.left, e.clientY - box.top] as const;
  };
  const overNote = (i: number) => {
    view.current!.point(i);
    setOver(i);
  };
  const down = (e: PointerEvent) => {
    if (e.button) return;
    canvas.current!.setPointerCapture?.(e.pointerId);
    if (!held.current.size) moved.current = 0;
    held.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
  };
  const move = (e: PointerEvent) => {
    const was = held.current.get(e.pointerId);
    if (!was) {
      if (e.pointerType !== "touch") overNote(view.current!.under(...point(e)));
      return;
    }
    const [dx, dy] = [e.clientX - was.x, e.clientY - was.y];
    // A press that shakes a little is still a press.
    if ((moved.current += Math.hypot(dx, dy)) < 4) return;
    const other = [...held.current].find(([id]) => id !== e.pointerId)?.[1];
    held.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (!other) return view.current!.pan(dx, dy);
    const box = canvas.current!.getBoundingClientRect();
    const [before, now] = [Math.hypot(was.x - other.x, was.y - other.y), Math.hypot(e.clientX - other.x, e.clientY - other.y)];
    view.current!.zoom(now / Math.max(1, before), (e.clientX + other.x) / 2 - box.left, (e.clientY + other.y) / 2 - box.top);
    view.current!.pan(dx / 2, dy / 2);
  };
  const up = (e: PointerEvent) => {
    if (!held.current.delete(e.pointerId) || moved.current >= 4) return;
    const i = view.current!.under(...point(e), e.pointerType === "touch" ? 16 : 6);
    if (i >= 0) openNote(notes[i].path);
  };
  const buttons = [
    { icon: Plus, name: t("knows.graph.nearer"), press: () => view.current!.zoom(1.35) },
    { icon: Minus, name: t("knows.graph.farther"), press: () => view.current!.zoom(1 / 1.35) },
    { icon: Maximize, name: t("knows.graph.fit"), press: () => view.current!.aim(true, true) },
  ];
  return (
    <section aria-label={t("knows.graph")} className="absolute inset-0 overflow-hidden" data-graph={look.n}>
      <canvas
        aria-label={tn("knows.graph.says", look.n, { links: vault.links.length })}
        className={cn("block size-full touch-none", over >= 0 ? "cursor-pointer" : "cursor-grab active:cursor-grabbing", ready ? rise : "opacity-0")}
        data-graph-found={look.found?.size}
        data-graph-open={open}
        data-graph-ready={ready || undefined}
        onPointerCancel={(e) => held.current.delete(e.pointerId)}
        onPointerDown={down}
        onPointerLeave={() => overNote(-1)}
        onPointerMove={move}
        onPointerUp={up}
        ref={canvas}
        role="img"
        title={notes[over]?.title}
      />
      {!look.n && <p className="absolute inset-x-6 top-1/2 text-center text-app-mut">{t("knows.graph.none")}</p>}
      <div className="absolute end-3 top-3 flex flex-col rounded-app-row border border-app-line bg-app-card" data-graph-zoom="" ref={zoom}>
        {buttons.map(({ icon: Icon, name, press }) => (
          <button aria-label={name} className={cn(iconButton, "phone:size-app-touch", focus)} key={name} onClick={press} title={name} type="button">
            <Icon aria-hidden="true" />
          </button>
        ))}
      </div>
      {children && (
        <div className="pointer-events-none absolute start-3.5 end-3.5 bottom-0 pb-3 *:pointer-events-auto" ref={foot}>
          {children}
        </div>
      )}
    </section>
  );
}
