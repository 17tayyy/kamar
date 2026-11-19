package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/vault"
)

// EvidenceEnv is the environment variable that tells a round's agent, while it works and when it tries its change,
// where to leave what shows it: the screenshots, the videos of the walk through, a log and the outputs of what it ran.
// Repositories' verify skills read it too.
const EvidenceEnv = "KAMAR_EVIDENCE"

const (
	// EvidenceFileMax is the most one file of evidence may weigh, and EvidenceTaskMax all of a task's, every round.
	EvidenceFileMax int64 = 100 << 20
	EvidenceTaskMax int64 = 200 << 20
)

// evidenceKinds are the files a trial may leave as evidence, by extension, and what they are.
var evidenceKinds = map[string]string{
	".png": "image", ".jpg": "image", ".jpeg": "image",
	".webm": "video", ".mp4": "video",
	".md": "log", ".json": "log", ".txt": "log", ".log": "log",
}

var evidenceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// EvidenceKind is what a file of evidence is, image, video or log, by its name, or nothing when it may not be one.
func EvidenceKind(name string) string {
	if !evidenceName.MatchString(name) {
		return ""
	}
	return evidenceKinds[strings.ToLower(filepath.Ext(name))]
}

// EvidenceDir is where the evidence of a task's round is, under kamar's data.
func EvidenceDir(data, id string, round int) string {
	return filepath.Join(data, "evidence", id, strconv.Itoa(round))
}

// EvidenceFile is one file of a round's evidence.
type EvidenceFile struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
}

// Evidence is the evidence a round's folder holds, by name, with what in it may not be evidence and why, such as a
// file of another type, one too big, or one past what the task may keep: what is left of the task's EvidenceTaskMax
// once its other rounds take theirs.
func Evidence(dir string, left int64) ([]EvidenceFile, []string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	var kept []EvidenceFile
	var dropped []string
	for _, e := range entries {
		info, err := e.Info()
		switch {
		case err != nil:
			continue
		case !info.Mode().IsRegular():
			dropped = append(dropped, e.Name()+": not a file")
		case EvidenceKind(e.Name()) == "":
			dropped = append(dropped, e.Name()+": only png, jpg, webm, mp4, md, json, txt and log files are kept")
		case info.Size() > EvidenceFileMax:
			dropped = append(dropped, fmt.Sprintf("%s: %s, more than the %s a file may take", e.Name(), size(info.Size()), size(EvidenceFileMax)))
		case info.Size() > left:
			dropped = append(dropped, fmt.Sprintf("%s: %s, past the %s a task may keep", e.Name(), size(info.Size()), size(EvidenceTaskMax)))
		default:
			left -= info.Size()
			kept = append(kept, EvidenceFile{Name: e.Name(), Kind: EvidenceKind(e.Name()), Size: info.Size()})
		}
	}
	return kept, dropped
}

// EvidenceLeft is how much evidence a task may still keep besides the round's in skip.
func EvidenceLeft(data, id string, skip int) int64 {
	left := EvidenceTaskMax
	rounds, _ := os.ReadDir(filepath.Join(data, "evidence", id))
	for _, rd := range rounds {
		if n, err := strconv.Atoi(rd.Name()); err != nil || n == skip {
			continue
		}
		kept, _ := Evidence(filepath.Join(data, "evidence", id, rd.Name()), EvidenceTaskMax)
		for _, f := range kept {
			left -= f.Size
		}
	}
	return max(left, 0)
}

// newEvidenceDir makes the empty folder a task's round leaves its evidence in, from when its agent starts to when its
// trial ends: what an earlier run of the round left there does not stay.
func newEvidenceDir(data, id string, round int) (string, error) {
	dir := EvidenceDir(data, id, round)
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	return dir, os.MkdirAll(dir, 0o700)
}

// keepEvidence leaves in a round's folder only what may be evidence, with the logs' secrets hidden, and says what
// it removed and why, and what it moved there from a subfolder, and as what.
func keepEvidence(dir string, left int64, secrets map[string]string) ([]EvidenceFile, []string, []string) {
	from, dropped := flattenEvidence(dir)
	kept, more := Evidence(dir, left)
	for _, d := range more {
		name, why, _ := strings.Cut(d, ":")
		_ = os.RemoveAll(filepath.Join(dir, name))
		if orig, ok := from[name]; ok {
			d = orig + ":" + why
		}
		dropped = append(dropped, d)
	}
	var flattened []string
	for _, f := range kept {
		if orig, ok := from[f.Name]; ok {
			flattened = append(flattened, orig+": kept as "+f.Name)
		}
	}
	if len(secrets) > 0 {
		for _, f := range kept {
			if f.Kind != "log" {
				continue
			}
			path := filepath.Join(dir, f.Name)
			if data, err := os.ReadFile(path); err == nil {
				if hidden := vault.Redact(string(data), secrets); hidden != string(data) {
					_ = os.WriteFile(path, []byte(hidden), 0o600)
				}
			}
		}
		kept, _ = Evidence(dir, left)
	}
	return kept, dropped, flattened
}

// flattenEvidence moves the files in a round's subfolders, at any depth, to the round's folder, with their path in
// their name (before/run-01.txt becomes before-run-01.txt) and without overwriting any other, and removes the
// subfolders. It neither follows links nor keeps what may not be evidence by its name, and says what each moved file
// was, by its new name, and what it removed and why.
func flattenEvidence(dir string) (map[string]string, []string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	from := map[string]string{}
	var dropped []string
	for _, top := range entries {
		if !top.IsDir() {
			continue
		}
		sub := filepath.Join(dir, top.Name())
		_ = filepath.WalkDir(sub, func(path string, d os.DirEntry, err error) error {
			rel, _ := filepath.Rel(dir, path)
			rel = filepath.ToSlash(rel)
			switch {
			case err != nil:
				dropped = append(dropped, rel+": could not be read")
				return nil
			case d.IsDir():
				return nil
			case !d.Type().IsRegular():
				dropped = append(dropped, rel+": not a file")
				return nil
			}
			name := strings.ReplaceAll(rel, "/", "-")
			if EvidenceKind(name) == "" {
				dropped = append(dropped, rel+": only png, jpg, webm, mp4, md, json, txt and log files are kept, with a name of letters, digits, dots, dashes and underscores")
				return nil
			}
			name = freeName(dir, name)
			if name == "" || os.Rename(path, filepath.Join(dir, name)) != nil {
				dropped = append(dropped, rel+": could not be moved out of its folder")
				return nil
			}
			from[name] = rel
			return nil
		})
		_ = os.RemoveAll(sub)
	}
	return from, dropped
}

// freeName is name, or name with a number before its extension, such that no file in dir has it, or nothing when
// every such name is taken or too long to be evidence.
func freeName(dir, name string) string {
	ext := filepath.Ext(name)
	for i := 1; i < 100; i++ {
		try := name
		if i > 1 {
			try = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), i, ext)
		}
		if EvidenceKind(try) == "" {
			return ""
		}
		if _, err := os.Lstat(filepath.Join(dir, try)); os.IsNotExist(err) {
			return try
		}
	}
	return ""
}

func size(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d KB", max(n>>10, 1))
}
