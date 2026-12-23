# A work beside the board

A task with its pull request, or someone else's pull request, open at the right of the new app's board, at
`/?work=<task id>` or `/?work=<owner>/<name>/<number>`. It is drawn from one answer, `GET /api/work/…`.

## Sub-features

- `work-open`: a card opens it; `F` gives it the whole page, `J` and `K` pass along its column, `Esc` closes it.
- `work-tabs`: Summary, Proofs, Rounds, Changes and Session, only those with something.
- `work-foot`: what can be done with it, by its state.
- `work-review`: «Go through them», over what waits, opens it one at a time; what is decided gives way to the next.
- `work-secret`: the key a task lacks, written in its field.
- `work-code`: a change of thousands of lines, drawn in blocks as they come near. The seeded `big` has one.

## Driving it with verify-kamar

- It opens as the board does, with the new app on: see [the board](./new-board.md).
- The handles: `[data-panel=work]`, with `data-work` and `data-wide`; `[data-work-tab=summary|proofs|rounds|changes|session]`;
  `[data-option=<n>]`; `[data-deed=start|tell|stop|answer|secret|merge|sure|ready|changes|send|resume]`; `[data-confirm]`;
  `[data-file="<path>"]`; `[data-slot=review]`.
- Merging needs a GitHub: `$V launch --github`, or the tests of `ui/src/app/WorkPanel.test.tsx`.
