// readme-data.mjs is the made-up shop of the README's pictures, in the shapes of kamar's API: ui/src/data says them.

export const now = new Date("2026-03-10T10:24:00Z");
const ago = (minutes) => new Date(now.getTime() - minutes * 60_000).toISOString();

export const total = "c42a7f10";
const pager = "b38d20c4";
const evidence = (task, round, name) => `/api/tasks/${task}/evidence/${round}/${name}`;

// What of the shop is photographed as proof: the page of readme-shop.html, and the size of its window, close to the one the
// app shows it at, so that its words are read in the README too.
export const photos = {
  "cart-total.png": { at: "cart", size: [200, 160] },
  "empty-cart.png": { at: "empty", size: [200, 160] },
  "last-page.png": { at: "catalogue", size: [200, 84] },
};

const shop = { project: "shop", repo: "acme/shop" };
const api = { project: "api", repo: "acme/api" };
const kamar = { issue_kind: "kamar" };

export const frame = (board) => {
  const running = board.working.filter((w) => w.state === "running");
  const of = (project) => running.filter((w) => w.project === project).length;
  return {
    projects: [shop, api].map(({ project, repo }) => ({ name: project, repos: [repo], running: of(project) })),
    waiting: board.waiting.length,
    pulls: board.waiting.filter((w) => w.pull).length,
    computers: [
      { name: "", online: true, slots: 2, running: running.filter((w) => w.machine === "server").length },
      { name: "studio", online: true, slots: 3, running: running.filter((w) => w.machine === "studio").length },
    ],
    accounts: [{ name: "Claude", tasks: true, chats: true, usage: { five_hour_used_percent: 22, five_hour_resets: ago(-140), week_used_percent: 34, week_resets: ago(-4300) } }],
  };
};

const asks = {
  key: "question:a91e5b02",
  kind: "question",
  task: "a91e5b02",
  ...shop,
  ...kamar,
  issue: "SHO-39",
  machine: "server",
  title: "Export the orders as CSV",
  gist: "The accountant copies them by hand at the end of each month.",
  round: 1,
  additions: 58,
  deletions: 3,
  since: ago(18),
  question: "Should the dates in the CSV go in UTC or in the user's time zone?",
  options: [
    { option: 1, label: "UTC", effect: "The same file for everyone, as the API already gives them." },
    { option: 2, label: "The user's time zone", effect: "Easier to read, and two people may get different days." },
  ],
  recommended: 1,
};
const pagerPull = {
  key: "pull:acme/shop#141",
  kind: "pull",
  task: pager,
  ...shop,
  ...kamar,
  issue: "SHO-38",
  machine: "studio",
  title: "Fix the pager on the last page",
  since: ago(42),
  pull: { pull: "acme/shop#141", number: 141, url: "https://github.com/acme/shop/pull/141", author: "kamar", state: "open", additions: 31, deletions: 9, rounds: 1, risk: "low", counts: true, image: { round: 1, name: "last-page.png", url: evidence(pager, 1, "last-page.png") } },
};
const totalPull = {
  key: "pull:acme/shop#142",
  kind: "pull",
  task: total,
  ...shop,
  ...kamar,
  issue: "SHO-42",
  machine: "studio",
  title: "Show the total before checkout",
  since: ago(0),
  pull: { pull: "acme/shop#142", number: 142, url: "https://github.com/acme/shop/pull/142", author: "kamar", state: "open", additions: 96, deletions: 14, rounds: 2, risk: "low", counts: true, image: { round: 2, name: "cart-total.png", url: evidence(total, 2, "cart-total.png") } },
};

