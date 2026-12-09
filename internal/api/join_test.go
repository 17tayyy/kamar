package api

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnotherComputerJoinsWithOneCommand(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Version = "abc1234"
	if code, _ := k.do("POST", "/api/machines/join", `{"name":"Work laptop"}`); code != http.StatusOK {
		t.Fatalf("asking for the command = %d", code)
	}
	_, body := k.do("POST", "/api/machines/join", `{"name":"laptop"}`)
	i := strings.Index(body, "/api/join/")
	if i < 0 || !strings.Contains(body, "curl -fsSL '") || !strings.Contains(body, "| sh") {
		t.Fatalf("the command = %s", body)
	}
	code := body[i+len("/api/join/") : i+len("/api/join/")+32]
	get := func(path string) (int, string, http.Header) {
		res, err := http.Get(k.url + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header
	}
	status, script, _ := get("/api/join/" + code)
	if status != http.StatusOK || !strings.Contains(script, "code='"+code+"'") || !strings.Contains(script, `"$bin/kamar" worker join`) {
		t.Fatalf("the script = %d %s", status, script)
	}
	os.MkdirAll(filepath.Join(k.s.Data, "dist"), 0o755)
	os.WriteFile(filepath.Join(k.s.Data, "dist", "kamar-darwin-arm64"), []byte("mac kamar"), 0o755)
	status, bin, h := get("/api/join/" + code + "/kamar?platform=darwin/arm64")
	if status != http.StatusOK || bin != "mac kamar" || h.Get("X-Kamar-Version") != "abc1234" || h.Get("X-Kamar-Sha256") == "" {
		t.Errorf("kamar for a Mac = %d %q %v", status, bin, h)
	}
	if status, _, _ := get("/api/join/" + code + "/kamar?platform=windows/386"); status != http.StatusBadRequest {
		t.Errorf("a platform kamar does not run on = %d", status)
	}
	if got := k.s.platforms(); len(got) != 2 || got[1] != "darwin/arm64" {
		t.Errorf("the platforms the server has kamar for = %v", got)
	}
	res, err := http.Post(k.url+"/api/join/"+code+"/config", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(cfg), `"machine":"laptop"`) || !strings.Contains(string(cfg), `"token":"kamar_`) {
		t.Fatalf("joining = %d %s", res.StatusCode, cfg)
	}
	if ms, _ := k.s.Store.Machines(); len(ms) != 1 || ms[0].Name != "laptop" {
		t.Errorf("the computers = %+v", ms)
	}
	if res, _ := http.Post(k.url+"/api/join/"+code+"/config", "", nil); res.StatusCode != http.StatusGone {
		t.Errorf("the code works twice: %d", res.StatusCode)
	}
	if status, _, _ := get("/api/join/" + code); status != http.StatusGone {
		t.Errorf("the script after joining = %d", status)
	}
	if status, _, _ := get("/api/join/nope"); status != http.StatusGone {
		t.Errorf("a code kamar never gave = %d", status)
	}
}

// Without Cloudflare Access the command carries no Access key, and says so, so that the app does not warn of one.
func TestTheCommandToJoinSaysWhetherItCarriesAnAccessKey(t *testing.T) {
	k := setup(t)
	k.pair()
	code, body := k.do("POST", "/api/machines/join", `{"name":"laptop"}`)
	if code != http.StatusOK || !strings.Contains(body, `"access":false`) || strings.Contains(body, "CF-Access") {
		t.Errorf("the command without Access = %d %s", code, body)
	}
}
