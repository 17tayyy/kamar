package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

func TestAComputerWorksWithTheGitHubOfItsServer(t *testing.T) {
	was := config.GitHubNow()
	t.Cleanup(func() { github.Use(was) })
	github.Use(config.GitHub{Web: "https://github.example.com"})
	_, _, url, token := server(t)
	got, err := Client{Server: url, Token: token}.Claim(t.Context(), Ask{Machine: "desk", Slots: 1})
	if err != nil || got.GitHubAt == nil || *got.GitHubAt != (config.GitHub{Web: "https://github.example.com", API: "https://github.example.com/api/v3"}) {
		t.Fatalf("the server says GitHub is at %+v, %v", got.GitHubAt, err)
	}
	orders, err := Client{Server: url, Token: token}.ChatPoll(t.Context(), nil, nil, nil, "", 0)
	if err != nil || orders.GitHubAt == nil || *orders.GitHubAt != *got.GitHubAt {
		t.Errorf("for the conversations, the server says GitHub is at %+v, %v", orders.GitHubAt, err)
	}
}

func TestAConversationComesWithTheAddressTheServerSays(t *testing.T) {
	was := config.GitHubNow()
	t.Cleanup(func() { github.Use(was) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"commands":[],"github_at":{"web":"https://github.example.com","api":"https://github.example.com/api/v3"}}`))
	}))
	defer srv.Close()
	c := &Chats{Client: Client{Server: srv.URL, Token: "x"}, Host: &chat.Host{}, Wait: 50 * time.Millisecond, Say: func(string) {}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()
	waitFor(t, "the conversations to work with the server's GitHub", func() bool { return config.GitHubNow().Web == "https://github.example.com" })
}

func TestAWorkerTakesTheAddressTheServerSays(t *testing.T) {
	was := config.GitHubNow()
	t.Cleanup(func() { github.Use(was) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"tasks":[],"stop":[],"github_at":{"web":"https://github.example.com","api":"https://github.example.com/api/v3"}}`))
	}))
	defer srv.Close()
	w := &Worker{Client: Client{Server: srv.URL, Token: "x"}, Machine: "desk", Slots: 1, Wait: 50 * time.Millisecond, ReadyEvery: -1, Say: func(string) {}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()
	waitFor(t, "the worker to work with the server's GitHub", func() bool { return config.GitHubNow().Web == "https://github.example.com" })
}
