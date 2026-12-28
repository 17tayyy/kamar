import { t } from "~/i18n";

// Loading takes the place of a whole page this device has nothing of yet: kamar's mark, whose loop runs. One that
// comes at once does not flash it.
export function Loading() {
  return (
    <div aria-label={t("frame.loading")} className="grid h-full min-h-40 flex-1 animate-app-late place-items-center" data-slot="loading" role="status">
      <svg aria-hidden="true" className="size-8 animate-app-load text-app-fg motion-reduce:animate-app-pulse" viewBox="0 0 40 40">
        <path
          d="M38 21L38 28A10 10 0 0 1 28 38L12 38A10 10 0 0 1 2 28L2 12A10 10 0 0 1 12 2L19 2L19 8L12 8A4 4 0 0 0 8 12L8 28A4 4 0 0 0 12 32L28 32A4 4 0 0 0 32 28L32 21Z"
          fill="currentColor"
          opacity="0.2"
        />
        <path d="M21 2L28 2A10 10 0 0 1 38 12L38 19L32 19L32 12A4 4 0 0 0 28 8L21 8Z" fill="var(--app-mark)" />
      </svg>
    </div>
  );
}