const issue = (of, ref, title, label, priority, points, days, gist) => ({ ...of, ...kamar, kind: "kamar", issue: ref, title, gist, labels: [label], priority, points, defined: true, starts: "person", at: ago(days * 1440) });
const totalGist = "Two in five leave at the last step, when they first see what the delivery adds.";
const totalIssue = issue(shop, "SHO-42", "Show the total before checkout", "checkout", 2, 3, 2, totalGist);
const issues = [
  issue(shop, "SHO-44", "Remember the size a customer picked last", "catalogue", 3, 2, 4, "Whoever comes back picks the same size again, and one in ten picks the wrong one."),
  issue(api, "API-26", "Limit how often a voucher can be tried", "payments", 2, 4, 5, "Someone tried nine thousand codes in a night until one worked."),
  issue(shop, "SHO-45", "Open an order from its email", "orders", 3, 2, 8, "The email says an order is on its way, and to see it one has to look for it by hand."),
];
const ideas = [
  { id: "i1", ...shop, title: "Gift wrapping as an extra at checkout", text: "Gift wrapping as an extra at checkout", gist: "Asked for each December, and by phone.", from: "app", at: ago(95) },
  { id: "i2", ...shop, title: "Scan a receipt to return something", text: "Scan a receipt to return something", gist: "The number of an order is long, and most mistype it.", from: "session", at: ago(1500) },
];
const work = (of, task, ref, title, gist, more) => ({ ...of, ...kamar, task, issue: ref, title, gist, state: "running", machine: "studio", additions: 0, deletions: 0, ...more });
const filters = work(shop, "f1c0a911", "SHO-40", "Filter products by size and colour", "Most look for one size, and see all of them.", { phase: "work", round: 1, since: ago(11.4), additions: 86, deletions: 12, doing: { kind: "tool", tool: "Edit", detail: "src/catalogue/Filters.tsx" } });
const payment = work(api, "d7720e3b", "API-21", "Try a payment again when the bank does not answer", "A payment the bank does not answer in time is lost, and with it the order.", { phase: "gates", round: 2, since: ago(26.1), additions: 54, deletions: 9, machine: "server" });
const delivery = work(shop, "e05b7d66", "SHO-41", "Say the delivery day of each order", "Half of what support is asked is when an order comes.", { state: "queued", waits: "slot" });
const ended = (of, ref, title, kind, minutes, worked, gist, more) => ({ ...of, ...kamar, task: ref.toLowerCase(), issue: ref, title, gist, ...more, kind, state: "done", ended: ago(minutes), rounds: 1, worked, machine: "studio" });
const done = [
  ended(shop, "SHO-36", "Keep the cart after signing in", "production", 66, 1500, "What is in the cart before signing in is still there after.", { pull: "acme/shop#140", additions: 74, deletions: 21, files: 5 }),
  ended(api, "API-20", "Send the receipt again from an order", "production", 98, 2160, "An order has a button that sends its receipt again.", { pull: "acme/api#87", additions: 112, deletions: 8, files: 6 }),
  ended(api, "API-19", "Which requests are the slowest", "report", 131, 840, "Three requests take most of the time, all of them of the catalogue."),
  ended(shop, "SHO-35", "Load the photos of the catalogue faster", "production", 154, 2820, "Each photo comes at the size it is shown, and not whole.", { pull: "acme/shop#139", additions: 203, deletions: 67, files: 9 }),
];

const settled = done
  .filter((d) => d.kind === "production")
  .slice(0, 2)
  .map((d) => ({ title: d.title, project: d.project, task: d.task, how: "merged", at: d.ended }));
const board = (more) => ({ ideas, issues, working: [], waiting: [], ended: done, resolved: settled, ended_yesterday: 6, github: { state: "" }, linear: { state: "" }, ...more });
export const day = board({ issues: [totalIssue, ...issues], working: [filters, payment, delivery], waiting: [asks, pagerPull] });

const gates = (passed = true) => [
  { name: "types", passed: true, output: "tsc --noEmit: no errors" },
  { name: "lint", passed: true, output: "eslint: 0 problems" },
  { name: "test", passed, output: "Test files  38 passed (38)\nTests       214 passed (214)" },
];
const points = [
  { point: "A screenshot shows the total in the cart", files: ["cart-total.png"] },
  { point: "A test covers an empty cart", files: ["empty-cart.png", "test-run.txt"] },
];
const shots = (task, round, names) => names.map((name) => ({ name, kind: /png$/.test(name) ? "image" : "log", size: 48_000, url: evidence(task, round, name) }));

const first = {
  number: 1,
  machine: "studio",
  turns: 14,
  agent_said: "The cart now shows the total.",
  gates: gates(),
  review: {
    approved: false,
    summary: "The total is right with items in the cart. An empty one still needs work.",
    findings: [{ file: "src/cart/Total.tsx", line: 18, severity: "major", problem: "An empty cart shows a total of 4.90 €: delivery is added even when there is nothing to send." }],
  },
};
const second = {
  number: 2,
  machine: "studio",
  turns: 6,
  agent_said: "An empty cart now says 0.00 €, and a test covers it.",
  gates: gates(),
  tried: true,
  evidence: shots(total, 2, ["cart-total.png", "empty-cart.png", "test-run.txt"]),
  proofs: points,
  review: { approved: true, summary: "Both points are met. Delivery is only added when there is something to send, and the new test fails without the fix." },
};

