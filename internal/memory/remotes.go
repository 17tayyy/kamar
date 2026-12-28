package memory

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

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

// names is a list of names, which a person may also write as a single one.
type names []string

func (n *names) UnmarshalYAML(v *yaml.Node) error {
	if v.Kind == yaml.ScalarNode {
		var one string
		if err := v.Decode(&one); err != nil {
			return err
		}
		if *n = nil; one != "" {
			*n = names{one}
		}
		return nil
	}
	return v.Decode((*[]string)(n))
}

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

// KeepAlso reads the remotes.yaml of a brain folder before wong writes it, which keeps only the project and the folder
// of each repository, and returns what puts back the also each had, to call once it did. A file wong left saying the
// same is put back as it was.
func KeepAlso(brain string) (restore func() error) {
	path := filepath.Join(brain, RemotesFile)
	old, err := os.ReadFile(path)
	var before map[string]Remote
	if err != nil || yaml.Unmarshal(old, &before) != nil {
		return func() error { return nil }
	}
	also := map[string]names{}
	for name, rm := range before {
		if len(rm.Also) > 0 {
			also[strings.ToLower(name)] = rm.Also
		}
	}
	return func() error {
		if len(also) == 0 {
			return nil
		}
		now, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) || bytes.Equal(now, old) {
			return nil
		}
		if err != nil {
			return err
		}
		var after map[string]Remote
		if err := yaml.Unmarshal(now, &after); err != nil {
			return err
		}
		same := len(after) == len(before)
		for name, rm := range after {
			if len(rm.Also) == 0 {
				rm.Also = also[strings.ToLower(name)]
				after[name] = rm
			}
			same = same && rm.Equal(before[name])
		}
		content := old
		if !same {
			var buf bytes.Buffer
			enc := yaml.NewEncoder(&buf)
			enc.SetIndent(2)
			if err := errors.Join(enc.Encode(after), enc.Close()); err != nil {
				return err
			}
			content = buf.Bytes()
		}
		if bytes.Equal(now, content) {
			return nil
		}
		return os.WriteFile(path, content, 0o644)
	}
}
