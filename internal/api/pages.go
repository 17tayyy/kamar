package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"net/http"
	"os"
	pathpkg "path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// pageCSP is the policy a published page runs under, in a frame or on its own: a sandbox without allow-same-origin
// gives it an origin of its own, so it sends no cookie of kamar's and reads nothing of the app, and connect-src
// 'none' keeps it from reaching any address, kamar's API or another.
const pageCSP = "sandbox allow-scripts allow-popups allow-modals; default-src 'self' data: blob:; " +
	"script-src 'self' 'unsafe-inline' data: blob:; style-src 'self' 'unsafe-inline' data:; img-src 'self' data: blob:; " +
	"connect-src 'none'; form-action 'none'; base-uri 'none'; frame-ancestors 'self'"

// pageKey is what signs the addresses of the pages' files. It is kept in kamar's data, so that the addresses an app
// already holds go on serving their pages when kamar starts again, as it does to update, while the app stays open; with
// no data folder, or one it cannot be kept in, it is this run's alone.
func (s *Server) pageKey() []byte {
	s.pageKeyOnce.Do(func() {
		if s.Data != "" {
			key, err := keptKey(filepath.Join(s.Data, "pages.key"))
			if err == nil {
				s.pageSecret = key
				return
			}
			log.Printf("pages: keeping the key of their addresses: %v", err)
		}
		s.pageSecret = make([]byte, 32)
		_, _ = rand.Read(s.pageSecret)
	})
	return s.pageSecret
}

// keptKey is the key of 32 bytes in path, made there when there is none yet.
func keptKey(path string) ([]byte, error) {
	key, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			return keptKey(path)
		}
		if err != nil {
			return nil, err
		}
		if _, err := f.Write(key); err != nil {
			f.Close()
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("%s is not a key of kamar's pages", path)
	}
	return key, nil
}

// pageLife is how long the address of a page's version the app gets serves it: the app asks for it anew, and one that
// ends up in a history or a log stops serving it.
const pageLife = 6 * time.Hour

// pageSeal is the part of the address of a version of a page that says kamar gave it to someone signed in, until then.
func (s *Server) pageSeal(id string, version int, until time.Time) string {
	m := hmac.New(sha256.New, s.pageKey())
	fmt.Fprintf(m, "%s/%d/%d", id, version, until.Unix())
	return strconv.FormatInt(until.Unix(), 36) + "-" + hex.EncodeToString(m.Sum(nil))[:32]
}

// sealed says whether a seal is one pageSeal made for a version of a page and still serves it.
func (s *Server) sealed(id string, version int, seal string) bool {
	when, _, ok := strings.Cut(seal, "-")
	unix, err := strconv.ParseInt(when, 36, 64)
	if !ok || err != nil || time.Now().Unix() > unix {
		return false
	}
	return hmac.Equal([]byte(seal), []byte(s.pageSeal(id, version, time.Unix(unix, 0))))
}

// pageFrame is where a version of a page is served, outside /api/ and with no session, until a while from now: the
// frame of the app opens it, and the page's own relative paths stay within it. The hour it starts from keeps the
// address the same while the app reads the page again.
func (s *Server) pageFrame(id string, version int) string {
	until := time.Now().Truncate(time.Hour).Add(pageLife)
	return fmt.Sprintf("/p/%s/%d/%s/", id, version, s.pageSeal(id, version, until))
}

type pageVersion struct {
	Version int      `json:"version"`
	Frame   string   `json:"frame"`
	Files   []string `json:"files"`
}

// page is a page whole, for the app: its versions with where each is served, and what the user said of it.
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	p, err := s.Store.GetPage(r.PathValue("id"))
	if err != nil {
		failPage(w, err)
		return
	}
	versions := make([]pageVersion, 0, p.Version)
	for v := p.Version; v >= 1; v-- {
		files, err := s.Store.PageFiles(p.ID, v)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		versions = append(versions, pageVersion{Version: v, Frame: s.pageFrame(p.ID, v), Files: files})
	}
	comments, err := s.Store.PageComments(p.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"page": p, "versions": versions, "comments": comments})
}

