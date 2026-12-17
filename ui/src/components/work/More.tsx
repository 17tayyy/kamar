import { useEffect, useRef } from "react";
import { t } from "~/i18n";
import { Button } from "~/components/ui/button";

// More asks for the next page of a list when it scrolls into view, and offers a button where that cannot be seen.
export function More({ more, loading, onMore }: { more: boolean; loading: boolean; onMore: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = ref.current;
    if (!el || !more) return;
    const seen = new IntersectionObserver((entries) => entries.some((e) => e.isIntersecting) && onMore(), { rootMargin: "300px" });
    seen.observe(el);
    return () => seen.disconnect();
  }, [more, onMore]);
  if (!more) return null;
  return (
    <div className="flex justify-center p-2" ref={ref}>
      <Button variant="ghost-muted" disabled={loading} onClick={onMore}>
        {loading ? t("common.loading") : t("common.more")}
      </Button>
    </div>
  );
}
