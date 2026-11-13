package remote

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminMakesAccounts(t *testing.T) {
	folder, err := OpenFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { folder.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(AdminHandler(folder, "admin-secret", log))
	t.Cleanup(srv.Close)
	off := httptest.NewServer(AdminHandler(folder, "", log))
	t.Cleanup(off.Close)
	call := func(base, method, path, token string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, base+path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}

	for name, c := range map[string]struct{ base, token string }{"a wrong token": {srv.URL, "guess"}, "no token": {srv.URL, ""}, "a server without one": {off.URL, ""}} {
		if code, _ := call(c.base, http.MethodPut, "/admin/accounts/alice", c.token); code != http.StatusNotFound {
			t.Errorf("%s: %d", name, code)
		}
	}
	if code, body := call(srv.URL, http.MethodPut, "/admin/accounts/alice", "admin-secret"); code != http.StatusCreated || !strings.Contains(body, `"created":true`) {
		t.Errorf("create: %d %s", code, body)
	}
	if code, _ := call(srv.URL, http.MethodPut, "/admin/accounts/alice", "admin-secret"); code != http.StatusOK {
		t.Errorf("create again: %d", code)
	}
	if code, _ := call(srv.URL, http.MethodPut, "/admin/accounts/Alice_1", "admin-secret"); code != http.StatusBadRequest {
		t.Errorf("an invalid account: %d", code)
	}
	if code, body := call(srv.URL, http.MethodGet, "/admin/accounts", "admin-secret"); code != http.StatusOK || !strings.Contains(body, `{"account":"alice","size":`) {
		t.Errorf("list accounts: %d %s", code, body)
	}
	if code, _ := call(srv.URL, http.MethodGet, "/admin/accounts", "guess"); code != http.StatusNotFound {
		t.Errorf("list accounts with a wrong token: %d", code)
	}
	if code, body := call(srv.URL, http.MethodGet, "/admin/accounts/alice/week", "admin-secret"); code != http.StatusOK || !strings.Contains(body, `"changes":0,"files":0,"added":0,"removed":0,"machines":[],"fixed":0`) {
		t.Errorf("an account's week: %d %s", code, body)
	}
	if code, _ := call(srv.URL, http.MethodGet, "/admin/accounts/nobody/week", "admin-secret"); code != http.StatusNotFound {
		t.Errorf("the week of an account that does not exist: %d", code)
	}
	if code, _ := call(srv.URL, http.MethodGet, "/admin/accounts/alice/week", "guess"); code != http.StatusNotFound {
		t.Errorf("an account's week with a wrong token: %d", code)
	}
}
