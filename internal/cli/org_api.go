package cli

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// The server's API for devices: enroll, hardware, requests, instances, ssh.

type apiError struct {
	Error  string `json:"error"`
	Enroll string `json:"enroll,omitempty"`
}

type apiProvider struct {
	Name        string `json:"name"`
	MaxLifetime int64  `json:"max_lifetime_seconds,omitempty"`
}

type apiMe struct {
	User      string        `json:"user"`
	Group     string        `json:"group"`
	Device    string        `json:"device"`
	Providers []apiProvider `json:"providers"`
	// Budget is this month's spend against the user's and group's budgets.
	Budget     string `json:"budget,omitempty"`
	OverBudget bool   `json:"over_budget,omitempty"`
	// ServerKey is the server's public signing key, which devices store at
	// the first connection and check template bundles against.
	ServerKey string `json:"server_key,omitempty"`
}

type apiHardware struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Memory string `json:"memory"`
	Rate   string `json:"rate"`
	Paid   bool   `json:"paid"`
	Note   string `json:"note,omitempty"`
}

type apiSSH struct {
	Options     []string `json:"options"`
	Destination string   `json:"destination"`
	Hint        string   `json:"hint,omitempty"`
	Warning     string   `json:"warning,omitempty"`
}

type apiEnroll struct {
	User     string `json:"user"`
	Hostname string `json:"hostname"`
	// Agent and Owner enroll an agent that runs on its own.
	Agent bool   `json:"agent,omitempty"`
	Owner string `json:"owner,omitempty"`
}

type apiComputeRequest struct {
	Provider   string `json:"provider"`
	Hardware   string `json:"hardware"`
	Name       string `json:"name"`
	MaxSeconds int64  `json:"max_seconds"`
	Image      string `json:"image,omitempty"`
	PublicKey  string `json:"public_key"`
	Reason     string `json:"reason"`
	Agent      string `json:"agent,omitempty"`
}

