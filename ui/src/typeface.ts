// The most the first page waits for its typeface, in milliseconds.
export const typefaceWait = 400;

// typefaceReady ends once the typeface of the app is there to draw with. It is asked for before there is text: were it to
// come after, its other widths would move what is drawn. A browser that has it already waits nothing, and one that takes
// long, cannot get it or does not say goes on without it.
export async function typefaceReady(): Promise<void> {
  const late = new Promise((done) => setTimeout(done, typefaceWait));
  try {
    await Promise.race([document.fonts?.load('1em "Inter Variable"'), late]);
  } catch {
    // The page is drawn with the next typeface of its list.
  }
}
