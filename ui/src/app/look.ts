// The looks the frame's parts share, by the tokens of index.css. On a phone everything pressed is at least 44 px high.
export const row =
  "flex h-app-row pointer-coarse:min-h-10 w-full min-w-0 shrink-0 cursor-pointer items-center gap-2.5 rounded-app-row px-2 text-start text-app-mut hover:bg-app-hov hover:text-app-fg aria-[current=page]:bg-app-sel aria-[current=page]:font-medium aria-[current=page]:text-app-fg aria-pressed:bg-app-sel aria-pressed:font-medium aria-pressed:text-app-fg [&>svg]:size-4 [&>svg]:shrink-0";

export const iconButton = "grid size-7 shrink-0 cursor-pointer place-items-center rounded-app-badge text-app-mut hover:bg-app-hov hover:text-app-fg [&>svg]:size-4";

export const touchButton = "grid size-app-touch shrink-0 cursor-pointer place-items-center rounded-app-row text-app-mut active:bg-app-hov [&>svg]:size-4.75";

export const badge = "grid h-4.5 min-w-4.75 shrink-0 place-items-center rounded-full bg-app-blue px-1.5 font-medium text-app-sm text-app-bg tabular-nums";

// What moves in the app moves in one way, by the animations of index.css, and not at all for who asks for less of it. rise
// is for a page or what is new in the place of something else, glide for what goes from a place to another, and draws and
// grows for a chart as its page opens: a line or a bar from its start, and a bar that stands from its foot.
const still = " motion-reduce:animate-none";
export const rise = "animate-app-in" + still;
export const enters = "animate-app-enter" + still;
export const leaves = "pointer-events-none animate-app-leave" + still;
export const draws = "animate-app-draw" + still;
export const grows = "animate-app-grow" + still;
export const glide = "transition-all duration-280 ease-app motion-reduce:transition-none";

// glideTime and glideEase are those of glide, for what is drawn on a canvas: the curve is --ease-app of index.css.
export const glideTime = 280;
export function glideEase(t: number): number {
  const along = (u: number, a: number, b: number) => 3 * a * u * (1 - u) ** 2 + 3 * b * u * u * (1 - u) + u ** 3;
  let [low, high] = [0, 1];
  for (let i = 0; i < 18; i++) {
    const mid = (low + high) / 2;
    if (along(mid, 0.22, 0.24) < t) low = mid;
    else high = mid;
  }
  return t >= 1 ? 1 : along((low + high) / 2, 0.9, 1);
}

// aside is where what is open goes: over all of a phone, in all the room the page leaves it, or beside the page. In the brain
// it goes in the middle, between the folders and the graph. Over the board, which moves nothing for it, it is a card that floats.
const inVault = "[[data-vault]_&]:w-auto [[data-vault]_&]:min-w-0 [[data-vault]_&]:flex-1 [[data-vault]_&]:border-s-0 ";
const floats =
  "[[data-over]_&]:absolute [[data-over]_&]:inset-y-2 [[data-over]_&]:end-2 [[data-over]_&]:z-30 [[data-over]_&]:overflow-hidden [[data-over]_&]:rounded-app-main [[data-over]_&]:border [[data-over]_&]:border-app-line2 [[data-over]_&]:shadow-app-over";
export const aside = (phone: boolean, full: boolean) =>
  phone
    ? "fixed inset-0 z-40 text-app animate-app-over" + still
    : full
      ? "@container flex-1"
      : "w-app-aside shrink-0 border-app-line border-s animate-app-side " + inVault + floats + still;

// Beside a list, a text starts where the top over it does, and ends where its foot does if it has nothing at its side.
export const splitText = "[[data-split]_&]:mx-0 @max-[860px]:[[data-split]_&]:max-w-none";

// With all the room, what is open is a page: its text in a column to be read, over what can be done with it, and its data at
// its side, or under it where they do not fit beside. At its side they stay while the text goes by, and go by on their own
// where they are taller than the page. The room of the bar of the scroll is kept, for them not to move with what the text has.
export const roomyBody = "items-start [scrollbar-gutter:stable] @max-[860px]:flex-col";
const column = "mx-auto w-full max-w-app-text px-8 ";
export const roomyText = column + "pt-9 @max-[860px]:flex-none [[data-split]_&]:pt-3 " + splitText;
export const roomyFoot = column + splitText;
export const roomySide =
  "sticky top-0 h-full w-app-rail shrink-0 overflow-y-auto border-app-line border-s px-5 py-5 [&>h3:first-child]:mt-0 @max-[860px]:static @max-[860px]:mx-auto @max-[860px]:h-auto @max-[860px]:w-full @max-[860px]:max-w-app-text @max-[860px]:border-0 @max-[860px]:px-8 " +
  splitText;

// box holds the rows of a list, item is one of them, and heading goes over it.
export const box = "overflow-hidden rounded-app-main border border-app-line bg-app-card shadow-app";
export const item = "flex min-h-10 w-full items-center gap-2.5 border-app-line border-t px-4 py-2 first:border-t-0 phone:min-h-app-touch";
export const heading = "mt-7 mb-2.25 flex flex-wrap items-center gap-x-2 gap-y-0.5 font-semibold";

