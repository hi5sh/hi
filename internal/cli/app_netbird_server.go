package cli

// The server's NetBird setup key for its machine's apps: one reusable key
// (NetBird's Setup Keys: reusable, for N peers or unlimited), kept with
// the server's other keys in the vault, so a new app joins the network
// without a key of its own. An app can still be given another key, for
// another NetBird network. hi never shows the key again.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// appNetBirdFromServer is an app's answer that it joins with the server's
// key.
const appNetBirdFromServer = "server"

// serverNetBirdKeyName is the key's name among the server's keys.
const serverNetBirdKeyName = "netbird"

// appNetBirdKeyPattern is a NetBird setup key, as its dashboard gives it.
var appNetBirdKeyPattern = regexp.MustCompile(`^[A-Za-z0-9-]{20,100}$`)

// serverNetBirdKeyOf is the server's NetBird setup key for apps, read from
// the vault; tests replace it.
var serverNetBirdKeyOf = func() (string, error) {
	dir := adminOrgDir()
	if dir == "" {
		return "", errors.New("this machine has no server")
	}
	data, err := readSecretFile(serverKeysSecret(dir))
	if err != nil {
		return "", errors.New("the server keeps no NetBird setup key for apps: Server → Keys on the admin page, or hi server netbird set")
	}
	keys := map[string]string{}
	json.Unmarshal(data, &keys)
	if keys[serverNetBirdKeyName] == "" {
		return "", errors.New("the server keeps no NetBird setup key for apps: Server → Keys on the admin page, or hi server netbird set")
	}
	return keys[serverNetBirdKeyName], nil
}

// serverHasNetBirdKey says the server keeps one.
func serverHasNetBirdKey() bool {
	_, err := serverNetBirdKeyOf()
	return err == nil
}

// netBirdKeyRoutes are the admin socket's: whether there is a key, and
// setting or removing it.
func (s *orgServer) netBirdKeyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/netbird", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		set := s.keys[serverNetBirdKeyName] != ""
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]bool{"set": set})
	})
	mux.HandleFunc("POST /admin/netbird", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			As  string `json:"as"`
			Key string `json:"key"`
		}
		json.NewDecoder(io.LimitReader(r.Body, serverMaxBody)).Decode(&input)
		key := strings.TrimSpace(input.Key)
		if !appNetBirdKeyPattern.MatchString(key) {
			writeAPIError(w, http.StatusBadRequest, "that isn't a NetBird setup key: copy it from NetBird's dashboard, Setup Keys")
			return
		}
		s.mu.Lock()
		if s.keys == nil {
			s.keys = map[string]string{}
		}
		s.keys[serverNetBirdKeyName] = key
		err := s.saveKeysLocked()
		s.mu.Unlock()
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(input.As, "set the NetBird setup key for apps", "", "")
		writeJSON(w, http.StatusOK, map[string]bool{"set": true})
	})
	mux.HandleFunc("DELETE /admin/netbird", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		delete(s.keys, serverNetBirdKeyName)
		err := s.saveKeysLocked()
		s.mu.Unlock()
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(r.URL.Query().Get("as"), "removed the NetBird setup key for apps", "", "")
		writeJSON(w, http.StatusOK, map[string]bool{"set": false})
	})
}

const serverNetBirdUsage = "usage: hi server netbird [set | unset]   the NetBird setup key the machine's apps join with"

// orgNetBirdCommand is hi server netbird: whether the server keeps a key
// for apps, and setting (asked, never an argument) or removing it.
func orgNetBirdCommand(args []string, stdin io.Reader, stdout io.Writer) error {
	dir, err := orgDirectory("")
	if err != nil {
		return err
	}
	as := currentUserName()
	switch {
	case len(args) == 0:
		var answer struct {
			Set bool `json:"set"`
		}
		if err := adminCall(dir, http.MethodGet, "/admin/netbird", nil, &answer); err != nil {
			return err
		}
		if answer.Set {
			fmt.Fprintln(stdout, "The server keeps a NetBird setup key: new apps join the network with it. hi server netbird set replaces it; unset removes it.")
		} else {
			fmt.Fprintln(stdout, "The server keeps no NetBird setup key: each app joins with a key of its own. hi server netbird set keeps a reusable one for them all.")
		}
		return nil
	case len(args) == 1 && args[0] == "set":
		fmt.Fprintln(stdout, "In NetBird's dashboard, Setup Keys → Create Setup Key: reusable, for as many apps as the machine will have (or unlimited), with an auto-group such as hi-apps. Not ephemeral.")
		key, err := appAskSecret(stdin, stdout, "NetBird setup key")
		if err != nil {
			return err
		}
		if err := adminCall(dir, http.MethodPost, "/admin/netbird", map[string]string{"as": as, "key": key}, nil); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "The server keeps the key. New apps join NetBird with it; an app not on a network yet joins with hi app dev <app> netbird --server.")
		return nil
	case len(args) == 1 && args[0] == "unset":
		if err := adminCall(dir, http.MethodDelete, "/admin/netbird?as="+as, nil, nil); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "The server keeps no NetBird setup key now. Apps on the network stay there.")
		return nil
	}
	return usageError{serverNetBirdUsage}
}
