// Package chat runs the user's conversations with a coding agent on the computer it is on, and reads what the agent
// says into the events kamar keeps and shows.
//
// # The format of the events
//
// An Event is neutral: it says what happened in a conversation, whichever agent it talks with, which the conversation
// names in its provider: claude, the official claude binary in stream-json, which Reader reads, or one of ACPAgents,
// such as codex, which speak the Agent Client Protocol and whose updates ACPReader reads into the same events. Host
// says those in lines of kamar's own that carry each event, so that the apps and the store do not change.
//
// A conversation is a list of turns. A turn starts with a user event, but for one the agent starts by itself, as when a
// command it left in the background ends, and ends with a turn_end, whose stop says why, in the words of the Agent
// Client Protocol's stop reasons with failed added. In between come, in the order they happened:
//
//	text, thinking     what the agent wrote or thought, whole (ACP: agent_message_chunk, agent_thought_chunk)
//	tool_use           a call to a tool: tool, tool_id, tool_kind and input, and subagent when it launches one
//	                   (ACP: tool_call)
//	tool_result        its result, by tool_id: text and is_error, and background when the subagent it launched goes on
//	                   (ACP: tool_call_update)
//	subagent_end       a subagent left in the background ended, by the tool_id of its call: text, what it answered, and
//	                   is_error
//	permission         the agent waits for the user: a permission, or questions when its tool is AskTool
//	                   (ACP: session/request_permission)
//	permission_answer  how the user answered it, by request: decision, with text or answers
//	files_changed      the files the turn changed in the conversation's worktree, in changes, right before it ends
//	cost               what the turn used: tokens, and cost_usd when the provider says it
//	notice             something kamar says of the conversation itself, by code
//
// Besides its turns, and also in the middle of one, a conversation has the events of what the user had kamar do with its
// worktree and pull request:
//
//	git                by code: committed, with the sha and subject in git; pushed, with the branch and sha; pr_opened,
//	                   with the repo, number and url of the pull request and its branch; merged, with its repo, number,
//	                   url and the sha merged; and commit_failed, push_failed, pr_failed and merge_failed, with why in
//	                   text. What kamar refuses before doing anything, such as a commit in the middle of a turn, the app
//	                   that asked hears, and the conversation does not.
//
// delta is a fragment of a text or thinking event that has not come whole yet. It is shown live and never kept: the
// kept events are enough to show the conversation again. Every kept event has a seq, from 1 and with no gaps in a
// conversation, for an app to ask for those after the latest it has.
//
// # Subagents
//
// The agent may launch another with a call to a tool, to do a part of the work. What that one does comes among the rest
// with the tool_id of the call in parent: its text and thinking, the tools it calls with their results, and the
// permissions it asks for. One that launches a third is the parent of its events in turn. An event with no parent is of
// the agent the user talks with. Nothing a subagent writes comes as a delta. One that goes on in the background may have
// events after the result of its call, and between turns, until its subagent_end, which always comes: with is_error and no
// text when the agent itself ended, as it takes its subagents with it.
//
// An app that does not know of parent would show what a subagent writes as said by the agent the user talks with. The API
// leaves out the text and thinking of subagents, and subagent_end, unless the app asks for them with subagents=1, and then
// the seqs of what it gets have gaps.
//
// # What each turn changed
//
// A conversation with a worktree of its own says which files each turn changed there, committed or not, from how the
// worktree was when the turn started to how it is when it ends, however it ends; a turn that changed none says nothing.
// Up to 300 files are said, with how many more there are in more, and unread says the worktree could not be read, or took
// too long, so that what changed is not known.
// files_changed carries each file's path, status and lines, and the API their diffs, by the event's seq, as well as what
// the whole conversation changes over its base branch by its latest turn. A turn the agent starts by itself counts
// what changed since the one before ended, which is what its background work did, and so does one the user starts while a
// subagent is in the background. The computer that runs the conversation
// looks at the worktree, and says it in a line of kamar's own among those of the agent.
//
// A field only one provider has is optional, and left out when it says nothing, so that no app needs it. Those of
// Claude Code are, in an event, subtype (the result's own word for how the turn ended, which stop says for all),
// tool_detail (the instructions of a skill, which go with the call that loaded it) and the suggestions and
// blocked_path of a permission; and, in a conversation, permission (its permission mode).
//
// # Committing, pushing and merging
//
// The user commits everything a conversation's worktree holds, pushes its branch and opens a draft pull request from it,
// and merges that once GitHub can and its checks pass. Host.Git reads and changes the worktree on the computer it is on:
// on kamar's server at once, and on one of the user's computers as a git command, which that computer answers with a
// line of kamar's own among the conversation's, kamar_git. The push goes with the GitHub token kamar's server lends
// with the command as it hands it over, never the agent's; the server opens and merges the pull request itself.
//
// # Where a conversation stands
//
// Its state is answering while the agent is in a turn, whoever started it, waiting while a permission or a question of
// the turn waits for the user, idle between turns, and closed once it takes no more messages. What the user says in the
// middle of a turn waits in the conversation's queue and goes when the turn ends, one message a turn, in order. A turn
// that does not end well, because it failed or the user stopped it, holds the queue, also a message the user had asked
// to send now, until they say something more, so that nothing queued for what Claude was doing runs on top of what went
// wrong. What they say to an archived conversation while its worktree is tidied waits there too, with the conversation
// idle, and goes once that is over.
package chat
