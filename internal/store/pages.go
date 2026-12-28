package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
)

// Page is a page the agent of a task published: an HTML file with the files it loads, kept in versions. Task says where
// it came from, or Chat, for one from when kamar's app had conversations; Version is its latest.
type Page struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Chat    string    `json:"chat,omitempty"`
	Task    string    `json:"task,omitempty"`
	Version int       `json:"version"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// PageComment is what the user said of a version of a page: of a spot of it, such as an element or a point, or of the
// page in general when Spot is empty.
type PageComment struct {
	ID      int64     `json:"id"`
	Page    string    `json:"page"`
	Version int       `json:"version"`
	Spot    string    `json:"spot,omitempty"`
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
}

// PageIndex is the file a page opens with.
const PageIndex = "index.html"

// Most a page's version may take, its files together, and how many files it may have.
const (
	MaxPageBytes = 20 << 20
	MaxPageFiles = 200
)

// ErrNoPage marks a page kamar does not keep.
var ErrNoPage = errors.New("no such page")

// CleanPagePath is a file's path within a page as kamar keeps it, or an error when it cannot be one.
func CleanPagePath(p string) (string, error) {
	p = strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "/")
	clean := path.Clean(p)
	if p == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || len(clean) > 300 ||
		strings.ContainsFunc(clean, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return "", fmt.Errorf("%q is not a path within the page", p)
	}
	return clean, nil
}

// PublishPage keeps a new version of a page with its files, which must hold index.html: a new page when id is empty,
// of the task it came from, or the next version of the page id names.
func (s *Store) PublishPage(id, title, task string, files map[string][]byte) (Page, error) {
	if _, ok := files[PageIndex]; !ok {
		return Page{}, fmt.Errorf("a page needs its %s", PageIndex)
	}
	if len(files) > MaxPageFiles {
		return Page{}, fmt.Errorf("a page may have %d files at most", MaxPageFiles)
	}
	size := 0
	for _, b := range files {
		size += len(b)
	}
	if size > MaxPageBytes {
		return Page{}, fmt.Errorf("a page may take %d MB at most", MaxPageBytes>>20)
	}
	now := nano(time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return Page{}, err
	}
	defer tx.Rollback()
	if id == "" {
		if strings.TrimSpace(title) == "" {
			return Page{}, errors.New("a new page needs a title")
		}
		id = newID()
		if _, err := tx.Exec(`INSERT INTO pages (id, title, task, version, created_at, updated_at) VALUES (?, ?, ?, 1, ?, ?)`,
			id, strings.TrimSpace(title), task, now, now); err != nil {
			return Page{}, err
		}
	} else {
		set := `UPDATE pages SET version = version + 1, updated_at = ?`
		args := []any{now}
		if strings.TrimSpace(title) != "" {
			set += `, title = ?`
			args = append(args, strings.TrimSpace(title))
		}
		res, err := tx.Exec(set+` WHERE id = ?`, append(args, id)...)
		if err != nil {
			return Page{}, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return Page{}, fmt.Errorf("%w %s", ErrNoPage, id)
		}
	}
	var version int
	if err := tx.QueryRow(`SELECT version FROM pages WHERE id = ?`, id).Scan(&version); err != nil {
		return Page{}, err
	}
	for name, b := range files {
		if _, err := tx.Exec(`INSERT INTO page_files (page, version, path, data) VALUES (?, ?, ?, ?)`, id, version, name, b); err != nil {
			return Page{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Page{}, err
	}
	return s.GetPage(id)
}

const pageColumns = `id, title, chat, task, version, created_at, updated_at`

func scanPage(row interface{ Scan(...any) error }) (Page, error) {
	var p Page
	var created, updated string
	err := row.Scan(&p.ID, &p.Title, &p.Chat, &p.Task, &p.Version, &created, &updated)
	p.Created, _ = time.Parse(time.RFC3339Nano, created)
	p.Updated, _ = time.Parse(time.RFC3339Nano, updated)
	return p, err
}

// GetPage is the page id names.
func (s *Store) GetPage(id string) (Page, error) {
	p, err := scanPage(s.read.QueryRow(`SELECT `+pageColumns+` FROM pages WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Page{}, fmt.Errorf("%w %s", ErrNoPage, id)
	}
	return p, err
}

// Pages are the pages kamar keeps, the most recently published first: all of them, or those of a task when task names
// one.
func (s *Store) Pages(task string) ([]Page, error) {
	query := `SELECT ` + pageColumns + ` FROM pages WHERE ? = '' OR task = ? ORDER BY updated_at DESC`
	rows, err := s.read.Query(query, task, task)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Page{}
	for rows.Next() {
		p, err := scanPage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PageChat is the title and the repository of the conversation of kamar's app the page p came from, both empty when it
// came from none: all that kamar still reads of the conversations it had.
func (s *Store) PageChat(p Page) (title, repo string, err error) {
	if p.Chat == "" {
		return "", "", nil
	}
	err = s.read.QueryRow(`SELECT title, repo FROM chats WHERE id = ?`, p.Chat).Scan(&title, &repo)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return title, repo, err
}

// PageFile is a file of a version of a page, or ErrNoPage when it has none by that path.
func (s *Store) PageFile(id string, version int, name string) ([]byte, error) {
	var b []byte
	err := s.read.QueryRow(`SELECT data FROM page_files WHERE page = ? AND version = ? AND path = ?`, id, version, name).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w file %s in version %d of %s", ErrNoPage, name, version, id)
	}
	return b, err
}

// PageFiles are the paths of the files of a version of a page.
func (s *Store) PageFiles(id string, version int) ([]string, error) {
	rows, err := s.read.Query(`SELECT path FROM page_files WHERE page = ? AND version = ? ORDER BY path`, id, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CommentPage keeps what the user said of a version of a page, of a spot of it or, with spot empty, of all of it.
func (s *Store) CommentPage(id string, version int, spot, text string) (PageComment, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return PageComment{}, errors.New("say something of the page")
	}
	p, err := s.GetPage(id)
	if err != nil {
		return PageComment{}, err
	}
	if version < 1 || version > p.Version {
		return PageComment{}, fmt.Errorf("page %s has no version %d", id, version)
	}
	now := time.Now().UTC()
	spot = strings.TrimSpace(spot)
	res, err := s.db.Exec(`INSERT INTO page_comments (page, version, spot, text, created_at) VALUES (?, ?, ?, ?, ?)`, id, version, spot, text, nano(now))
	if err != nil {
		return PageComment{}, err
	}
	n, err := res.LastInsertId()
	return PageComment{ID: n, Page: id, Version: version, Spot: spot, Text: text, At: now}, err
}

// PageComments are what the user said of a page, the oldest first.
func (s *Store) PageComments(id string) ([]PageComment, error) {
	rows, err := s.read.Query(`SELECT id, page, version, spot, text, created_at FROM page_comments WHERE page = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PageComment{}
	for rows.Next() {
		var c PageComment
		var at string
		if err := rows.Scan(&c.ID, &c.Page, &c.Version, &c.Spot, &c.Text, &at); err != nil {
			return nil, err
		}
		c.At, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, c)
	}
	return out, rows.Err()
}