const task = {
  id: total,
  repo: "acme/shop",
  source: "acme/shop",
  issue: "SHO-42",
  issue_kind: "kamar",
  task: "Show the total before checkout",
  asked: "Show the total before checkout\n\nPeople reach the payment without knowing what they will pay.\n\nDone when:\n- A screenshot shows the total in the cart\n- A test covers an empty cart",
  wants_pr: true,
  created: ago(60),
  machine: "studio",
  branch: "kamar/" + total,
  gates: ["types", "lint", "test"],
};
const pull = {
  pull: "acme/shop#142",
  title: "Show the total before checkout",
  author: "kamar",
  state: "open",
  created: ago(0),
  url: "https://github.com/acme/shop/pull/142",
  head_sha: "5d1f0c7",
  head: "kamar/" + total,
  base: "main",
  body: "",
  task: total,
  files: 4,
  additions: 96,
  deletions: 14,
  files_touched: [
    { path: "src/cart/Cart.tsx", status: "modified", additions: 21, deletions: 9 },
    { path: "src/cart/Total.tsx", status: "added", additions: 34, deletions: 0 },
    { path: "src/cart/Total.test.tsx", status: "added", additions: 33, deletions: 0 },
    { path: "src/cart/cart.css", status: "modified", additions: 8, deletions: 5 },
  ],
  brief_status: "fresh",
  brief: {
    summary: "The cart adds up its items and delivery, and shows the total above the checkout button.",
    why: "People reached the payment without knowing what they would pay.",
    risks: [{ level: "low", area: "cart", what: "Vouchers are still taken off at the payment, so the total does not count them" }],
    check: ["The total of a cart with two of the same item"],
    read_commit: "5d1f0c7",
  },
};
const notes = {
  knew: [
    { path: "projects/shop/prices-in-cents.md", title: "Prices are kept in cents: divide only to show them", kind: "pitfall", said: "helped" },
    { path: "me/amounts.md", title: "Amounts go with two decimals and the currency after", kind: "preference", said: "helped" },
  ],
};
const finished = { task: { ...task, state: "done", started: ago(24), ended: ago(0), pr: pull.url, pr_state: "open", round: 2, can_go_on: true, rounds: [first, second], cost: { usd: 1.84, parts: [] } }, pull, own: true, counts: true, notes };
// The question of the inbox, which is open from the start.
const asked = {
  task: {
    ...task,
    id: asks.task,
    issue: asks.issue,
    task: asks.title,
    asked: asks.title,
    machine: asks.machine,
    branch: "kamar/" + asks.task,
    state: "waiting",
    started: ago(41),
    ended: asks.since,
    round: 1,
    can_go_on: true,
    rounds: [{ number: 1, machine: asks.machine, turns: 9, agent_said: "The button and the file are done. Only the dates are left." }],
    question: asks.question,
    decision: {
      question: asks.question,
      recommended: asks.recommended,
      options: asks.options,
    },
  },
};
export const works = { [total]: finished, [asks.task]: asked };

