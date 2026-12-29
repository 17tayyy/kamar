import { Maximize, Minus, Plus } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type PointerEvent, type ReactNode } from "react";
import { cardAsked, kindOf, nameOf, type BrainVault, type Kind } from "~/data/brainPage";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { GraphView, laidOf } from "./graphView";
import { focus, iconButton, rise, smallButton } from "./look";

interface Props {
  vault: BrainVault;
  // only are the types that are on, about the only folder that is seen, and found what a search found, by its paths.
  only?: Kind[];
  about?: string;
  found?: string[];
  open?: string;
  openNote: (path: string) => void;
  // whole goes back to all of the graph, with no note open.
  whole: () => void;
  children?: ReactNode;
}

const calm = () => matchMedia("(prefers-reduced-motion: reduce)").matches;

// BrainGraph is the brain as a graph, on a canvas: each note a point of the color of its type, larger the more links it
// has. It is dragged, brought nearer and farther, and a note pressed opens. Who cannot see it has the same in the folders.
export function BrainGraph({ vault, only, about, found, open, openNote, whole, children }: Props) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const view = useRef<GraphView>(undefined);
  const [ready, setReady] = useState(false);
  const [touched, setTouched] = useState(false);
  const [over, setOver] = useState(-1);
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
    const now = new GraphView(el, calm, { ready: () => setReady(true), touched: () => setTouched(true) });
    view.current = now;
    const theme = new MutationObserver(() => now.paint());
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    const sizes =
      typeof ResizeObserver === "undefined"
        ? undefined
        : new ResizeObserver(() => {
            now.measure();
            now.fit();
          });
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
    view.current!.set(look);
    view.current!.measure();
    view.current!.show(laidOf(notes, vault.links, view.current!.wide()));
  }, [look, notes, vault.links]);
  // Another note, or none, moves what is looked at: from where it was to the note, in the room there is now.
  const aimed = useRef(at);
  useEffect(() => {
    if (aimed.current === at) return;
    aimed.current = at;
    setTouched(false);
    view.current!.aim();
  }, [at]);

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
  const back = () => {
    setTouched(false);
    whole();
    if (at < 0) view.current!.aim();
  };
  const button = cn(iconButton, "border border-app-line bg-app-card phone:size-app-touch", focus);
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
      {children && <div className="absolute inset-x-4 top-1 rounded-app-row bg-app-bg">{children}</div>}
      {(at >= 0 || touched) && (
        <button className={cn(smallButton, "absolute start-3 top-3 phone:top-14", rise, focus)} data-graph-all="" onClick={back} type="button">
          <Maximize aria-hidden="true" />
          {t("knows.graph.all")}
        </button>
      )}
      {!look.n && <p className="absolute inset-x-6 top-1/2 text-center text-app-mut">{t("knows.graph.none")}</p>}
      <div className="absolute end-3 bottom-3 flex flex-col gap-1">
        <button aria-label={t("knows.graph.nearer")} className={button} onClick={() => view.current!.zoom(1.35)} title={t("knows.graph.nearer")} type="button">
          <Plus />
        </button>
        <button aria-label={t("knows.graph.farther")} className={button} onClick={() => view.current!.zoom(1 / 1.35)} title={t("knows.graph.farther")} type="button">
          <Minus />
        </button>
      </div>
    </section>
  );
}
