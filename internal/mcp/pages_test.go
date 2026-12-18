package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestAConversationPublishesAPageAndItsNextVersion(t *testing.T) {
	s, _ := world(t)
	s.Address = func() string { return "https://kamar.example/" }
	c, err := s.Store.AddChat(store.ClaudeChat{Title: "the pager"})
	if err == nil {
		err = s.Store.SetChatSession(c.ID, "session-a", "")
	}
	if err != nil {
		t.Fatal(err)
	}
	if s.Writes("publish_page") != true || s.Writes("list_pages") || s.Writes("get_page_comments") {
		t.Error("publish_page writes, and list_pages and get_page_comments only read")
	}
	if out, failed := call(t, s, "publish_page", `{"title":"Plan","files":[{"path":"index.html","text":"<p>x</p>"}]}`); !failed ||
		!strings.Contains(out, "conversation") {
		t.Errorf("a page of no conversation nor task = %s", out)
	}
	if out, failed := call(t, s, "publish_page", `{"title":"Plan","files":[{"path":"../index.html","text":"x"}]}`); !failed {
		t.Errorf("a file out of the page = %s", out)
	}
	var page struct {
		ID, Chat, URL string
		Version       int
	}
	asOK(t, s, "session-a", "publish_page", `{"title":"Plan","files":[{"path":"index.html","text":"<img src=logo.png>"},`+
		`{"path":"logo.png","base64":"iVBORw=="}]}`, &page)
	if page.Chat != c.ID || page.Version != 1 || page.URL != "https://kamar.example/next/pages/"+page.ID {
		t.Fatalf("the page = %+v", page)
	}
	if b, err := s.Store.PageFile(page.ID, 1, "logo.png"); err != nil || string(b) != "\x89PNG" {
		t.Errorf("the image = %q, %v", b, err)
	}
	asOK(t, s, "session-b", "publish_page", `{"id":"`+page.ID+`","files":[{"path":"index.html","text":"<p>two</p>"}]}`, &page)
	if page.Chat != c.ID || page.Version != 2 {
		t.Errorf("the next version = %+v", page)
	}

	task, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Draw the plan"})
	var ofTask struct{ Task string }
	callOK(t, s, "publish_page", `{"title":"Chart","task":"`+task.ID+`","files":[{"path":"index.html","text":"<p>c</p>"}]}`, &ofTask)
	if ofTask.Task != task.ID {
		t.Errorf("the page of a task = %+v", ofTask)
	}
	var listed struct {
		Pages []struct{ ID, Chat, Task string }
	}
	callOK(t, s, "list_pages", `{}`, &listed)
	if len(listed.Pages) != 2 || listed.Pages[0].Task != task.ID || listed.Pages[1].Chat != c.ID {
		t.Errorf("the pages = %+v", listed)
	}

	s.Store.CommentPage(page.ID, 1, "img", "bigger")
	s.Store.CommentPage(page.ID, 2, "", "good")
	var comments struct {
		Comments []store.PageComment
	}
	callOK(t, s, "get_page_comments", `{"id":"`+page.ID+`"}`, &comments)
	if len(comments.Comments) != 2 || comments.Comments[0].Spot != "img" || comments.Comments[0].Version != 1 {
		t.Errorf("the comments = %+v", comments)
	}
	callOK(t, s, "get_page_comments", fmt.Sprintf(`{"id":%q,"after":%d}`, page.ID, comments.Comments[0].ID), &comments)
	if len(comments.Comments) != 1 || comments.Comments[0].Text != "good" {
		t.Errorf("the comments after the first = %+v", comments)
	}
}

func TestATasksAgentGetsTheToolsOfItsOwnPagesAlone(t *testing.T) {
	s, _ := world(t)
	mine, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Draw the plan"})
	other, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Draw the chart"})
	theirs, err := s.Store.PublishPage("", "Chart", "", other.ID, map[string][]byte{"index.html": []byte("c")})
	if err != nil {
		t.Fatal(err)
	}
	s.Task = mine.ID

	got := serve(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var listed struct{ Tools []struct{ Name string } }
	if len(got) != 1 || json.Unmarshal(got[0].Result, &listed) != nil || len(listed.Tools) != 2 ||
		listed.Tools[0].Name != "publish_page" || listed.Tools[1].Name != "get_page_comments" {
		t.Fatalf("a task's agent gets %s", got[0].Result)
	}
	if out, failed := call(t, s, "list_tasks", `{}`); !failed || !strings.Contains(out, "Unknown tool") {
		t.Errorf("list_tasks for a task's agent = %s", out)
	}
	var page struct{ ID, Task string }
	callOK(t, s, "publish_page", `{"title":"Plan","files":[{"path":"index.html","text":"<p>x</p>"}]}`, &page)
	if page.Task != mine.ID {
		t.Errorf("the page of a task's agent = %+v", page)
	}
	callOK(t, s, "publish_page", `{"id":"`+page.ID+`","files":[{"path":"index.html","text":"<p>y</p>"}]}`, &page)
	for name, args := range map[string]string{
		"another task's":            `{"task":"` + other.ID + `","title":"X","files":[{"path":"index.html","text":"x"}]}`,
		"a version of another's":    `{"id":"` + theirs.ID + `","files":[{"path":"index.html","text":"x"}]}`,
		"the comments of another's": `{"id":"` + theirs.ID + `"}`,
	} {
		tool := "publish_page"
		if strings.HasPrefix(name, "the comments") {
			tool = "get_page_comments"
		}
		if out, failed := call(t, s, tool, args); !failed {
			t.Errorf("%s page for a task's agent = %s", name, out)
		}
	}
	if p, _ := s.Store.GetPage(theirs.ID); p.Version != 1 {
		t.Errorf("another task's page changed: %+v", p)
	}
}
