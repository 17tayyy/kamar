// The files the user attaches to a message: picked with the clip, dropped on the box or pasted, sent as base64 with
// the message, and shown as a thumbnail when they are an image, or else as a chip.

export interface Picked {
  key: string;
  name: string;
  type: string;
  size: number;
  // data is the file's bytes as base64, and preview a data: address to show an image by.
  data: string;
  preview?: string;
}

const shown = new Set(["image/png", "image/jpeg", "image/gif", "image/webp"]);

// isImage says whether the app shows a file as a thumbnail.
export function isImage(type: string | undefined): boolean {
  return shown.has(type || "");
}

// fileSize says how big a file is, short.
export function fileSize(n: number): string {
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1).replace(/\.0$/, "") + " MB";
  if (n >= 1 << 10) return Math.round(n / (1 << 10)) + " KB";
  return n + " B";
}

// tooMuch says whether files take more than mb megabytes in all, what a message may carry.
export function tooMuch(files: { size: number }[], mb: number): boolean {
  return files.reduce((n, f) => n + f.size, 0) > mb * (1 << 20);
}

// base64Of is the base64 of a data: address.
export function base64Of(url: string): string {
  const i = url.indexOf(";base64,");
  return i < 0 ? "" : url.slice(i + 8);
}

// pastedName is the name of a file pasted without one of its own, as a screenshot is, by its type.
export function pastedName(name: string, type: string, at = new Date()): string {
  if (name && name !== "image.png") return name;
  const ext = type.split("/")[1]?.replace("jpeg", "jpg") || "bin";
  const p = (n: number) => String(n).padStart(2, "0");
  return `screenshot-${at.getFullYear()}${p(at.getMonth() + 1)}${p(at.getDate())}-${p(at.getHours())}${p(at.getMinutes())}${p(at.getSeconds())}.${ext}`;
}

let seq = 0;

// readFile reads a file the user picked, to send.
export function readFile(file: File): Promise<Picked> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onerror = () => reject(r.error);
    r.onload = () => {
      const url = String(r.result);
      const type = file.type || "application/octet-stream";
      resolve({
        key: "f" + ++seq,
        name: pastedName(file.name, type),
        type,
        size: file.size,
        data: base64Of(url),
        preview: isImage(type) ? url : undefined,
      });
    };
    r.readAsDataURL(file);
  });
}
