// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { CornerDownLeft, MessageSquareText, Monitor, Moon, Settings, SquarePen, Sun, type LucideIcon } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { messageHash } from "~/chat/find";
import { api } from "~/data/api";
import { stateOf } from "~/data/sidebar";
import type { Chat } from "~/data/types";
import { t } from "~/i18n";
import { keyLabels } from "~/lib/shortcuts";
import { navigate } from "~/router";
import { sections } from "~/sections";
import { setTheme, themes, useTheme } from "~/theme";
import { StateDot, stateText } from "./ChatList";
import {
  Command,
  CommandCollection,
  CommandDialog,
  CommandDialogPopup,
  CommandEmpty,
  CommandFooter,
  CommandGroup,
  CommandGroupLabel,
  CommandInput,
  CommandItem,
  CommandList,
  CommandShortcut,
} from "./ui/command";
import { Kbd } from "./ui/kbd";

interface Item {
  value: string;
  label: string;
  sub?: string;
  icon?: LucideIcon;
  chat?: Chat;
  keys?: string;
  run: () => void;
}

interface Group {
  value: string;
  items: Item[];
}

const themeIcons = { system: Monitor, light: Sun, dark: Moon };

// Hit is a message of a conversation with the words the user looks for.
interface Hit {
  chat: string;
  title: string;
  seq: number;
  text: string;
}

// useHits looks for the words in every conversation's messages, once the user stops typing.
function useHits(query: string): Hit[] {
  const [hits, setHits] = useState<{ q: string; hits: Hit[] }>({ q: "", hits: [] });
  const q = query.trim();
  useEffect(() => {
    if (q.length < 2) return;
    let gone = false;
    const timer = window.setTimeout(() => {
      api<Hit[]>("/chats/search?q=" + encodeURIComponent(q)).then(
        (got) => !gone && setHits({ q, hits: got || [] }),
        () => !gone && setHits({ q, hits: [] }),
      );
    }, 200);
    return () => {
      gone = true;
      window.clearTimeout(timer);
    };
  }, [q]);
  return q.length >= 2 && hits.q === q ? hits.hits : [];
}

// CommandPalette goes anywhere in kamar and does what the app does, by typing.
export function CommandPalette({ open, onOpenChange, chats }: { open: boolean; onOpenChange: (open: boolean) => void; chats: Chat[] }) {
  const [query, setQuery] = useState("");
  const theme = useTheme();
  const hits = useHits(query);
  const groups = useMemo<Group[]>(
    () => [
      {
        value: t("palette.actions"),
        items: [
          { value: "new-chat", label: t("nav.newChat"), icon: SquarePen, keys: "c", run: () => navigate("/chat") },
          ...themes.filter((name) => name !== theme).map((name) => ({ value: "theme-" + name, label: t(`theme.use.${name}`), icon: themeIcons[name], run: () => setTheme(name) })),
        ],
      },
      {
        value: t("palette.goTo"),
        items: [
          ...sections.map((s) => ({ value: s.name, label: t(`nav.${s.name}`), icon: s.icon, keys: "g " + s.jump, run: () => navigate(s.to) })),
          { value: "settings", label: t("nav.settings"), icon: Settings, keys: "mod+,", run: () => navigate("/settings") },
        ],
      },
      {
        value: t("chats.title"),
        items: chats.map((c) => ({ value: "chat-" + c.id, label: c.title || t("chats.untitled"), chat: c, run: () => navigate("/chat/" + encodeURIComponent(c.id)) })),
      },
      {
        value: t("palette.messages"),
        items: hits.map((h) => ({
          value: `hit-${h.chat}-${h.seq}`,
          label: h.text,
          sub: h.title || t("chats.untitled"),
          icon: MessageSquareText,
          run: () => navigate("/chat/" + encodeURIComponent(h.chat) + messageHash(h.seq)),
        })),
      },
    ],
    [chats, theme, hits],
  );

  const close = () => onOpenChange(false);
  return (
    <CommandDialog onOpenChange={onOpenChange} onOpenChangeComplete={(shown) => !shown && setQuery("")} open={open}>
      <CommandDialogPopup aria-label={t("nav.search")}>
        <Command items={groups} onValueChange={setQuery} value={query}>
          <CommandInput placeholder={t("palette.placeholder")} />
          <CommandEmpty>{t("palette.nothing", { q: query })}</CommandEmpty>
          <CommandList>
            {(group: Group) => (
              <CommandGroup items={group.items} key={group.value}>
                <CommandGroupLabel>{group.value}</CommandGroupLabel>
                <CommandCollection>
                  {(item: Item) => {
                    const state = item.chat && stateOf(item.chat);
                    return (
                      <CommandItem
                        key={item.value}
                        onClick={() => {
                          close();
                          item.run();
                        }}
                        value={item}
                      >
                        {item.icon ? <item.icon /> : <span className="flex size-4 items-center justify-center">{state && <StateDot state={state} />}</span>}
                        <span className="min-w-0 flex-1 truncate">{item.label}</span>
                        {item.sub && <span className="max-w-40 shrink-0 truncate text-2xs text-muted-foreground">{item.sub}</span>}
                        {item.chat && state === "waits" && <span className="text-2xs text-warning-foreground">{stateText(item.chat)}</span>}
                        {item.keys && <CommandShortcut keys={keyLabels(item.keys)} />}
                      </CommandItem>
                    );
                  }}
                </CommandCollection>
              </CommandGroup>
            )}
          </CommandList>
          <CommandFooter>
            <span className="flex items-center gap-1">
              <Kbd>↑</Kbd>
              <Kbd>↓</Kbd>
              {t("palette.move")}
            </span>
            <span className="flex items-center gap-1">
              <Kbd>
                <CornerDownLeft />
              </Kbd>
              {t("palette.pick")}
            </span>
          </CommandFooter>
        </Command>
      </CommandDialogPopup>
    </CommandDialog>
  );
}
