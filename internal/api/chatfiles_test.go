package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

var shot = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)

func b64(data []byte) string { return base64.StdEncoding.EncodeToString(data) }

// get fetches path as the paired device, with the headers of the answer.
func (k *kit) get(path string) (int, http.Header, []byte) {
	k.t.Helper()
	req, _ := http.NewRequest("GET", k.url+path, nil)
	req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	res, err := k.client.Do(req)
	if err != nil {
		k.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, data
}

func TestFilesAttachedReachClaudeAndShowInTheThread(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	t.Setenv("HOME", t.TempDir())
	c := k.newChat(`{"where":"server","text":"hi"}`)
	k.waitChat(c.ID, "the first turn", turns(1))

	body := fmt.Sprintf(`{"text":"what fails?","files":[{"name":"shot.png","type":"image/png","data":%q},`+
		`{"name":"../app.log","type":"text/plain","data":%q},{"name":"fake.png","type":"image/png","data":%q}]}`,
		b64(shot), b64([]byte("boom\n")), b64([]byte("not an image")))
	if code, out := k.do("POST", "/api/chats/"+c.ID+"/messages", body); code != http.StatusAccepted {
		t.Fatalf("saying with files = %d %s", code, out)
	}
	evs := k.waitChat(c.ID, "the second turn", turns(2))
	var said chat.Event
	for _, e := range evs {
		if e.Kind == chat.User && e.Text == "what fails?" {
			said = e
		}
	}
	if len(said.Files) != 3 || said.Files[0].Name != "shot.png" || said.Files[0].Type != "image/png" || said.Files[1].Name != "app.log" ||
		said.Files[2].Type != "text/plain" || said.Files[0].Size != len(shot) {
		t.Fatalf("the message's files = %+v", said.Files)
	}

	files := chat.FilesDir(k.s.Data, c.ID)
	stdin := chattest.Read(t, dir, "stdin")
	last := stdin[strings.LastIndex(strings.TrimSpace(stdin), "\n")+1:]
	var line struct {
		Message struct {
			Content []struct {
				Type   string `json:"type"`
				Text   string `json:"text"`
				Source struct {
					MediaType string `json:"media_type"`
					Data      string `json:"data"`
				} `json:"source"`
			} `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(last), &line); err != nil {
		t.Fatalf("%v: %s", err, last)
	}
	content := line.Message.Content
	if len(content) != 2 || content[0].Type != "image" || content[0].Source.MediaType != "image/png" || content[0].Source.Data != b64(shot) {
		t.Fatalf("claude was not shown the screenshot alone as an image: %s", last)
	}
	for _, name := range []string{"shot.png", "app.log", "fake.png"} {
		if !strings.Contains(content[1].Text, filepath.Join(files, name)) {
			t.Errorf("claude was not told where %s is: %s", name, content[1].Text)
		}
	}
	if data, err := os.ReadFile(filepath.Join(files, "app.log")); err != nil || string(data) != "boom\n" {
		t.Errorf("app.log in the conversation's folder = %q, %v", data, err)
	}

	code, h, data := k.get("/api/chats/" + c.ID + "/files/" + said.Files[0].ID)
	if code != http.StatusOK || h.Get("Content-Type") != "image/png" || string(data) != string(shot) || !strings.HasPrefix(h.Get("Content-Disposition"), "inline") ||
		h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
		t.Errorf("the screenshot = %d %v", code, h)
	}
	code, h, _ = k.get("/api/chats/" + c.ID + "/files/" + said.Files[2].ID)
	if code != http.StatusOK || h.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") {
		t.Errorf("a file that is no image = %d %v", code, h)
	}
	for _, bad := range []string{"..%2F..%2Fkamar.db", ".hidden", "nope"} {
		if code, _, _ := k.get("/api/chats/" + c.ID + "/files/" + bad); code != http.StatusBadRequest && code != http.StatusNotFound {
			t.Errorf("file %s = %d", bad, code)
		}
	}

	// Closing the conversation takes away the server's copies of its files, and those where it ran.
	if code, _ := k.do("POST", "/api/chats/"+c.ID+"/close", `{}`); code != http.StatusOK {
		t.Fatalf("closing = %d", code)
	}
	if code, _, _ := k.get("/api/chats/" + c.ID + "/files/" + said.Files[0].ID); code != http.StatusNotFound {
		t.Errorf("the screenshot once closed = %d", code)
	}
	chattest.Eventually(t, "the files to go", func() bool {
		_, err := os.Stat(files)
		_, kept := os.Stat(k.s.attachmentsDir(c.ID))
		return os.IsNotExist(err) && os.IsNotExist(kept)
	})
}

func TestAMessageCarriesNoMoreFilesThanTheSettingsLet(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	k.s.Config.Update(func(c *config.Config) error {
		c.Chat.AttachMB = 1
		return nil
	})
	c := k.newChat(`{"where":"server"}`)
	big := b64(make([]byte, 1<<20+1))
	code, out := k.do("POST", "/api/chats/"+c.ID+"/messages", fmt.Sprintf(`{"files":[{"name":"a.bin","data":%q}]}`, big))
	if code != http.StatusBadRequest || !strings.Contains(out, "chat.attach_mb") {
		t.Errorf("too much = %d %s", code, out)
	}
	if code, out := k.do("POST", "/api/chats/"+c.ID+"/messages", `{"text":" "}`); code != http.StatusBadRequest {
		t.Errorf("nothing said = %d %s", code, out)
	}
}

func TestAComputerGetsTheFilesWithTheMessage(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	w := k.worker("desk", 1)
	w.takesFiles = true
	w.poll()
	c := k.newChat(fmt.Sprintf(`{"text":"look","files":[{"name":"shot.png","type":"image/png","data":%q}]}`, b64(shot)))
	if c.Machine != "desk" {
		t.Fatalf("it runs on %q", c.Machine)
	}
	cmds := w.poll()
	if len(cmds) != 2 || cmds[0].Kind != "start" || cmds[1].Kind != "say" {
		t.Fatalf("the computer got %+v", cmds)
	}
	var m chat.Message
	if err := json.Unmarshal(cmds[1].Data, &m); err != nil || m.Text != "look" || len(m.Files) != 1 || string(m.Files[0].Data) != string(shot) {
		t.Errorf("the message = %+v, %v", m, err)
	}
	if got := k.chatState(c.ID); got.Title != "look" {
		t.Errorf("title = %q", got.Title)
	}
}

func TestHowMuchAMessageCarriesAndDictationAreSettings(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, body := k.do("GET", "/api/settings", ""); code != http.StatusOK || !strings.Contains(body, `"attach_mb":20,"dictation":true`) {
		t.Errorf("the settings = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"chat":{"attach_mb":100}}`); code != http.StatusBadRequest {
		t.Errorf("100 MB a message = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"chat":{"attach_mb":5,"dictation":false}}`); code != http.StatusOK ||
		!strings.Contains(body, `"attach_mb":5,"dictation":false`) {
		t.Errorf("changing them = %d %s", code, body)
	}
	if c := k.s.Config.Get().Chat; c.AttachMB != 5 || c.Dictates() {
		t.Errorf("kamar.yaml has %+v", c)
	}
	// What an app does not send stays as it was.
	k.do("POST", "/api/settings", `{"chat":{"server_slots":3}}`)
	if c := k.s.Config.Get().Chat; c.AttachMB != 5 || c.Dictates() || c.Slots() != 3 {
		t.Errorf("after changing the slots, kamar.yaml has %+v", c)
	}
	k.do("POST", "/api/settings", `{"chat":{"server_slots":2,"attach_mb":20,"dictation":true}}`)
	if c := k.s.Config.Get().Chat; c.AttachMB != 0 || c.Dictation != nil {
		t.Errorf("the defaults are written in kamar.yaml: %+v", c)
	}
}

func TestMessagesWithLargeFilesReachAComputerOnePollEach(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	w := k.worker("desk", 1)
	w.takesFiles = true
	w.poll()
	c := k.newChat(`{"text":"hi"}`)
	if cmds := w.poll(); len(cmds) != 2 {
		t.Fatalf("the computer got %+v", cmds)
	}
	big := b64(make([]byte, 5<<20))
	ends := func() {
		t.Helper()
		if code, out := w.do("POST", "/api/worker/chats/"+c.ID+"/lines", `{"lines":[{"type":"result","subtype":"success"}]}`); code != http.StatusOK {
			t.Fatalf("ending the turn = %d %s", code, out)
		}
	}
	for i := range 3 {
		ends()
		body := fmt.Sprintf(`{"text":"part %d","files":[{"name":"big.bin","data":%q}]}`, i, big)
		if code, out := k.do("POST", "/api/chats/"+c.ID+"/messages", body); code != http.StatusAccepted {
			t.Fatalf("message %d = %d %s", i, code, out)
		}
	}
	ends()
	k.do("POST", "/api/chats/"+c.ID+"/messages", `{"text":"small"}`)
	var got []string
	for range 4 {
		cmds := w.poll(c.ID)
		if len(cmds) == 0 {
			break
		}
		size := 0
		for _, cmd := range cmds {
			size += len(cmd.Data)
			var m chat.Message
			json.Unmarshal(cmd.Data, &m)
			got = append(got, cmd.Kind+":"+m.Text)
		}
		if len(cmds) > 1 && size > chatPollBytes {
			t.Errorf("one poll handed %d commands of %d bytes", len(cmds), size)
		}
	}
	if want := "say:part 0,say:part 1,say:part 2,write:"; strings.Join(got, ",") != want {
		t.Errorf("the computer got %v, want %s", got, want)
	}
}

func TestTheFilesOfAConversationWhoseComputerWentOffGo(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	w := k.worker("desk", 1)
	w.takesFiles = true
	w.poll()
	c := k.newChat(fmt.Sprintf(`{"text":"look","files":[{"name":"shot.png","type":"image/png","data":%q}]}`, b64(shot)))
	w.poll()
	if _, err := os.Stat(k.s.attachmentsDir(c.ID)); err != nil {
		t.Fatalf("the server kept no copy: %v", err)
	}
	k.s.checkChats(time.Now().Add(2 * store.MachineGone))
	if got := k.chatState(c.ID); !got.Lost {
		t.Fatalf("with its computer off: %+v", got)
	}
	if _, err := os.Stat(k.s.attachmentsDir(c.ID)); !os.IsNotExist(err) {
		t.Errorf("the copies stayed once it was left to read only: %v", err)
	}
}

// A poll that came between kamar marking a conversation running and its start, which took it for ended, does not
// have the computer close it, with its files: it goes on there.
func TestAConversationKamarTookForEndedGoesOnWhereItRuns(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	w := k.worker("desk", 1)
	w.takesFiles = true
	w.poll()
	c := k.newChat(fmt.Sprintf(`{"text":"look","files":[{"name":"shot.png","type":"image/png","data":%q}]}`, b64(shot)))
	w.poll()
	if err := k.s.Store.SetChatRunning(c.ID, false); err != nil {
		t.Fatal(err)
	}
	if cmds := w.poll(c.ID); len(cmds) != 0 {
		t.Errorf("the computer was told %+v about a conversation it runs", cmds)
	}
	if got := k.chatState(c.ID); !got.Running {
		t.Errorf("kamar does not take it as running again: %+v", got)
	}
	k.s.checkChats(time.Now().Add(2 * store.MachineGone))
	if cmds := w.poll(c.ID); len(cmds) != 1 || cmds[0].Kind != "close" {
		t.Errorf("a lost conversation still running there got %+v", cmds)
	}
}

func TestAComputerWhoseWorkerTakesNoFilesGetsTheTextAndClaudeIsTold(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	w := k.worker("desk", 1)
	w.poll()
	c := k.newChat(fmt.Sprintf(`{"text":"look","files":[{"name":"shot.png","type":"image/png","data":%q}]}`, b64(shot)))
	cmds := w.poll()
	if len(cmds) != 2 || cmds[1].Kind != "write" || !strings.Contains(string(cmds[1].Data), "look") ||
		!strings.Contains(string(cmds[1].Data), "shot.png, which did not reach this computer") {
		t.Fatalf("an older kamar worker got %+v", cmds)
	}
	evs := k.chatEventsOf(c.ID)
	if last := evs[len(evs)-1]; last.Kind != chat.Notice || last.Code != chat.NoticeNoFiles || last.Text != "shot.png" {
		t.Errorf("the thread was not told: %+v", evs)
	}
}
