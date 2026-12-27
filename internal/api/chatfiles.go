package api

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/17tayyy/kamar/internal/attach"
)

// The files the user attaches to a message reach Claude Code with it, where it runs; kamar's server keeps a copy of
// each, in chat-attachments/<conversation>/<id>, for the apps to show in the thread until the conversation is closed, or left to read only when its computer went off.

// readSaid reads what the user says to a conversation: its text, and the files attached to it, as base64, up to what
// chat.attach_mb lets a message carry.
func (s *Server) readSaid(w http.ResponseWriter, r *http.Request, into any) error {
	return messageTooBig(attach.Read(w, r, into, s.chatConfig().AttachLimit()))
}

// checkFiles readies the files attached to a message, up to what chat.attach_mb lets it carry.
func (s *Server) checkFiles(files []attach.Attachment) error {
	return messageTooBig(attach.Check(files, s.chatConfig().AttachLimit()))
}

// messageTooBig has the error of files over the limit name the setting that says it.
func messageTooBig(err error) error {
	var big attach.TooBig
	if errors.As(err, &big) {
		return fmt.Errorf("the files of a message may take up to %d MB in all (chat.attach_mb in kamar.yaml)", big.Limit>>20)
	}
	return err
}

func (s *Server) attachmentsDir(id string) string {
	return filepath.Join(s.Data, "chat-attachments", id)
}

// keepFiles keeps a copy of the files attached to a message of the conversation id, and says how its events name them.
func (s *Server) keepFiles(id string, files []attach.Attachment) ([]attach.File, error) {
	return attach.Keep(s.attachmentsDir(id), files)
}

// chatFile gives a file attached to a message of a conversation: an image to show, or anything else to download.
func (s *Server) chatFile(w http.ResponseWriter, r *http.Request) {
	id, fid := r.PathValue("id"), r.PathValue("file")
	if _, err := s.Store.GetChat(id); err != nil {
		chatFail(w, err)
		return
	}
	serveKept(w, r, s.attachmentsDir(id), fid, fmt.Errorf("conversation %s has no such file", id))
}

// dropFiles takes away the server's copies of the files attached to the conversation id, once it is closed.
func (s *Server) dropFiles(id string) {
	if err := os.RemoveAll(s.attachmentsDir(id)); err != nil {
		log.Printf("conversation %s: removing its files: %v", id, err)
	}
}
