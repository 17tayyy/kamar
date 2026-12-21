// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { CheckIcon, CopyIcon, type LucideIcon } from "lucide-react";
import { memo } from "react";
import { Button } from "~/components/ui/button";
import { Hint } from "~/components/ui/tooltip";
import { t } from "~/i18n";
import { useCopied } from "./Markdown";

export const MessageCopyButton = memo(function MessageCopyButton({
  text,
  label: labelProp,
  icon: Icon = CopyIcon,
  size = "xs",
  variant = "outline",
  className,
}: {
  text: string;
  label?: string;
  icon?: LucideIcon;
  size?: "xs" | "icon-xs";
  variant?: "outline" | "ghost";
  className?: string;
}) {
  const label = labelProp ?? t("tl.copyMessage");
  const { copied, copy } = useCopied();
  return (
    <Hint label={<p>{label}</p>}>
      <Button
        aria-label={label}
        className={className}
        disabled={copied}
        onClick={() => copy(text)}
        size={size}
        type="button"
        variant={variant === "ghost" ? "ghost-muted" : variant}
      >
        {copied ? <CheckIcon className="size-3 text-primary" /> : <Icon className="size-3" />}
      </Button>
    </Hint>
  );
});
