import { boardHome } from "~/data/whole";
import { hasPage, ownAddress } from "~/router";

const split = (address: string) => {
  const [page, search] = address.split("?");
  return { page, all: new URLSearchParams(search) };
};
const written = (page: string, all: URLSearchParams) => page + (all.size ? "?" + all.toString().replaceAll("%2F", "/").replaceAll("%3A", ":") : "");

// cameFrom is the page a work opened from on the whole page, which closing it goes back to. Its address has it for a reload
// to leave it the same.
export function cameFrom(address: string): string | undefined {
  const from = ownAddress(split(address).all.get("from"));
  return from && hasPage(from) ? from : undefined;
}

// largeFrom is the address of a work of the board on the whole page, from the one at at. Another opened from it goes back to
// where the first did.
export function largeFrom(to: string, at: string): string {
  const { page, all } = split(to);
  if (page !== boardHome) return to;
  const from = split(at);
  // The same one beside a page is not to be closed twice.
  if (from.all.get("work") === all.get("work")) for (const k of ["work", "in", "review", "tab"]) from.all.delete(k);
  all.set("from", cameFrom(at) ?? written(from.page, from.all));
  return written(page, all);
}

// asLarge has another work open as the one at at is, and notLarge leaves it beside the board.
export function asLarge(to: string, at: string): string {
  return cameFrom(at) ? largeFrom(to, at) : to;
}
export function notLarge(address: string): string {
  const { page, all } = split(address);
  all.delete("from");
  return written(page, all);
}
