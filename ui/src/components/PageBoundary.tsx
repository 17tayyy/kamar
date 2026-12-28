import { RotateCw, TriangleAlert } from "lucide-react";
import { Component, type ReactNode } from "react";
import { focus, mainButton } from "~/app/look";
import { t } from "~/i18n";
import { Message } from "~/pages/Message";
import { cn } from "~/lib/utils";
import { page } from "~/version";

interface Props {
  // at is the address the page is for: another one tries to draw again.
  at: string;
  children: ReactNode;
}

// PageBoundary keeps a page that fails to draw, as one whose file kamar no longer has once it updated itself, from
// leaving the whole app blank: the page says so and offers to load the app again.
export class PageBoundary extends Component<Props, { failed: boolean; at: string }> {
  state = { failed: false, at: this.props.at };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  static getDerivedStateFromProps(props: Props, state: { failed: boolean; at: string }) {
    return props.at === state.at ? null : { failed: false, at: props.at };
  }

  render() {
    if (!this.state.failed) return this.props.children;
    return (
      <Message icon={TriangleAlert} text={t("broken.text")} title={t("broken.title")}>
        <button className={cn(mainButton, focus)} onClick={() => page.reload()} type="button">
          <RotateCw /> {t("broken.reload")}
        </button>
      </Message>
    );
  }
}
