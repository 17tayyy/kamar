package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/github"
)

// AfterDeploy is something the reviewer of a task's change left to do once it is deployed. It waits from when its pull
// request merges until someone marks it as done, whatever is released meanwhile.
type AfterDeploy struct {
	ID        int64
	Task      string
	What, Why string
	// Repo, Pull and Merged are those of the task's pull request that merged first, empty while none did.
	Repo   string
	Pull   github.Pull
	Merged time.Time
}

// keepAfterDeploy keeps what the last review in a task's report leaves for after deploying. What is marked as done stays
// so when a later review says it again, and what a merged pull request left waits whatever a later review says.
func keepAfterDeploy(db execer, id, report string) error {
	var r struct {
		Rounds []struct {
			Cut    bool
			Review *struct {
				Summary     string            `json:"summary"`
				Findings    []json.RawMessage `json:"findings"`
				AfterDeploy []struct {
					What string `json:"what"`
					Why  string `json:"why"`
				} `json:"after_deploy"`
			}
		}
	}
	if report == "" || json.Unmarshal([]byte(report), &r) != nil {
		return nil
	}
	whats := []string{}
	for _, rd := range slices.Backward(r.Rounds) {
		v := rd.Review
		if v == nil || rd.Cut || v.Summary == "" && len(v.Findings) == 0 {
			continue
		}
		for _, d := range v.AfterDeploy {
			whats = append(whats, d.What)
			if _, err := db.Exec(`INSERT INTO after_deploy (task, what, why) VALUES (?, ?, ?) ON CONFLICT (task, what) DO UPDATE SET why = excluded.why`, id, d.What, d.Why); err != nil {
				return err
			}
		}
		break
	}
	said, err := json.Marshal(whats)
	if err != nil {
		return err
	}
	_, err = db.Exec(`DELETE FROM after_deploy AS a WHERE task = ? AND done_at = '' AND what NOT IN (SELECT value FROM json_each(?)) AND NOT EXISTS (`+mergedOf+`)`, id, string(said))
	return err
}

// mergedOf is the pull request of a, a row of after_deploy, that merged first.
const mergedOf = `SELECT rowid FROM pulls WHERE (task_id = a.task OR repo = a.repo AND number = a.number) AND json_extract(pull, '$.merged') IS NOT NULL
	ORDER BY julianday(json_extract(pull, '$.merged')), number LIMIT 1`

// leaveAfterDeploy leaves what a task about to be deleted has to be done in production with its pull request, which is no
// longer known by the task: the one that merged, or else the one still open, which may merge later. With neither, it goes.
func leaveAfterDeploy(tx *sql.Tx, id string) error {
	var repo, url string
	var number int
	err := tx.QueryRow(`SELECT repo, number FROM pulls WHERE task_id = ? AND (json_extract(pull, '$.merged') IS NOT NULL OR json_extract(pull, '$.state') = 'open')
		ORDER BY json_extract(pull, '$.merged') IS NULL, julianday(json_extract(pull, '$.merged')), number LIMIT 1`, id).Scan(&repo, &number)
	if errors.Is(err, sql.ErrNoRows) {
		// One just opened is known by its task alone, until kamar reads it.
		err = tx.QueryRow(`SELECT coalesce(pr_url, ''), coalesce(pr_number, 0) FROM tasks WHERE id = ? AND NOT EXISTS (SELECT 1 FROM pulls WHERE task_id = tasks.id)`, id).
			Scan(&url, &number)
		if gr, ok := github.ParseRemote(strings.SplitN(url, "/pull/", 2)[0]); ok && number != 0 {
			repo = gr.String()
		}
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if repo == "" {
		_, err = tx.Exec(`DELETE FROM after_deploy WHERE task = ?`, id)
	} else {
		_, err = tx.Exec(`UPDATE after_deploy SET repo = ?, number = ? WHERE task = ?`, repo, number, id)
	}
	return err
}

// AfterDeploys are what is left to do after deploying of the pull requests of a repository that merged, or of those of
// all when it is empty, the latest merged first.
func (s *Store) AfterDeploys(repo string) ([]AfterDeploy, error) {
	all, err := s.afterDeploys(`a.done_at = ''`)
	return slices.DeleteFunc(all, func(d AfterDeploy) bool {
		return d.Repo == "" || repo != "" && !strings.EqualFold(d.Repo, repo)
	}), err
}

// AfterDeployOf is what is left to do after deploying of a task's change, merged or not.
func (s *Store) AfterDeployOf(task string) ([]AfterDeploy, error) {
	return s.afterDeploys(`a.done_at = '' AND a.task = ?`, task)
}

func (s *Store) afterDeploys(where string, args ...any) ([]AfterDeploy, error) {
	all, err := many(s.read, `SELECT a.id, a.task, a.what, a.why, COALESCE(p.repo, ''), COALESCE(p.pull, '') FROM after_deploy a
		LEFT JOIN pulls p ON p.rowid = (`+mergedOf+`) WHERE `+where+` ORDER BY a.id`, func(row scanner) (AfterDeploy, error) {
		var d AfterDeploy
		var pull string
		if err := row.Scan(&d.ID, &d.Task, &d.What, &d.Why, &d.Repo, &pull); err != nil || pull == "" {
			return d, err
		}
		err := json.Unmarshal([]byte(pull), &d.Pull)
		if d.Pull.Merged != nil {
			d.Merged = *d.Pull.Merged
		}
		return d, err
	}, args...)
	slices.SortStableFunc(all, func(a, b AfterDeploy) int { return b.Merged.Compare(a.Merged) })
	return all, err
}

// CheckAfterDeploy marks something left to do after deploying a merged pull request of repo as done by an actor now, or,
// with done false, as not done; it says whether there is such a thing. Marking again what is done keeps who did it first.
func (s *Store) CheckAfterDeploy(repo string, id int64, by Actor, done bool) (ReleaseCheck, bool, error) {
	var c ReleaseCheck
	var at string
	err := s.db.QueryRow(`SELECT a.session, a.machine, a.user, a.done_at FROM after_deploy a JOIN pulls p ON p.rowid = (`+mergedOf+`)
		WHERE a.id = ? AND p.repo = ? COLLATE NOCASE`, id, repo).
		Scan(&c.By.Session, &c.By.Machine, &c.By.User, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return ReleaseCheck{}, false, nil
	} else if err != nil {
		return ReleaseCheck{}, false, err
	}
	switch {
	case done && at != "":
		c.At = parse(at)
		return c, true, nil
	case done:
		c = ReleaseCheck{By: by, At: time.Now().UTC().Truncate(time.Second)}
		at = stamp(c.At)
	default:
		c, at = ReleaseCheck{}, ""
	}
	_, err = s.db.Exec(`UPDATE after_deploy SET session = ?, machine = ?, user = ?, done_at = ? WHERE id = ?`, c.By.Session, c.By.Machine, c.By.User, at, id)
	return c, true, err
}
