// Live keeps what the app shows of kamar up to date without asking for every list on every change. kamar's "changed"
// says only that something changed, and on a busy server it comes several times a second, so each list has a pace: it
// is asked for again at most once per pace however many changes come, one request at a time, only while something shows
// it, and only while the page is visible.

export interface Loaded<T = unknown> {
  data?: T;
  error?: string;
  // status is the HTTP status of the error, when kamar answered one.
  status?: number;
}

export interface LiveEvent {
  type: string;
  data?: unknown;
}

interface List {
  state: Loaded;
  text: string;
  watchers: Map<() => void, number>;
  asked: number;
  loading: boolean;
  stale: boolean;
  timer?: ReturnType<typeof setTimeout>;
  // answered is what kamar last answered, before what the user did since, and seen when it was asked for.
  answered?: unknown;
  seen: number;
}

// Change is what the user did to a path's answer, as it shows before kamar says it too.
export type Change = (path: string, data: unknown) => unknown;

interface Applied {
  change: Change;
  // settled is when kamar took it: an answer asked for after it has the change in it.
  settled?: number;
}

// Pending is a change on screen that kamar has not taken yet.
export interface Pending {
  done(): void;
  undo(): void;
}

// settle is how long a list waits after a change, for the ones that come together to be one request.
const settle = 150;
const none: Loaded = {};

export class Live {
  private lists = new Map<string, List>();
  private applied: Applied[] = [];
  private turn = 0;

  constructor(
    private ask: (path: string) => Promise<unknown>,
    private hidden: () => boolean = () => document.hidden,
  ) {}

  get(path: string): Loaded {
    return this.lists.get(path)?.state ?? none;
  }

  // answers says whether this is what kamar last answered to a path, with nothing over it that the user did since.
  answers(path: string, data: unknown): boolean {
    return data !== undefined && this.lists.get(path)?.answered === data;
  }

  // loaded is what the paths of a page have answered, whatever their parameters, the last one asked for first.
  loaded(page: string): unknown[] {
    return [...this.lists]
      .filter(([path, list]) => path.split("?")[0].startsWith(page) && list.state.data !== undefined)
      .sort(([, a], [, b]) => b.seen - a.seen)
      .map(([, list]) => list.state.data);
  }

  // watch keeps a path loaded, asking for it again at most once per pace, until the function it returns is called.
  watch(path: string, pace: number, changed: () => void): () => void {
    let list = this.lists.get(path);
    if (!list) {
      list = { state: none, text: "", watchers: new Map(), asked: -Infinity, loading: false, stale: true, seen: -1 };
      this.lists.set(path, list);
    }
    list.watchers.set(changed, pace);
    if (list.stale && !list.loading) this.load(path, list);
    return () => {
      list.watchers.delete(changed);
      if (list.watchers.size) return;
      clearTimeout(list.timer);
      list.timer = undefined;
      list.stale = true;
    };
  }

  // apply shows a change at once in every list it touches. It stays until each list is asked for again after kamar took
  // it, so nothing goes back and forth, or until it is undone.
  apply(change: Change): Pending {
    const one: Applied = { change };
    this.applied.push(one);
    this.redraw();
    return {
      done: () => {
        one.settled = this.turn++;
        this.changed(true);
      },
      undo: () => {
        this.applied = this.applied.filter((a) => a !== one);
        this.redraw();
      },
    };
  }

  private redraw() {
    for (const [path, list] of this.lists) {
      if (list.state.data === undefined) continue;
      const data = this.drawn(path, list);
      if (data !== list.state.data) this.set(list, { ...list.state, data });
    }
  }

  private drawn(path: string, list: List): unknown {
    return this.applied.filter((a) => a.settled === undefined || a.settled > list.seen).reduce((data, a) => a.change(path, data), list.answered);
  }

  // take applies an event of kamar's.
  take(e: LiveEvent) {
    if (e.type === "changed") this.changed();
    else if (e.type === "board") this.boardMoved();
    else if (e.type === "chat") this.tool(e.data as { id?: string; tool?: string } | undefined);
  }

  // changed marks every list as old. With now, as after the events stopped for a while, none waits for its pace.
  changed(now = false) {
    for (const [path, list] of this.lists) {
      list.stale = true;
      if (now) {
        list.asked = -Infinity;
        // One that already waits for its pace would go on waiting.
        clearTimeout(list.timer);
        list.timer = undefined;
      }
      this.plan(path, list);
    }
  }

  // boardMoved marks as old only the board, the pull requests and what is open of them, which move every few seconds while something runs.
  private boardMoved() {
    for (const [path, list] of this.lists) {
      if (!["/board", "/prs"].includes(path.split("?")[0]) && !path.startsWith("/work/")) continue;
      list.stale = true;
      this.plan(path, list);
    }
  }

  // again asks for a path the app shows now, whatever its pace.
  again(path: string) {
    const list = this.lists.get(path);
    if (list?.watchers.size && !list.loading) void this.load(path, list);
  }

  // shown asks for what changed while the page was hidden.
  shown() {
    for (const [path, list] of this.lists) if (list.stale) this.plan(path, list);
  }

  private plan(path: string, list: List) {
    if (!list.watchers.size || list.loading || list.timer !== undefined || this.hidden()) return;
    const pace = Math.min(...list.watchers.values());
    const wait = Math.max(settle, list.asked + pace - Date.now());
    list.timer = setTimeout(() => {
      list.timer = undefined;
      if (!this.hidden()) this.load(path, list);
    }, wait);
  }

  private async load(path: string, list: List) {
    clearTimeout(list.timer);
    list.timer = undefined;
    list.asked = Date.now();
    list.loading = true;
    list.stale = false;
    const turn = this.turn++;
    try {
      const answered = await this.ask(path);
      const text = textOf(answered);
      const same = text === list.text && !list.state.error;
      const changes = this.applied.length > 0;
      if (!same) list.answered = answered;
      list.text = text;
      list.seen = turn;
      const data = same && !changes ? list.state.data : this.drawn(path, list);
      if (!same || data !== list.state.data) this.set(list, { data });
      this.applied = this.applied.filter((a) => a.settled === undefined || [...this.lists.values()].some((l) => l.seen >= 0 && l.seen < a.settled!));
    } catch (e) {
      list.stale = true;
      this.set(list, { data: list.state.data, error: (e as Error).message, status: (e as { status?: number }).status });
    }
    list.loading = false;
    if (list.stale) this.plan(path, list);
  }

  // tool puts the tool a conversation uses now in the lists that have it, which changes nothing else of them.
  private tool(now?: { id?: string; tool?: string }) {
    if (!now?.id) return;
    for (const [path, list] of this.lists) {
      if (!path.startsWith("/chats") || !Array.isArray(list.state.data)) continue;
      const chats = list.state.data as { id: string; tool?: string }[];
      if (!chats.some((c) => c.id === now.id && c.tool !== now.tool)) continue;
      const data = chats.map((c) => (c.id === now.id ? { ...c, tool: now.tool } : c));
      list.text = textOf(data);
      list.answered = data;
      this.set(list, { ...list.state, data });
    }
  }

  private set(list: List, state: Loaded) {
    list.state = state;
    for (const changed of list.watchers.keys()) changed();
  }
}

// textOf is an answer to compare with the next one, without the time the status says it was made at.
function textOf(data: unknown): string {
  return JSON.stringify(data, (key, value) => (key === "now" ? undefined : value)) ?? "";
}
