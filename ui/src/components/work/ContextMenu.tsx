import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type ReactNode } from "react";

// A context menu is what something can do, opened where the user right-clicks it, or long-presses it on a touch
// screen. Its items are the same buttons as a Menu's.

type Render = (close: () => void) => ReactNode;
type Open = { x: number; y: number; render: Render; el?: HTMLElement } | null;

let current: Open = null;
const listeners = new Set<() => void>();
const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => listeners.delete(l);
};
// set opens or closes the menu; what it was opened on stays marked while it is open.
const set = (v: Open) => {
  current?.el?.classList.remove("ctx-on");
  v?.el?.classList.add("ctx-on");
  current = v;
  listeners.forEach((l) => l());
};

export const closeMenu = () => set(null);

// openMenu opens a menu under a button, for who does not right-click or long-press.
export function openMenu(button: HTMLElement, render: Render) {
  const at = button.getBoundingClientRect();
  set({ x: at.left, y: at.bottom + 4, render, el: button });
}

// press is the long press under way on a touch screen, and swallow says the click that ends it opened a menu
// instead of following the link.
let press: { x: number; y: number; timer: number } | null = null;
let swallow = false;

// near says a finger is still where it pressed, give or take what it trembles.
const near = (at: { clientX: number; clientY: number }, from: { x: number; y: number }) => Math.hypot(at.clientX - from.x, at.clientY - from.y) <= 10;

const stopPress = () => {
  if (press) window.clearTimeout(press.timer);
  press = null;
};

// pressed marks a touch an element with a menu took, for the elements around it to leave it to the innermost.
const pressed = new WeakSet<Event>();

// contextMenu is what makes an element open its menu: spread it on the element. With touch false only a right click
// opens it, and a long press is left to the browser, as on text the user may want to select.
export function contextMenu(render: Render | null | undefined, { touch = true }: { touch?: boolean } = {}) {
  if (!render) return {};
  const onContextMenu = (e: React.MouseEvent) => {
    if (!touch && (e.nativeEvent as PointerEvent).pointerType === "touch") return;
    e.preventDefault();
    e.stopPropagation();
    stopPress();
    set({ x: e.clientX, y: e.clientY, render, el: e.currentTarget as HTMLElement });
  };
  if (!touch) return { onContextMenu };
  return {
    "data-ctx": "",
    onContextMenu,
    onTouchStart: (e: React.TouchEvent) => {
      if (pressed.has(e.nativeEvent)) return;
      pressed.add(e.nativeEvent);
      const t = e.touches[0];
      if (!t || e.touches.length > 1) return stopPress();
      stopPress();
      swallow = false;
      const at = { x: t.clientX, y: t.clientY, el: e.currentTarget as HTMLElement };
      press = {
        ...at,
        timer: window.setTimeout(() => {
          press = null;
          swallow = true;
          navigator.vibrate?.(8);
          set({ ...at, render });
        }, 480),
      };
    },
    onTouchMove: (e: React.TouchEvent) => {
      const t = e.touches[0];
      if (press && t && !near(t, press)) stopPress();
    },
    onTouchEnd: stopPress,
    onTouchCancel: stopPress,
    onClickCapture: (e: React.MouseEvent) => {
      if (!swallow) return;
      swallow = false;
      e.preventDefault();
      e.stopPropagation();
    },
  };
}

const before =
  "top-8 flex flex-col max-h-[70vh] overflow-auto p-1 bg-popover shadow-lg border dropdown-glass fixed z-[130] min-w-48 rounded-lg [&_[role=menuitem]]:flex [&_[role=menuitem]]:min-h-8 [&_[role=menuitem]]:w-full [&_[role=menuitem]]:cursor-pointer [&_[role=menuitem]]:items-center [&_[role=menuitem]]:gap-2 [&_[role=menuitem]]:rounded-sm [&_[role=menuitem]]:px-2 [&_[role=menuitem]]:text-start [&_[role=menuitem]]:text-sm [&_[role=menuitem]]:outline-none [&_[role=menuitem]:hover]:bg-accent [&_[role=menuitem]:focus-visible]:bg-accent [&_svg]:text-muted-foreground";

// ContextMenuHost shows the menu that is open, once for the whole app, with the look of the app it is in.
export function ContextMenuHost({ look = before }: { look?: string }) {
  const open = useSyncExternalStore(subscribe, () => current);
  const ref = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState<{ left: number; top: number } | null>(null);
  useLayoutEffect(() => {
    if (!open || !ref.current) return setAt(null);
    const { width, height } = ref.current.getBoundingClientRect();
    const left = Math.max(8, Math.min(open.x, window.innerWidth - width - 8));
    const top = open.y + height + 8 > window.innerHeight ? Math.max(8, open.y - height) : open.y;
    setAt({ left, top });
  }, [open]);
  useEffect(() => {
    if (!open) return;
    const away = (e: Event) => {
      // The mouse events some browsers send when a long press ends land on what was pressed, or on what is there by
      // then if the page moved under the finger: they do not close it.
      if (swallow && e instanceof MouseEvent && e.type === "mousedown" && (open.el?.contains(e.target as Node) || near(e, open))) return;
      if (!ref.current?.contains(e.target as Node)) closeMenu();
    };
    const esc = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.stopPropagation();
      closeMenu();
    };
    document.addEventListener("mousedown", away, true);
    document.addEventListener("touchstart", away, true);
    document.addEventListener("scroll", away, true);
    window.addEventListener("keydown", esc, true);
    window.addEventListener("resize", closeMenu);
    window.addEventListener("blur", closeMenu);
    return () => {
      document.removeEventListener("mousedown", away, true);
      document.removeEventListener("touchstart", away, true);
      document.removeEventListener("scroll", away, true);
      window.removeEventListener("keydown", esc, true);
      window.removeEventListener("resize", closeMenu);
      window.removeEventListener("blur", closeMenu);
    };
  }, [open]);
  if (!open) return null;
  return (
    <div
      ref={ref}
      className={look}
      role="menu"
      style={at ? { left: at.left, top: at.top } : { left: open.x, top: open.y, visibility: "hidden" }}
      onContextMenu={(e) => e.preventDefault()}
    >
      {open.render(closeMenu)}
    </div>
  );
}
