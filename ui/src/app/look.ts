// The looks the frame's parts share, by the tokens of index.css. On a phone everything pressed is at least 44 px high.
export const row =
  "flex h-app-row pointer-coarse:min-h-10 w-full min-w-0 shrink-0 cursor-pointer items-center gap-2.25 rounded-app-row px-2 text-start font-medium text-app-fg2 hover:bg-app-hov aria-[current=page]:bg-app-sel aria-[current=page]:text-app-fg aria-pressed:bg-app-sel aria-pressed:text-app-fg [&>svg]:size-4 [&>svg]:shrink-0 [&>svg]:text-app-mut aria-[current=page]:[&>svg]:text-app-fg";

export const iconButton = "grid size-7 shrink-0 cursor-pointer place-items-center rounded-app-badge text-app-mut hover:bg-app-hov hover:text-app-fg [&>svg]:size-4";

export const touchButton = "grid size-app-touch shrink-0 cursor-pointer place-items-center rounded-app-row text-app-mut active:bg-app-hov [&>svg]:size-4.75";

export const badge = "grid h-4.25 min-w-4.75 shrink-0 place-items-center rounded-app-badge bg-app-green-soft px-1.25 font-semibold text-2xs text-app-green tabular-nums";

// box holds the rows of a list of a page, and heading goes over it.
export const box = "overflow-hidden rounded-app-card border border-app-line bg-app-card shadow-app";
export const heading = "mt-7 mb-2.25 flex flex-wrap items-center gap-x-2 gap-y-0.5 font-semibold phone:text-app-touch";

// reviewLink goes through what waits, over the list that has it.
export const reviewLink = "flex h-6 shrink-0 items-center rounded-app-badge px-2 font-medium text-app-fg2 text-app-sm hover:bg-app-hov hover:text-app-fg";

// headline is the title of what is open beside a page, larger where that takes all of it.
export const headline = "text-pretty font-semibold text-lg leading-[1.32] tracking-[-.016em] wrap-anywhere [[data-wide]_&]:text-[22px]";

export const popRow =
  "flex h-app-touch w-full min-w-0 cursor-pointer items-center gap-3 rounded-app-badge px-2 text-start font-medium text-app-touch active:bg-app-hov aria-pressed:bg-app-sel [&>svg]:size-4.5 [&>svg]:shrink-0 [&>svg]:text-app-mut";

export const focus = "outline-none focus-visible:outline-2 focus-visible:outline-app-on focus-visible:outline-offset-1";

const pressed =
  "flex h-8 min-w-0 cursor-pointer items-center justify-center gap-1.5 whitespace-nowrap rounded-app-row px-3 font-medium disabled:cursor-default disabled:opacity-42 phone:h-app-touch phone:text-app-touch [&>svg]:size-3.5";
export const mainButton = pressed + " bg-app-primary text-app-primary-fg hover:opacity-88";
export const plainButton = pressed + " border border-app-line bg-app-card hover:bg-app-hov";
