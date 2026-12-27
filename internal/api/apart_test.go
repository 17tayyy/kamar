package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The accounts of each computer, the ideas and issues with their captures, and the log of a task's run stand without the
// conversations: their code imports nothing of internal/chat, uses nothing the files of the conversations declare and
// none of the fields of Server that are the conversations' own.
func TestNothingThatStaysHangsFromTheConversations(t *testing.T) {
	for _, c := range []struct {
		dir, chats string
		apart      []string
	}{
		{".", "chat*.go", []string{"accounts.go", "remoteaccount.go", "workerpoll.go", "ownissues.go", "runs.go"}},
		{"../remote", "chat*.go", []string{"listener.go"}},
		{"../account", "", nil},
		{"../attach", "", nil},
		{"../sessionlog", "", nil},
	} {
		rest, methods := map[string]string{}, map[string]string{}
		if c.chats != "" {
			chats := parsed(t, c.dir, c.chats)
			for name, f := range chats {
				declared(f, name, rest)
			}
			for name, f := range chats {
				methodsOf(f, name, rest, methods)
			}
			if len(rest) == 0 || len(methods) == 0 {
				t.Fatalf("%s: the files of the conversations declare nothing", c.dir)
			}
		}
		files := parsed(t, c.dir, "*.go")
		apart := c.apart
		if apart == nil {
			for name := range files {
				apart = append(apart, name)
			}
		}
		if c.dir == "." {
			own := chatFields(files, c.chats, c.apart)
			for _, field := range []string{"chats", "feeds"} {
				if !slices.Contains(own, field) {
					t.Errorf("Server.%s is not among the fields only the conversations use: %v", field, own)
				}
			}
			for _, field := range own {
				methods[field] = "the conversations in Server"
			}
		}
		for _, name := range apart {
			f, ok := files[name]
			if !ok {
				t.Errorf("%s/%s is gone: say here where what it had is", c.dir, name)
				continue
			}
			for _, i := range f.Imports {
				if strings.HasSuffix(strings.Trim(i.Path.Value, `"`), "/internal/chat") {
					t.Errorf("%s/%s imports internal/chat", c.dir, name)
				}
			}
			for _, used := range uses(f, rest, methods) {
				t.Errorf("%s/%s uses %s", c.dir, name, used)
			}
		}
	}
}

// parsed are the files of dir that pattern names, but for its tests.
func parsed(t *testing.T, dir, pattern string) map[string]*ast.File {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*ast.File{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if out[filepath.Base(path)], err = parser.ParseFile(token.NewFileSet(), path, src, 0); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// declared notes in rest what f, called name, declares for the whole package, but for methods.
func declared(f *ast.File, name string, rest map[string]string) {
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				rest[d.Name.Name] = name
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					rest[spec.Name.Name] = name
				case *ast.ValueSpec:
					for _, n := range spec.Names {
						rest[n.Name] = name
					}
				}
			}
		}
	}
}

// methodsOf notes in methods those f, called name, gives to types that are not in rest, such as Server: one of a type of
// the conversations is not used without the type.
func methodsOf(f *ast.File, name string, rest, methods map[string]string) {
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv == nil {
			continue
		}
		of := fn.Recv.List[0].Type
		if star, ok := of.(*ast.StarExpr); ok {
			of = star.X
		}
		if id, ok := of.(*ast.Ident); ok && rest[id.Name] == "" {
			methods[fn.Name.Name] = name
		}
	}
}

// chatFields are the fields of Server that are the conversations' own: those the files pattern names use and no other of
// files does, leaving aside the ones in apart, whose use of them is what is looked for.
func chatFields(files map[string]*ast.File, pattern string, apart []string) []string {
	inChats, elsewhere := map[string]bool{}, map[string]bool{}
	fields := map[string]bool{}
	for name, f := range files {
		if o := f.Scope.Lookup("Server"); o != nil {
			for _, field := range o.Decl.(*ast.TypeSpec).Type.(*ast.StructType).Fields.List {
				for _, n := range field.Names {
					fields[n.Name] = true
				}
			}
		}
		used := elsewhere
		if ok, _ := filepath.Match(pattern, name); ok {
			used = inChats
		} else if slices.Contains(apart, name) {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && isServer(sel.X) {
				used[sel.Sel.Name] = true
			}
			return true
		})
	}
	var out []string
	for name := range fields {
		if inChats[name] && !elsewhere[name] {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// isServer says whether x is a receiver or a parameter of type *Server.
func isServer(x ast.Expr) bool {
	id, ok := x.(*ast.Ident)
	if !ok || id.Obj == nil {
		return false
	}
	field, ok := id.Obj.Decl.(*ast.Field)
	if !ok {
		return false
	}
	star, ok := field.Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	of, ok := star.X.(*ast.Ident)
	return ok && of.Name == "Server"
}

// uses are the names f uses of those in rest, and of those in methods as a method or a field of a variable, such as s.
func uses(f *ast.File, rest, methods map[string]string) []string {
	var out []string
	note := func(name, from string) {
		if said := name + ", of " + from; !slices.Contains(out, said) {
			out = append(out, said)
		}
	}
	// What the parser finds no declaration for in f itself is of the rest of the package.
	for _, id := range f.Unresolved {
		if from, ok := rest[id.Name]; ok {
			note(id.Name, from)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if _, ofVar := sel.X.(*ast.Ident); ofVar && methods[sel.Sel.Name] != "" {
				note(sel.Sel.Name, methods[sel.Sel.Name])
			}
		}
		return true
	})
	return out
}
