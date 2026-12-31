package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
)

// millionths rounds a cost to a millionth of a dollar, which leaves out what adding floats adds.
func millionths(usd float64) float64 { return math.Round(usd*1e6) / 1e6 }

// endedStates are the states of a task that ended, whatever came of it.
const endedStates = `('done', 'not_done', 'needs_human', 'failed', 'cancelled')`

// keepCost keeps what a task that ended cost and what else its report, as it is now, says of its work, what is left to do
// after deploying it too.
func keepCost(db execer, id string) error {
	var report string
	err := db.QueryRow(`SELECT report FROM tasks WHERE id = ? AND state IN `+endedStates, id).Scan(&report)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	if err := keepAfterDeploy(db, id, report); err != nil {
		return err
	}
	m, usd := measureOf(report)
	if _, err := db.Exec(`INSERT INTO task_costs (task, usd) VALUES (?, ?) ON CONFLICT (task) DO UPDATE SET usd = excluded.usd`,
		id, sql.NullFloat64{Float64: usd, Valid: usd > 0}); err != nil {
		return err
	}
	text, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO task_measures (task, measure) VALUES (?, ?) ON CONFLICT (task) DO UPDATE SET measure = excluded.measure`, id, string(text))
	return err
}

// keepMissingCosts does what keepCost does for the tasks that ended before kamar kept it.
func keepMissingCosts(db *sql.DB) error {
	ids, err := many(db, `SELECT id FROM tasks WHERE state IN `+endedStates+` AND (id NOT IN (SELECT task FROM task_costs) OR id NOT IN (SELECT task FROM task_measures))`, func(row scanner) (string, error) {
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