type apiExtend struct {
	Seconds int64  `json:"seconds"`
	Reason  string `json:"reason"`
	Agent   string `json:"agent,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}

func writeAPIError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, apiError{Error: message})
}

// clientHandler serves connected devices. Every route but enrollment needs
// an approved device.
func (s *orgServer) clientHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/enroll", s.handleEnroll)
	mux.HandleFunc("GET /v1/me", s.device(s.handleMe))
	mux.HandleFunc("GET /v1/hardware", s.device(s.handleHardware))
	mux.HandleFunc("POST /v1/requests", s.device(s.handleCreateRequest))
	mux.HandleFunc("GET /v1/requests", s.device(s.handleListRequests))
	mux.HandleFunc("GET /v1/requests/{id}", s.device(s.handleGetRequest))
	mux.HandleFunc("GET /v1/instances", s.device(s.handleListInstances))
	mux.HandleFunc("POST /v1/instances/{name}/stop", s.device(s.handleStopInstance))
	mux.HandleFunc("GET /v1/instances/{name}/ssh", s.device(s.handleSSH))
	mux.HandleFunc("POST /v1/instances/{name}/extend", s.device(s.handleExtend))
	mux.HandleFunc("GET /v1/live", s.device(s.handleLive))
	mux.HandleFunc("POST /v1/activity", s.device(s.handleActivity))
	mux.HandleFunc("POST /v1/slack-link", s.device(s.handleSlackLink))
	mux.HandleFunc("GET /v1/templates", s.device(s.handleTemplateCatalog))
	mux.HandleFunc("GET /v1/templates/{source}/{commit}", s.device(s.handleTemplateBundle))
	s.aiRoutes(mux)
	s.serveRoutes(mux)
	s.dataRoutes(mux)
	return mux
}

type deviceHandler func(w http.ResponseWriter, r *http.Request, device serverDevice, body []byte)

func (s *orgServer) device(next deviceHandler) http.HandlerFunc {
	return s.deviceLimited(serverMaxBody, next)
}

// deviceLimited is device with its own limit on the body's size.
func (s *orgServer) deviceLimited(limit int64, next deviceHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		public, body, err := s.verifyRequest(r, limit)
		if err != nil {
			writeAPIError(w, http.StatusUnauthorized, err.Error())
			return
		}
		fingerprint := keyFingerprint(public)
		s.mu.Lock()
		device, known := s.state.Devices[fingerprint]
		if known {
			if _, ok := s.state.Users[device.User]; !ok {
				known = false
			}
		}
		if !known {
			pending := ""
			for _, request := range s.state.Requests {
				if request.Kind == "enroll" && request.Device == fingerprint && request.State == "pending" {
					pending = request.ID
				}
			}
			s.mu.Unlock()
			message := "this device is not enrolled; run `hi server join`"
			if pending != "" {
				message = fmt.Sprintf("this device is waiting for approval (%s)", pending)
			}
			writeJSON(w, http.StatusForbidden, apiError{Error: message, Enroll: pending})
			return
		}
		device.LastSeen = computeNow()
		if agent := r.UserAgent(); strings.HasPrefix(agent, "hi/") && len(agent) < 40 {
			device.Version = strings.TrimPrefix(agent, "hi/")
		}
		copy := *device
		s.mu.Unlock()
		s.net.noteDevice(serverVia(r.Context()), &copy)
		next(w, r, copy, body)
	}
}

// serverMaxPendingEnrolls is how many asks to join wait at one time, and
// serverMaxStrangerNonces how many requests from unknown keys the server
// remembers at once (about 20 minutes of them).
var (
	serverMaxPendingEnrolls = 100
	// serverMaxExtend is the most one ask for more time may add.
	serverMaxExtend         = 30 * 24 * time.Hour
	serverMaxStrangerNonces = 5000
)

func (s *orgServer) handleEnroll(w http.ResponseWriter, r *http.Request) {
	public, body, err := s.verifyRequest(r, serverMaxBody)
	if err != nil {
		writeAPIError(w, http.StatusUnauthorized, err.Error())
		return
	}
	var enroll apiEnroll
	if err := json.Unmarshal(body, &enroll); err != nil || !validServerName(enroll.User) || len(enroll.Hostname) > 64 {
		writeAPIError(w, http.StatusBadRequest, "use a user name of lowercase letters, digits, dots, or hyphens")
		return
	}
	if enroll.Agent && !validServerName(enroll.Owner) {
		writeAPIError(w, http.StatusBadRequest, "an agent needs --owner, the person responsible for it")
		return
	}
	fingerprint := keyFingerprint(public)
	s.mu.Lock()
	defer s.mu.Unlock()
	if device, ok := s.state.Devices[fingerprint]; ok {
		if _, ok := s.state.Users[device.User]; ok {
			if device.User != enroll.User {
				writeAPIError(w, http.StatusConflict, fmt.Sprintf("this device is enrolled as %s", device.User))
				return
			}
			writeJSON(w, http.StatusOK, serverRequest{State: "approved", User: device.User, Kind: "enroll"})
			return
		}
	}
	for _, request := range s.state.Requests {
		if request.Kind == "enroll" && request.Device == fingerprint && request.State == "pending" {
			writeJSON(w, http.StatusAccepted, request)
			return
		}
	}
	// Anyone who reaches the server can ask to join, with a key they made
	// themselves: so many asks at most wait for an admin, and no more are
	// kept (each one is a Slack message and a write of the state).
	waiting := 0
	for _, request := range s.state.Requests {
		if request.Kind == "enroll" && request.State == "pending" {
			waiting++
		}
	}
	if waiting >= serverMaxPendingEnrolls {
		writeAPIError(w, http.StatusTooManyRequests, fmt.Sprintf("%d devices wait for an admin's answer already; ask an admin to answer them (hi server requests), then try again", waiting))
		return
	}
	request := &serverRequest{
		ID:        newServerID("e"),
		Kind:      "enroll",
		State:     "pending",
		User:      enroll.User,
		Device:    fingerprint,
		Hostname:  enroll.Hostname,
		PublicKey: base64.StdEncoding.EncodeToString(public),
		Created:   computeNow(),
	}
	if enroll.Agent {
		request.Agent, request.Owner = enroll.User, enroll.Owner
	}
	s.keepRequestLocked(request)
	if err := s.saveLocked(); err != nil {
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(enroll.User, "requested enrollment", request.ID, fmt.Sprintf("%s from %s", fingerprint, enroll.Hostname))
	s.notifyRequest(request.ID)
	writeJSON(w, http.StatusAccepted, request)
}

func (s *orgServer) handleMe(w http.ResponseWriter, _ *http.Request, device serverDevice, _ []byte) {
	policy := s.policy()
	s.mu.Lock()
	user := s.state.Users[device.User]
	if user == nil {
		// Removed since the request was checked.
		s.mu.Unlock()
		writeAPIError(w, http.StatusForbidden, "this device's user isn't in the server any more")
		return
	}
	me := apiMe{User: user.Name, Group: user.Group, Device: device.Fingerprint,
		ServerKey: base64.StdEncoding.EncodeToString(s.serverKey.Public().(ed25519.PublicKey))}
	if budget := s.budgetLocked(policy, user.Name, computeNow()); budget.IsSet || budget.UserSpend > 0 {
		me.Budget, me.OverBudget = budget.text(), budget.over()
	}
	s.mu.Unlock()
	providers := s.providerSnapshot()
	names := make([]string, 0, len(providers))
	for name := range providers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		me.Providers = append(me.Providers, apiProvider{
			Name: name, MaxLifetime: int64(providers[name].maxLifetime() / time.Second),
		})
	}
	writeJSON(w, http.StatusOK, me)
}

// providerSnapshot copies the managed providers; admins can change them
// while the server runs.
func (s *orgServer) providerSnapshot() map[string]computeProvider {
	s.mu.Lock()
	defer s.mu.Unlock()
	providers := make(map[string]computeProvider, len(s.providers))
	for name, provider := range s.providers {
		providers[name] = provider
	}
	return providers
}

func (s *orgServer) provider(name string) (computeProvider, error) {
	s.mu.Lock()
	provider, ok := s.providers[name]
	s.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("this server does not manage %q", name)
	}
	return provider, nil
}

func (s *orgServer) handleHardware(w http.ResponseWriter, r *http.Request, _ serverDevice, _ []byte) {
	provider, err := s.provider(r.URL.Query().Get("provider"))
	if err != nil {
		writeAPIError(w, http.StatusNotFound, err.Error())
		return
	}
	var options []computeHardware
	query := r.URL.Query()
	switch {
	case query.Get("name") != "":
		var one computeHardware
		one, err = resolveHardware(provider, query.Get("name"))
		options = []computeHardware{one}
	case query.Get("community") == "1":
		lister, ok := provider.(interface {
			communityHardware() ([]computeHardware, error)
		})
		if !ok {
			writeAPIError(w, http.StatusBadRequest, "--community applies to RunPod only")
			return
		}
		options, err = lister.communityHardware()
	default:
		options, err = provider.hardware()
	}
	if err != nil {
		writeAPIError(w, http.StatusBadGateway, err.Error())
		return
	}
	result := make([]apiHardware, len(options))
	for i, option := range options {
		result[i] = apiHardware{Name: option.name, Kind: option.kind, Memory: option.memory,
			Rate: option.rate, Paid: option.paid, Note: option.note}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *orgServer) handleCreateRequest(w http.ResponseWriter, _ *http.Request, device serverDevice, body []byte) {
	if s.isViewer(device.User) {
		writeAPIError(w, http.StatusForbidden, "a viewer can only watch")
		return
	}
	var input apiComputeRequest
	if err := json.Unmarshal(body, &input); err != nil {
		writeAPIError(w, http.StatusBadRequest, "malformed request")
		return
	}
	provider, err := s.provider(input.Provider)
	if err != nil {
		writeAPIError(w, http.StatusNotFound, err.Error())
		return
	}
	switch {
	case !validInstanceName(input.Name):
		writeAPIError(w, http.StatusBadRequest, fmt.Sprintf("invalid name %q", input.Name))
		return
	case input.MaxSeconds <= 0:
		writeAPIError(w, http.StatusBadRequest, "managed instances need a time limit; set --max")
		return
	case strings.TrimSpace(input.Reason) == "":
		writeAPIError(w, http.StatusBadRequest, "a reason is required; approvers see it")
		return
	case len(input.Reason) > 500 || len(input.Image) > 200 || len(input.PublicKey) > 2000:
		writeAPIError(w, http.StatusBadRequest, "the reason, image, or SSH key is too long")
		return
	case strings.TrimSpace(input.PublicKey) == "" || strings.ContainsAny(input.PublicKey, "\n\r"):
		writeAPIError(w, http.StatusBadRequest, "an SSH public key is required; run `ssh-keygen -t ed25519`")
		return
	}
	if limit := provider.maxLifetime(); limit > 0 && time.Duration(input.MaxSeconds)*time.Second > limit {
		writeAPIError(w, http.StatusBadRequest, fmt.Sprintf("--max exceeds the %s limit of %s", input.Provider, formatDuration(limit)))
		return
	}
	hardware, err := resolveHardware(provider, input.Hardware)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, err.Error())
		return
	}
	// A pod already using the name, even one the server didn't start, would
	// make a later stop ambiguous.
	instances, err := provider.list()
	if err != nil {
		writeAPIError(w, http.StatusBadGateway, err.Error())
		return
	}
	for _, instance := range instances {
		if instance.name == input.Name {
			writeAPIError(w, http.StatusConflict, fmt.Sprintf("an instance named %q already exists; choose another --name", input.Name))
			return
		}
	}

	policy := s.policy()
	s.mu.Lock()
	if _, taken := s.state.Leases[input.Name]; taken || s.nameRequestedLocked(input.Name) {
		s.mu.Unlock()
		writeAPIError(w, http.StatusConflict, fmt.Sprintf("an instance named %q already exists; choose another --name", input.Name))
		return
	}
	hours := float64(input.MaxSeconds) / 3600
	autoApproved, budget, err := s.checkRequestLocked(policy, device.User, hardware.name, hardware.rate, hours)
	if err != nil {
		s.mu.Unlock()
		writeAPIError(w, http.StatusForbidden, err.Error())
		return
	}
	request := &serverRequest{
		ID:         newServerID("r"),
		Kind:       "compute",
		State:      "pending",
		User:       device.User,
		Device:     device.Fingerprint,
		Hostname:   device.Hostname,
		Created:    computeNow(),
		Provider:   input.Provider,
		Hardware:   hardware.name,
		Rate:       hardware.rate,
		Name:       input.Name,
		MaxSeconds: input.MaxSeconds,
		Image:      input.Image,
		PublicKey:  strings.TrimSpace(input.PublicKey),
		Reason:     strings.TrimSpace(input.Reason),
		Agent:      cleanAgentName(input.Agent),
	}
	if budget.IsSet {
		request.Budget, request.OverBudget = budget.text(), budget.over()
	}
	request.PolicyGroup = budget.Group
	if autoApproved == "" {
		request.Waits = policyWaits(policy, budget.Group, budget, hardware.rate, hours)
	}
	s.keepRequestLocked(request)
	err = s.saveLocked()
	copy := *request
	s.mu.Unlock()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(device.User, "requested compute", request.ID, describeServerRequest(&copy))
	if autoApproved != "" {
		// decide notifies Slack once, already approved.
		if decided, err := s.decide(copy.ID, autoApproved, true, "", ""); err == nil {
			copy = decided
		}
	} else {
		s.notifyRequest(copy.ID)
	}
	writeJSON(w, http.StatusAccepted, copy)
}

// cleanAgentName keeps an agent label short and plain.
func cleanAgentName(name string) string {
	name = strings.TrimSpace(name)
	if len(name) > 40 {
		name = name[:40]
	}
	return strings.Map(func(r rune) rune {
		if r < ' ' || r == '<' || r == '>' || r == '&' {
			return -1
		}
		return r
	}, name)
}

// handleExtend asks for more time on one of the user's running instances.
// It goes through the same approval as a start.
func (s *orgServer) handleExtend(w http.ResponseWriter, r *http.Request, device serverDevice, body []byte) {
	if s.isViewer(device.User) {
		writeAPIError(w, http.StatusForbidden, "a viewer can only watch")
		return
	}
	var input apiExtend
	if err := json.Unmarshal(body, &input); err != nil || input.Seconds <= 0 {
		writeAPIError(w, http.StatusBadRequest, "say how much longer, such as 1h")
		return
	}
	if strings.TrimSpace(input.Reason) == "" || len(input.Reason) > 500 {
		writeAPIError(w, http.StatusBadRequest, "a reason is required; approvers see it")
		return
	}
	lease, ok := s.ownLease(r.PathValue("name"), device.User)
	if !ok {
		writeAPIError(w, http.StatusNotFound, fmt.Sprintf("you have no instance named %q", r.PathValue("name")))
		return
	}
	// The same limits a start has: the provider's own, and a number of
	// seconds that is a time (a huge one wrapped around to the past).
	more := time.Duration(input.Seconds) * time.Second
	if input.Seconds > int64(serverMaxExtend/time.Second) {
		writeAPIError(w, http.StatusBadRequest, "that is more than "+formatDuration(serverMaxExtend)+" at once; ask again later for more")
		return
	}
	if provider, err := s.provider(lease.Provider); err == nil {
		if limit := provider.maxLifetime(); limit > 0 && lease.Deadline.Add(more).Sub(lease.Started) > limit {
			writeAPIError(w, http.StatusBadRequest, fmt.Sprintf("%s would run longer than the %s limit of %s", lease.Name, lease.Provider, formatDuration(limit)))
			return
		}
	}
	policy := s.policy()
	now := computeNow()
	total := lease.Deadline.Sub(lease.Started).Hours() + float64(input.Seconds)/3600
	s.mu.Lock()
	for _, request := range s.state.Requests {
		if request.Kind == "extend" && request.Name == lease.Name && request.State == "pending" {
			s.mu.Unlock()
			writeAPIError(w, http.StatusConflict, fmt.Sprintf("%s already asks for more time on %s", request.ID, lease.Name))
			return
		}
	}
	autoApproved, budget, err := s.checkRequestLocked(policy, device.User, lease.Hardware, lease.Rate, total)
	if err != nil {
		s.mu.Unlock()
		writeAPIError(w, http.StatusForbidden, err.Error())
		return
	}
	request := &serverRequest{
		ID: newServerID("x"), Kind: "extend", State: "pending", User: device.User, Device: device.Fingerprint,
		Hostname: device.Hostname, Created: now, Provider: lease.Provider, Hardware: lease.Hardware,
		Rate: lease.Rate, Name: lease.Name, MaxSeconds: input.Seconds, Reason: strings.TrimSpace(input.Reason),
		Agent: cleanAgentName(input.Agent),
	}
	if budget.IsSet {
		request.Budget, request.OverBudget = budget.text(), budget.over()
	}
	request.PolicyGroup = budget.Group
	if autoApproved == "" {
		request.Waits = policyWaits(policy, budget.Group, budget, lease.Rate, total)
	}
	s.keepRequestLocked(request)
	err = s.saveLocked()
	copy := *request
	s.mu.Unlock()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(device.User, "asked for more time", copy.ID, fmt.Sprintf("%s by %s: %s", copy.Name,
		formatDuration(time.Duration(copy.MaxSeconds)*time.Second), copy.Reason))
	if autoApproved != "" {
		if decided, err := s.decide(copy.ID, autoApproved, true, "", ""); err == nil {
			copy = decided
		}
	} else {
		s.notifyRequest(copy.ID)
	}
	writeJSON(w, http.StatusAccepted, copy)
}

// nameRequestedLocked reports an open request that will use this name.
func (s *orgServer) nameRequestedLocked(name string) bool {
	for _, request := range s.state.Requests {
		if request.Kind == "compute" && request.Name == name && (request.State == "pending" || request.State == "starting") {
			return true
		}
	}
	return false
}

func describeServerRequest(request *serverRequest) string {
	image := ""
	if request.Image != "" {
		image = ", image " + request.Image
	}
	return fmt.Sprintf("%s/%s on %s (%s)%s, max %s: %s", request.Provider, request.Name, request.Hardware,
		request.Rate, image, formatDuration(time.Duration(request.MaxSeconds)*time.Second), request.Reason)
}

func (s *orgServer) handleListRequests(w http.ResponseWriter, _ *http.Request, device serverDevice, _ []byte) {
	s.mu.Lock()
	var mine []serverRequest
	for _, request := range s.state.Requests {
		if request.Kind == "compute" && request.User == device.User {
			mine = append(mine, *request)
		}
	}
	s.mu.Unlock()
	sort.Slice(mine, func(i, j int) bool { return mine[i].Created.After(mine[j].Created) })
	if len(mine) > 20 {
		mine = mine[:20]
	}
	writeJSON(w, http.StatusOK, mine)
}

func (s *orgServer) handleGetRequest(w http.ResponseWriter, r *http.Request, device serverDevice, _ []byte) {
	s.mu.Lock()
	request, ok := s.state.Requests[r.PathValue("id")]
	var copy serverRequest
	if ok {
		copy = *request
	}
	s.mu.Unlock()
	if !ok || copy.User != device.User {
		writeAPIError(w, http.StatusNotFound, fmt.Sprintf("no request %q", r.PathValue("id")))
		return
	}
	writeJSON(w, http.StatusOK, copy)
}

func (s *orgServer) handleListInstances(w http.ResponseWriter, _ *http.Request, device serverDevice, _ []byte) {
	s.mu.Lock()
	var mine []serverLease
	for _, lease := range s.state.Leases {
		if lease.User == device.User {
			mine = append(mine, *lease)
		}
	}
	s.mu.Unlock()
	sort.Slice(mine, func(i, j int) bool { return mine[i].Name < mine[j].Name })
	writeJSON(w, http.StatusOK, mine)
}

// ownLease finds the named lease if it belongs to the device's user.
func (s *orgServer) ownLease(name, user string) (serverLease, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lease, ok := s.state.Leases[name]
	if !ok || lease.User != user {
		return serverLease{}, false
	}
	return *lease, true
}

func (s *orgServer) handleStopInstance(w http.ResponseWriter, r *http.Request, device serverDevice, _ []byte) {
	lease, ok := s.ownLease(r.PathValue("name"), device.User)
	if !ok {
		writeAPIError(w, http.StatusNotFound, fmt.Sprintf("you have no instance named %q", r.PathValue("name")))
		return
	}
	if err := s.stopLease(lease, device.User); err != nil {
		writeAPIError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"stopped": lease.Name})
}

func (s *orgServer) handleSSH(w http.ResponseWriter, r *http.Request, device serverDevice, _ []byte) {
	lease, ok := s.ownLease(r.PathValue("name"), device.User)
	if !ok {
		writeAPIError(w, http.StatusNotFound, fmt.Sprintf("you have no instance named %q", r.PathValue("name")))
		return
	}
	provider, err := s.provider(lease.Provider)
	if err != nil {
		writeAPIError(w, http.StatusNotFound, err.Error())
		return
	}
	target, err := provider.ssh(lease.Name)
	if err != nil {
		writeAPIError(w, http.StatusBadGateway, err.Error())
		return
	}
	warning := target.warning
	if warning == "" && isCommunityHardware(lease.Hardware) {
		warning = communityWarning
	}
	writeJSON(w, http.StatusOK, apiSSH{Options: target.options, Destination: target.destination,
		Hint: "hi: the instance accepts the SSH key from ~/.ssh that hi sent with the request", Warning: warning})
}
