package api

import (
	"slices"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
)

// projectsView is the names the search of the settings finds: the projects, their repositories and the keys kamar keeps
// for them, never what a key is.
type projectsView struct {
	Projects []projectNames `json:"projects"`
	// Problem is why some keys may be missing.
	Problem string `json:"problem,omitempty"`
}

type projectNames struct {
	Name  string      `json:"name"`
	Repos []repoNames `json:"repos"`
}

type repoNames struct {
	Source string   `json:"source"`
	Name   string   `json:"name"`
	Keys   []string `json:"keys"`
}

func (s *Server) projectsSection(seen settingsSeen) projectsView {
	v := projectsView{Projects: []projectNames{}}
	for _, name := range seen.config.ProjectNames() {
		p := projectNames{Name: name, Repos: []repoNames{}}
		for _, r := range seen.config.ReposOf(name) {
			rn := repoNames{Source: r.Source, Name: repo.Name(r.Source), Keys: []string{}}
			if gr, ok := github.ParseRemote(r.Source); ok {
				rn.Name = gr.String()
			}
			if s.Vault != nil {
				kept, err := s.Vault.List(r.Source)
				if err != nil {
					v.Problem = err.Error()
				}
				for _, k := range kept {
					rn.Keys = append(rn.Keys, k.Name)
				}
			}
			for _, u := range r.Secrets {
				// kamar.yaml may say where a key goes before the key has a value.
				if !slices.Contains(rn.Keys, u.Name) {
					rn.Keys = append(rn.Keys, u.Name)
				}
			}
			slices.Sort(rn.Keys)
			p.Repos = append(p.Repos, rn)
		}
		v.Projects = append(v.Projects, p)
	}
	return v
}
