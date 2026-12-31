package exetest

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// busyAfter is how many of n programs are busy when run right after write writes them, while others start processes.
func busyAfter(t *testing.T, n int, write func(path string) error) int {
	t.Helper()
	stop := make(chan struct{})
	var others sync.WaitGroup
	defer others.Wait()
	defer close(stop)
	for range 4 {
		others.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					_ = exec.Command("true").Run()
				}
			}
		})
	}
	busy, dir := 0, t.TempDir()
	for i := range n {
		path := filepath.Join(dir, strconv.Itoa(i))
		if err := write(path); err != nil {
			t.Fatal(err)
		}
		if err := exec.Command(path).Run(); errors.Is(err, syscall.ETXTBSY) {
			busy++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	return busy
}

func TestAProgramRunsAtOnceWhileOtherTestsStartProcesses(t *testing.T) {
	const program = "#!/bin/sh\nexit 0\n"
	if n := busyAfter(t, 500, func(path string) error { return File(path, program) }); n != 0 {
		t.Errorf("%d of 500 programs were busy", n)
	}
}

// writers are the calls of a test that write a program by hand: those given a mode that lets a file run, but the ones
// that make a folder or change the mode of what is there.
func writers(set *token.FileSet, f *ast.File) []string {
	var found []string
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if s, ok := c.Fun.(*ast.SelectorExpr); ok && (s.Sel.Name == "Mkdir" || s.Sel.Name == "MkdirAll" || s.Sel.Name == "Chmod") {
			return true
		}
		for _, a := range c.Args {
			l, ok := a.(*ast.BasicLit)
			if !ok || l.Kind != token.INT || !strings.HasPrefix(l.Value, "0") {
				continue
			}
			if mode, err := strconv.ParseInt(l.Value, 0, 64); err == nil && len(l.Value) >= 4 && mode&0o111 != 0 {
				found = append(found, set.Position(l.Pos()).String())
			}
		}
		return true
	})
	return found
}

func TestNoTestWritesAProgramByHand(t *testing.T) {
	root, read := filepath.Join("..", ".."), 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			// The tests of app/, a module of its own, start one process at a time.
			if n := d.Name(); n == "node_modules" || n == "testdata" || rel == "app" || strings.HasPrefix(n, ".") && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		ofTests := strings.HasSuffix(rel, "_test.go") || strings.HasSuffix(filepath.Dir(rel), "test") && strings.HasSuffix(rel, ".go")
		if !ofTests || strings.HasPrefix(rel, "internal/exetest/") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		read++
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, rel, src, 0)
		if err != nil {
			return err
		}
		for _, at := range writers(set, f) {
			t.Errorf("%s: write a program with exetest.Write: written by hand, it fails now and then with \"text file busy\"", at)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read < 100 {
		t.Errorf("read %d files of tests only: is %s the repository?", read, root)
	}
}

func TestAProgramWrittenByHandIsFound(t *testing.T) {
	for call, want := range map[string]int{
		`os.WriteFile(bin, script, 0o755)`:                 1,
		`os.WriteFile(bin, script, 0700)`:                  1,
		`os.OpenFile(bin, os.O_CREATE|os.O_WRONLY, 0o711)`: 1,
		`write(bin, script, 0o755)`:                        1,
		`os.WriteFile(page, text, 0o644)`:                  0,
		`os.MkdirAll(dir, 0o755)`:                          0,
		`os.Chmod(dir, 0o700)`:                             0,
		`exetest.Write(t, bin, script)`:                    0,
		`wait(0, 1755)`:                                    0,
	} {
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, "x.go", "package x\n\nfunc x() { "+call+" }\n", 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := writers(set, f); len(got) != want {
			t.Errorf("%s: found %v, not %d", call, got, want)
		}
	}
}
