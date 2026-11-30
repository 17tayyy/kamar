package remote

import (
	"context"
	"time"
)

// LinearState is what kamar's server read in Linear with its key: the teams' keys and where the issues asked for stand.
type LinearState struct {
	Teams  []string      `json:"teams"`
	Issues []LinearIssue `json:"issues"`
}

type LinearIssue struct {
	Identifier string    `json:"identifier"`
	State      string    `json:"state"`
	Type       string    `json:"type"`
	ClosedAt   time.Time `json:"closed_at"`
}

// Linear asks kamar's server for Linear's teams and for where the issues of ids, such as ENG-76, stand; ids Linear
// does not have are left out.
func (c Client) Linear(ctx context.Context, ids []string) (LinearState, error) {
	if ids == nil {
		ids = []string{}
	}
	var out LinearState
	err := c.post(ctx, "/api/brain/linear", map[string]any{"ids": ids}, &out)
	return out, err
}
