// marked is code, or words between * or _; those inside a word or a name, as in pull_answers, are part of it.
const marked = /(`+)(.+?)\1|(?<![\p{L}\p{N}*_])(\*{1,3}|_{1,3})(?=\S)((?:`[^`]+`|[^`])+?)(?<=\S)\3(?![\p{L}\p{N}*_])/gu;

const unmarked = (md: string): string => md.replace(marked, (_, _ticks, code?: string, _mark?: string, words?: string) => code ?? unmarked(words!));

// open is a mark that what a title was cut at left with no other to close it.
const open = /(?<![\p{L}\p{N}*`])(?:`+|\*{2,3})(?=[^\s*`][^*`]*…$)/u;

// plain is a line of markdown as plain text: without its marks, and with what it names as it is written.
export function plain(md: string): string {
  const lines = md.replace(/^[ \t]*(?:(?:#{1,6}|>|\*)[ \t]+)+/gm, "");
  return unmarked(lines.replace(/\[([^\]]*)\]\([^)]*\)/g, "$1"))
    .replace(open, "")
    .trim();
}
