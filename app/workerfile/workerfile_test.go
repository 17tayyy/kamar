package workerfile

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

func read(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var got map[string]any
	if err := yaml.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestConnectingAgainKeepsWhatWorkerYAMLHad(t *testing.T) {
	old := "server: https://old.example.com\nmachine: old\nslots: 1\nmemory: 10G\ntoken: old-token\n" +
		"access_id: old-id\naccess_secret: old-secret\nremote_control: /home/user/code\nsomething_new: kept\n"
	data, err := Merge([]byte(old), Connection{Server: "https://kamar.example.com", Machine: "workstation", Token: "new-token", Slots: 2,
		AccessID: "new-id", AccessSecret: "new-secret"})
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, data)
	want := map[string]any{
		"server": "https://kamar.example.com", "machine": "workstation", "slots": 2, "token": "new-token",
		"access_id": "new-id", "access_secret": "new-secret",
		"memory": "10G", "remote_control": "/home/user/code", "something_new": "kept",
	}
	if len(got) != len(want) {
		t.Errorf("worker.yaml is\n%s", data)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v\n%s", k, got[k], v, data)
		}
	}
}

func TestConnectingAgainWithoutAccessDropsTheOldToken(t *testing.T) {
	data, err := Merge([]byte("memory: 10G\naccess_id: old-id\naccess_secret: old-secret\n"), Connection{Server: "s", Machine: "m", Token: "t", Slots: 1})
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, data)
	if _, ok := got["access_id"]; ok || got["access_secret"] != nil || got["memory"] != "10G" {
		t.Errorf("worker.yaml is\n%s", data)
	}
}

func TestConnectingWithoutWorkerYAMLCreatesIt(t *testing.T) {
	data, err := Merge(nil, Connection{Server: "https://kamar.example.com", Machine: "laptop", Token: "tok", Slots: 3})
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, data)
	want := map[string]any{"server": "https://kamar.example.com", "machine": "laptop", "slots": 3, "token": "tok"}
	if len(got) != len(want) {
		t.Errorf("worker.yaml is\n%s", data)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v\n%s", k, got[k], v, data)
		}
	}
}

func TestConnectingAgainKeepsTheTasksAtOnceOfWorkerYAMLWhenAsked(t *testing.T) {
	again := Connection{Server: "s", Machine: "m", Token: "new", Slots: 3, KeepSlots: true}
	for old, want := range map[string]int{"slots: 5\ntoken: old\n": 5, "token: old\n": 3, "": 3} {
		data, err := Merge([]byte(old), again)
		if err != nil {
			t.Fatal(err)
		}
		if got := read(t, data); got["slots"] != want || got["token"] != "new" {
			t.Errorf("from %q worker.yaml is\n%s", old, data)
		}
	}
}

func TestABrokenWorkerYAMLIsNotWrittenOver(t *testing.T) {
	if _, err := Merge([]byte("memory: [10G\n"), Connection{Server: "s", Machine: "m", Token: "t", Slots: 1}); err == nil {
		t.Error("it merged into a worker.yaml it could not read")
	}
	if _, err := Merge([]byte("- a\n"), Connection{Server: "s", Machine: "m", Token: "t", Slots: 1}); err == nil {
		t.Error("it merged into a worker.yaml that is a list")
	}
}

// Joined from a terminal, the app does not know its name: proposing another would add a second computer to the list.
func TestTheNameThisComputerJoinedWithIsThatOfItsServer(t *testing.T) {
	joined, err := Merge(nil, Connection{Server: "https://kamar.example.com/", Machine: "laptop", Token: "kamar_t", Slots: 2})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ data, server, want string }{
		"its server":                {string(joined), "https://Kamar.example.com", "laptop"},
		"another server":            {string(joined), "https://other.example.com", ""},
		"no worker.yaml":            {"", "https://kamar.example.com", ""},
		"a worker.yaml not to read": {"server: [", "https://kamar.example.com", ""},
	} {
		if got := Machine([]byte(c.data), c.server); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
