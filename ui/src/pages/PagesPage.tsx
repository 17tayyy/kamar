import { PageView } from "~/components/pages/PageView";

// PageWhole is a page on its own, full screen, at its address.
export function PageWhole({ id }: { id: string }) {
  return <PageView id={id} whole />;
}
