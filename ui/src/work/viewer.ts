import type { EvidenceFile } from "~/data/work";

// The viewer's logic, apart from the page so that it can be tested on its own: which files it passes through, where a
// key or a swipe takes it, and how far a zoomed photo zooms and moves.

export type Media = EvidenceFile & { kind: "image" | "video" };

// sequence is what the viewer passes through: a round's photos and videos, in the order the round lists them.
export function sequence(files: EvidenceFile[] | undefined): Media[] {
  return (files || []).filter((f): f is Media => f.kind === "image" || f.kind === "video");
}

// at is where the viewer opens to show name, or -1 when the round did not keep it as a photo or a video.
export function at(seq: Media[], name: string): number {
  return seq.findIndex((f) => f.name === name);
}

// pointed is the photos and videos of seq a point of when the task is done gives as its proof, in the order it gives them.
export function pointed(seq: Media[], files: string[] | undefined): Media[] {
  const kept = new Map(seq.map((f) => [f.name, f]));
  return (files || []).flatMap((name) => kept.get(name) || []);
}

// step is where moving by from i lands; the ends stay where they are.
export function step(i: number, by: number, n: number): number {
  return Math.min(Math.max(i + by, 0), Math.max(n - 1, 0));
}

// keyStep is how far a key moves the viewer: ← back, → on, any other none.
export function keyStep(key: string): number {
  return key === "ArrowLeft" ? -1 : key === "ArrowRight" ? 1 : 0;
}

export interface Swipe {
  // passAt is the share of the width a sideways swipe goes to pass, and closeAt the pixels down one goes to close.
  passAt: number;
  closeAt: number;
  // flick is the speed, in pixels a millisecond, at which a shorter swipe counts.
  flick: number;
  // maxZoom is how far a pinch zooms a photo, and tapZoom how far a double tap does.
  maxZoom: number;
  tapZoom: number;
}

export const swipe: Swipe = { passAt: 0.18, closeAt: 110, flick: 0.45, maxZoom: 4, tapZoom: 2.5 };

export type Gesture = "prev" | "next" | "close" | "stay";

// released says what a one finger swipe over a photo that is not zoomed does when it lifts: dx and dy are how far it
// went, ms how long it took and width how wide the viewer is.
export function released(dx: number, dy: number, ms: number, width: number, s: Swipe = swipe): Gesture {
  const fast = (d: number) => Math.abs(d) / Math.max(ms, 1) >= s.flick && Math.abs(d) > 24;
  if (Math.abs(dx) >= Math.abs(dy)) {
    if (Math.abs(dx) >= width * s.passAt || fast(dx)) return dx < 0 ? "next" : "prev";
    return "stay";
  }
  if (dy > 0 && (dy >= s.closeAt || fast(dy))) return "close";
  return "stay";
}

export interface View {
  scale: number;
  x: number;
  y: number;
}

export const unzoomed: View = { scale: 1, x: 0, y: 0 };

// clamp keeps a zoomed photo covering the box it is in: w and h are the photo's size unzoomed and bw and bh the box's,
// both centred, so that it can be moved only as far as its edges reach the box's.
export function clamp(v: View, w: number, h: number, bw: number, bh: number, s: Swipe = swipe): View {
  const scale = Math.min(Math.max(v.scale, 1), s.maxZoom);
  if (scale <= 1) return unzoomed;
  const mx = Math.max(0, (w * scale - bw) / 2);
  const my = Math.max(0, (h * scale - bh) / 2);
  const within = (d: number, m: number) => Math.min(Math.max(d, -m), m) || 0;
  return { scale, x: within(v.x, mx), y: within(v.y, my) };
}

// pinched is the view while two fingers pinch: from where it was when they landed (start), as far apart as d0 with
// their middle at m0, to as far apart as d with their middle at m, the point of the photo under the middle stays under
// it. Points are from the box's centre.
export function pinched(start: View, d0: number, m0: [number, number], d: number, m: [number, number], s: Swipe = swipe): View {
  const scale = Math.min(Math.max((start.scale * d) / Math.max(d0, 1), 1), s.maxZoom);
  const cx = (m0[0] - start.x) / start.scale;
  const cy = (m0[1] - start.y) / start.scale;
  return { scale, x: m[0] - cx * scale, y: m[1] - cy * scale };
}

// tapped is the view after a double tap at p, from the box's centre: zoomed in there, or back to whole when zoomed.
export function tapped(v: View, p: [number, number], s: Swipe = swipe): View {
  if (v.scale > 1) return unzoomed;
  return { scale: s.tapZoom, x: -p[0] * (s.tapZoom - 1), y: -p[1] * (s.tapZoom - 1) };
}
