# The pictures of the README

What someone sees of kamar in the repository's README before installing it: a recording of an issue that becomes a pull
request, the board, a finished work with its proof and the Brain, each in light and dark, and of a phone on a narrow
screen. They are in `docs/assets/`.

## Sub-features

- `demo`: an issue dragged to Running, its agent at work, what the reviewer said in two rounds, the proof and the pull
  request on the board. On a phone, which has no dragging, it starts from the issue's menu.
- `board`: two works running and one queued, a question with options and a pull request that wait, and four finished. A
  phone shows one column at a time: those that wait and the last finished.
- `work`: a pull request to review, with its checks, its photos and what it had to show.
- `brain`: whose the notes are, and those of today and yesterday.

## How to get to it (user POV)

- The README on GitHub, which picks among the four of each with `<picture>`, by the theme and the width of the screen.

## Driving it with verify-kamar

Preconditions: none. It needs no launch, and takes nothing of one that runs: it builds `ui/` and serves it by itself.
- **All of them.** `$V readme` writes the 16 files in half a minute and says what each weighs. Run twice, it leaves the same
  files: `git status --short docs/assets` says nothing when the app did not change.
- **Some of them.** `$V readme '^board'`, a regular expression over `<name>[-phone]-<theme>`.
- **What they say.** `bin/readme-data.mjs` has the answers of kamar's API, all made up, with the steps of the recording and
  how long each is shown; `bin/readme-shop.html` is the shop in the photos.
- **Look at them.** Each one at the size GitHub gives it, some 830 px wide on a computer and 358 on a phone: every word has
  to be read. The recording stays between 15 and 25 seconds and under 3 MB, and all of them under 8 MB.

## Gotchas

- This file is not `readme.md`: on a disk that ignores case, as those of macOS and Windows, that is the index, `README.md`.
- Chromium starts here with no sandbox, as it only opens this app, so it also goes where the system does not allow one.
- The answers do not come from kamar: when one changes its shape in `ui/src/data`, change it in `bin/readme-data.mjs` too, or
  the picture is of a page kamar no longer draws.
- What a page asks for behind and no picture shows, such as the other pages of the bar, is answered 404 and listed at the end.
- The app shows a photo of the shop some 200 px wide, and cut: the shop is photographed at that width, so its letters are as
  large as the app's. A wider window makes them too small to read in the README.
- On the board, the head of «Waits for you» takes two lines in any window under some 1600 px, as its column is narrower than
  260 px there. It is the app's, and a picture that wide could not be read.
- The page's clock is set, so the hours are the same every day. A step waits for its counters to tick.
- Headless Chromium does not draw the card that is dragged: the script moves a copy of it.
- `playwright-core` and `sharp` go together in `~/.cache/verify-kamar/node`: npm would take out the one it is not asked for.
- The letters are the app's, but those of paths are the system's fixed-width ones: another computer may draw those apart.
