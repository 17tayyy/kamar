package remote

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

type adminAccount struct {
	Account string `json:"account"`
	Created bool   `json:"created"`
}

// AdminHandler lets a sign-up service, such as kamar cloud's, make accounts and see how they are and what changed in
// each over the last week. It holds the admin token; with none, it answers nothing.
func AdminHandler(folder *Folder, adminToken string, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	admitted := func(r *http.Request) bool {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		return adminToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(adminToken)) == 1
	}
	admin := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !admitted(r) {
				http.NotFound(w, r)
				return
			}
			if ValidAccount(r.PathValue("account")) != nil {
				http.Error(w, "invalid account", http.StatusBadRequest)
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("PUT /admin/accounts/{account}", admin(func(w http.ResponseWriter, r *http.Request) {
		account := r.PathValue("account")
		_, created, err := folder.Create(account)
		if err != nil {
			log.Error("admin", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if created {
			log.Info("account created", "account", account)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(adminAccount{Account: account, Created: true})
			return
		}
		writeJSON(w, adminAccount{Account: account})
	}))
	mux.HandleFunc("PUT /admin/accounts/{account}/standing", admin(func(w http.ResponseWriter, r *http.Request) {
		var st Standing
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&st); err != nil {
			http.Error(w, "invalid standing", http.StatusBadRequest)
			return
		}
		store, err := folder.Store(r.PathValue("account"))
		if errors.Is(err, ErrNoAccount) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		if err == nil {
			err = store.SetStanding(st)
		}
		if err != nil {
			log.Error("admin", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		log.Info("account standing", "account", r.PathValue("account"), "mode", st.Mode, "size", st.Size)
		writeJSON(w, st)
	}))
	mux.HandleFunc("DELETE /admin/accounts/{account}", admin(func(w http.ResponseWriter, r *http.Request) {
		err := folder.Delete(r.PathValue("account"))
		if errors.Is(err, ErrNoAccount) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		if err != nil {
			log.Error("admin", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		log.Info("account deleted", "account", r.PathValue("account"))
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("GET /admin/accounts", func(w http.ResponseWriter, r *http.Request) {
		if !admitted(r) {
			http.NotFound(w, r)
			return
		}
		accounts, err := folder.Accounts()
		if err != nil {
			log.Error("admin", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, struct {
			Accounts []AccountInfo `json:"accounts"`
		}{accounts})
	})
	mux.HandleFunc("GET /admin/accounts/{account}/week", admin(func(w http.ResponseWriter, r *http.Request) {
		store, err := folder.Store(r.PathValue("account"))
		if errors.Is(err, ErrNoAccount) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		var week Week
		if err == nil {
			week, err = store.Week(time.Now().AddDate(0, 0, -7))
		}
		if err != nil {
			log.Error("admin", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, week)
	}))
	return mux
}
