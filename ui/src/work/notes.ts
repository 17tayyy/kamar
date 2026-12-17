export function notePath(path: string) {
  return "/memory?note=" + encodeURIComponent(path);
}
