package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// Stop is who stopped a task, or left it short, when and why: By is one of the StopBy kinds, Name the device, the
// Claude Code session or kamar's part that did, Machine the computer it was on, and Reason, optional for a person,
// why in their words or in kamar's. Proposal is Strange's proposal the user approved to stop it, when it was so.
type Stop struct {
	By       string    `json:"by"`
	Name     string    `json:"name,omitempty"`
	Machine  string    `json:"machine,omitempty"`
	At       time.Time `json:"at"`
	Reason   string    `json:"reason,omitempty"`
	Proposal string    `json:"proposal,omitempty"`
}

const (
	// StopByUser is the user from a paired device, which Name names.
	StopByUser = "user"
	// StopBySession is a Claude Code session, over kamar's tools, which Name names.
	StopBySession = "session"
	// StopByCLI is kamar's command line on the computer Machine names.
	StopByCLI = "cli"
	// StopByKamar is kamar on its own, its part Name.
	StopByKamar = "kamar"
)

// The parts of kamar that stop a task or leave it short on their own.
const (
	PartAgent    = "agent"
	PartGates    = "gates"
	PartReviewer = "reviewer"
	PartPublish  = "publish"
	PartWorker   = "worker"
	PartRestart  = "restart"
	PartPull     = "pull"
	PartFactory  = "factory"
)

type stopperKey struct{}

// WithStopper says who a request comes from, as a task it stops keeps it, for what stops tasks on its behalf, such as
// a proposal it approves.
func WithStopper(ctx context.Context, by Stop) context.Context {
	return context.WithValue(ctx, stopperKey{}, by)
}

// StopperOf is who WithStopper said a request comes from, and whether it said.
func StopperOf(ctx context.Context) (Stop, bool) {
	by, ok := ctx.Value(stopperKey{}).(Stop)
	return by, ok
}

// MaxStopReason is the most characters a person's reason to stop a task keeps.
const MaxStopReason = 500

func (st Stop) json(at time.Time) string {
	st.At = at.UTC().Truncate(time.Second)
	st.Reason = strings.TrimSpace(st.Reason)
	if r := []rune(st.Reason); len(r) > MaxStopReason {
		st.Reason = string(r[:MaxStopReason])
	}
	data, _ := json.Marshal(st)
	return string(data)
}

// kamarStop is the stopped column of a task kamar stops on its own, where it runs, from its arguments: the part, when
// and why.
const kamarStop = `json_object('by', 'kamar', 'name', ?, 'machine', machine, 'at', ?, 'reason', ?)`

// partOf is the part of kamar a task that ended short on its own ended in, from why it did.
func partOf(why string) string {
	switch {
	case strings.Contains(why, "publishing: ") || strings.Contains(why, "updating its pull request: "):
		return PartPublish
	case strings.HasPrefix(why, "the gates "):
		return PartGates
	case strings.HasPrefix(why, "the reviewer "), strings.HasPrefix(why, "the evidence map "), strings.HasPrefix(why, "the work map "):
		return PartReviewer
	case strings.HasPrefix(why, "the agent "):
		return PartAgent
	case strings.HasPrefix(why, "kamar worker was stopped"), strings.HasPrefix(why, "the computer running it"):
		return PartWorker
	case strings.HasPrefix(why, "kamar stopped"), strings.HasPrefix(why, "kamar updated itself"):
		return PartRestart
	}
	return PartFactory
}
