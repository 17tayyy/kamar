// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { clsx, type ClassValue } from "clsx";
import { extendTailwindMerge } from "tailwind-merge";

// These are font sizes of this theme, which tailwind-merge would take for colors.
const sizes = ["text-2xs", "text-app", "text-app-sm", "text-app-xs", "text-app-2xs", "text-app-touch", "text-app-title", "text-app-project"];
const merge = extendTailwindMerge({ extend: { classGroups: { "font-size": sizes } } });

export function cn(...inputs: ClassValue[]) {
  return merge(clsx(inputs));
}
