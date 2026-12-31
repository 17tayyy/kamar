package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/attach"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/logo"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// A project is told by its logo: the best its repositories carry, one the user uploads, or one an agent draws. kamar.yaml
// says which, in what it says of the project, so that it follows its name and goes with it. The images are files whose
// names change with what they show.

// logosAsked is how many logos the user is given to choose from, and logosFresh how long what a repository carries is
// taken as it was.
const (
	logosAsked = 4
	logosFresh = time.Minute
)

// repoLogo is what kamar found in a repository at a commit: the id of its logo, empty when it carries none.
type repoLogo struct {
	Commit string    `json:"commit"`
	Logo   string    `json:"logo,omitempty"`
	Rank   logo.Rank `json:"rank,omitzero"`
}

// drawnLogos is how the last drawing the user asked for went.
type drawnLogos struct {
	State string   `json:"state"`
	Wish  string   `json:"wish,omitempty"`
	Logos []string `json:"logos,omitempty"`
	Error string   `json:"error,omitempty"`
	// Why is plan when the plan ran out as the agent drew, or claude when Claude Code cannot run at all.
	Why string `json:"why,omitempty"`
}

func (s *Server) logosDir() string { return filepath.Join(s.Data, "logos") }

// copyOf is where kamar reads a repository, and whether it is the user's own checkout: false when there is none yet.
func (s *Server) copyOf(r config.Repo) (dir string, own, ok bool) {
	if _, away := github.ParseRemote(r.Source); !away && repo.IsCheckout(r.Source) {
		return r.Source, true, true
	}
	dir = repo.CloneDir(s.Data, r.Source)
	return dir, false, s.Data != "" && repo.IsCheckout(dir)
}

// repoLogoOf is the logo a repository carries, as kamar last read it; it is looked for again behind the answer when its
// default branch moved. It is not known while kamar has no copy of it.
func (s *Server) repoLogoOf(r config.Repo) (found repoLogo, known bool) {
	key := "logo-found:" + r.Source
	kept, _, _ := s.lastKept(key, logosFresh, func(ctx context.Context) ([]byte, error) {
		var was repoLogo
		if c, ok, _ := s.Store.Cached(key); ok {
			_ = json.Unmarshal(c.Value, &was)
		}
		now, err := s.lookForLogo(ctx, r, was)
		if err != nil {
			return nil, err
		}
		return json.Marshal(now)
	})
	return found, json.Unmarshal(kept.Value, &found) == nil && found.Commit != ""
}

func (s *Server) lookForLogo(ctx context.Context, r config.Repo, was repoLogo) (repoLogo, error) {
	dir, own, ok := s.copyOf(r)
	if !ok {
		return repoLogo{}, nil
	}
	commit, err := repo.Latest(ctx, dir, own)
	if err != nil {
		return repoLogo{}, err
	}
	if commit == was.Commit && (was.Logo == "" || logo.Kept(s.logosDir(), was.Logo)) {
		return was, nil
	}
	found, ok, err := logo.In(ctx, dir, commit, repo.Name(r.Source))
	if err != nil || !ok {
		return repoLogo{Commit: commit}, err
	}
	id, err := logo.Save(s.logosDir(), logo.OfRepo, found.Logo)
	return repoLogo{Commit: commit, Logo: id, Rank: found.Rank}, err
}

// foundLogo is the best logo of the repositories of a project, and whether kamar looked in all of them.
func (s *Server) foundLogo(c config.Config, project string) (id string, all bool) {
	var best repoLogo
	all = true
	for _, r := range c.ReposOf(project) {
		found, known := s.repoLogoOf(r)
		all = all && known
		if found.Logo != "" && (best.Logo == "" || found.Rank.Compare(best.Rank) < 0) {
			best = found
		}
	}
	return best.Logo, all
}

// logoOf is the logo a project is told by, empty for its initial.
func (s *Server) logoOf(c config.Config, project string) string {
	picked := c.ProjectNamed(project).Logo
	if picked == config.LogoLetter {
		return ""
	}
	if logo.Kept(s.logosDir(), picked) {
		return picked
	}
	id, _ := s.foundLogo(c, project)
	return id
}

