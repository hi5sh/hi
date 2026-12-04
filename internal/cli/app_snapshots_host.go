package cli

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
)

// Snapshots from the host: the socket and the calls on it.

// The host's socket is the broker's door for the people on the machine:
// a snapshot, a rollback. It is never mounted in a box, so what comes
// through it needs no yes in the channel.

func appHostSocket(team string) string {
	return filepath.Join(appBrokerDir(team)+"-host", appSocketName)
}

func (b *appBroker) hostHandler() http.Handler {
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, value any, err error) {
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(value)
	}
	mux.HandleFunc("POST /snapshot", func(w http.ResponseWriter, r *http.Request) {
		var request appSnapshotRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&request); err != nil {
			reply(w, nil, err)
			return
		}
		if request.Kind != appSnapshotDaily {
			request.Kind = appSnapshotManual
		}
		snapshot, err := b.snapshot(request.Kind, "")
		reply(w, snapshot, err)
	})
	mux.HandleFunc("POST /rollback", func(w http.ResponseWriter, r *http.Request) {
		var request appHostRollback
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&request); err != nil {
			reply(w, nil, err)
			return
		}
		result, err := b.release(appReleaseRequest{Version: request.Version, Data: !request.CodeOnly, host: firstNonEmpty(request.Who, "someone") + " on the machine"})
		reply(w, result, err)
	})
	mux.HandleFunc("POST /data/copy", func(w http.ResponseWriter, r *http.Request) {
		var request appDataCopyRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&request); err != nil {
			reply(w, nil, err)
			return
		}
		request.Who = firstNonEmpty(request.Who, "someone")
		result, err := b.copyData(request)
		reply(w, result, err)
	})
	// The admin page opens the dev page for an admin as they are in the
	// app (hi_admin.md): a link of their own, not sent in a DM.
	mux.HandleFunc("POST /devlink", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			User string `json:"user"`
			By   string `json:"by"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&request); err != nil {
			reply(w, nil, err)
			return
		}
		link, err := b.devPageLinkFor(request.User)
		reply(w, map[string]string{"link": link}, err)
	})
	// The admin page's invitations (hi_people.md): a sign-in link for
	// someone with a level, which the admin page puts in its email.
	mux.HandleFunc("POST /emailinvite", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Email string `json:"email"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&request); err != nil {
			reply(w, nil, err)
			return
		}
		email, err := appCheckEmail(request.Email)
		if err != nil {
			reply(w, nil, err)
			return
		}
		invite, err := b.mailInvite(email)
		reply(w, invite, err)
	})
	mux.HandleFunc("POST /say", func(w http.ResponseWriter, r *http.Request) {
		var request appSayRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&request); err != nil {
			reply(w, nil, err)
			return
		}
		said, err := b.say(request)
		reply(w, said, err)
	})
	mux.HandleFunc("POST /greet", func(w http.ResponseWriter, r *http.Request) {
		var request appGreetRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&request); err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, struct{}{}, b.greet(request))
	})
	// The coder's work in a Slack window (app_devwatch.go).
	mux.HandleFunc("POST /devwatch", func(w http.ResponseWriter, r *http.Request) {
		var request appDevWatchRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, appDevChatTextMax+4096)).Decode(&request); err != nil {
			reply(w, nil, err)
			return
		}
		view, err := b.devWatch(request)
		reply(w, view, err)
	})
	return mux
}

type appHostRollback struct {
	Version  int    `json:"version"`
	CodeOnly bool   `json:"code_only,omitempty"`
	Who      string `json:"who,omitempty"`
}

// appHostCall calls the team's service on the host's socket. ok is false
// when the service isn't there to ask, or runs a hi from before it had one.
func appHostCall(team, path string, body, out any) (ok bool, err error) {
	socket := appHostSocket(team)
	if !fileExists(socket) {
		return false, nil
	}
	client := appSocketClient(socket)
	data, _ := json.Marshal(body)
	response, err := client.Post("http://team"+path, "application/json", strings.NewReader(string(data)))
	if err != nil {
		return false, nil // a socket left by a team that stopped
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return false, nil
	}
	answer, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK {
		var failure struct{ Error string }
		json.Unmarshal(answer, &failure)
		return true, errors.New(firstNonEmpty(failure.Error, response.Status))
	}
	return true, json.Unmarshal(answer, out)
}
