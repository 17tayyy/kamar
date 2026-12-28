// What Settings shows of each of kamar's own settings, and how its search finds them. Nothing here touches the page,
// so that it can be tested on its own; the words of the interface come from the page.

// plain is a text for searching: lowercase, without accents.
export function plain(s: string): string {
  return s
    .normalize("NFD")
    .replace(/\p{Diacritic}/gu, "")
    .toLowerCase();
}

// anchor is the id of a setting's row on its page.
export function anchor(key: string): string {
  return "opt-" + key.replace(/\./g, "-");
}
