package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Decisions, starts and stops: a request becomes an instance, and ends.

type serverUsageError struct{ message string }

func (e serverUsageError) Error() string { return e.message }

// decide approves or denies a pending request. Nobody decides their own.
func (s *orgServer) decide(id, actor string, approve bool, group, reason string) (serverRequest, error) {
	s.mu.Lock()
	request, ok := s.state.Requests[id]
	if !ok {
		s.mu.Unlock()
		return serverRequest{}, serverUsageError{fmt.Sprintf("no request %q", id)}
	}
	if request.State != "pending" {
		state := request.State
		s.mu.Unlock()
		return serverRequest{}, serverUsageError{fmt.Sprintf("%s is already %s", id, state)}
	}
	if actor == request.User {
		s.mu.Unlock()
		return serverRequest{}, serverUsageError{"nobody can approve or deny their own request; ask another approver " +
			"(an admin adds their own device with `hi server user add <user> --group G --key K`)"}
	}
	if approve && request.Kind == "enroll" {
		if _, exists := s.state.Users[request.User]; !exists && group == "" {
			s.mu.Unlock()
			return serverRequest{}, serverUsageError{fmt.Sprintf("%s is a new user; choose a group with --group", request.User)}
		}
	}
	request.DecidedBy, request.DecidedAt = actor, computeNow()
	if request.Kind == "serve" {
		if approve {
			return s.approveServeLocked(request, actor)
		}
		s.forgetDeniedServeLocked(request)
	}
	if !approve {
		request.State, request.DenyReason = "denied", reason
		err := s.saveLocked()
		copy := *request
		s.mu.Unlock()
		s.audit(actor, "denied", id, reason)
		s.notifyRequest(id)
		if copy.Kind != "enroll" {
			text := fmt.Sprintf("Your request %s for `%s` was denied by %s.", id, copy.Name, actor)
			if reason != "" {
				text += " Reason: " + reason
			}
			s.notifyUser(copy.User, text)
		}
		return copy, err
	}
	if request.Kind == "enroll" {
		user, exists := s.state.Users[request.User]
		if !exists {
			user = &serverUser{Name: request.User, Group: group, Added: computeNow()}
			if request.Owner != "" {
				user.Kind, user.Owner = "agent", request.Owner
			}
			s.state.Users[request.User] = user
		}
		request.State, request.Group = "approved", user.Group
		s.state.Devices[request.Device] = &serverDevice{
			Fingerprint: request.Device, PublicKey: request.PublicKey, User: request.User,
			Hostname: request.Hostname, Added: computeNow(),
		}
		err := s.saveLocked()
		copy := *request
		s.mu.Unlock()
		s.audit(actor, "approved enrollment", id, fmt.Sprintf("%s (%s) on %s", request.User, user.Group, request.Hostname))
		s.notifyRequest(id)
		return copy, err
	}
	if request.Kind == "extend" {
		lease, running := s.state.Leases[request.Name]
		if !running {
			request.State, request.Error = "failed", request.Name+" is no longer running"
			err := s.saveLocked()
			copy := *request
			s.mu.Unlock()
			s.notifyRequest(id)
			return copy, err
		}
		lease.Deadline = lease.Deadline.Add(time.Duration(request.MaxSeconds) * time.Second)
		lease.Warned = false
		request.State = "approved"
		deadline := lease.Deadline
		original := lease.Request
		err := s.saveLocked()
		copy := *request
		s.mu.Unlock()
		s.audit(actor, "extended", request.Name, fmt.Sprintf("%s by %s, now stops at %s", id,
			formatDuration(time.Duration(request.MaxSeconds)*time.Second), deadline.Local().Format("15:04")))
		s.notifyRequest(id)
		s.notifyRequest(original)
		s.notifyThread(original, fmt.Sprintf("Extended by %s (%s, approved by %s). It now stops at %s.",
			formatDuration(time.Duration(request.MaxSeconds)*time.Second), id, actor, deadline.Local().Format("15:04")))
		return copy, err
	}
	request.State = "starting"
	err := s.saveLocked()
	copy := *request
	s.mu.Unlock()
	s.audit(actor, "approved", id, describeServerRequest(&copy))
	s.notifyRequest(id)
	s.notifyThread(id, fmt.Sprintf("Approved by %s. Starting it on %s: this usually takes 1–3 minutes, "+
		"and the main message turns 🟢 when it's ready.", actor, copy.Provider))
	go s.start(copy)
	return copy, err
}

// progressWriter keeps the last line a driver printed, for clients to show.
type progressWriter struct {
	server *orgServer
	id     string
}