// reviewLink goes through what waits, over the list that has it.
export const reviewLink = "flex h-6 phone:h-app-touch shrink-0 items-center rounded-app-badge px-2 font-medium text-app-fg2 text-app-sm hover:bg-app-hov hover:text-app-fg";

// headline is the title of what is open beside a page, larger where that takes all of it.
export const headline = "text-pretty font-semibold text-app-xl wrap-anywhere [[data-wide]_&]:text-app-2xl";

// menu is what can be done with something, over the page, and the rows in it.
export const menu =
  "fixed z-[130] flex max-h-[70vh] min-w-55 max-w-[calc(100vw-16px)] flex-col overflow-auto rounded-app-main border border-app-line bg-app-card p-1 text-app text-app-fg shadow-app-pop [&_svg]:size-3.5 [&_svg]:shrink-0 [&_svg]:text-app-mut phone:[&_svg]:size-4.5 " +
  "[&_[role^=menuitem]]:flex [&_[role^=menuitem]]:h-app-row [&_[role^=menuitem]]:w-full [&_[role^=menuitem]]:cursor-pointer [&_[role^=menuitem]]:items-center [&_[role^=menuitem]]:gap-2.5 [&_[role^=menuitem]]:rounded-app-row [&_[role^=menuitem]]:px-2 [&_[role^=menuitem]]:text-start [&_[role^=menuitem]]:outline-none [&_[role^=menuitem]]:hover:bg-app-hov [&_[role^=menuitem]]:focus-visible:bg-app-hov phone:[&_[role^=menuitem]]:h-app-touch phone:[&_[role^=menuitem]]:gap-3";

// choices is the list that a field of a few choices opens, with the look of a menu.
export const choices =
  "rounded-app-main border-app-line! bg-app-card! text-app text-app-fg shadow-app-pop dark:shadow-app-pop [&_[role=menuitemradio]]:min-h-app-row [&_[role=menuitemradio]]:rounded-app-row [&_[role=menuitemradio]]:text-app [&_[role=menuitemradio]]:text-app-fg [&_[role=menuitemradio]]:data-highlighted:bg-app-hov phone:[&_[role=menuitemradio]]:min-h-app-touch";

// notices is what says that something was done, over the page.
export const notices =
  "[&>div]:rounded-app-card [&>div]:border-app-line [&>div]:bg-app-card [&>div]:text-app [&>div]:text-app-fg [&>div]:shadow-app-pop [&_button]:rounded-app-badge phone:[&>div]:min-h-app-touch";

export const popRow =
  "flex h-app-touch w-full min-w-0 cursor-pointer items-center gap-3 rounded-app-row px-2 text-start text-app active:bg-app-hov aria-pressed:bg-app-sel [&>svg]:size-4.5 [&>svg]:shrink-0 [&>svg]:text-app-mut";

export const focus = "outline-none focus-visible:outline-2 focus-visible:outline-app-blue focus-visible:outline-offset-1";

const pressed =
  "flex h-8 min-w-0 cursor-pointer items-center justify-center gap-1.5 whitespace-nowrap rounded-app-row px-3 font-medium disabled:cursor-default disabled:opacity-42 phone:h-app-touch [&>svg]:size-3.5";
export const mainButton = pressed + " bg-app-primary text-app-primary-fg hover:opacity-88";
export const plainButton = pressed + " border border-app-line bg-app-card shadow-app hover:border-app-line2";

// smallButton goes beside a text, and changes what it says.
export const smallButton =
  "flex h-7 min-w-0 max-w-full cursor-pointer items-center gap-1.5 rounded-app-row border border-app-line bg-app-card px-2.5 font-medium text-app-md shadow-app hover:border-app-line2 disabled:cursor-default disabled:opacity-42 phone:h-app-touch phone:px-3 [&>svg]:size-3.5 [&>svg]:shrink-0";

// keycap is a key beside what it does, where there is a keyboard.
export const keycap = "grid h-4.25 min-w-4.25 shrink-0 place-items-center rounded-app-mark px-1 font-sans text-app-sm text-app-mut phone:hidden";

// field is where something is written.
export const field =
  "block w-full resize-none rounded-app-row border border-app-line bg-app-card px-2.75 py-2 leading-normal outline-none placeholder:text-app-mut focus:border-app-mut phone:text-base";

// severityChip is how much a finding matters, by its color.
export const severityChip = (severity: string) =>
  "shrink-0 rounded-app-badge px-1.5 py-0.5 font-medium text-app-sm " +
  (["blocker", "major"].includes(severity) ? "bg-app-red-soft text-app-red" : severity === "minor" ? "bg-app-amber-soft text-app-amber" : "bg-app-gray-soft text-app-fg2");

// prose is a text someone wrote, as large as what is around it.
export const prose = "wrap-anywhere text-[length:inherit] text-app-fg2 leading-[1.55] [&_p]:my-0 [&_p+p]:mt-2";