func (s *Server) logoFile(w http.ResponseWriter, r *http.Request) {
	if !logo.Serve(w, r, s.logosDir(), r.PathValue("file")) {
		fail(w, http.StatusNotFound, errors.New("no such logo"))
	}
}

// logoView is what the window of a project's logo shows. Repo is the one of its repositories, and Drawn what the agent
// last drew for the user to choose.
type logoView struct {
	Project string `json:"project"`
	// Logo is the one it is told by, and From where it comes from: repo, mine, drawn or letter.
	Logo  string     `json:"logo,omitempty"`
	From  string     `json:"from"`
	Repo  string     `json:"repo,omitempty"`
	Drawn drawnLogos `json:"drawn"`
	// Held says the plan of the tasks has no room now for an agent to draw, and Draws that this kamar has one.
	Held  bool `json:"held,omitempty"`
	Draws bool `json:"draws"`
}

func projectGone(name string) error {
	return no("project_gone", fmt.Sprintf("kamar has no project named %q", name), map[string]any{"name": name})
}

func (s *Server) getLogo(w http.ResponseWriter, r *http.Request) {
	name, c := r.URL.Query().Get("project"), s.Config.Get()
	if !slices.Contains(c.ProjectNames(), name) {
		refuseChange(w, projectGone(name))
		return
	}
	v := logoView{Project: name, Logo: s.logoOf(c, name), Drawn: s.drawnFor(c, name), Held: s.OwnHeld() != "", Draws: s.Drawer != nil}
	if v.From = logo.From(v.Logo); v.From == "" {
		v.From = config.LogoLetter
	}
	v.Repo, _ = s.foundLogo(c, name)
	v.Drawn.Logos = withPicked(v.Drawn.Logos, v.Logo)
	reply(w, http.StatusOK, v)
}

// setLogo picks the logo of a project: that of its repositories, its initial, one kamar keeps or the image that comes.
func (s *Server) setLogo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Project string `json:"project"`
		Pick    string `json:"pick"`
		Data    []byte `json:"data"`
	}
	if err := attach.Read(w, r, &in, logo.Max); err != nil {
		if errors.As(err, &attach.TooBig{}) {
			err = no("logo_big", logo.ErrBig.Error(), nil)
		}
		refuseChange(w, err)
		return
	}
	pick, err := in.Pick, error(nil)
	switch {
	case len(in.Data) > 0:
		pick, err = s.uploaded(in.Data)
	case pick == config.LogoRepo:
		if found, _ := s.foundLogo(s.Config.Get(), in.Project); found == "" {
			err = no("logo_none", "its repositories carry no logo", nil)
		}
	case pick != config.LogoLetter && !logo.Kept(s.logosDir(), pick):
		err = no("logo_gone", "kamar no longer has that logo", nil)
	}
	if err == nil {
		err = s.Config.Update(func(c *config.Config) error {
			if !slices.Contains(c.ProjectNames(), in.Project) {
				return projectGone(in.Project)
			}
			p := c.ProjectNamed(in.Project)
			p.Logo = pick
			c.SetProject(p)
			return nil
		})
	}
	if err != nil {
		refuseChange(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"logo": s.logoOf(s.Config.Get(), in.Project)})
}

func (s *Server) uploaded(data []byte) (string, error) {
	if len(data) > logo.Max {
		return "", no("logo_big", logo.ErrBig.Error(), nil)
	}
	l, err := logo.Read(data)
	switch {
	case errors.Is(err, logo.ErrBig):
		return "", no("logo_big", err.Error(), nil)
	case errors.Is(err, logo.ErrEmpty):
		return "", no("logo_empty", err.Error(), nil)
	case err != nil:
		return "", no("logo_type", err.Error(), nil)
	}
	return logo.Save(s.logosDir(), logo.Mine, l)
}

