// The color of a label comes from its name alone, so that it is the same everywhere and nobody chooses it.
const tones = ["text-app-violet", "text-app-blue", "text-app-green", "text-app-amber", "text-app-red"];

export function toneOf(label: string): string {
  let n = 0;
  for (const c of label.trim().toLowerCase()) n = (n * 31 + c.codePointAt(0)!) % 9973;
  return tones[n % tones.length];
}
