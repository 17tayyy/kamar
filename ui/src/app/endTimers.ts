import { afterEach, beforeEach, vi } from "vitest";

// endTimers has what a test leaves for later end with it, for the tests that share what is sent. What can be undone goes
// to kamar 5 s after the press: on a slow computer another test runs by then, and would see it as its own.
export function endTimers() {
  const left = new Set<ReturnType<typeof setTimeout>>();
  beforeEach(() => {
    const later = setTimeout;
    vi.stubGlobal("setTimeout", (...how: Parameters<typeof setTimeout>) => {
      const timer = later(...how);
      left.add(timer);
      return timer;
    });
  });
  afterEach(() => {
    left.forEach((timer) => clearTimeout(timer));
    left.clear();
  });
}
