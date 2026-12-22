package github

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/network"
)

func init() { network.Waits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond} }

// failingFirst is a GitHub whose first bad requests fail answers, and good the rest; asked counts them all.
func failingFirst(t *testing.T, bad int32, fail, good http.HandlerFunc) (c Client, asked *atomic.Int32) {
	t.Helper()
	asked = new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) <= bad {
			fail(w, r)
			return
		}
		good(w, r)
	}))
	t.Cleanup(srv.Close)
	return Client{Token: "tok", API: srv.URL}, asked
}

func cutOff(w http.ResponseWriter, _ *http.Request) {
	if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
		conn.Close()
	}
}

func answers(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

var api = Repo{Owner: "acme", Name: "api"}

func TestACallIsTriedAgainWhileTheNetworkFails(t *testing.T) {
	for name, fail := range map[string]http.HandlerFunc{"502": answers(502, "bad gateway"), "429": answers(429, "slow down"), "cut": cutOff,
		"cut halfway": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			io.WriteString(w, `{"login":`)
		}} {
		c, asked := failingFirst(t, 1, fail, answers(200, `{"login":"ann"}`))
		if login, err := c.User(context.Background()); err != nil || login != "ann" || asked.Load() != 2 {
			t.Errorf("after a %s: User = %q, %v, in %d requests", name, login, err, asked.Load())
		}
	}
}

func TestACallThatIsTriedAgainSendsItsBodyAgain(t *testing.T) {
	var got PR
	c, asked := failingFirst(t, 2, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusBadGateway)
	}, func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		answers(201, `{"number":7,"html_url":"https://github.com/acme/api/pull/7"}`)(w, r)
	})
	pr, err := c.OpenPR(context.Background(), api, PR{Title: "Add x", Head: "kamar/1", Base: "main"})
	if err != nil || pr.Number != 7 || got.Title != "Add x" || asked.Load() != 3 {
		t.Errorf("OpenPR = %+v, %v, in %d requests; GitHub got %+v", pr, err, asked.Load(), got)
	}
}

func TestACallThatKeepsFailingSaysHowManyTimesItTried(t *testing.T) {
	for name, c := range map[string]struct {
		fail http.HandlerFunc
		want string
	}{
		"503": {answers(503, "unavailable"), "github: GET /user: 503 unavailable (tried 4 times)"},
		"cut": {cutOff, "EOF (tried 4 times)"},
	} {
		client, asked := failingFirst(t, 1000, c.fail, nil)
		if _, err := client.User(context.Background()); err == nil || !strings.Contains(err.Error(), c.want) || asked.Load() != 4 {
			t.Errorf("%s: User = %v, in %d requests", name, err, asked.Load())
		}
	}
}

func TestACallGitHubRefusesIsNotTriedAgain(t *testing.T) {
	for _, status := range []int{401, 403, 404, 409, 422} {
		c, asked := failingFirst(t, 1000, answers(status, "no"), nil)
		if _, err := c.User(context.Background()); err == nil || strings.Contains(err.Error(), "tried") || asked.Load() != 1 {
			t.Errorf("a %d: User = %v, in %d requests", status, err, asked.Load())
		}
	}
}

func TestACancelledCallIsNotTriedAgain(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c, asked := failingFirst(t, 1000, func(w http.ResponseWriter, _ *http.Request) {
		cancel()
		w.WriteHeader(http.StatusBadGateway)
	}, nil)
	if _, err := c.User(ctx); err == nil || asked.Load() != 1 {
		t.Errorf("User = %v, in %d requests", err, asked.Load())
	}
}

func TestACommentIsNotLeftTwice(t *testing.T) {
	left := 0
	leave := func(then http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			left++
			then(w, r)
		}
	}
	for name, fail := range map[string]http.HandlerFunc{"502": answers(502, "bad gateway"), "cut": cutOff} {
		left = 0
		c, _ := failingFirst(t, 1, leave(fail), leave(answers(201, "{}")))
		if err := c.Comment(context.Background(), api, 4, "hi"); err == nil || left != 1 {
			t.Errorf("a %s once GitHub has the comment: Comment = %v, left %d times", name, err, left)
		}
		left = 0
		c, _ = failingFirst(t, 1, leave(fail), leave(answers(200, "{}")))
		if err := c.ReviewPull(context.Background(), api, 4, "COMMENT", "hi"); err == nil || left != 1 {
			t.Errorf("a %s once GitHub has the review: ReviewPull = %v, left %d times", name, err, left)
		}
	}
	left = 0
	c, asked := failingFirst(t, 1, answers(429, "slow down"), leave(answers(201, "{}")))
	if err := c.Comment(context.Background(), api, 4, "hi"); err != nil || left != 1 || asked.Load() != 2 {
		t.Errorf("a comment GitHub did not take at first: %v, left %d times in %d requests", err, left, asked.Load())
	}
}

func TestAMergeWhoseAnswerWasLostIsDone(t *testing.T) {
	for _, c := range []struct {
		name     string
		lost     int32
		merged   bool
		mergedOK bool
	}{
		{"lost, and merged", 1, true, true},
		{"lost, and not merged", 1, false, false},
		// Somebody else merged it before kamar's first try: the merge is not kamar's.
		{"refused at the first try", 0, true, false},
	} {
		asked := 0
		client, _ := failingFirst(t, c.lost, cutOff, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPut {
				answers(405, `{"message":"Pull Request is not mergeable"}`)(w, r)
				return
			}
			asked++
			json.NewEncoder(w).Encode(map[string]any{"merged": c.merged})
		})
		err := client.Merge(context.Background(), api, 4, "squash", "abc")
		if c.mergedOK != (err == nil) || err != nil && !strings.Contains(err.Error(), "405 Pull Request is not mergeable") {
			t.Errorf("%s: Merge = %v", c.name, err)
		}
		if read := c.lost > 0; read != (asked == 1) {
			t.Errorf("%s: read the pull request %d times", c.name, asked)
		}
	}
}

func TestADownloadIsTriedAgainWhileTheNetworkFails(t *testing.T) {
	c, asked := failingFirst(t, 2, answers(502, "bad gateway"), answers(200, "zip"))
	var zip bytes.Buffer
	if err := c.DownloadArtifact(context.Background(), Artifact{Name: "kamar", Download: c.API + "/zip"}, &zip, 100); err != nil || zip.String() != "zip" || asked.Load() != 3 {
		t.Errorf("DownloadArtifact = %v, wrote %q, in %d requests", err, zip.String(), asked.Load())
	}
}

func TestTheUsersTokenIsRenewedOnceTheNetworkIsBack(t *testing.T) {
	c, asked := failingFirst(t, 2, cutOff, answers(200, `{"access_token":"ghu_new","expires_in":28800,"refresh_token":"ghr_new"}`))
	was := config.GitHubNow()
	Use(config.GitHub{API: was.API, Web: c.API})
	t.Cleanup(func() { Use(was) })
	u, err := (App{ClientID: "Iv1.x", ClientSecret: "s"}).oauth(context.Background(), map[string][]string{"grant_type": {"refresh_token"}})
	if err != nil || u.Access != "ghu_new" || asked.Load() != 3 {
		t.Errorf("oauth = %+v, %v, in %d requests", u, err, asked.Load())
	}
}
