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
