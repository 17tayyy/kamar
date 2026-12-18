import { FileText } from "lucide-react";
import { useData } from "~/data/api";
import { PageView, type Page } from "~/components/pages/PageView";
import { t } from "~/i18n";
import { navigate } from "~/router";

// PagesPage lists the pages agents published, each with the conversation or the task it came from.
export function PagesPage() {
  const loaded = useData<{ pages: Page[] }>("/pages");
  const pages = loaded.data?.pages || [];
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex h-12 shrink-0 items-center border-b px-5">
        <h1 className="font-medium text-sm">{t("pages.title")}</h1>
      </header>
      <div className="mx-auto w-full max-w-3xl overflow-y-auto px-5 py-4">
        {loaded.data && !pages.length && <p className="py-10 text-center text-muted-foreground text-sm">{t("pages.empty")}</p>}
        <ul className="flex flex-col">
          {pages.map((p) => (
            <li key={p.id}>
              <button className="flex w-full items-center gap-3 rounded-md px-2 py-2 text-left text-sm hover:bg-muted" onClick={() => navigate(`/pages/${p.id}`)} type="button">
                <FileText className="size-4 shrink-0 text-muted-foreground" />
                <span className="min-w-0 flex-1 truncate">{p.title}</span>
                <span className="text-muted-foreground text-xs">{t("pages.version", { n: p.version })}</span>
                <span
                  className="text-muted-foreground text-xs underline-offset-2 hover:underline"
                  onClick={(e) => {
                    e.stopPropagation();
                    navigate(p.chat ? `/chat/${p.chat}?page=${p.id}` : `/tasks/${p.task}`);
                  }}
                >
                  {p.chat ? t("pages.ofChat") : t("pages.ofTask", { id: (p.task || "").slice(0, 8) })}
                </span>
              </button>
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}

// PageWhole is a page on its own, full screen, at its address.
export function PageWhole({ id }: { id: string }) {
  return <PageView id={id} whole />;
}
