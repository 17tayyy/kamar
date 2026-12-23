import type { Sending } from "./types";

// maxFiles is the most, in bytes, kamar takes with a message unless it is set up for less or more, which it says itself.
export const maxFiles = 20 * 1024 * 1024;

// Attached is a file in the box, waiting for the message to go; preview shows an image.
export interface Attached extends Sending {
  id: string;
  size: number;
  preview?: string;
}

// The ids start with the page that read the file: what waits on the device is also seen by other tabs and later pages.
const page = "f" + Date.now().toString(36) + Math.random().toString(36).slice(2) + ".";
let next = 0;

// ofThisPage says whether this page read a file, and not another tab or one from before.
export const ofThisPage = (file: { id: string }) => file.id.startsWith(page);

// nameOf is the name a file goes with: a pasted image has none of its own, and two with the same get a number.
export function nameOf(file: { name: string; type: string }, taken: string[]): string {
  const name = file.name || "file" + (file.type ? "." + file.type.split("/")[1].replace(/\+.*/, "") : "");
  if (!taken.includes(name)) return name;
  const dot = name.lastIndexOf(".") > 0 ? name.lastIndexOf(".") : name.length;
  for (let n = 2; ; n++) {
    const other = `${name.slice(0, dot)}-${n}${name.slice(dot)}`;
    if (!taken.includes(other)) return other;
  }
}

function base64(file: Blob): Promise<string> {
  return new Promise((done, failed) => {
    const reader = new FileReader();
    reader.onload = () => done(String(reader.result).replace(/^[^,]*,?/, ""));
    reader.onerror = () => failed(reader.error);
    reader.readAsDataURL(file);
  });
}

// attach reads files for the message that has these already, up to limit bytes in all, and says which do not fit.
export async function attach(files: File[], has: Attached[], limit = maxFiles): Promise<{ added: Attached[]; left: string[] }> {
  const added: Attached[] = [];
  const left: string[] = [];
  let size = has.reduce((n, f) => n + f.size, 0);
  for (const file of files) {
    const name = nameOf(
      file,
      [...has, ...added].map((f) => f.name),
    );
    if (size + file.size > limit) {
      left.push(name);
      continue;
    }
    try {
      const data = await base64(file);
      size += file.size;
      added.push({ id: page + next++, name, type: file.type, size: file.size, data, preview: file.type.startsWith("image/") ? `data:${file.type};base64,${data}` : undefined });
    } catch {
      // A folder dropped on the box comes as a file that cannot be read.
      left.push(name);
    }
  }
  return { added, left };
}

export function sizeText(bytes: number): string {
  if (bytes < 1024) return bytes + " B";
  if (bytes < 1024 * 1024) return Math.round(bytes / 1024) + " KB";
  return (bytes / 1024 / 1024).toFixed(1) + " MB";
}
