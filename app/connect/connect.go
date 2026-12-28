// Package connect is the app's own page, which asks where kamar serve is, and what serves it: apart from Wails, so that it
// can be tested anywhere.
package connect

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/17tayyy/kamar/app/shell"
	"github.com/17tayyy/kamar/app/words"
)

//go:embed connect.html
var page string

// font is Inter for the letters of English and Spanish, as ui/ has it; see NOTICE.
//
//go:embed inter.woff2
var font []byte

var drawn = template.Must(template.New("connect").Parse(page))

// What can go wrong with an address, as the page is told: it has the words for each.
const (
	// NotAnAddress is one that is no http or https address.
	NotAnAddress = "address"
	// NoAnswer is one where nothing answers.
	NoAnswer = "silent"
	// NotKamar is one where what answers is not kamar's API, as when what is in front of kamar answers for it.
	NotKamar = "other"
)

var said = map[string]words.Key{
	NotAnAddress: words.NotAnAddress,
	NoAnswer:     words.NoAnswer,
	NotKamar:     words.NotKamar,
}

// Problem is why the app cannot show the kamar of an address.
type Problem struct {
	What   string `json:"error"`
	Server string `json:"server,omitempty"`
	Status int    `json:"status,omitempty"`
}

func (p *Problem) Error() string { return strings.TrimSpace(p.What + " " + p.Server) }

// Normalize is the address the user wrote as the app keeps it.
func Normalize(server string) (string, *Problem) {
	server = strings.TrimSpace(server)
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", &Problem{What: NotAnAddress}
	}
	return shell.Origin(server), nil
}

// Reach looks whether kamar serve answers at server: its API does, paired or not.
func Reach(server string) *Problem {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(server, "/")+"/api/me", nil)
	if err != nil {
		return &Problem{What: NotAnAddress}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return &Problem{What: NoAnswer, Server: server}
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusUnauthorized {
		return &Problem{What: NotKamar, Server: server, Status: res.StatusCode}
	}
	return nil
}

// Handler serves the page in lang. server is the address it starts with, and connected gets the one where kamar answers,
// once the page knows.
func Handler(lang words.Lang, server func() string, connected func(server string)) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		var out bytes.Buffer
		if err := drawn.Execute(&out, texts(lang, server())); err != nil {
			log.Printf("drawing the connect page: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(out.Bytes())
	})
	mux.HandleFunc("GET /inter.woff2", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "font/woff2")
		_, _ = w.Write(font)
	})
	mux.HandleFunc("POST /shell/connect", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Server string `json:"server"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
		at, problem := Normalize(in.Server)
		if problem == nil {
			problem = Reach(at)
		}
		w.Header().Set("Content-Type", "application/json")
		if problem != nil {
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(problem)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"server": at})
		connected(at)
	})
	return mux
}

type texted struct {
	Lang                                       words.Lang
	Server, Title, Before, After, Address, Yes string
	// Words are those the page's script says: of each problem, of connecting, and of an app that does not answer.
	Words map[string]string
}

func texts(lang words.Lang, server string) texted {
	before, after, _ := strings.Cut(lang.Say(words.ConnectLead), "{command}")
	t := texted{Lang: lang, Server: server, Title: lang.Say(words.ConnectTitle), Before: before, After: after,
		Address: lang.Say(words.ConnectAddress), Yes: lang.Say(words.Connect),
		Words: map[string]string{"connecting": lang.Say(words.Connecting), "app": lang.Say(words.AppSilent)}}
	for what, key := range said {
		t.Words[what] = lang.Say(key)
	}
	return t
}
