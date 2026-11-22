package factory

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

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

// mediaKinds are the images and videos a trial may leave as evidence, by extension. Any other file is evidence when
// it is UTF-8 text, a log.
var mediaKinds = map[string]string{
	".png": "image", ".jpg": "image", ".jpeg": "image",
	".webm": "video", ".mp4": "video",
}

var (
	evidenceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	badRunes     = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	goodExt      = regexp.MustCompile(`^\.[A-Za-z0-9]{1,10}$`)
)

// fitMax is how long fitName leaves a name, short of the 100 an evidence name may take, for freeName to add a number.
const fitMax = 96

const (
	badName = "only names of up to 100 letters, digits, dots, dashes and underscores, starting with a letter or a digit, are kept"
	binary  = "binary, and only images (png, jpg), videos (webm, mp4) and text files are kept"
)

// EvidenceName says whether a file of evidence may be called name.
func EvidenceName(name string) bool {
	return evidenceName.MatchString(name)
}

// MediaKind is image or video when name is one by its extension, or nothing.
func MediaKind(name string) string {
	return mediaKinds[strings.ToLower(filepath.Ext(name))]
}

// EvidenceKind is what a file of evidence called name is, image, video or log, the last one when content is UTF-8
// text without null bytes whatever its name, or nothing when it may not be evidence.
func EvidenceKind(name string, content io.Reader) string {
	if !EvidenceName(name) {
		return ""
	}
	if kind := MediaKind(name); kind != "" {
		return kind
	}
	if isText(content) {
		return "log"
	}
	return ""
}

// isText says whether r holds valid UTF-8 without null bytes, read a piece at a time.
func isText(r io.Reader) bool {
	buf := make([]byte, 64<<10)
	carry := 0
	for {
		n, err := r.Read(buf[carry:])
		chunk := buf[:carry+n]
		if bytes.IndexByte(chunk[carry:], 0) >= 0 {
			return false
		}
		end := len(chunk)
		if err == nil {
			// A rune cut by the end of the piece is read whole with the next one.
			for i := 1; i <= utf8.UTFMax-1 && i <= len(chunk); i++ {
				if utf8.RuneStart(chunk[len(chunk)-i]) {
					if !utf8.FullRune(chunk[len(chunk)-i:]) {
						end = len(chunk) - i
					}
					break
				}
			}
		}
		if !utf8.Valid(chunk[:end]) {
			return false
		}
		carry = copy(buf, chunk[end:])
		switch {
		case err == io.EOF:
			return true
		case err != nil:
			return false
		}
	}
}

func fileKind(name, path string) string {
	if MediaKind(name) != "" {
		return MediaKind(name)
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	return EvidenceKind(name, f)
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
// binary file that is not an image nor a video, one too big, or one past what the task may keep: what is left of the task's EvidenceTaskMax
// once its other rounds take theirs.
func Evidence(dir string, left int64) ([]EvidenceFile, []string) {
	return evidence(dir, left, true)
}

// KeptEvidence is the evidence a round's folder holds once kamar kept in it only what may be evidence, as
// keepEvidence and an upload to the server do: by name and size, without reading the files again, as any one that is
// not an image nor a video was kept because it is text.
func KeptEvidence(dir string) []EvidenceFile {
	kept, _ := evidence(dir, EvidenceTaskMax, false)
	return kept
}

func evidence(dir string, left int64, read bool) ([]EvidenceFile, []string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	var kept []EvidenceFile
	var dropped []string
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		kind := ""
		if info.Mode().IsRegular() && EvidenceName(e.Name()) && info.Size() <= EvidenceFileMax {
			switch {
			case read:
				kind = fileKind(e.Name(), filepath.Join(dir, e.Name()))
			case MediaKind(e.Name()) != "":
				kind = MediaKind(e.Name())
			default:
				kind = "log"
			}
		}
		switch {
		case !info.Mode().IsRegular():
			dropped = append(dropped, e.Name()+": not a file")
		case !EvidenceName(e.Name()):
			dropped = append(dropped, e.Name()+": "+badName)
		case info.Size() > EvidenceFileMax:
			dropped = append(dropped, fmt.Sprintf("%s: %s, more than the %s a file may take", e.Name(), size(info.Size()), size(EvidenceFileMax)))
		case kind == "":
			dropped = append(dropped, e.Name()+": "+binary)
		case info.Size() > left:
			dropped = append(dropped, fmt.Sprintf("%s: %s, past the %s a task may keep", e.Name(), size(info.Size()), size(EvidenceTaskMax)))
		default:
			left -= info.Size()
			kept = append(kept, EvidenceFile{Name: e.Name(), Kind: kind, Size: info.Size()})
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
		for _, f := range KeptEvidence(filepath.Join(data, "evidence", id, rd.Name())) {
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

// fitName is name when it may be the name of a file of evidence, or else one that may: with what may not be in it
// as dashes, its middle cut, its extension kept, and a short suffix taken from orig, for two long names alike not to
// come out the same.
func fitName(name, orig string) string {
	if EvidenceName(name) {
		return name
	}
	ext := filepath.Ext(name)
	if !goodExt.MatchString(ext) {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	stem = strings.TrimLeft(badRunes.ReplaceAllString(stem, "-"), "._-")
	sum := sha256.Sum256([]byte(orig))
	tag := "-" + hex.EncodeToString(sum[:4])
	if room := fitMax - len(tag) - len(ext); len(stem) > room {
		head := (room - 1) / 2
		stem = strings.TrimRight(stem[:head], "-") + "-" + strings.TrimLeft(stem[len(stem)-(room-1-head):], "-")
	}
	stem = strings.TrimRight(stem, "._-")
	if stem == "" {
		stem = "file"
	}
	return stem + tag + ext
}

// renameEvidence gives the files in a round's folder whose name may not be evidence one that may, as fitName does,
// and says what each renamed file was, by its new name. Hidden files keep their name, and are not evidence.
func renameEvidence(dir string) map[string]string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	from := map[string]string{}
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") || EvidenceName(e.Name()) {
			continue
		}
		if name := freeName(dir, fitName(e.Name(), e.Name())); name != "" && os.Rename(filepath.Join(dir, e.Name()), filepath.Join(dir, name)) == nil {
			from[name] = e.Name()
		}
	}
	return from
}

// keepEvidence leaves in a round's folder only what may be evidence, with the logs' secrets hidden, and says what
// it removed and why, and what it moved there from a subfolder or renamed, and as what.
func keepEvidence(dir string, left int64, secrets map[string]string) ([]EvidenceFile, []string, []string) {
	from, dropped := flattenEvidence(dir)
	for name, orig := range renameEvidence(dir) {
		from[name] = orig
	}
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
		kept = KeptEvidence(dir)
	}
	return kept, dropped, flattened
}

// flattenEvidence moves the files in a round's subfolders, at any depth, to the round's folder, with their path in
// their name (before/run-01.txt becomes before-run-01.txt) and without overwriting any other, and removes the
// subfolders. It neither follows links nor keeps hidden files nor what is in hidden folders, gives a name that may
// be evidence to what has one that may not, as fitName does, and says what each moved file was, by its new name, and
// what it removed and why.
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
			if strings.HasPrefix(rel, ".") || strings.Contains(rel, "/.") {
				dropped = append(dropped, rel+": "+badName)
				return nil
			}
			name := freeName(dir, fitName(strings.ReplaceAll(rel, "/", "-"), rel))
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
		if !EvidenceName(try) {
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
