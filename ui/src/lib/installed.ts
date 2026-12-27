import { desktop } from "./desktop";

// onIphone says whether this device is an iPhone or an iPad, which says it is a Mac.
export const onIphone = () => /iphone|ipad|ipod/i.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);

// installed says whether kamar is open as an app of the device, rather than in a page of its browser.
export const installed = () => !!desktop || matchMedia("(display-mode: standalone)").matches || (navigator as { standalone?: boolean }).standalone === true;

// installs is how the user puts kamar as an app on the device they look from, where it is by hand: from Safari on a Mac,
// after opening it there from another browser, or from the share menu of an iPhone. None where kamar is one already.
export function installs(): "safari" | "mac" | "iphone" | undefined {
  if (installed()) return undefined;
  if (onIphone()) return "iphone";
  const agent = navigator.userAgent;
  if (!/Macintosh/.test(agent)) return undefined;
  return /Version\/\S+ Safari\//.test(agent) && !/Chrom|Edg|OPR|Firefox/.test(agent) ? "safari" : "mac";
}
