package remote

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

type approvalsServer struct {
	t     *testing.T
	srv   *httptest.Server
	token string
}

func newApprovalsServer(t *testing.T) (*approvalsServer, *Store, *OAuth, *Devices) {
	t.Helper()
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	o, err := NewOAuth(filepath.Join(dir, "oauth-key"))
	if err != nil {
		t.Fatal(err)
	}
	token, err := store.NewToken("desktop")
	if err != nil {
		t.Fatal(err)
	}
	devices := NewDevices()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mux := http.NewServeMux()
	mux.Handle("/api/approvals/", ApprovalsHandler(store, devices, log))
	mux.Handle("/api/device", DeviceHandler(devices, log))
	mux.Handle("/api/device/", DeviceHandler(devices, log))
	mux.Handle("/oauth/", OAuthHandler(o, devices, log))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &approvalsServer{t, srv, token}, store, o, devices
}

func (a *approvalsServer) call(method, code string, body any, out any) int {
	a.t.Helper()
	var in io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		in = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, a.srv.URL+"/api/approvals/"+url.PathEscape(code), in)
	req.Header.Set("Authorization", "Bearer "+a.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			a.t.Fatal(err)
		}
	}
	return resp.StatusCode
}

func TestApproveAMachineWithItsCode(t *testing.T) {
	a, store, _, devices := newApprovalsServer(t)
	secret, code, err := devices.Ask("laptop", "192.0.2.7")
	if err != nil {
		t.Fatal(err)
	}
	var got Approval
	if status := a.call(http.MethodGet, strings.ToLower(ShowCode(code)), nil, &got); status != http.StatusOK || got.App || got.Name != "laptop" || got.From != "192.0.2.7" {
		t.Fatalf("GET = %d %+v", status, got)
	}
	if status := a.call(http.MethodPost, code, Decision{Approve: true, Name: "desktop"}, nil); status != http.StatusConflict {
		t.Errorf("approving under the name of another machine's token without replacing it: %d", status)
	}
	var done Decided
	if status := a.call(http.MethodPost, code, Decision{Approve: true, Name: "Work Laptop"}, &done); status != http.StatusOK || done.Name != "work-laptop" || done.Sealed {
		t.Fatalf("POST = %d %+v", status, done)
	}
	status, s, token, err := devices.Poll(secret)
	if err != nil || status != DeviceApproved || s.Machine != "work-laptop" {
		t.Fatalf("Poll = %v %+v %v", status, s, err)
	}
	if s, _ := store.Auth(token); s.Machine != "work-laptop" {
		t.Errorf("the token opens %+v", s)
	}
	if status := a.call(http.MethodGet, code, nil, nil); status != http.StatusNotFound {
		t.Errorf("a code used already: %d", status)
	}

	_, code, _ = devices.Ask("stranger", "198.51.100.9")
	if status := a.call(http.MethodPost, code, Decision{}, nil); status != http.StatusOK {
		t.Fatalf("deny: %d", status)
	}
	if _, ok := devices.Find(code); ok {
		t.Error("a machine turned away still waits")
	}
}

func TestApprovalsNeedATokenAndStopGuesses(t *testing.T) {
	a, _, _, devices := newApprovalsServer(t)
	_, code, _ := devices.Ask("laptop", "192.0.2.7")
	resp, err := http.Get(a.srv.URL + "/api/approvals/" + code)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a token: %d", resp.StatusCode)
	}
	for range maxWrongCodes {
		if status := a.call(http.MethodGet, "BBBBBBBB", nil, nil); status != http.StatusNotFound {
			t.Fatalf("a wrong code: %d", status)
		}
	}
	if status := a.call(http.MethodGet, code, nil, nil); status != http.StatusTooManyRequests {
		t.Errorf("the right code after too many wrong ones: %d", status)
	}
}

