package notice

import (
	"bytes"
	"testing"
)

func TestTheAppHearsTheWorkersNotifications(t *testing.T) {
	var log bytes.Buffer
	var got []Notice
	w := &Writer{W: &log, Show: func(n Notice) { got = append(got, n) }}
	line := Line(Notice{Title: "Vuelve a manual · Añade la opción «sí»", Body: "¿Lo arrancas?", Key: "task:1"})
	w.Write([]byte("12:00 running here\n" + line[:20]))
	w.Write([]byte(line[20:] + "\r\nkamar-notice not json\n"))
	if len(got) != 1 || got[0].Title != "Vuelve a manual · Añade la opción «sí»" || got[0].Body != "¿Lo arrancas?" || got[0].Key != "task:1" {
		t.Fatalf("the app heard %+v", got)
	}
	if !bytes.Contains(log.Bytes(), []byte("running here")) {
		t.Errorf("the log lost the worker's output: %q", log.String())
	}
}

func TestANotificationSaysWhereInKamarItIs(t *testing.T) {
	for line, want := range map[string]string{
		// As the worker writes it, and as one of before does.
		`{"body":"","key":"proposal:7","path":"/?work=wait:proposal:7","title":"Kamar proposes"}`: "/?work=wait:proposal:7",
		`{"body":"","key":"task:3","title":"Did not work out"}`:                                   "",
		// What is not kamar's opens nothing, and the notification shows all the same.
		`{"key":"1","title":"x","path":"https://evil.example.org/"}`: "",
		`{"key":"1","title":"x","path":"//evil.example.org/"}`:       "",
		`{"key":"1","title":"x","path":"/\\evil.example.org/"}`:      "",
		`{"key":"1","title":"x","path":"tasks/1"}`:                   "",
	} {
		var got []Notice
		w := &Writer{W: &bytes.Buffer{}, Show: func(n Notice) { got = append(got, n) }}
		w.Write([]byte(Prefix + line + "\n"))
		if len(got) != 1 || got[0].Path != want {
			t.Errorf("%s: the app heard %+v, want the path %q", line, got, want)
		}
	}
}