func (p progressWriter) Write(data []byte) (int, error) {
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		p.server.mu.Lock()
		changed := false
		if request, ok := p.server.state.Requests[p.id]; ok && request.Progress != last {
			request.Progress, changed = last, true
		}
		p.server.mu.Unlock()
		if changed {
			p.server.notifyRequest(p.id)
		}
	}
	return len(data), nil
}

// start creates an approved instance and records its lease.
func (s *orgServer) start(request serverRequest) {
	fail := func(err error) {
		s.mu.Lock()
		if current, ok := s.state.Requests[request.ID]; ok {
			current.State, current.Error = "failed", err.Error()
		}
		s.saveLocked()
		s.mu.Unlock()
		s.audit("server", "failed to start", request.ID, err.Error())
		s.notifyRequest(request.ID)
	}
	provider, err := s.provider(request.Provider)
	if err != nil {
		fail(err)
		return
	}
	hardware, err := resolveHardware(provider, request.Hardware)
	if err != nil {
		fail(err)
		return
	}
	lifetime := time.Duration(request.MaxSeconds) * time.Second
	progress := progressWriter{server: s, id: request.ID}
	started := computeNow()
	create := func(hardware computeHardware) error {
		started = computeNow()
		return provider.create(upRequest{
			name: request.Name, hardware: hardware, max: lifetime, image: request.Image,
			publicKey: request.PublicKey, brokered: true,
		}, progress, progress)
	}
	err = create(hardware)
	// Sold out: the approval covers free hardware with at least as much
	// memory, up to the price bound.
	var soldOut noCapacityError
	if err != nil && errors.As(err, &soldOut) && s.fallback.enabled() {
		if fallback, ok := provider.(fallbackProvider); ok {
			ceiling := s.fallback.ceiling(hourlyRate(hardware.rate))
			alternatives, listErr := fallback.alternatives(hardware.name, ceiling)
			if listErr == nil && len(alternatives) == 0 {
				err = fmt.Errorf("%s is sold out, and nothing free with as much memory costs at most $%.2f/h",
					hardware.name, ceiling)
				// Say what is free at any price, so the next request can ask for it.
				if free, _ := fallback.alternatives(hardware.name, 1e6); len(free) > 0 {
					var names []string
					for i, option := range free {
						if i == 3 {
							break
						}
						names = append(names, fmt.Sprintf("%s (%s)", option.name, option.rate))
					}
					err = fmt.Errorf("%w. Free now with as much memory: %s", err, strings.Join(names, ", "))
				}
			}
			for i, alternative := range alternatives {
				if i == 3 {
					break
				}
				fmt.Fprintf(progress, "%s is sold out; starting %s (%s) instead\n", hardware.name, alternative.name, alternative.rate)
				s.audit("server", "replaced sold-out hardware", request.ID, fmt.Sprintf("%s (%s) with %s (%s), within $%.2f/h",
					hardware.name, hardware.rate, alternative.name, alternative.rate, ceiling))
				s.notifyThread(request.ID, fmt.Sprintf("%s was sold out; starting %s (%s) instead, within the approval's "+
					"bound of $%.2f/h.", hardware.name, alternative.name, alternative.rate, ceiling))
				if err = create(alternative); err == nil {
					s.mu.Lock()
					if current, ok := s.state.Requests[request.ID]; ok {
						current.Approved = fmt.Sprintf("%s (%s)", request.Hardware, request.Rate)
						current.Hardware, current.Rate = alternative.name, alternative.rate
					}
					s.mu.Unlock()
					request.Hardware, request.Rate = alternative.name, alternative.rate
					break
				}
				if !errors.As(err, &soldOut) {
					break
				}
			}
		}
	}
	if err != nil {
		s.cleanUpFailedStart(provider, request, started)
		fail(err)
		return
	}
	s.mu.Lock()
	s.state.Leases[request.Name] = &serverLease{
		Name: request.Name, Provider: request.Provider, Hardware: request.Hardware, Rate: request.Rate,
		User: request.User, Device: request.Device, Request: request.ID,
		Started: started, Deadline: started.Add(lifetime), State: "running",
	}
	if current, ok := s.state.Requests[request.ID]; ok {
		current.State, current.Progress, current.Started = "running", "", started
	}
	s.saveLocked()
	s.mu.Unlock()
	s.notifyRequest(request.ID)
	s.notifyThread(request.ID, fmt.Sprintf("Started on %s (%s). It stops at %s.", request.Hardware, request.Rate,
		started.Add(lifetime).Local().Format("15:04")))
	s.audit("server", "started", request.Name, fmt.Sprintf("%s on %s for %s, stops at %s", request.ID, request.Hardware,
		request.User, started.Add(lifetime).Local().Format("15:04")))
}