func TestApproveAnAppWithItsCode(t *testing.T) {
	a, _, _, devices := newApprovalsServer(t)
	resp, err := http.Post(a.srv.URL+"/oauth/register", "application/json", strings.NewReader(`{"client_name":"Claude","redirect_uris":["https://claude.example/cb"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var reg map[string]any
	json.NewDecoder(resp.Body).Decode(&reg)
	resp.Body.Close()
	id, _ := reg["client_id"].(string)
	browser := &http.Client{CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		if req.URL.Host == "claude.example" {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	get := func(path string) (*http.Response, string) {
		t.Helper()
		resp, err := browser.Get(a.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp, string(body)
	}
	params := url.Values{"response_type": {"code"}, "client_id": {id}, "redirect_uri": {"https://claude.example/cb"},
		"state": {"s1"}, "code_challenge": {"abc"}, "code_challenge_method": {"S256"}}

	bad := url.Values{"response_type": {"code"}, "client_id": {id}, "redirect_uri": {"https://evil.example/cb"}, "code_challenge": {"abc"}, "code_challenge_method": {"S256"}}
	if resp, body := get("/oauth/authorize?" + bad.Encode()); resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "not valid") {
		t.Errorf("a redirect the client did not register: %d", resp.StatusCode)
	}
	noPKCE := url.Values{"response_type": {"code"}, "client_id": {id}, "redirect_uri": {"https://claude.example/cb"}, "state": {"s0"}}
	if resp, _ := get("/oauth/authorize?" + noPKCE.Encode()); resp.StatusCode != http.StatusFound || !strings.Contains(resp.Header.Get("Location"), "error=invalid_request") {
		t.Errorf("a request without PKCE: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}

	resp, body := get("/oauth/authorize?" + params.Encode())
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "<h1>Connect Claude</h1>") || !strings.Contains(body, `http-equiv="refresh"`) {
		t.Fatalf("the page to approve: %d", resp.StatusCode)
	}
	if !strings.HasPrefix(resp.Request.URL.Path, "/oauth/wait/") || strings.Contains(resp.Header.Get("Content-Security-Policy"), "script-src") {
		t.Errorf("waiting at %s with policy %q", resp.Request.URL.Path, resp.Header.Get("Content-Security-Policy"))
	}
	wait := resp.Request.URL.Path
	start := strings.Index(body, "kamar approve ") + len("kamar approve ")
	code := body[start : start+9]
	var got Approval
	if status := a.call(http.MethodGet, code, nil, &got); status != http.StatusOK || !got.App || got.Client != "Claude" || got.Name != "claude" || got.Host != "claude.example" || got.Closed {
		t.Fatalf("GET = %d %+v", status, got)
	}
	if status := a.call(http.MethodPost, code, Decision{Approve: true}, nil); status != http.StatusOK {
		t.Fatalf("approve: %d", status)
	}
	resp, _ = get(wait)
	to, _ := url.Parse(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusFound || to.Host != "claude.example" || to.Query().Get("code") == "" || to.Query().Get("state") != "s1" {
		t.Fatalf("after approval: %d %v", resp.StatusCode, to)
	}
	if resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Error("the way back to the app may leak the waiting page's address")
	}
	if resp, _ := get(wait); resp.StatusCode != http.StatusGone {
		t.Errorf("the waiting page after its answer: %d", resp.StatusCode)
	}
	resp, body = get("/oauth/authorize?" + params.Encode())
	start = strings.Index(body, "kamar approve ") + len("kamar approve ")
	if status := a.call(http.MethodPost, body[start:start+9], Decision{}, nil); status != http.StatusOK {
		t.Fatalf("deny: %d", status)
	}
	denied, _ := get(resp.Request.URL.Path)
	if to, _ := url.Parse(denied.Header.Get("Location")); to.Query().Get("error") != "access_denied" || to.Query().Get("state") != "s1" {
		t.Errorf("deny went to %v", to)
	}
	if _, ok := devices.Find(body[start : start+9]); ok {
		t.Error("an app turned away still waits")
	}
}

func TestAnAppAskingForASealedBrainIsToldItReadsNothing(t *testing.T) {
	a, store, _, devices := newApprovalsServer(t)
	if err := store.StartSeal("desktop", []byte("public"), []byte("wrapped"), []byte("public"), []byte("wrapped"), 0); err != nil {
		t.Fatal(err)
	}
	_, code, _ := devices.AskApp(AppRequest{Client: "Claude", Redirect: "https://claude.example/cb"}, "192.0.2.7")
	var got Approval
	if status := a.call(http.MethodGet, code, nil, &got); status != http.StatusOK || !got.Closed {
		t.Errorf("GET = %d %+v", status, got)
	}
	secret, code, _ := devices.Ask("laptop", "192.0.2.7")
	var done Decided
	if status := a.call(http.MethodPost, code, Decision{Approve: true}, &done); status != http.StatusOK || !done.Sealed {
		t.Errorf("a machine let into a sealed brain should be told it needs the key: %d %+v", status, done)
	}
	if status, _, _, _ := devices.Poll(secret); status != DeviceApproved {
		t.Errorf("Poll = %v", status)
	}
}
