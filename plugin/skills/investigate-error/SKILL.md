---
name: investigate-error
description: "Find out why an error of the user's software happened, with evidence, and fix nothing: sift it, gather proof from the tracker, the code of its release, the logs and the services outside, class it, weigh its impact, and write a report whose first line is the verdict. Works for any error tracker, cloud, language and repository. Use when the user asks to look at an error in production, an issue of their error tracker, or why something failed for a customer."
---

# Investigate an error

Find out what happened and why, with evidence for every claim. Change nothing: no code, no data, no state of any
service. What you deliver is a report a person can act on, or decide not to.

What is particular to each repository (where its logs are, how to read its data, which services it talks to, which
incidents keep coming back) is not in this method: it is in the repository's notes and docs. Read them first: search
the brain with `kamar note search <words>` (the error's title, its route, the service, "logs", "incident"), and read
the repository's README, docs and runbooks. When you needed a recipe that was not written down, such as how to reach
the logs of a service, propose it as a note at the end of your report, so that the next investigation finds it.

## 1. Sift before digging

Answer each of these from the tracker's data before you open the code. Each answer can end the investigation early.

- **Real or a test?** An environment such as test, staging, local or ci; a title, message or release that says test,
  example or dummy; a user or account that is a known test one. A test error is classed as such, not fixed.
- **One incident or several?** Look at the other issues first seen in the same window of time. Several issues that
  start together are often one incident seen at several layers. An issue that only wraps another one (a "task
  failed" or "job error" around the real exception) is that other issue: find it, and investigate it instead.
- **Already known?** A linked issue in the work tracker, an open pull request, or a fix already on the base branch but
  not deployed: compare the release of the event with `git log` of the base branch (`git log <release>..origin/<base>`
  over the files involved). A fix merged after the release the event ran is "already fixed", waiting to deploy.
- **A regression?** If it was resolved before and came back, find what changed between the release it was resolved in
  and the first release it came back in.
- **Still happening?** Its last event, and its rate: a burst that stopped, a steady trickle, or growing.
- **Who does it hit?** The environment, the accounts or organizations, how many users, the route or job.

## 2. Evidence, never assumptions

- **The tracker's whole context and several events, not only the last.** Read the events' tags, request, user,
  breadcrumbs and stack, and look for what they have in common (one account, one route, one release, one browser, one
  time of day) and for what differs.
- **The code as it was in the event's release**, not as it is on the base branch: `git show <release>:<path>`, or
  `git log -1 --before=<time of the event>` when releases are not tags. The base branch may already differ.
- **The logs of each service at that time.** Follow the request id, trace id or correlation id from one service to the
  next, and read what each one logged around the event. How to reach the logs is in the repository's notes.
- **Data only to read, and only as the notes say.** Never a query that writes, locks or loads a production database.
- **A service outside**: when another company's service took part (an API that refused, a payment that failed, a
  message that bounced), read its documentation or its status page for that exact error code and message, and quote
  it with its link.
- **What changed** between the last good release and the first bad one: the commits, the configuration, the
  dependencies, the infrastructure.
- **Reproduce it when it pays**, with the repository's verification skill or its tests, on your own machine or a
  staging environment. Never against production.

## 3. Class it

Put it in exactly one of these classes, the one the evidence supports:

| Class | What it means |
|---|---|
| `our-bug` | a fault in our code |
| `mishandled-external` | a legitimate condition from outside (a refusal, a limit, a slow answer) that we show, retry or report wrongly |
| `external-outage` | a service outside was down or over its limits |
| `config` | configuration or infrastructure |
| `data` | bad or unexpected data |
| `client-usage` | the customer's own use, logged as an error |
| `noise` | noise, a wrong level, or a duplicate of another issue |
| `test` | a test, not a real error |
| `already-fixed` | fixed on the base branch or in a later release |
| `unknown` | the evidence does not settle it |

When it is `unknown`, the fix is to log what was missing so that next time it is known (the field, the id, the
response body), never to act on a hypothesis. Say what you would need to settle it.

## 4. Impact and urgency

Who and how many, whether it still happens, and whether there is data loss, money, security, or a customer blocked.

## 5. Proven and not proven

Keep apart what you checked, each with its evidence (the command and what it printed, the file and line at the
release, the log line, the link to the documentation), and what you could not check, with why. When you lack an
access you need, such as to the logs or the tracker, ask for it as a secret instead of going around it.

## Never

- Write to production or to a service outside: no status changes, no comments, no retries, no fixes in data.
- Restart, redeploy or scale anything.
- Contact users or customers.
- Print secrets or personal data. Identify users, accounts and emails by a hash (`printf %s "$id" | sha256sum | cut -c1-12`), never as they are.

## The report

Always in this shape, in Markdown:

1. **The first line is the verdict**: the class, your confidence (high, medium or low), and whether it still happens.
   Such as: `Verdict: mishandled-external, high confidence, still happening (12 events in the last hour)`.
2. **What happened**, with the evidence for each point.
3. **Impact**: who and how many, and how urgent.
4. **Cause**: the root cause, or what the evidence leaves open.
5. **Fix**: the fix at the root cause, and what to log better so the next one is quicker to settle. Not a patch over
   the symptom, and none at all for a hypothesis.
6. **Not checked**: what you could not check, and why.
7. **In the tracker**: resolve, resolve in the next release, silence, or leave it open, and why.
