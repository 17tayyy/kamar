# The pull requests of the new app

The page at `/pulls` of the new app: every pull request in one group, by what it waits for, and the merged ones by day.
It is drawn from one answer, `GET /api/prs`; the days before come from `GET /api/prs/merged?before=…` on going down.

## Sub-features

- `pulls-groups`: those that wait for the user, other people's with the robots' in a line that unfolds, those kamar goes on
  with, and the merged ones. A group with nothing is not there.
- `pulls-open`: a row opens its work beside the list, as [a work beside the board](./new-work.md); `J` and `K` go through
  the whole list as it is seen. An address of before, `/pulls/<owner>/<name>/<n>`, opens it here too.
- `pulls-merge`: one button, «Merge». A draft goes in with one press; one whose checks run is left to go in once they
  pass, and that can be taken off.
- `pulls-talk`: the Conversation tab: read it, comment, approve and ask for changes.
- `pulls-filter`: words, repository, author and those closed without merging, in all that kamar keeps.
- `pulls-menu`: right click or a long press: merge, open on GitHub and copy the link.

## How to get to it (user POV)

- With the new app on, «PRs» in the bar, or its tab on a phone.
- A link to a pull request, from a notification or the board.

## Driving it with verify-kamar

Preconditions: the new app on, as in [the board](./new-board.md); `ON="goto=/ click=[role=switch] wait=[data-board]"`.
Merging, commenting and approving need a GitHub: `$V launch --github`. The rest works with the seed.

- The handles: `[data-prs]`; `[data-group=yours|others|working|merged|closed]`; `[data-pr="<task id>"]` or
  `[data-pr="<owner>/<name>/<n>"]`, with `[data-line]` for its sentence; `[data-bots]`; `[data-review]`; `[data-day]`;
  `[data-older]`; `[data-filter-button]`, `[data-filter]` and `[data-unfilter]`; `[data-does=merge|github|link]` in a menu;
  `[data-work-tab=talk]` and `[data-talk-does=comment|approve|changes]`; `[data-deed=merge|hold|sure]`; `[data-confirm]`.
- **The groups.** `VK_SIZE=1440x900 $V browse pulls $ON "goto=/pulls" "wait=[data-prs]" "wait=[data-group=merged]"`, and
  `$V api GET /api/prs` has the same numbers in each group.
- **Open one and pass.** `"click=[data-group=others] [data-pr]" "wait=[data-panel=work]" press=j press=k press=Escape
  "gone=[data-panel=work]"`.
- **Merge a draft.** `"click=[data-group=yours] [data-pr]" "click=[data-deed=merge]"`: the row goes at once to the head of
  `[data-group=merged]`, and `$V api GET /api/prs` says so too.
- **The filter.** `"click=[data-filter-button]" "click=[data-filter] input[type=checkbox]" "wait=[data-group=closed]"
  "click=[data-unfilter]" "gone=[data-group=closed]"`.
- **An address of before.** `"goto=/pulls/verify-kamar-seed/demo/8?tab=changes" "wait=[data-work-tab=changes][aria-selected=true]"`.
- **Beside the mockup.** `VK_LOCALE=es-ES`, at `1440x900` and `390x844`, in `VK_SCHEME=light` and `dark`.

## Gotchas

- These recipes are written from the code and its tests, and are still to be driven once from start to end.
- `kamar` holds a merge or a close for ten minutes until it reads GitHub again: `GET /api/prs` may say merged before
  `GET /api/pulls` does.
- What cannot be done with the GitHub double is in `internal/api/prs_test.go` and `ui/src/app/Prs.test.tsx`.