// The brain: the notes of each folder, by their short names, the latest first in each type.
const folders = [
  {
    place: "me",
    about: ["how you like texts, amounts and pull requests"],
    preference: ["Amounts with two decimals", "One thing per pull request", "Plain words in every text", "Both themes in screenshots", "Short commit messages", "No pop-ups", "Dates with the month's name", "Buttons say what they do"],
    decision: ["English in the code"],
  },
  {
    place: "project",
    project: shop.project,
    about: ["the cart", "the catalogue", "photos"],
    pitfall: ["Prices kept in cents", "Delivery only with items", "Vouchers off at payment", "Photos turned by the camera", "Search ignores accents", "Old carts lose their sizes", "Safari drops the session", "Stock read twice", "Filters lost going back", "Fonts late on phones", "Empty cart breaks checkout", "Sale prices end at midnight", "Long names push the price"],
    decision: ["Pages count from one", "Cart kept on the device", "Photos served as WebP", "No account to buy", "One checkout page", "Sizes come from the API", "Filters go in the address"],
    preference: ["Cards with one button"],
    other: ["See an email without sending", "Where the theme lives", "How photos are cut"],
  },
  {
    place: "project",
    project: api.project,
    about: ["payments", "orders", "the database"],
    pitfall: ["The bank pays twice", "Refunds need the first charge", "Orders lock their rows", "Slow report without index", "Tests share one database", "Retries send two emails", "Tax rounds per line", "Old keys still open", "Exports stop at midnight"],
    decision: ["Every date in UTC", "Money as whole numbers", "Errors carry a code", "Webhooks wait in a queue", "Orders are never deleted", "One migration per change", "Pages by cursor", "Logs without customer data"],
    other: ["Try a payment locally", "Restore a backup"],
  },
];
// Each of these is linked with those after it.
const tied = [
  ["Prices kept in cents", "Money as whole numbers", "Amounts with two decimals", "Tax rounds per line", "Vouchers off at payment", "Delivery only with items", "Sale prices end at midnight", "Long names push the price"],
  ["The bank pays twice", "Webhooks wait in a queue", "Refunds need the first charge", "Try a payment locally", "Retries send two emails", "Orders are never deleted"],
  ["Cart kept on the device", "Old carts lose their sizes", "Safari drops the session", "Empty cart breaks checkout", "No account to buy", "Delivery only with items"],
  ["One checkout page", "No account to buy", "Vouchers off at payment", "Empty cart breaks checkout", "Buttons say what they do"],
  ["Every date in UTC", "Sale prices end at midnight", "Exports stop at midnight", "Dates with the month's name"],
  ["Orders lock their rows", "Stock read twice", "Orders are never deleted", "Slow report without index", "The bank pays twice"],
  ["Pages count from one", "Pages by cursor", "Filters go in the address", "Filters lost going back"],
  ["Photos served as WebP", "Photos turned by the camera", "How photos are cut"],
  ["Sizes come from the API", "Old carts lose their sizes", "Stock read twice"],
  ["Money as whole numbers", "Tax rounds per line", "Refunds need the first charge"],
  ["Retries send two emails", "See an email without sending"],
];
const kinds = ["pitfall", "decision", "preference", "other"];
const counts = (of) => Object.fromEntries(kinds.map((k) => [k, of.reduce((n, f) => n + (f[k]?.length ?? 0), 0)]));
// Its types take turns, so that a folder has them mixed.
const items = folders.flatMap((f, i) =>
  kinds
    .flatMap((kind) => (f[kind] ?? []).map((short, at) => ({ kind, short, late: (at + 0.5) / f[kind].length })))
    .sort((a, b) => a.late - b.late)
    .map(({ kind, short }) => ({ path: `${f.project ? "projects/" + f.project : "me"}/${short.toLowerCase().replace(/[^a-z]+/g, "-")}.md`, title: short, short, kind, in: [i] })),
);
const placeOf = (short) => {
  const at = items.findIndex((n) => n.short === short);
  if (at < 0) throw new Error("no note is called " + short);
  return at;
};
export const brain = {
  vault: true,
  today: now.toISOString().slice(0, 10),
  learns: true,
  notes: items.length,
  used: 318,
  since: "2026-01-12",
  cards: folders.map((f) => ({ place: f.place, project: f.project, about: f.about, notes: items.filter((n) => folders[n.in[0]] === f).length, kinds: counts([f]) })),
  kinds: counts(folders),
  items,
  links: tied.flatMap(([one, ...others]) => others.map((other) => [placeOf(one), placeOf(other)])),
};

// The story of the recording: what kamar answers at each step, how far on its clock is and how long the step is shown.
const waits = [asks];
const others = [filters];
const at = (minutes) => new Date(now.getTime() + minutes * 60_000);
const doing = (tool, detail) => ({ kind: "tool", tool, detail });
const step = (minutes, ms, card, rounds = []) => {
  const running = work(shop, total, "SHO-42", task.task, totalGist, { since: now.toISOString(), ...card });
  return {
    time: at(minutes),
    ms,
    board: board({ issues, working: card.state === "queued" ? [...others, running] : [running, ...others], waiting: waits }),
    works: { [total]: { task: { ...task, state: running.state, started: now.toISOString(), phase: running.phase, round: running.round ?? 1, rounds }, doing: running.doing, lines: { additions: running.additions, deletions: running.deletions } } },
  };
};
export const story = {
  before: { time: at(0), ms: 1300, board: board({ issues: [totalIssue, ...issues], working: others, waiting: waits }), works },
  queued: step(0, 900, { state: "queued" }),
  made: [
    step(0.4, 900, { phase: "work", round: 1, doing: doing("Read", "src/cart/Cart.tsx") }),
    step(2.2, 900, { phase: "work", round: 1, additions: 34, doing: doing("Write", "src/cart/Total.tsx") }),
    step(4.7, 900, { phase: "work", round: 1, additions: 63, deletions: 9, doing: doing("Edit", "src/cart/Cart.tsx") }),
    step(6.1, 900, { phase: "gates", round: 1, additions: 63, deletions: 9 }),
    step(8.3, 1100, { phase: "review", round: 1, additions: 63, deletions: 9, doing: doing("Read", "src/cart/Total.tsx") }),
  ],
  returned: step(9.6, 3000, { phase: "work", round: 2, additions: 71, deletions: 9, doing: doing("Edit", "src/cart/Total.tsx") }, [first]),
  approved: { time: at(17.8), ms: 3000 },
  proof: { ms: 3600 },
  pulled: { ms: 3200 },
};
const last = { ...finished, task: { ...finished.task, started: now.toISOString(), ended: at(17.7).toISOString() }, pull: { ...pull, created: at(17.7).toISOString() } };
Object.assign(story.approved, { board: board({ issues, working: others, waiting: [{ ...totalPull, since: at(17.7).toISOString() }, ...waits] }), works: { ...works, [total]: last } });