// stopLease terminates an instance and ends its lease.
func (s *orgServer) stopLease(lease serverLease, actor string) error {
	provider, err := s.provider(lease.Provider)
	if err != nil {
		return err
	}
	if err := provider.stop(lease.Name, io.Discard, io.Discard); err != nil {
		return fmt.Errorf("stop %s: %w", lease.Name, err)
	}
	s.endLease(lease.Name, actor)
	ran := formatDuration(computeNow().Sub(lease.Started))
	s.audit(actor, "stopped", lease.Name, fmt.Sprintf("ran %s, started by %s", ran, lease.User))
	if actor == "limit" {
		s.notifyThread(lease.Request, fmt.Sprintf("Reached its time limit after %s and was stopped.", ran))
	} else {
		s.notifyThread(lease.Request, fmt.Sprintf("Stopped by %s after %s.", actor, ran))
	}
	return nil
}

func (s *orgServer) endLease(name, stoppedBy string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lease, ok := s.state.Leases[name]
	if !ok {
		return
	}
	delete(s.state.Leases, name)
	if request, ok := s.state.Requests[lease.Request]; ok {
		request.State, request.StoppedBy, request.Ended = "stopped", stoppedBy, computeNow()
		if request.Started.IsZero() {
			request.Started = lease.Started
		}
	}
	s.saveLocked()
	s.notifyRequest(lease.Request)
}

// reconcile expires old requests, stops instances past their limit, ends
// leases whose instance is gone, and reports instances with no lease.
// leaseStillDue says a lease is still past its deadline as the state has
// it now: the copy reconcile took is from before the providers were
// listed, and an approver may have extended it since.
func (s *orgServer) leaseStillDue(name string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.state.Leases[name]
	return ok && !now.Before(current.Deadline)
}

// pruneRequestsLocked forgets requests that ended more than
// serverRequestKept ago. Nothing deleted them before, so state.json, which
// is written whole on every change, only grew. It keeps a request that
// waits or starts, one a lease or a served model names, and every one
// that started a machine: the spend of past months is counted from those.
// The audit log has each request's decision either way.
func (s *orgServer) pruneRequestsLocked(now time.Time) {
	named := map[string]bool{}
	for _, lease := range s.state.Leases {
		named[lease.Request] = true
	}
	for _, served := range s.state.Served {
		named[served.Request] = true
	}
	pruned := 0
	for id, request := range s.state.Requests {
		if request.State == "pending" || request.State == "starting" || named[id] || !request.Started.IsZero() {
			continue
		}
		last := request.Created
		for _, at := range []time.Time{request.DecidedAt, request.Ended} {
			if at.After(last) {
				last = at
			}
		}
		if now.Sub(last) > serverRequestKept {
			delete(s.state.Requests, id)
			pruned++
		}
	}
	if pruned > 0 {
		s.audit("server", "pruned", fmt.Sprint(pruned), "requests that ended more than "+formatDuration(serverRequestKept)+" ago")
	}
}

