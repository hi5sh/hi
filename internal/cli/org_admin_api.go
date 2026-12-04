package cli

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The admin API, over a Unix socket that only the server's user can open.

func (s *orgServer) adminHandler() http.Handler {
	mux := http.NewServeMux()
	s.vaultRoutes(mux)
	s.templateAdminRoutes(mux)
	s.dataAdminRoutes(mux)
	s.exposeAdminRoutes(mux)
	mux.HandleFunc("GET /admin/requests", func(w http.ResponseWriter, r *http.Request) {
		all := r.URL.Query().Get("all") == "1"
		s.mu.Lock()
		var list []serverRequest
		for _, request := range s.state.Requests {
			if all || request.State == "pending" || request.State == "starting" {
				list = append(list, *request)
			}
		}
		s.mu.Unlock()
		sort.Slice(list, func(i, j int) bool { return list[i].Created.Before(list[j].Created) })
		writeJSON(w, http.StatusOK, list)
	})
	mux.HandleFunc("POST /admin/requests/{id}/{decision}", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			As     string `json:"as"`
			Group  string `json:"group"`
			Reason string `json:"reason"`
		}
		json.NewDecoder(io.LimitReader(r.Body, serverMaxBody)).Decode(&input)
		decision := r.PathValue("decision")
		if decision != "approve" && decision != "deny" {
			writeAPIError(w, http.StatusNotFound, "unknown decision")
			return
		}
		if input.As == "" {
			writeAPIError(w, http.StatusBadRequest, "say who is deciding with --as")
			return
		}
		request, err := s.decide(r.PathValue("id"), input.As, decision == "approve", input.Group, input.Reason)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, request)
	})
	mux.HandleFunc("GET /admin/instances", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		var list []serverLease
		for _, lease := range s.state.Leases {
			list = append(list, *lease)
		}
		s.mu.Unlock()
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
		writeJSON(w, http.StatusOK, list)
	})
	mux.HandleFunc("POST /admin/stop", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			As   string `json:"as"`
			Name string `json:"name"`
			User string `json:"user"`
			All  bool   `json:"all"`
		}
		json.NewDecoder(io.LimitReader(r.Body, serverMaxBody)).Decode(&input)
		s.mu.Lock()
		var chosen []serverLease
		for _, lease := range s.state.Leases {
			if input.All || (input.Name != "" && lease.Name == input.Name) || (input.User != "" && lease.User == input.User) {
				chosen = append(chosen, *lease)
			}
		}
		s.mu.Unlock()
		if len(chosen) == 0 {
			writeAPIError(w, http.StatusNotFound, "nothing matched; see `hi server ls`")
			return
		}
		var stopped, failed []string
		for _, lease := range chosen {
			if err := s.stopLease(lease, input.As); err != nil {
				failed = append(failed, err.Error())
			} else {
				stopped = append(stopped, lease.Name)
			}
		}
		writeJSON(w, http.StatusOK, map[string][]string{"stopped": stopped, "failed": failed})
	})
	mux.HandleFunc("GET /admin/users", func(w http.ResponseWriter, _ *http.Request) {
		type userRow struct {
			serverUser
			Devices []serverDevice `json:"devices"`
		}
		s.mu.Lock()
		var rows []userRow
		for _, user := range s.state.Users {
			row := userRow{serverUser: *user}
			for _, device := range s.state.Devices {
				if device.User == user.Name {
					row.Devices = append(row.Devices, *device)
				}
			}
			rows = append(rows, row)
		}
		s.mu.Unlock()
		sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
		writeJSON(w, http.StatusOK, rows)
	})
	mux.HandleFunc("POST /admin/users", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			As    string `json:"as"`
			Name  string `json:"name"`
			Group string `json:"group"`
			Key   string `json:"key"`
		}
		json.NewDecoder(io.LimitReader(r.Body, serverMaxBody)).Decode(&input)
		if !validServerName(input.Name) || input.Group == "" {
			writeAPIError(w, http.StatusBadRequest, "give a user name and --group")
			return
		}
		var public ed25519.PublicKey
		if input.Key != "" {
			var err error
			if public, err = decodeDeviceKey(input.Key); err != nil {
				writeAPIError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		s.mu.Lock()
		user, exists := s.state.Users[input.Name]
		if !exists {
			user = &serverUser{Name: input.Name, Added: computeNow()}
			s.state.Users[input.Name] = user
		}
		user.Group = input.Group
		if public != nil {
			fingerprint := keyFingerprint(public)
			s.state.Devices[fingerprint] = &serverDevice{Fingerprint: fingerprint, PublicKey: input.Key,
				User: input.Name, Hostname: "(added by an admin)", Added: computeNow()}
		}
		err := s.saveLocked()
		s.mu.Unlock()
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(input.As, "added user", input.Name, input.Group)
		writeJSON(w, http.StatusOK, user)
	})
	mux.HandleFunc("DELETE /admin/users/{name}", func(w http.ResponseWriter, r *http.Request) {
		name, as := r.PathValue("name"), r.URL.Query().Get("as")
		s.mu.Lock()
		if _, ok := s.state.Users[name]; !ok {
			s.mu.Unlock()
			writeAPIError(w, http.StatusNotFound, fmt.Sprintf("no user %q", name))
			return
		}
		delete(s.state.Users, name)
		for fingerprint, device := range s.state.Devices {
			if device.User == name {
				delete(s.state.Devices, fingerprint)
			}
		}
		err := s.saveLocked()
		s.mu.Unlock()
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(as, "removed user", name, "")
		writeJSON(w, http.StatusOK, map[string]string{"removed": name})
	})
	mux.HandleFunc("GET /admin/providers", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		names := make([]string, 0, len(s.providers))
		for name := range s.providers {
			names = append(names, name)
		}
		s.mu.Unlock()
		sort.Strings(names)
		writeJSON(w, http.StatusOK, names)
	})
	mux.HandleFunc("POST /admin/providers", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			As   string `json:"as"`
			Name string `json:"name"`
			Key  string `json:"key"`
		}
		json.NewDecoder(io.LimitReader(r.Body, serverMaxBody)).Decode(&input)
		if _, ok := serverProviderFactories[input.Name]; !ok {
			writeAPIError(w, http.StatusBadRequest, fmt.Sprintf("%q can't be managed yet; managed providers: %s",
				input.Name, strings.Join(managedProviderNames(), ", ")))
			return
		}
		key := strings.TrimSpace(input.Key)
		if check := serverKeyCheck[input.Name]; check != nil {
			if err := check(key); err != nil {
				writeAPIError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		s.mu.Lock()
		s.keys[input.Name] = key
		s.enableProvider(input.Name, key)
		err := s.saveKeysLocked()
		s.mu.Unlock()
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(input.As, "set provider key", input.Name, "")
		writeJSON(w, http.StatusOK, map[string]string{"provider": input.Name})
	})
	mux.HandleFunc("DELETE /admin/providers/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		// A provider's key, and only one: the AI's, the data's, and the
		// templates' keys are in the same file under other names.
		if _, ok := serverProviderFactories[name]; !ok {
			writeAPIError(w, http.StatusBadRequest, fmt.Sprintf("%q isn't a provider; the providers are %s", name, strings.Join(slices.Sorted(maps.Keys(serverProviderFactories)), ", ")))
			return
		}
		s.mu.Lock()
		if _, ok := s.keys[name]; !ok {
			s.mu.Unlock()
			writeAPIError(w, http.StatusNotFound, "the server keeps no "+name+" key")
			return
		}
		delete(s.keys, name)
		delete(s.providers, name)
		if env := serverKeyEnv[name]; env != "" {
			os.Unsetenv(env)
		}
		err := s.saveKeysLocked()
		s.mu.Unlock()
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(r.URL.Query().Get("as"), "removed provider key", name, "")
		writeJSON(w, http.StatusOK, map[string]string{"removed": name})
	})
	s.approversHandler(mux)
	s.slackSetupHandler(mux)
	s.netBirdKeyRoutes(mux)
	s.netRoutes(mux)
	s.peopleAdminRoutes(mux)
	s.policyAdminRoutes(mux)
	s.aiAdminRoutes(mux)
	mux.HandleFunc("GET /admin/live", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.liveSnapshot(""))
	})
	mux.HandleFunc("GET /admin/spend", func(w http.ResponseWriter, r *http.Request) {
		seconds, _ := strconv.ParseInt(r.URL.Query().Get("seconds"), 10, 64)
		to := computeNow()
		from := monthStart(to)
		if seconds > 0 {
			from = to.Add(-time.Duration(seconds) * time.Second)
		}
		writeJSON(w, http.StatusOK, map[string]string{"text": s.spendSummary(from, to)})
	})
	return mux
}

