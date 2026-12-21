// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import {
  BotIcon,
  BrainIcon,
  CheckIcon,
  CircleAlertIcon,
  Code2Icon,
  EyeIcon,
  GitPullRequestIcon,
  GlobeIcon,
  HammerIcon,
  ListTodoIcon,
  MessageCircleIcon,
  SearchIcon,
  SquarePenIcon,
  TerminalIcon,
  WrenchIcon,
  XIcon,
  ZapIcon,
} from "lucide-react";
import type { GroupKind } from "~/chat/timeline";
import { cn } from "~/lib/utils";

export const failedToolIconClassName = "text-tool-error-icon/40";

export type WorkEntryIconName =
  | "bot"
  | "brain"
  | "check"
  | "list-todo"
  | "circle-alert"
  | "code"
  | "eye"
  | "globe"
  | "hammer"
  | "message-circle"
  | "search"
  | "square-pen"
  | "terminal"
  | "pull-request"
  | "wrench"
  | "x"
  | "zap";

export function toolGroupSummaryIconName(kind: GroupKind): WorkEntryIconName {
  switch (kind) {
    case "read":
      return "eye";
    case "edit":
      return "square-pen";
    case "command":
      return "terminal";
    case "search":
      return "globe";
    case "file-search":
    case "code-search":
      return "search";
    case "other":
      return "wrench";
    case "mixed":
      return "hammer";
    case "reasoning":
      return "brain";
    case "agent":
      return "bot";
    case "todo":
      return "list-todo";
  }
}

export function ToolActivityIconView(props: { fallbackName: WorkEntryIconName; className: string; muted: boolean }) {
  return <WorkEntryIcon className={cn(props.className, props.muted && "opacity-70 light:brightness-60")} name={props.fallbackName} />;
}

function WorkEntryIcon({ name, className }: { name: WorkEntryIconName; className: string }) {
  switch (name) {
    case "pull-request":
      return <GitPullRequestIcon aria-hidden className={className} />;
    case "bot":
      return <BotIcon aria-hidden className={className} />;
    case "brain":
      return <BrainIcon aria-hidden className={className} />;
    case "code":
      return <Code2Icon aria-hidden className={className} />;
    case "check":
      return <CheckIcon aria-hidden className={className} />;
    case "list-todo":
      return <ListTodoIcon aria-hidden className={className} />;
    case "circle-alert":
      return <CircleAlertIcon aria-hidden className={className} />;
    case "eye":
      return <EyeIcon aria-hidden className={className} />;
    case "globe":
      return <GlobeIcon aria-hidden className={className} />;
    case "hammer":
      return <HammerIcon aria-hidden className={className} />;
    case "search":
      return <SearchIcon aria-hidden className={className} />;
    case "message-circle":
      return <MessageCircleIcon aria-hidden className={className} />;
    case "square-pen":
      return <SquarePenIcon aria-hidden className={className} />;
    case "terminal":
      return <TerminalIcon aria-hidden className={className} />;
    case "wrench":
      return <WrenchIcon aria-hidden className={className} />;
    case "x":
      return <XIcon aria-hidden className={className} />;
    case "zap":
      return <ZapIcon aria-hidden className={className} />;
  }
}
