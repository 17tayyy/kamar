package agent

import (
	"encoding/json"
	"time"
)

// stage is where a task the agent launched is.
type stage int

const (
	// attached is one whose call the agent waits for.
	attached stage = iota
	// apart goes on without the call that launched it.
	apart
	// untold went apart and ended, but the agent was not told yet: a turn may still come of it.
	untold
)

// background follows the subagents and workflows a run leaves going on their own. When one ends after the turn that
// launched it did, Claude Code opens another turn with what it found, so the run's result is that of its last turn.
type background struct {
	// tasks has, by task, where each one is until the agent is told that it ended.
	tasks map[string]stage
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
		b.set(id, apart)
	case e.Subtype == "task_started" && e.TaskType == "local_agent":
		// A command left in the background is not waited for: it may be a server, which never ends.
		b.set(id, attached)
		if e.Backgrounded {
			b.set(id, apart)
		}
	case e.Subtype == "task_updated" && e.Patch.Status == "killed", e.Subtype == "task_notification":
		delete(b.tasks, id)
	case e.Subtype == "task_updated":
		at, ok := b.tasks[id]
		switch ended := e.Patch.Status == "completed" || e.Patch.Status == "failed"; {
		case !ok:
		case ended && at == attached:
			delete(b.tasks, id)
		case ended:
			b.tasks[id] = untold
		case e.Patch.Backgrounded:
			b.tasks[id] = apart
		}
	}
}

func (b *background) set(id string, at stage) {
	if b.tasks == nil {
		b.tasks = map[string]stage{}
	}
	b.tasks[id] = at
}

// has says whether some task is at that stage.
func (b *background) has(at stage) bool {
	for _, t := range b.tasks {
		if t == at {
			return true
		}
	}
	return false
}

// Lines of kamar's own in a run's log: it waits, after a result, for what the agent left in the background, and what
// was left ended with no turn after it, so the result before stands. A log whose last line is a result, or Over, is that
// of a run that ended.
const (
	Waits = `{"type":"kamar_waits"}`
	Over  = `{"type":"kamar_over"}`
)

// ending tells when a run is over: at a result that leaves nothing in the background, at an error, or when what was left
// ended and no other turn came of it for wait.
type ending struct {
	background background
	wait       time.Duration
	over       func()
	// log takes the lines of kamar's own.
	log      func(line string)
	resulted bool
	timer    *time.Timer
}

// saw takes the run's next event, with whether it is a result and whether that one is an error.
func (e *ending) saw(line []byte, result, failed bool) {
	e.background.saw(line)
	left := e.background.has(apart)
	if result {
		if failed || !left && !e.background.has(untold) {
			e.stop()
			e.over()
			return
		}
		e.resulted = true
		e.log(Waits)
	}
	switch {
	case !e.resulted:
	case left || e.background.inTurn:
		e.stop()
	case e.timer == nil:
		e.timer = time.AfterFunc(e.wait, func() {
			e.log(Over)
			e.over()
		})
	}
}

func (e *ending) stop() {
	if e.timer != nil {
		e.timer.Stop()
		e.timer = nil
	}
}
