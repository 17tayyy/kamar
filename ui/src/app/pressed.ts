import { useRef, type MouseEvent } from "react";

// usePressed has a press reach what it was on. A field that is left closes as the button of the mouse goes down, and what
// is under it moves before the button is up: the browser then gives the click to what holds both places, and not to it.
export function usePressed() {
  const pressed = useRef<{ on: HTMLElement; x: number; y: number }>(undefined);
  return {
    onMouseDownCapture: (e: MouseEvent) => {
      const on = (e.target as Element).closest<HTMLElement>("a, button, [data-shown]");
      pressed.current = on && e.button === 0 ? { on, x: e.clientX, y: e.clientY } : undefined;
    },
    onClickCapture: (e: MouseEvent) => {
      const was = pressed.current;
      pressed.current = undefined;
      // A click with no detail comes from the keyboard, or from here.
      if (!was || !e.detail || !was.on.isConnected || was.on.contains(e.target as Node)) return;
      if (Math.hypot(e.clientX - was.x, e.clientY - was.y) > 5) return;
      e.preventDefault();
      e.stopPropagation();
      was.on.click();
    },
  };
}
