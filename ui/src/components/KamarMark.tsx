import { cn } from "~/lib/utils";

// KamarMark is kamar's mark without its tile: the loop in the color of the text around it, and the quarter that runs in
// kamar's orange.
export function KamarMark({ className }: { className?: string }) {
  return (
    <svg aria-hidden="true" className={cn("size-4 shrink-0", className)} viewBox="0 0 40 40" xmlns="http://www.w3.org/2000/svg">
      <path
        d="M38 21L38 28A10 10 0 0 1 28 38L12 38A10 10 0 0 1 2 28L2 12A10 10 0 0 1 12 2L19 2L19 8L12 8A4 4 0 0 0 8 12L8 28A4 4 0 0 0 12 32L28 32A4 4 0 0 0 32 28L32 21Z"
        fill="currentColor"
      />
      <path d="M21 2L28 2A10 10 0 0 1 38 12L38 19L32 19L32 12A4 4 0 0 0 28 8L21 8Z" fill="#e8743b" />
    </svg>
  );
}
