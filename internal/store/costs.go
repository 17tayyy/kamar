package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"

	"github.com/17tayyy/kamar/internal/agent"
)

// costReport is what a task's report says of what its runs cost, as factory.Report has it.
type costReport struct {
	Plan *struct {
		Agent agent.Result `json:"agent"`
	}
	Rounds []struct {
		Agent  agent.Result
		Trial  *agent.Result
		Review *struct {
			Agent   agent.Result
			Confirm *agent.Result
		}
	}
	Describe, Learn, NoteReview *agent.Result
}

// costIn is what the runs of a report cost, as metrics.CostOf says it, and whether any said so.
func costIn(report string) (float64, bool) {
	var r costReport
	if report == "" || json.Unmarshal([]byte(report), &r) != nil {
		return 0, false
	}
	var runs []*agent.Result
	if r.Plan != nil {
		runs = append(runs, &r.Plan.Agent)
	}
	for i := range r.Rounds {
		rd := &r.Rounds[i]
		runs = append(runs, &rd.Agent, rd.Trial)
		if rd.Review != nil {
			runs = append(runs, &rd.Review.Agent, rd.Review.Confirm)
		}
	}
	usd := 0.0
	for _, spent := range agent.Spent(append(runs, r.Describe, r.Learn, r.NoteReview)) {
		usd += spent
	}
	usd = math.Round(usd*1e6) / 1e6
	return usd, usd > 0
}

// endedStates are the states of a task that ended, whatever came of it.
const endedStates = `('done', 'not_done', 'needs_human', 'failed', 'cancelled')`

// keepCost keeps what a task that ended cost, from its report as it is now.
func keepCost(db execer, id string) error {
	var report string
	err := db.QueryRow(`SELECT report FROM tasks WHERE id = ? AND state IN `+endedStates, id).Scan(&report)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	usd, known := costIn(report)
	_, err = db.Exec(`INSERT INTO task_costs (task, usd) VALUES (?, ?) ON CONFLICT (task) DO UPDATE SET usd = excluded.usd`,
		id, sql.NullFloat64{Float64: usd, Valid: known})
	return err
}

// keepMissingCosts keeps the cost of the tasks that ended before kamar kept it.
func keepMissingCosts(db *sql.DB) error {
	ids, err := many(db, `SELECT id FROM tasks WHERE state IN `+endedStates+` AND id NOT IN (SELECT task FROM task_costs)`, func(row scanner) (string, error) {
		var id string
		return id, row.Scan(&id)
	})
	if err != nil || len(ids) == 0 {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if err := keepCost(tx, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Costs are what the tasks of ids that ended cost, by id: one whose cost nobody knows is not there.
func (s *Store) Costs(ids []string) (map[string]float64, error) {
	type cost struct {
		task string
		usd  float64
	}
	found, err := many(s.read, `SELECT task, usd FROM task_costs WHERE usd IS NOT NULL AND task IN (SELECT value FROM json_each(?))`, func(row scanner) (cost, error) {
		var c cost
		return c, row.Scan(&c.task, &c.usd)
	}, jsonList(ids))
	out := make(map[string]float64, len(found))
	for _, c := range found {
		out[c.task] = c.usd
	}
	return out, err
}

// jsonList is a list as the one argument json_each reads.
func jsonList[T any](list []T) string {
	if len(list) == 0 {
		return "[]"
	}
	data, _ := json.Marshal(list)
	return string(data)
}
