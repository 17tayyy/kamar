package memory

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"

	wongmemory "github.com/17tayyy/wong/memory"
	"go.yaml.in/yaml/v3"
)

// RemotesFile is the file of the brain that says which project each repository belongs to.
const RemotesFile = "remotes.yaml"

// Remote is a repository as the brain knows it: the shelf of its project, where what its tasks learn goes; the name of
// the folder the user keeps it in, which its notes cite its files by; and the shelves of other projects whose notes it
// reads too, such as one several repositories share.
type Remote struct {
	Project string `yaml:"project"`
	Dir     string `yaml:"dir"`
	Also    names  `yaml:"also,omitempty"`
}

// names is a list of names, which a person may also write as a single one. What is written there and is neither is left
// out, with a line in the log, so that a slip in one repository does not lose what the file says of the rest.
type names []string

func (n *names) UnmarshalYAML(v *yaml.Node) error {
	*n = nil
	items := []*yaml.Node{v}
	if v.Kind == yaml.SequenceNode {
		items = v.Content
	}
	for _, item := range items {
		var one string
		if err := item.Decode(&one); err != nil {
			said := fmt.Sprintf("%s: line %d, in an also, is not the name of a project: left out", RemotesFile, item.Line)
			if _, before := warned.LoadOrStore(said, true); !before {
				log.Print(said)
			}
		} else if one != "" {
			*n = append(*n, one)
		}
	}
	return nil
}

// warned are the lines the log already has: remotes.yaml is read at every step of a task and a session.
var warned sync.Map

// Equal says whether two repositories are known the same.
func (r Remote) Equal(o Remote) bool {
	return r.Project == o.Project && r.Dir == o.Dir && slices.Equal(r.Also, o.Also)
}

// Shared are the shelves of Also, each once, but the repository's own, me, which is the user's, and what names no
// shelf.
func (r Remote) Shared() []string {
	var out []string
	for _, shelf := range r.Also {
		if _, err := wongmemory.Folder(shelf); err == nil && shelf != "me" && shelf != r.Project && !slices.Contains(out, shelf) {
			out = append(out, shelf)
		}
	}
	return out
}

// RemoteIn is what a remotes.yaml says of the repository owner/name.
func RemoteIn(content []byte, repo string) (Remote, bool) {
	var remotes map[string]Remote
	if yaml.Unmarshal(content, &remotes) != nil {
		return Remote{}, false
	}
	for name, rm := range remotes {
		if strings.EqualFold(name, repo) {
			return rm, true
		}
	}
	return Remote{}, false
}

// Sharing are the projects of the repositories a remotes.yaml gives shelves they share with others, each once and in
// order.
func Sharing(content []byte) []string {
	var remotes map[string]Remote
	if yaml.Unmarshal(content, &remotes) != nil {
		return nil
	}
	var out []string
	for _, rm := range remotes {
		if len(rm.Shared()) > 0 {
			out = append(out, rm.Project)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// written is a repository of a remotes.yaml with its also as the user wrote it, whether or not it reads as names.
type written struct {
	Project string    `yaml:"project"`
	Dir     string    `yaml:"dir"`
	Also    yaml.Node `yaml:"also,omitempty"`
}

// HasAlso says whether a remotes.yaml gives any repository an also.
func HasAlso(content []byte) bool {
	var remotes map[string]written
	if yaml.Unmarshal(content, &remotes) != nil {
		return false
	}
	for _, rm := range remotes {
		if !rm.Also.IsZero() {
			return true
		}
	}
	return false
}

// KeepAlso is now, the remotes.yaml wong left, which keeps only the project and the folder of each repository, with the
// also each had in old, as it was written: old itself when now says the same but for that, or is empty, which wong only
// leaves when it is cut as it writes.
func KeepAlso(now, old []byte) ([]byte, error) {
	if len(bytes.TrimSpace(now)) == 0 {
		return old, nil
	}
	var after, before map[string]written
	if err := errors.Join(yaml.Unmarshal(now, &after), yaml.Unmarshal(old, &before)); err != nil {
		return nil, fmt.Errorf("%s: %w", RemotesFile, err)
	}
	also := map[string]*yaml.Node{}
	for name, rm := range before {
		if !rm.Also.IsZero() {
			also[strings.ToLower(name)] = plain(&rm.Also)
		}
	}
	added, same := false, len(after) == len(before)
	for name, rm := range after {
		was, ok := before[name]
		same = same && ok && rm.Also.IsZero() && rm.Project == was.Project && rm.Dir == was.Dir
		if had := also[strings.ToLower(name)]; had != nil && rm.Also.IsZero() {
			rm.Also, added = *had, true
			after[name] = rm
		}
	}
	switch {
	case !added:
		return now, nil
	case same:
		return old, nil
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := errors.Join(enc.Encode(after), enc.Close()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// plain is a value without anchors nor references to them, which may be gone from the file it goes to.
func plain(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return plain(n.Alias)
	}
	out := *n
	out.Anchor, out.Content = "", nil
	for _, c := range n.Content {
		out.Content = append(out.Content, plain(c))
	}
	return &out
}
