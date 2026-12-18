package api

import (
	"context"
	"fmt"
	"log"
	"strings"
)

// noticeTag opens what kamar tells a conversation of a task it follows, which the apps show as a notice of kamar's
// instead of something the user said.
const noticeTag = "<kamar-notice"

var noticeWhat = map[string]string{
	hWaiting:    "waits for the user",
	hDone:       "ended",
	hPull:       "ended with a pull request",
	hNeedsHuman: "stopped and needs the user",
	hFailed:     "did not work out",
}

// noticeAsk is what the conversation's agent does with a notice: propose the next step, doing alone only what needs no
// OK from the user.
const noticeAsk = `This is kamar, not the user: a task this conversation follows moved. Look at what happened with get_task, ` +
	`and get_pull when it has a pull request, and show it with them. Then tell the user the next step in a line or two, ` +
	`and end the turn by asking with AskUserQuestion which next step to take, as its options, the one you recommend first, ` +
	`so that the user picks one with a click and you do it. Do on your own only what needs no OK from the user: read, ` +
	`sum up, start what is set to start on its own. Merging, deploying, answering the task or a pull request's decision ` +
	`for the user always waits for their pick.`

// chatNotice is the message a conversation gets when a task it follows ends, waits or stops.
func chatNotice(h happening) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s task=%q kind=%q>\n", noticeTag, h.Task, h.Kind)
	fmt.Fprintf(&b, "Task %s of %s %s: %s", h.Task, h.Repo, noticeWhat[h.Kind], h.Subject)
	if h.Recommended != "" {
		fmt.Fprintf(&b, " (its agent recommends: %s)", h.Recommended)
	}
	if h.Pull != "" {
		fmt.Fprintf(&b, "\nPull request: %s", h.Pull)
	}
	b.WriteString("\n</kamar-notice>\n")
	b.WriteString(noticeAsk)
	return b.String()
}

// wakeChats has each conversation whose session follows the task a happening is about hear of it, which starts a turn
// of its agent, or one once the turn it is in ends. The push notification goes as for anything else.
func (s *Server) wakeChats(ctx context.Context, h happening) {
	if h.Task == "" || noticeWhat[h.Kind] == "" {
		return
	}
	sessions, err := s.Store.Followers(h.Task)
	if err != nil {
		log.Printf("notifications: %v", err)
		return
	}
	told := map[string]bool{}
	for _, session := range sessions {
		id, err := s.Store.ChatOfSession(session)
		if err != nil || id == "" || told[id] {
			continue
		}
		told[id] = true
		if err := s.sayToChat(ctx, id, chatNotice(h), nil); err != nil {
			log.Printf("notifications: telling conversation %s of task %s: %v", id, h.Task, err)
		}
	}
}
