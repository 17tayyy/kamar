// The project whose logo is being changed, in a window over the app.
let project = "";
const watchers = new Set<() => void>();

export function askLogo(of = "") {
  project = of;
  watchers.forEach((w) => w());
}
export const logoAsked = () => project;
export const watchLogo = (w: () => void) => {
  watchers.add(w);
  return () => void watchers.delete(w);
};
