package store

import (
	"errors"
	"testing"
)

func TestAPageKeepsEachVersionAndItsComments(t *testing.T) {
	s, _ := open(t)
	if _, err := s.PublishPage("", "Plan", "c1", "", map[string][]byte{"style.css": []byte("a{}")}); err == nil {
		t.Error("a page without index.html was published")
	}
	p, err := s.PublishPage("", "Plan", "c1", "", map[string][]byte{"index.html": []byte("<h1>one</h1>"), "style.css": []byte("a{}")})
	if err != nil || p.Version != 1 || p.Chat != "c1" || p.Title != "Plan" {
		t.Fatalf("published %+v, %v", p, err)
	}
	p2, err := s.PublishPage(p.ID, "", "", "", map[string][]byte{"index.html": []byte("<h1>two</h1>")})
	if err != nil || p2.Version != 2 || p2.Title != "Plan" || p2.Chat != "c1" {
		t.Fatalf("second version %+v, %v", p2, err)
	}
	if b, err := s.PageFile(p.ID, 1, "index.html"); err != nil || string(b) != "<h1>one</h1>" {
		t.Errorf("version 1 = %q, %v", b, err)
	}
	if b, err := s.PageFile(p.ID, 2, "index.html"); err != nil || string(b) != "<h1>two</h1>" {
		t.Errorf("version 2 = %q, %v", b, err)
	}
	if _, err := s.PageFile(p.ID, 2, "style.css"); !errors.Is(err, ErrNoPage) {
		t.Errorf("version 2 kept a file of version 1: %v", err)
	}
	if _, err := s.PublishPage("nope", "", "", "", map[string][]byte{"index.html": nil}); !errors.Is(err, ErrNoPage) {
		t.Errorf("a version of a page that is not = %v", err)
	}
	if _, err := s.CommentPage(p.ID, 3, "", "too new"); err == nil {
		t.Error("a comment on a version the page does not have was kept")
	}
	if _, err := s.CommentPage(p.ID, 1, "h1", "  bigger  "); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CommentPage(p.ID, 2, "", "good"); err != nil {
		t.Fatal(err)
	}
	cs, err := s.PageComments(p.ID)
	if err != nil || len(cs) != 2 || cs[0].Text != "bigger" || cs[0].Spot != "h1" || cs[0].Version != 1 || cs[1].Spot != "" {
		t.Errorf("comments = %+v, %v", cs, err)
	}
	if ps, _ := s.Pages("c1", ""); len(ps) != 1 {
		t.Errorf("pages of the conversation = %+v", ps)
	}
	if ps, _ := s.Pages("", "t1"); len(ps) != 0 {
		t.Errorf("pages of a task with none = %+v", ps)
	}
}

func TestAPagePathStaysWithinThePage(t *testing.T) {
	for _, bad := range []string{"", "..", "../x", "a/../../x", "a\x00b"} {
		if _, err := CleanPagePath(bad); err == nil {
			t.Errorf("%q was taken as a path within the page", bad)
		}
	}
	if p, err := CleanPagePath("/img/./logo.png"); err != nil || p != "img/logo.png" {
		t.Errorf("clean = %q, %v", p, err)
	}
}

// A page is published by the agent's own kamar, which cannot tell the clients of it: Version does.
func TestAPublishedPageChangesTheVersion(t *testing.T) {
	s, _ := open(t)
	last, _ := s.Version()
	files := map[string][]byte{"index.html": []byte("<h1>Hello</h1>")}
	p, err := s.PublishPage("", "Hello", "", "abc12345", files)
	if err != nil {
		t.Fatal(err)
	}
	now, _ := s.Version()
	if now == last {
		t.Error("a page published does not change the version")
	}
	if _, err := s.PublishPage(p.ID, "", "", "abc12345", files); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.Version(); again == now {
		t.Error("a new version of a page does not change the version")
	}
}