// spendSummary is spend per user and group between from and to, as text.
func (s *orgServer) spendSummary(from, to time.Time) string {
	policy := s.policy()
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, perGroup := s.spendTableLocked(policy, from, to)
	ai := ""
	if usage := readAIUsage(s.dir, from, to); len(usage) > 0 {
		ai = "\n\nModels through hi q: " + describeAIUsage(usage)
	}
	if len(rows) == 0 {
		return fmt.Sprintf("No compute was used since %s.", from.Local().Format("2 Jan 15:04")) + ai
	}
	var total float64
	for _, row := range rows {
		total += row.Spend
	}
	return fmt.Sprintf("Since %s: %s\n\nBy user\n%s\n\nBy group\n%s", from.Local().Format("2 Jan 15:04"),
		formatDollars(total), describeSpendRows(rows, 50), describeGroupSpend(policy, perGroup)) + ai
}

// decodeDeviceKey reads a device key as `hi server key` prints it.
func decodeDeviceKey(key string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(key))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("that is not a device key; get it with `hi server key` on the device")
	}
	return ed25519.PublicKey(raw), nil
}

// isViewer reports a device that may only watch the dashboard.
func (s *orgServer) isViewer(user string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.state.Users[user]
	return ok && record.Kind == "viewer"
}

func managedProviderNames() []string {
	names := make([]string, 0, len(serverProviderFactories))
	for name := range serverProviderFactories {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func validServerName(name string) bool {
	if len(name) == 0 || len(name) > 32 {
		return false
	}
	for _, char := range name {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' && char != '.' && char != '_' {
			return false
		}
	}
	return true
}
