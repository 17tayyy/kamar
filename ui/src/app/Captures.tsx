import { Camera, FileText, ImagePlus, X } from "lucide-react";
import { useRef, useState, type ClipboardEvent, type DragEvent } from "react";
import { toast } from "~/components/Toast";
import { Viewer } from "~/components/work/Viewer";
import { attach, type Attached } from "~/data/files";
import { captureURL, type Capture } from "~/data/own";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import type { Media } from "~/work/viewer";
import { focus } from "./look";

const isImage = (c: Capture) => c.type.startsWith("image/");

// take reads the files the user gives, and says which do not fit beside those there are.
export async function take(files: File[], has: Attached[], onAdd: (added: Attached[]) => unknown) {
  const { added, left } = await attach(files, has);
  if (left.length) toast(t("own.tooBig", { names: left.join(", ") }), { kind: "error" });
  if (added.length) onAdd(added);
}

// useFiles has what it is spread on take the files pasted in it or dropped on it. over says some are over it now.
export function useFiles(onFiles?: (files: File[]) => void) {
  const [over, setOver] = useState(false);
  if (!onFiles) return { over: false, takes: {} };
  const has = (e: DragEvent) => [...(e.dataTransfer?.types ?? [])].includes("Files");
  return {
    over,
    takes: {
      onPaste: (e: ClipboardEvent) => {
        const files = [...(e.clipboardData?.files ?? [])];
        if (!files.length) return;
        e.preventDefault();
        onFiles(files);
      },
      onDragOver: (e: DragEvent) => {
        if (!has(e)) return;
        e.preventDefault();
        setOver(true);
      },
      onDragLeave: (e: DragEvent) => !e.currentTarget.contains(e.relatedTarget as Node | null) && setOver(false),
      onDrop: (e: DragEvent) => {
        setOver(false);
        if (!has(e)) return;
        e.preventDefault();
        onFiles([...e.dataTransfer.files]);
      },
    },
  };
}

interface Props {
  files: Capture[];
  phone: boolean;
  onFiles?: (files: File[]) => void;
  onRemove?: (c: Capture) => void;
}

// Captures are the images and files of an idea or an issue, each a press from its whole size.
export function Captures({ files, phone, onFiles, onRemove }: Props) {
  const [open, setOpen] = useState<number>();
  const input = useRef<HTMLInputElement>(null);
  const images = files.filter(isImage);
  // The viewer knows a file by its name, and two may have the same.
  const media: Media[] = images.map((c, i) => ({
    name: images.findIndex((o) => o.name === c.name) === i ? c.name : `${c.name} (${i + 1})`,
    kind: "image",
    size: c.size,
    url: captureURL(c),
  }));
  return (
    <div data-captures="">
      {files.length > 0 && (
        <ul className="mb-2.5 grid grid-cols-[repeat(auto-fill,minmax(132px,1fr))] gap-2">
          {files.map((c) => (
            <li className="group/capture relative" data-capture={c.name} key={c.id}>
              {isImage(c) ? (
                <button
                  aria-label={c.name}
                  className={cn("block h-22 w-full cursor-zoom-in overflow-hidden rounded-app-badge border border-app-line bg-app-soft phone:h-28", focus)}
                  onClick={() => setOpen(images.indexOf(c))}
                  title={c.name}
                  type="button"
                >
                  <img alt="" className="size-full object-cover object-top" decoding="async" loading="lazy" src={captureURL(c)} />
                </button>
              ) : (
                <a
                  className={cn(
                    "flex h-22 w-full flex-col items-center justify-center gap-1.5 rounded-app-badge border border-app-line bg-app-soft px-2 text-app-mut text-app-sm phone:h-28",
                    focus,
                  )}
                  href={captureURL(c)}
                  rel="noreferrer"
                  target="_blank"
                >
                  <FileText className="size-4" />
                  <span className="max-w-full truncate">{c.name}</span>
                </a>
              )}
              {onRemove && (
                <button
                  aria-label={t("own.remove", { name: c.name })}
                  className={cn("group/x absolute end-0 top-0 grid cursor-pointer place-items-center rounded-app-badge", phone ? "size-app-touch" : "size-8", focus)}
                  onClick={() => onRemove(c)}
                  type="button"
                >
                  <span
                    className={cn(
                      "grid size-6 place-items-center rounded-app-badge border border-app-line bg-app-card text-app-mut shadow-app group-hover/x:text-app-fg",
                      !phone && "opacity-0 group-focus-visible/x:opacity-100 group-hover/capture:opacity-100 pointer-coarse:opacity-100",
                    )}
                  >
                    <X className="size-3.5" />
                  </span>
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      {onFiles && (
        <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1.5 text-app-mut text-app-sm">
          <button
            className={cn(
              "flex cursor-pointer items-center gap-1.5 rounded-app-row border border-app-line font-medium hover:bg-app-hov hover:text-app-fg [&>svg]:size-3.5",
              phone ? "h-app-touch px-3 text-app" : "h-6.75 px-2.25",
              focus,
            )}
            onClick={() => input.current?.click()}
            type="button"
          >
            {phone ? <Camera /> : <ImagePlus />}
            {t(phone ? "own.capturePhone" : "own.capture")}
          </button>
          {!phone && <span>{t("own.captureHint")}</span>}
          <input
            accept="image/*"
            aria-label={t("own.capture")}
            className="hidden"
            multiple
            onChange={(e) => {
              onFiles([...(e.target.files ?? [])]);
              e.target.value = "";
            }}
            ref={input}
            type="file"
          />
        </div>
      )}
      {open !== undefined && media[open] && <Viewer items={media} onClose={() => setOpen(undefined)} start={open} url={(name) => media.find((m) => m.name === name)?.url ?? ""} />}
    </div>
  );
}
