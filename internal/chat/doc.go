// Package chat runs the user's conversations with a coding agent on the computer it is on, and reads what the agent
// says into the events kamar keeps and shows.
//
// # The format of the events
//
// An Event is neutral: it says what happened in a conversation, whichever agent it talks with, which the conversation
// names in its provider. Today that is only claude, the official claude binary in stream-json, which Reader reads; the
// next provider brings a reader of its own lines into the same events, and the apps and the store do not change.
//
// A conversation is a list of turns. A turn starts with a user event, but for one the agent starts by itself, as when a
// command it left in the background ends, and ends with a turn_end, whose stop says why, in the words of the Agent
// Client Protocol's stop reasons with failed added. In between come, in the order they happened:
//
//	text, thinking     what the agent wrote or thought, whole (ACP: agent_message_chunk, agent_thought_chunk)
//	tool_use           a call to a tool: tool, tool_id, tool_kind and input (ACP: tool_call)
//	tool_result        its result, by tool_id: text and is_error (ACP: tool_call_update)
//	permission         the agent waits for the user: a permission, or questions when its tool is AskTool
//	                   (ACP: session/request_permission)
//	permission_answer  how the user answered it, by request: decision, with text or answers
//	cost               what the turn used: tokens, and cost_usd when the provider says it
//	notice             something kamar says of the conversation itself, by code
//
// delta is a fragment of a text or thinking event that has not come whole yet. It is shown live and never kept: the
// kept events are enough to show the conversation again. Every kept event has a seq, from 1 and with no gaps in a
// conversation, for an app to ask for those after the latest it has.
//
// A field only one provider has is optional, and left out when it says nothing, so that no app needs it. Those of
// Claude Code are, in an event, subtype (the result's own word for how the turn ended, which stop says for all),
// tool_detail (the instructions of a skill, which go with the call that loaded it) and the suggestions and
// blocked_path of a permission; and, in a conversation, permission (its permission mode).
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