// commentPage keeps what the user said of a version of a page and tells it to the task that published it, with the
// version and the spot. Nobody hears it of one from a conversation of kamar's app, which are gone, and it says so.
func (s *Server) commentPage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version int    `json:"version"`
		Spot    string `json:"spot"`
		Text    string `json:"text"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	p, err := s.Store.GetPage(r.PathValue("id"))
	if err != nil {
		failPage(w, err)
		return
	}
	if in.Version == 0 {
		in.Version = p.Version
	}
	c, err := s.Store.CommentPage(p.ID, in.Version, in.Spot, in.Text)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	told := ""
	switch {
	case p.Chat != "":
		told = "this page came from a conversation of kamar's app, which are gone: nobody receives the comment"
	case p.Task != "":
		// The task hears it as what the user tells it with answer_task: while it runs, its agent reads it; otherwise
		// it goes on with it, when it can.
		args, _ := json.Marshal(map[string]string{"id": p.Task, "answer": pageCommentMessage(p, c)})
		if _, err := s.Tools.Call(asUser(r), "answer_task", args); err != nil {
			told = err.Error()
		}
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusCreated, map[string]any{"comment": c, "not_told": told})
}

// pageCommentMessage is how a comment reaches the agent that published the page.
func pageCommentMessage(p store.Page, c store.PageComment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s%q version=\"%d\"", store.PageCommentOpens, p.ID, c.Version)
	if c.Spot != "" {
		fmt.Fprintf(&b, " spot=%q", c.Spot)
	}
	fmt.Fprintf(&b, ">\nThe user commented on version %d of the page %q", c.Version, p.Title)
	if c.Spot != "" {
		fmt.Fprintf(&b, ", at %s", c.Spot)
	} else {
		b.WriteString(", on all of it")
	}
	fmt.Fprintf(&b, ":\n%s%s\n", c.Text, store.PageCommentCloses)
	b.WriteString("Publish its next version with publish_page and the page's id when the comment asks for a change; " +
		"get_page_comments reads them all.")
	return b.String()
}

// pageFile serves a file of a version of a page to whoever has the sealed address the app got for it, isolated from
// kamar by pageCSP.
func (s *Server) pageFile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || !s.sealed(id, version, r.PathValue("seal")) {
		http.NotFound(w, r)
		return
	}
	name := r.PathValue("file")
	if name == "" {
		name = store.PageIndex
	}
	name, err = store.CleanPagePath(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	b, err := s.Store.PageFile(id, version, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if ext := strings.ToLower(pathpkg.Ext(name)); ext == ".html" || ext == ".htm" {
		b = append(b, pickSpot...)
	}
	ctype := mime.TypeByExtension(pathpkg.Ext(name))
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Content-Security-Policy", pageCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(b)
}

// pickSpot goes at the end of each HTML file of a page: when the app asks, the next click on the page names the spot
// clicked, as a selector and a point, to the app, for a comment on it. The page's own click does not happen then.
const pickSpot = `<script>(()=>{let on=false;const sel=(e)=>{const p=[];for(;e&&e.nodeType===1&&p.length<6;e=e.parentElement){` +
	`if(e.id){p.unshift("#"+CSS.escape(e.id));break}let s=e.localName,n=1;for(let o=e;(o=o.previousElementSibling);)` +
	`if(o.localName===e.localName)n++;p.unshift(n>1?s+":nth-of-type("+n+")":s)}return p.join(" > ")};` +
	`addEventListener("message",(m)=>{if(m.source===parent&&m.data&&m.data.kamar==="pick"){on=!!m.data.on;` +
	`document.documentElement.style.cursor=on?"crosshair":""}});addEventListener("click",(e)=>{if(!on)return;` +
	`e.preventDefault();e.stopPropagation();on=false;document.documentElement.style.cursor="";parent.postMessage({kamar:"spot",` +
	`selector:sel(e.target),x:Math.round(e.pageX),y:Math.round(e.pageY)},"*")},true)})();</script>`

func failPage(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNoPage) {
		fail(w, http.StatusNotFound, err)
		return
	}
	fail(w, http.StatusInternalServerError, err)
}
