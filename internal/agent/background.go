package agent

import (
	"encoding/json"
	"time"
)

// background follows the subagents and workflows a run leaves going on their own. When one ends after the turn that
// launched it did, Claude Code opens another turn with what it found, so the run's result is that of its last turn.
type background struct {
	// tasks has those that have not ended, by task, and whether they go on without the call that launched them.
	tasks map[string]bool
	// inTurn is whether the agent itself is at work, and not only what it left.
	inTurn bool
}

// saw takes the run's next event.
func (b *background) saw(line []byte) {
	var e struct {
		Type         string `json:"type"`
		Subtype      string `json:"subtype"`
		Parent       string `json:"parent_tool_use_id"`
		TaskID       string `json:"task_id"`
		ToolUseID    string `json:"tool_use_id"`
		TaskType     string `json:"task_type"`
		Backgrounded bool   `json:"is_backgrounded"`
		Patch        struct {
			Status       string `json:"status"`
			Backgrounded bool   `json:"is_backgrounded"`
		} `json:"patch"`
	}
	if json.Unmarshal(line, &e) != nil {
		return
	}
	id := e.TaskID
	if id == "" {
		id = e.ToolUseID
	}
	switch {
	case e.Type == "result":
		b.inTurn = false
	case e.Type == "assistant" && e.Parent == "", e.Type == "system" && e.Subtype == "init":
		b.inTurn = true
	case e.Type != "system":
	case e.Subtype == "task_started" && e.TaskType == "local_workflow":
		b.set(id, true)
	case e.Subtype == "task_started" && e.TaskType == "local_agent":
		// A command left in the background is not waited for: it may be a server, which never ends.
		b.set(id, e.Backgrounded)
	case e.Subtype == "task_updated" && e.Patch.Status == "killed", e.Subtype == "task_notification":
		delete(b.tasks, id)
	case e.Subtype == "task_updated" && e.Patch.Backgrounded:
		if _, ok := b.tasks[id]; ok {
			b.tasks[id] = true
		}
	}
}

func (b *background) set(id string, apart bool) {
	if b.tasks == nil {
		b.tasks = map[string]bool{}
	}
	b.tasks[id] = apart
}

// left says whether something goes on without the agent.
func (b *background) left() bool {
	for _, apart := range b.tasks {
		if apart {
			return true
		}
	}
	return false
}

// ending tells when a run is over: at a result that leaves nothing in the background, at an error, or when what was left
// ended and no other turn came of it for wait.
type ending struct {
	background background
	wait       time.Duration
	over       func()
	resulted   bool
	timer      *time.Timer
}

// saw takes the run's next event, with whether it is a result and whether that one is an error.
func (e *ending) saw(line []byte, result, failed bool) {
	e.background.saw(line)
	left := e.background.left()
	switch {
	case result && (failed || !left):
		e.stop()
		e.over()
	case result:
		e.resulted = true
	case !e.resulted:
	case left || e.background.inTurn:
		e.stop()
	case e.timer == nil:
		e.timer = time.AfterFunc(e.wait, e.over)
	}
}

func (e *ending) stop() {
	if e.timer != nil {
		e.timer.Stop()
		e.timer = nil
	}
}