func (s *orgServer) reconcile() {
	now := computeNow()
	s.mu.Lock()
	for _, request := range s.state.Requests {
		if request.State == "pending" && now.Sub(request.Created) > serverRequestExpiry {
			request.State = "expired"
			s.audit("server", "expired", request.ID, "no decision within "+formatDuration(serverRequestExpiry))
			s.notifyRequest(request.ID)
		}
	}
	s.pruneRequestsLocked(now)
	starting := map[string]bool{}
	for _, request := range s.state.Requests {
		if request.State == "starting" {
			starting[request.Name] = true
		}
	}
	leases := make([]serverLease, 0, len(s.state.Leases))
	for _, lease := range s.state.Leases {
		leases = append(leases, *lease)
	}
	s.saveLocked()
	s.mu.Unlock()

	for name, provider := range s.providerSnapshot() {
		if forget, ok := provider.(interface{ forgetHardware() }); ok {
			forget.forgetHardware()
		}
		instances, err := provider.list()
		if err != nil {
			s.audit("server", "could not list", name, err.Error())
			continue
		}
		running := map[string]bool{}
		for _, instance := range instances {
			running[instance.name] = true
		}
		leased := map[string]bool{}
		for _, lease := range leases {
			if lease.Provider != name {
				continue
			}
			leased[lease.Name] = true
			switch {
			case lease.State == "cleanup":
				// What a failed start left: stop it until it's gone.
				if !running[lease.Name] {
					s.endLease(lease.Name, "gone")
					s.audit("server", "cleaned up", lease.Name, lease.Request+" failed to start; it's gone from the provider")
				} else if provider, err := s.provider(lease.Provider); err == nil {
					if err := provider.stop(lease.Name, io.Discard, io.Discard); err == nil {
						s.endLease(lease.Name, "cleanup")
						s.audit("server", "cleaned up", lease.Name, lease.Request+" failed to start; what the provider had made is deleted")
					}
				}
			case !running[lease.Name] && now.Sub(lease.Started) > time.Minute:
				s.endLease(lease.Name, "gone")
				s.audit("server", "lease ended", lease.Name, "the instance is no longer running")
			case !now.Before(lease.Deadline) && s.leaseStillDue(lease.Name, now):
				if err := s.stopLease(lease, "limit"); err != nil {
					s.audit("server", "could not stop", lease.Name, err.Error())
					s.notifyThread(lease.Request, "Could not stop it at its limit: "+err.Error())
				}
			case !lease.Warned && now.Sub(lease.Started) >= time.Duration(slackWarnAt*float64(lease.Deadline.Sub(lease.Started))):
				s.mu.Lock()
				if current, ok := s.state.Leases[lease.Name]; ok {
					current.Warned = true
					s.saveLocked()
				}
				s.mu.Unlock()
				s.notifyThread(lease.Request, fmt.Sprintf("%s has used %d%% of its time; it stops at %s.",
					lease.Name, int(slackWarnAt*100), lease.Deadline.Local().Format("15:04")))
			}
		}
		listed := map[string]bool{}
		for _, instance := range instances {
			key := name + "/" + instance.name
			listed[key] = true
			// A machine that failed to start never ran, and costs nothing.
			if leased[instance.name] || starting[instance.name] || instance.state == "error" {
				continue
			}
			s.mu.Lock()
			if s.state.Unleased == nil {
				s.state.Unleased = map[string]time.Time{}
			}
			_, said := s.state.Unleased[key]
			if !said {
				s.state.Unleased[key] = now
				s.saveLocked()
			}
			whose := s.requestNamedLocked(name, instance.name)
			s.mu.Unlock()
			if said {
				continue
			}
			where := "running on the server's account"
			if state := strings.ToLower(instance.state); state != "" && state != "running" && state != "active" {
				where = "on the server's account (" + state + ")"
			}
			s.audit("server", "unleased instance", key, where+" without a request"+whose)
			s.notifyChannel(fmt.Sprintf("⚠️ `%s` is %s without a request%s. Stop it on the provider's website if nobody expects it.",
				instance.name, strings.Replace(where, "the server's account", "the server's "+name+" account", 1), whose))
		}
		// One that's gone may be said again if it comes back.
		s.mu.Lock()
		for key := range s.state.Unleased {
			if strings.HasPrefix(key, name+"/") && !listed[key] {
				delete(s.state.Unleased, key)
				s.saveLocked()
			}
		}
		s.mu.Unlock()
	}
	s.checkBudgets(now)
	s.maybeReport(now)
}

// cleanUpFailedStart stops what a failed start left on the provider's
// account: the provider may have made the machine before the start failed,
// as when it ends in an error or isn't reachable in time. When the stop
// fails too, a cleanup lease keeps it tracked, and reconcile tries again
// until it's gone.
func (s *orgServer) cleanUpFailedStart(provider computeProvider, request serverRequest, started time.Time) {
	instances, err := provider.list()
	if err != nil {
		return
	}
	found := false
	for _, instance := range instances {
		found = found || instance.name == request.Name
	}
	if !found {
		return
	}
	if err := provider.stop(request.Name, io.Discard, io.Discard); err == nil {
		s.audit("server", "cleaned up", request.Name, request.ID+" failed to start; what the provider had made is deleted")
		return
	} else {
		s.audit("server", "could not clean up", request.Name, err.Error()+"; trying again every half minute")
	}
	s.mu.Lock()
	s.state.Leases[request.Name] = &serverLease{Name: request.Name, Provider: request.Provider, Hardware: request.Hardware,
		Rate: request.Rate, User: request.User, Device: request.Device, Request: request.ID,
		Started: started, Deadline: computeNow(), State: "cleanup"}
	s.saveLocked()
	s.mu.Unlock()
}

// requestNamedLocked says which request last named an instance, so an
// unleased one can be traced: ", named by r-1eec1d of sam (failed to
// start)", or "".
func (s *orgServer) requestNamedLocked(provider, name string) string {
	var found *serverRequest
	for _, request := range s.state.Requests {
		if request.Name == name && (request.Provider == provider || found == nil) {
			if found == nil || request.Created.After(found.Created) || request.Provider == provider && found.Provider != provider {
				found = request
			}
		}
	}
	if found == nil {
		return ""
	}
	return fmt.Sprintf(", named by %s of %s (%s)", found.ID, found.User, found.State)
}