// logoKey is what the drawings of a project are kept by, made for it the first time.
func (s *Server) logoKey(project string) (key string, err error) {
	if key = s.Config.Get().ProjectNamed(project).LogoKey; key != "" {
		return key, nil
	}
	err = s.Config.Update(func(c *config.Config) error {
		if !slices.Contains(c.ProjectNames(), project) {
			return projectGone(project)
		}
		p := c.ProjectNamed(project)
		if p.LogoKey == "" {
			p.LogoKey = strings.ToLower(rand.Text())
			c.SetProject(p)
		}
		key = p.LogoKey
		return nil
	})
	return key, err
}

// drawnIn is the project whose drawings are kept by key, whatever became of its name and its repositories meanwhile.
func drawnIn(c config.Config, key string) (config.Project, bool) {
	for _, name := range c.ProjectNames() {
		if p := c.ProjectNamed(name); p.LogoKey == key {
			return p, true
		}
	}
	return config.Project{}, false
}

func (s *Server) drawnFor(c config.Config, project string) (d drawnLogos) {
	key := c.ProjectNamed(project).LogoKey
	if key == "" {
		return d
	}
	if kept, ok, _ := s.Store.Cached("logos-drawn:" + key); ok {
		_ = json.Unmarshal(kept.Value, &d)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drawing[key] {
		d.State, d.Error, d.Why = "drawing", "", ""
	} else if d.State == "drawing" {
		// kamar stopped while the agent drew.
		d.State = ""
	}
	return d
}

// withPicked are the drawings to choose from, with the one that is the logo when it is of before them: it is not lost for
// drawing again, nor for picking another.
func withPicked(drawn []string, picked string) []string {
	if logo.From(picked) != logo.Drawn || slices.Contains(drawn, picked) {
		return drawn
	}
	return append(slices.Clone(drawn), picked)
}

func (s *Server) keepDrawn(key string, d drawnLogos) {
	value, err := json.Marshal(d)
	if err == nil {
		err = s.Store.SetCached("logos-drawn:"+key, store.Cached{Value: value, At: time.Now().UTC()})
	}
	if err != nil {
		log.Printf("keeping the logos drawn: %v", err)
	}
}

// claimDrawing says logos are being drawn for a project from now on, unless they already are.
func (s *Server) claimDrawing(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drawing[key] {
		return false
	}
	if s.drawing == nil {
		s.drawing = map[string]bool{}
	}
	s.drawing[key] = true
	return true
}

func (s *Server) drawingDone(key string) {
	s.mu.Lock()
	delete(s.drawing, key)
	s.mu.Unlock()
	s.Hub.Publish(Event{Type: "changed"})
}

// drawLogos has the agent draw logos for the user to choose, with what they want, if they say it. It spends the plan of
// the tasks, so that it does not start while that has no room.
func (s *Server) drawLogos(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Project string `json:"project"`
		Wish    string `json:"wish"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	switch {
	case !slices.Contains(s.Config.Get().ProjectNames(), in.Project):
		refuseChange(w, projectGone(in.Project))
		return
	case s.Drawer == nil:
		refuseChange(w, no("logo_no_agents", "this kamar runs no agents", nil))
		return
	}
	if why := s.OwnHeld(); why != "" {
		refuseChange(w, no("logo_held", why, nil))
		return
	}
	key, err := s.logoKey(in.Project)
	if err != nil {
		refuseChange(w, err)
		return
	}
	if s.claimDrawing(key) {
		base := s.ctx
		if base == nil {
			base = context.Background()
		}
		c := s.Config.Get()
		was := s.drawnFor(c, in.Project)
		wish := clip(strings.TrimSpace(in.Wish), 500)
		go func() {
			defer s.drawingDone(key)
			ids, err := s.draw(base, c, in.Project, wish, logosAsked)
			d := drawnLogos{State: "ready", Wish: wish, Logos: ids}
			if err != nil {
				// The ones of before stay, for the user to have something to choose.
				d = drawnLogos{State: "failed", Wish: wish, Logos: was.Logos, Error: err.Error(), Why: whyNoAgent(err)}
			}
			if p, ok := drawnIn(s.Config.Get(), key); ok {
				d.Logos = withPicked(d.Logos, p.Logo)
				s.keepDrawn(key, d)
			}
		}()
		s.Hub.Publish(Event{Type: "changed"})
	}
	reply(w, http.StatusAccepted, map[string]any{"state": "drawing"})
}

// whyNoAgent is what kept every agent from running, when err says so.
func whyNoAgent(err error) string {
	switch {
	case errors.Is(err, factory.ErrPlanSpent):
		return "plan"
	case agent.Unavailable(err) != nil:
		return "claude"
	}
	return ""
}

// draw has the agent draw n logos for a project, and keeps those that are fit to be one.
func (s *Server) draw(ctx context.Context, c config.Config, project, wish string, n int) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	ask := factory.LogoAsk{Project: project, Wish: wish, N: n}
	for _, r := range c.ReposOf(project) {
		dir, own, ok := s.copyOf(r)
		if !ok {
			continue
		}
		if commit, err := repo.Latest(ctx, dir, own); err == nil {
			if ask.Readme = logo.Readme(ctx, dir, commit); ask.Readme != "" {
				break
			}
		}
	}
	drawn, err := s.Drawer(ctx, ask)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, svg := range drawn {
		l, err := logo.ReadDrawn(svg)
		if err != nil {
			log.Printf("a logo the agent drew for %s: %v", project, err)
			continue
		}
		id, err := logo.Save(s.logosDir(), logo.Drawn, l)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("the agent drew nothing that can be a logo")
	}
	return ids, nil
}

// KeepLogos looks for the logos the repositories carry, and has the agent draw one, once, for each project that has none,
// while the plan has room, until ctx ends.
func (s *Server) KeepLogos(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		wait := s.drawMissing(ctx)
		if wait > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// drawMissing has a logo drawn for each project nobody picked one for, whose repositories carry none and that had none
// drawn before. It gives how long to leave it when no agent can run.
func (s *Server) drawMissing(ctx context.Context) (wait time.Duration) {
	if s.Config == nil {
		return 0
	}
	for _, name := range s.Config.Get().ProjectNames() {
		if ctx.Err() != nil {
			return 0
		}
		// The projects may have changed while another's was drawn.
		c := s.Config.Get()
		if !slices.Contains(c.ProjectNames(), name) {
			continue
		}
		found, all := s.foundLogo(c, name)
		if p := c.ProjectNamed(name); found != "" || !all || s.Drawer == nil || p.Logo != "" || p.LogoDrawn {
			continue
		}
		if paused, _, err := s.Store.Paused(); paused || err != nil || s.OwnHeld() != "" {
			return 0
		}
		key, err := s.logoKey(name)
		if err != nil {
			// With no way to say it was drawn, it would be drawn at each pass.
			log.Printf("the logo of %s: %v", name, err)
			return time.Hour
		}
		if !s.claimDrawing(key) {
			continue
		}
		was := s.drawnFor(s.Config.Get(), name)
		ids, err := s.draw(ctx, c, name, "", 1)
		if ctx.Err() != nil || whyNoAgent(err) != "" {
			// It was not for the agent to say: it is tried again once one can run.
			s.drawingDone(key)
			return time.Hour
		}
		if err != nil {
			log.Printf("drawing the logo of %s: %v", name, err)
		} else {
			s.keepDrawn(key, drawnLogos{State: "ready", Wish: was.Wish, Logos: withPicked(was.Logos, ids[0])})
		}
		if err := s.Config.Update(func(now *config.Config) error {
			p, ok := drawnIn(*now, key)
			if !ok {
				// All its repositories left it: the one they went to has the drawing, unless it was there before.
				p = now.ProjectNamed(now.ProjectOf(c.ReposOf(name)[0].Source))
				if p.Name == "" || slices.Contains(c.ProjectNames(), p.Name) {
					return nil
				}
				if p.LogoKey == "" {
					p.LogoKey = key
				}
			}
			// The user may have picked one while it was drawn.
			if p.LogoDrawn = true; p.Logo == "" && len(ids) > 0 {
				p.Logo = ids[0]
			}
			now.SetProject(p)
			return nil
		}); err != nil {
			log.Printf("the logo of %s: %v", name, err)
			wait = time.Hour
		}
		s.drawingDone(key)
		if wait > 0 {
			return wait
		}
	}
	return 0
}
