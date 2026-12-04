package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// org server brokers compute for connected devices: it holds the provider
// keys, makes every provider call itself, and starts nothing without an
// approval. See docs/specs/approved/hi_server.md.

const (
	// A replacement for sold-out hardware may cost up to this many times the
	// approved price, or the approved price plus this many dollars an hour,
	// whichever is higher, unless config.json says otherwise. Cheap hardware
	// gets a lot of room; expensive hardware stays near 2x.
	serverFallbackFactor = 2.0
	serverFallbackExtra  = 1.0
	serverDefaultPort    = 7373
	serverClockSkew      = 5 * time.Minute
	serverRequestExpiry  = 30 * time.Minute
	// serverRequestKept is how long an ended request that started no
	// machine stays in the server's state.
	serverRequestKept = 90 * 24 * time.Hour
	serverMaxBody     = 1 << 20
)

var (
	serverReconcileEvery = 30 * time.Second
	// serverProviderFactories are the providers a server can manage. Colab is
	// never managed: it runs under each user's own Google sign-in.
	serverProviderFactories = map[string]func() computeProvider{
		"runpod":    func() computeProvider { return newRunpodProvider() },
		"shadeform": func() computeProvider { return newShadeformProvider() },
	}
	// serverKeyEnv is where each managed driver reads its key.
	serverKeyEnv = map[string]string{"runpod": "RUNPOD_API_KEY", "shadeform": "SHADEFORM_API_KEY"}
	// serverKeyCheck validates a key before the server stores it.
	serverKeyCheck = map[string]func(key string) error{
		"runpod":    func(key string) error { return runpodRequest(key, http.MethodGet, "/catalog/cpus", nil, nil) },
		"shadeform": func(key string) error { return shadeformRequest(key, http.MethodGet, "/sshkeys", nil, nil) },
	}
)

// ---------------------------------------------------------------------------
// state

type serverState struct {
	Users    map[string]*serverUser    `json:"users"`
	Devices  map[string]*serverDevice  `json:"devices"`
	Requests map[string]*serverRequest `json:"requests"`
	Leases   map[string]*serverLease   `json:"leases"`
	// Alerts records budget alerts already sent, per month.
	Alerts map[string]bool `json:"alerts,omitempty"`
	// TemplateSources are the repositories of templates and skills served
	// to devices (org_templates.go).
	TemplateSources map[string]*templateSource `json:"template_sources,omitempty"`
	// Reported records the last period each Slack report covered.
	Reported map[string]string `json:"reported,omitempty"`
	// Runs are the cloud runs given run tokens, kept until their tokens
	// expire, so one can be revoked (org_expose.go).
	Runs map[string]*serverRun `json:"runs,omitempty"`
	// DataTokens says whose token reads each data organization, and with
	// what access, as of the last add or test (org_data.go).
	DataTokens map[string]*dataTokenOwner `json:"data_tokens,omitempty"`
	// Served are models on the team's machines named to the org, which
	// devices reach through hi server ai (org_serve.go).
	Served map[string]*serverServed `json:"served,omitempty"`
	// Unleased are the instances on the organization's accounts that no
	// request started, as provider/name, each said once, across restarts.
	Unleased map[string]time.Time `json:"unleased,omitempty"`
}

type serverUser struct {
	Name  string    `json:"name"`
	Group string    `json:"group"`
	Added time.Time `json:"added"`
	// Kind is "agent" for an agent that runs on its own; Owner is the
	// person responsible for it.
	Kind  string `json:"kind,omitempty"`
	Owner string `json:"owner,omitempty"`
}

type serverDevice struct {
	Fingerprint string    `json:"fingerprint"`
	PublicKey   string    `json:"public_key"`
	User        string    `json:"user"`
	Hostname    string    `json:"hostname"`
	Added       time.Time `json:"added"`
	LastSeen    time.Time `json:"last_seen"`
	// Version is the hi version the device last connected with.
	Version string `json:"version,omitempty"`
}

// serverRequest is an enrollment ("enroll") or a compute start ("compute").
// Compute requests move pending → starting → running → stopped, or end as
// denied, expired, or failed.
type serverRequest struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	State    string    `json:"state"`
	User     string    `json:"user"`
	Device   string    `json:"device"`
	Hostname string    `json:"hostname,omitempty"`
	Created  time.Time `json:"created"`
	Provider string    `json:"provider,omitempty"`
	Hardware string    `json:"hardware,omitempty"`
	Rate     string    `json:"rate,omitempty"`
	// Approved is the hardware as approved, when a sold-out start used a
	// replacement within the approval's bounds.
	Approved   string `json:"approved,omitempty"`
	Name       string `json:"name,omitempty"`
	MaxSeconds int64  `json:"max_seconds,omitempty"`
	Image      string `json:"image,omitempty"`
	// Model and Endpoint are a served model's, for a "serve" request.
	Model      string    `json:"model,omitempty"`
	Endpoint   string    `json:"endpoint,omitempty"`
	PublicKey  string    `json:"public_key,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	DecidedBy  string    `json:"decided_by,omitempty"`
	DecidedAt  time.Time `json:"decided_at,omitzero"`
	DenyReason string    `json:"deny_reason,omitempty"`
	Group      string    `json:"group,omitempty"`
	Progress   string    `json:"progress,omitempty"`
	Error      string    `json:"error,omitempty"`
	StoppedBy  string    `json:"stopped_by,omitempty"`
	Started    time.Time `json:"started,omitzero"`
	Ended      time.Time `json:"ended,omitzero"`
	// SlackTS is the request's message in the approvals channel.
	SlackTS string `json:"slack_ts,omitempty"`
	// Agent names the coding agent that sent it for the user, if any.
	Agent string `json:"agent,omitempty"`
	// Budget is the user's and group's spend this month when it was sent.
	Budget     string `json:"budget,omitempty"`
	OverBudget bool   `json:"over_budget,omitempty"`
	// PolicyGroup is the user's group when it was sent, and Waits why
	// the policy didn't approve it by itself.
	PolicyGroup string `json:"policy_group,omitempty"`
	Waits       string `json:"waits,omitempty"`
	// Owner is the person responsible for an agent that enrolls itself.
	// A request of kind "extend" asks for MaxSeconds more on the running
	// instance Name.
	Owner string `json:"owner,omitempty"`
}

// serverLease is a running instance the server started, and the limits it
// enforces on it.
type serverLease struct {
	Name     string    `json:"name"`
	Provider string    `json:"provider"`
	Hardware string    `json:"hardware"`
	Rate     string    `json:"rate"`
	User     string    `json:"user"`
	Device   string    `json:"device"`
	Request  string    `json:"request"`
	Started  time.Time `json:"started"`
	Deadline time.Time `json:"deadline"`
	State    string    `json:"state,omitempty"`
	// Warned is set once the thread has been told the limit is near.
	Warned bool `json:"warned,omitempty"`
}

type orgServer struct {
	dir       string
	mu        sync.Mutex
	state     serverState
	keys      map[string]string
	providers map[string]computeProvider
	// nonces are the requests seen in the last minutes, by device and
	// nonce, so none is taken twice. strangers counts the ones from keys
	// the server doesn't know, which are capped: anyone who reaches the
	// listener can sign with a key they just made.
	nonces      map[string]serverNonce
	strangers   int
	noncesSwept time.Time
	log         io.Writer
	// fallback bounds replacements for sold-out hardware.
	fallback priceBound
	// slack is the Slack bridge, or nil when Slack isn't set up.
	slack *slackBridge
	// runCtx is serve's: a Slack set up from the page runs under it.
	runCtx context.Context
	// net is the server's NetBird peers and addresses (org_peer.go), and
	// clients the client API they all serve.
	net     serverNet
	clients http.Handler
	// slackSetup serializes setting Slack up from the page.
	slackSetup sync.Mutex
	// vault is the vault's hold this server answers with; nil is the
	// machine's (vaultServing).
	vault *vaultHold
	// feed is recent activity for the live dashboard.
	feed liveFeed
	// serverKey signs what devices must trust, such as template bundles.
	serverKey ed25519.PrivateKey
	// templateMu serializes git work on the template mirrors.
	templateMu sync.Mutex
	// exposure is the instance listener's netbird expose, if any.
	exposure serverExposure
	// dataMu guards the hi data listings and data_usage.jsonl.
	dataMu    sync.Mutex
	dataLists map[string]*dataListing
}

// orgDirectory is the org server's state: --dir, then HI_ORG_DIR, then
// HI_SERVER_DIR (its name until hi 2.6.57), then ~/.local/state/hi/org, or
// the old ~/.local/state/hi/server until hi server run has moved it.
func orgDirectory(flagValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	if dir := firstNonEmpty(os.Getenv("HI_ORG_DIR"), os.Getenv("HI_SERVER_DIR")); dir != "" {
		return dir, nil
	}
	parent, err := orgStateParent()
	if err != nil {
		return "", err
	}
	return orgDirectoryIn(parent), nil
}

type serverConfig struct {
	Listen string `json:"listen"`
	// FallbackPriceFactor and FallbackPriceExtra bound replacements for
	// sold-out hardware: an approval covers free hardware with at least as
	// much memory costing up to factor times the approved price, or the
	// price plus extra dollars an hour, whichever is higher. A factor of 1
	// and an extra of 0 turn replacements off.
	FallbackPriceFactor float64  `json:"fallback_price_factor,omitempty"`
	FallbackPriceExtra  *float64 `json:"fallback_price_extra,omitempty"`
	// ExposeListen is the listener netbird expose publishes for cloud
	// machines (org_expose.go): the client address's host on port 7374
	// by default, or "off".
	ExposeListen string `json:"expose_listen,omitempty"`
	// Peer is the server's NetBird peer of its own (org_peer.go); OldPeer
	// the one from before a move, answering beside it until devices have
	// followed. With a peer, Listen is the machine's NetBird address from
	// before it, or "".
	Peer    *serverPeerConfig `json:"peer,omitempty"`
	OldPeer *serverPeerConfig `json:"old_peer,omitempty"`
	// LocalListen is where the machine's own hi reaches the server:
	// 127.0.0.1:7373 by default, or "off".
	LocalListen string `json:"local_listen,omitempty"`
}

// priceBound is how much a replacement for sold-out hardware may cost.
type priceBound struct {
	factor float64
	extra  float64
}

// ceiling is the highest hourly price a replacement for price may have.
func (b priceBound) ceiling(price float64) float64 {
	return max(price*b.factor, price+b.extra)
}

func (b priceBound) enabled() bool { return b.factor > 1 || b.extra > 0 }

// fallbackProvider can suggest replacements for sold-out hardware: free
// hardware of the same kind with at least as much memory, costing at most
// ceiling dollars an hour, cheapest first.
type fallbackProvider interface {
	alternatives(name string, ceiling float64) ([]computeHardware, error)
}

func openServer(dir string, log io.Writer) (*orgServer, error) {
	server := &orgServer{
		dir:       dir,
		keys:      map[string]string{},
		providers: map[string]computeProvider{},
		nonces:    map[string]serverNonce{},
		log:       log,

		fallback: priceBound{factor: serverFallbackFactor, extra: serverFallbackExtra},
	}
	data, err := os.ReadFile(filepath.Join(dir, "state.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(data, &server.state); err != nil {
			return nil, fmt.Errorf("read %s: %w", filepath.Join(dir, "state.json"), err)
		}
	}
	if server.state.Users == nil {
		server.state.Users = map[string]*serverUser{}
	}
	if server.state.Devices == nil {
		server.state.Devices = map[string]*serverDevice{}
	}
	if server.state.Requests == nil {
		server.state.Requests = map[string]*serverRequest{}
	}
	if server.state.Leases == nil {
		server.state.Leases = map[string]*serverLease{}
	}
	if server.state.TemplateSources == nil {
		server.state.TemplateSources = map[string]*templateSource{}
	}
	if server.serverKey, err = loadServerKey(dir); err != nil {
		return nil, err
	}
	if err := server.loadKeys(); err != nil {
		var locked vaultLockedError
		if !errors.As(err, &locked) {
			return nil, err
		}
		// Locked: the providers wait until it opens (vault_server.go).
		fmt.Fprintln(server.log, "hi server: the provider keys wait for the vault, locked")
	}
	server.feed.loadRecentAudit(dir)
	// A start interrupted by a restart can't be resumed. If the instance was
	// created, the reconciler reports it as unleased.
	for _, request := range server.state.Requests {
		if request.State == "starting" {
			request.State = "failed"
			request.Error = "the server restarted while starting it; check `hi server ls` and the audit log"
		}
	}
	return server, nil
}

// loadKeys reads the provider keys and enables each.
func (s *orgServer) loadKeys() error {
	data, err := readSecretFile(serverKeysSecret(s.dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	keys := map[string]string{}
	if err := json.Unmarshal(data, &keys); err != nil {
		return fmt.Errorf("read the provider keys: %w", err)
	}
	// One lock for the keys and the providers: this also runs when the
	// vault opens, while the server answers requests that read both.
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = keys
	for name, key := range keys {
		s.enableProvider(name, key)
	}
	return nil
}

// enableProvider puts the key where the driver reads it and registers the
// driver. The key never leaves this process except to the provider.
// The caller holds s.mu.
func (s *orgServer) enableProvider(name, key string) {
	factory, ok := serverProviderFactories[name]
	if !ok {
		return
	}
	if env := serverKeyEnv[name]; env != "" {
		os.Setenv(env, key)
	}
	s.providers[name] = factory()
}

func (s *orgServer) saveLocked() error {
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, "state.json")
	return writeFileAtomic(path, append(data, '\n'), 0o600)
}

func (s *orgServer) saveKeysLocked() error {
	data, err := json.MarshalIndent(s.keys, "", "  ")
	if err != nil {
		return err
	}
	return writeSecretFile(serverKeysSecret(s.dir), append(data, '\n'), 0o600)
}

type auditEntry struct {
	Time    time.Time `json:"time"`
	Actor   string    `json:"actor"`
	Action  string    `json:"action"`
	Subject string    `json:"subject"`
	Detail  string    `json:"detail,omitempty"`
}

// audit appends one line to the audit log. It never records keys.
func (s *orgServer) audit(actor, action, subject, detail string) {
	detail = strings.Join(strings.Fields(strings.ReplaceAll(detail, "\n", " · ")), " ")
	entry := auditEntry{Time: computeNow().UTC(), Actor: actor, Action: action, Subject: subject, Detail: detail}
	s.feed.add(auditEvent(entry))
	data, _ := json.Marshal(entry)
	file, err := os.OpenFile(filepath.Join(s.dir, "audit.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		file.Write(append(data, '\n'))
		file.Close()
	}
	if s.log != nil {
		line := fmt.Sprintf("%s %s %s", actor, action, subject)
		if detail != "" {
			line += ": " + detail
		}
		fmt.Fprintln(s.log, line)
	}
}

// keepRequestLocked adds a new request to the state. Its ID is short, for
// people to type, so two can come out the same: one that is taken is
// made again, never written over the request that has it.
func (s *orgServer) keepRequestLocked(request *serverRequest) {
	prefix, _, _ := strings.Cut(request.ID, "-")
	for {
		if _, taken := s.state.Requests[request.ID]; !taken {
			break
		}
		request.ID = newServerID(prefix)
	}
	s.state.Requests[request.ID] = request
}

func newServerID(prefix string) string {
	suffix := make([]byte, 3)
	rand.Read(suffix)
	return prefix + "-" + hex.EncodeToString(suffix)
}

// ---------------------------------------------------------------------------
// request signing

// Every client request is signed with the device's ed25519 key over the
// method, path, time, a nonce, and the body's hash, so it can't be forged or
// replayed. NetBird's encryption is a second layer, not the only one.

const (
	headerKey       = "Hi-Key"
	headerTime      = "Hi-Time"
	headerNonce     = "Hi-Nonce"
	headerSignature = "Hi-Signature"
)

func signingPayload(method, path, timestamp, nonce string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte(strings.Join([]string{method, path, timestamp, nonce, hex.EncodeToString(sum[:])}, "\n"))
}

func keyFingerprint(public ed25519.PublicKey) string {
	sum := sha256.Sum256(public)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

func signRequest(request *http.Request, key ed25519.PrivateKey, body []byte) {
	timestamp := strconv.FormatInt(computeNow().Unix(), 10)
	nonceBytes := make([]byte, 16)
	rand.Read(nonceBytes)
	nonce := hex.EncodeToString(nonceBytes)
	signature := ed25519.Sign(key, signingPayload(request.Method, request.URL.RequestURI(), timestamp, nonce, body))
	request.Header.Set(headerKey, base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)))
	request.Header.Set(headerTime, timestamp)
	request.Header.Set(headerNonce, nonce)
	request.Header.Set(headerSignature, base64.StdEncoding.EncodeToString(signature))
}

// verifyRequest checks the signature and returns the key and its body.
func (s *orgServer) verifyRequest(request *http.Request, limit int64) (ed25519.PublicKey, []byte, error) {
	body, err := io.ReadAll(io.LimitReader(request.Body, limit+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(body)) > limit {
		// Said as it is: cut to the limit, it read as a bad signature.
		return nil, nil, fmt.Errorf("the request is larger than the server takes (%d KB)", limit>>10)
	}
	public, err := base64.StdEncoding.DecodeString(request.Header.Get(headerKey))
	if err != nil || len(public) != ed25519.PublicKeySize {
		return nil, nil, errors.New("missing or malformed device key")
	}
	signature, err := base64.StdEncoding.DecodeString(request.Header.Get(headerSignature))
	if err != nil {
		return nil, nil, errors.New("malformed signature")
	}
	timestamp, nonce := request.Header.Get(headerTime), request.Header.Get(headerNonce)
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || nonce == "" || len(nonce) > 64 {
		return nil, nil, errors.New("missing time or nonce")
	}
	now := computeNow()
	if skew := now.Sub(time.Unix(seconds, 0)); skew > serverClockSkew || skew < -serverClockSkew {
		return nil, nil, errors.New("the request time is too far from the server's clock; check this machine's time")
	}
	if !ed25519.Verify(public, signingPayload(request.Method, request.URL.RequestURI(), timestamp, nonce, body), signature) {
		return nil, nil, errors.New("bad signature")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.noncesSwept) > time.Minute || now.Before(s.noncesSwept) {
		for seen, kept := range s.nonces {
			if now.After(kept.expires) {
				delete(s.nonces, seen)
				if kept.stranger {
					s.strangers--
				}
			}
		}
		s.noncesSwept = now
	}
	// By device: two devices may pick the same nonce.
	fingerprint := keyFingerprint(public)
	key := fingerprint + " " + nonce
	if kept, used := s.nonces[key]; used && !now.After(kept.expires) {
		return nil, nil, errors.New("replayed request")
	}
	_, known := s.state.Devices[fingerprint]
	if !known {
		if s.strangers >= serverMaxStrangerNonces {
			return nil, nil, errors.New("the server has too many requests from machines it doesn't know; try again in a few minutes")
		}
		s.strangers++
	}
	s.nonces[key] = serverNonce{expires: now.Add(2 * serverClockSkew), stranger: !known}
	return ed25519.PublicKey(public), body, nil
}

type serverNonce struct {
	expires  time.Time
	stranger bool
}

// ---------------------------------------------------------------------------
// client API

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

// ---------------------------------------------------------------------------
// decisions, starts, and stops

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

// ---------------------------------------------------------------------------
// admin API, over a Unix socket that only the server's user can open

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

// ---------------------------------------------------------------------------
// running

// serve listens for clients and admins until the context ends.
func (s *orgServer) serve(ctx context.Context, listen string) error {
	s.clients = s.clientHandler()
	var addresses []string
	// The machine's NetBird address: the server's own before it had a
	// peer, and since then its old one, until hi server net forget-old.
	if listen != "" {
		listener, err := net.Listen("tcp", listen)
		if err != nil {
			if peer, _ := s.net.current(); peer == nil {
				return fmt.Errorf("listen on %s: %w", listen, err)
			}
			fmt.Fprintf(s.log, "hi server: not on its old address %s: %v\n", listen, err)
		} else {
			s.openClient("listen", listener, s.clients)
			addresses = append(addresses, listen)
		}
	}
	// The machine's own hi and apps, whatever network the peer is on.
	if local := s.net.local; local != "" {
		if listener, err := net.Listen("tcp", local); err != nil {
			fmt.Fprintf(s.log, "hi server: not on %s for this machine's hi: %v\n", local, err)
		} else {
			s.openClient("local", listener, s.clients)
			addresses = append(addresses, local)
		}
	}
	s.listenPeers(s.clients)
	if peer, _ := s.net.current(); peer != nil {
		addresses = append(addresses, "its NetBird peer "+peer.Name)
	}
	socket := filepath.Join(s.dir, "admin.sock")
	os.Remove(socket)
	adminListener, err := net.Listen("unix", socket)
	if err != nil {
		s.shutdownClients(context.Background())
		return fmt.Errorf("open the admin socket: %w", err)
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		s.shutdownClients(context.Background())
		adminListener.Close()
		return err
	}
	s.runCtx = ctx
	admin := &http.Server{Handler: s.adminHandler(), ReadHeaderTimeout: 10 * time.Second}
	go admin.Serve(adminListener)
	s.openInstance()
	listen = strings.Join(addresses, ", ")
	if listen == "" {
		listen = "its admin socket only"
	}
	fmt.Fprintf(s.log, "hi server %s listening on %s\n", version, listen)
	if err := s.startSlack(ctx); err != nil {
		var locked vaultLockedError
		if errors.As(err, &locked) && vaultServing != nil {
			// Its tokens are in the vault: Slack starts once it opens.
			vaultServing.whenOpen(func() {
				if err := s.loadKeys(); err != nil {
					fmt.Fprintf(s.log, "hi server: the provider keys: %v\n", err)
				}
				if err := s.startSlack(ctx); err != nil {
					fmt.Fprintf(s.log, "slack: %v\n", err)
				}
				fmt.Fprintln(s.log, "hi server: the vault is open; the provider keys and Slack run")
			})
		} else {
			fmt.Fprintf(s.log, "slack: %v\n", err)
		}
	}

	ticker := time.NewTicker(serverReconcileEvery)
	defer ticker.Stop()
	templates := time.NewTicker(templateSyncEvery)
	defer templates.Stop()
	// Each team store's path an app takes, read when its version moved.
	sources := time.NewTicker(vaultSourcesEvery)
	defer sources.Stop()
	// A shared OpenRouter key spending outside hi's apps (model_calls.go).
	shared := time.NewTicker(15 * time.Minute)
	defer shared.Stop()
	var polling sync.Mutex
	s.reconcile()
	s.keepNet()
	s.syncTemplatesInBackground()
	for {
		select {
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			s.shutdownClients(shutdown)
			admin.Shutdown(shutdown)
			s.stopExposure()
			s.closeInstance(shutdown)
			os.Remove(socket)
			return nil
		case <-ticker.C:
			s.reconcile()
			s.reapExposure()
			s.remindRecovery()
			s.keepNet()
		case <-templates.C:
			s.syncTemplatesInBackground()
		case <-shared.C:
			go s.tellSharedKeys()
			go s.tellFirecrawl()
		case <-sources.C:
			if polling.TryLock() {
				go func() {
					defer polling.Unlock()
					vaultPollSources()
				}()
			}
		}
	}
}

// netbirdAddress finds this machine's NetBird address, so the server
// listens inside the VPN only.
func netbirdAddress() (string, error) {
	iface, err := net.InterfaceByName("wt0")
	if err != nil {
		return "", errors.New("no NetBird interface (wt0) found; enroll with `hi net` or pass --listen")
	}
	addresses, err := iface.Addrs()
	if err != nil {
		return "", err
	}
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.To4() != nil {
			return network.IP.String(), nil
		}
	}
	return "", errors.New("the NetBird interface has no IPv4 address; pass --listen")
}

// ---------------------------------------------------------------------------
// commands

func runOrgServer(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printOrgUsage(stdout)
		return 0
	}
	command, rest := args[0], args[1:]
	switch command {
	case "help", "-h", "--help":
		printOrgUsage(stdout)
		return 0
	case "init":
		return exitCode(orgInitCommand(rest, stdin, stdout, stderr), stderr)
	case "run":
		return exitCode(orgRunCommand(rest, stdout, stderr), stderr)
	case "provider":
		return exitCode(orgProviderCommand(rest, stdin, stdout, stderr), stderr)
	case "user":
		return exitCode(orgUserCommand(rest, stdout, stderr), stderr)
	case "requests":
		return exitCode(orgRequestsCommand(rest, stdout, stderr), stderr)
	case "approve", "deny":
		return exitCode(orgDecideCommand(command, rest, stdout, stderr), stderr)
	case "ls":
		return exitCode(orgListCommand(rest, stdout, stderr), stderr)
	case "stop":
		return exitCode(orgStopCommand(rest, stdout, stderr), stderr)
	case "audit":
		return exitCode(orgAuditCommand(rest, stdout, stderr), stderr)
	case "slack":
		return exitCode(orgSlackCommand(rest, stdin, stdout, stderr), stderr)
	case "netbird":
		return exitCode(orgNetBirdCommand(rest, stdin, stdout), stderr)
	case "approvers":
		return exitCode(orgApproversCommand(rest, stdout, stderr), stderr)
	case "owner":
		return exitCode(orgOwnerCommand(rest, stdout, stderr), stderr)
	case "admins":
		return exitCode(orgAdminsCommand(rest, stdout, stderr), stderr)
	case "policy":
		return exitCode(orgPolicyCommand(rest, stdin, stdout, stderr), stderr)
	case "spend":
		return exitCode(orgSpendCommand(rest, stdout, stderr), stderr)
	case "ai":
		return exitCode(orgAICommand(rest, stdin, stdout, stderr), stderr)
	case "live", "viewer", "wall":
		fmt.Fprintf(stderr, "hi: hi server %s is gone: the admin page shows what runs and what waits (Running and Requests), and a wall screen opens a wall link from it, in a browser. On this machine: hi server init.\n", command)
		return 1
	case "templates":
		return exitCode(orgTemplatesCommand(rest, stdin, stdout, stderr), stderr)
	case "data":
		return exitCode(orgDataCommand(rest, stdin, stdout, stderr), stderr)
	case "expose":
		return exitCode(orgExposeCommand(rest, stdout, stderr), stderr)
	case "net":
		return exitCode(orgNetCommand(rest, stdin, stdout, stderr), stderr)
	case "watch":
		fmt.Fprintln(stderr, "hi: hi server watch is gone: apps watch themselves on their own machine (hi app watch), and this machine's heartbeat is hi heartbeat <url>.")
		return 1
	default:
		if serveOwns(command) {
			fmt.Fprintf(stderr, "hi: hi server is the server your machines and people join; did you mean hi serve %s?\n", command)
			return 2
		}
		fmt.Fprintf(stderr, "hi: unknown server command %q\n\n", command)
		printOrgUsage(stderr)
		return 2
	}
}

func orgFlags(name string, stderr io.Writer) (*flagSet, *string) {
	flags := newComputeFlags("server "+name, stderr)
	dir := flags.String("dir", "", "state directory")
	return &flagSet{flags}, dir
}

func orgInitCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("init", stderr)
	listen := flags.String("listen", "", "address to listen on")
	ownerSlack := flags.String("owner", "", "the server owner's Slack member ID")
	ownerEmail := flags.String("email", "", "the server owner's email")
	ownerName := flags.String("owner-name", "", "the owner's hi user name (default: from their email)")
	noStart := flags.Bool("no-start", false, "don't install and start the server's user service")
	pageLocal := flags.Bool("local", false, "the admin page on this machine only, 127.0.0.1:1984")
	pageNetbird := flags.String("netbird", "", "the admin page's own NetBird peer: its setup key, in a file")
	peerKeyFile := flags.String("setup-key-file", "", "the server's own NetBird peer: its setup key, in a file")
	peerManagement := flags.String("management-url", "", "the peer's network's management server, when it isn't NetBird's own")
	peerName := flags.String("peer-name", "", "the peer's name on the network (default <machine>-server)")
	if _, err := flags.parse(args); err != nil {
		return err
	}
	dir, err := orgDirectory(*dirFlag)
	if err != nil {
		return err
	}
	// The server's NetBird peer of its own (org_peer.go), with a setup
	// key; or the machine's NetBird address, as before it had one.
	previous, previousErr := loadServerConfig(dir)
	hasPeer := previousErr == nil && previous.Peer != nil
	var peerKey []byte
	if !hasPeer && *listen == "" {
		if peerKey, err = orgInitPeerKey(*peerKeyFile, stdin, stdout); err != nil {
			return err
		}
		defer clear(peerKey)
	}
	switch {
	case peerKey != nil:
		if _, err := serverPeerEngine(); err != nil {
			return err
		}
	case hasPeer && *listen == "":
		*listen = previous.Listen
	case *listen == "":
		address, err := netbirdAddress()
		if err != nil {
			return fmt.Errorf("%v; or give the server a NetBird peer of its own: hi server init --setup-key-file <file>", err)
		}
		*listen = net.JoinHostPort(address, strconv.Itoa(serverDefaultPort))
	}
	if *listen != "" {
		if _, _, err := net.SplitHostPort(*listen); err != nil {
			return usageError{fmt.Sprintf("--listen %q is not host:port", *listen)}
		}
	}
	// A machine joined to another org stays there until it leaves: its
	// apps would ask that one for compute while the page showed this one.
	// An org in a folder of its own (--dir) isn't the machine's. The
	// machine's own hi reaches a server with a peer on 127.0.0.1.
	ownURL := "http://" + serverLocalListen
	if peerKey == nil && !hasPeer {
		ownURL, _ = normalizeServerURL(*listen)
	}
	ownURLs := map[string]bool{ownURL: true, "http://" + serverLocalListen: true}
	for _, address := range []string{*listen, previous.Listen} {
		if address != "" {
			if url, err := normalizeServerURL(address); err == nil {
				ownURLs[url] = true
			}
		}
	}
	var apps []string
	if *dirFlag == "" {
		if existing, err := loadServerConnection(); err != nil {
			return err
		} else if existing != nil && !ownURLs[existing.URL] {
			return fmt.Errorf("this machine is joined through the server at %s, and its apps get their compute there; to run a server of its own, leave that one first: hi server leave", existing.URL)
		}
		apps = orgMachineApps()
	}
	// Every org has an owner: asked at a terminal, or given as flags.
	owner := orgPeopleInput{As: currentUserName(), Action: "owner", Slack: *ownerSlack, Email: *ownerEmail, Name: *ownerName}
	hasOwner := loadOrgPeople(dir).Owner != nil
	if !hasOwner {
		if owner.Slack == "" && interactive(stdin, stdout) {
			fmt.Fprintln(stdout, "Every server has an owner: the first approver, and the first admin of its admin page.")
			owner.Slack = adminAsk(stdin, stdout, "The owner's Slack member ID (in Slack: their profile, ⋮, Copy member ID)", "")
			if owner.Email == "" {
				owner.Email = adminAsk(stdin, stdout, "The owner's email", "")
			}
		}
		if owner.Slack == "" || owner.Email == "" {
			return usageError{"a server has an owner: hi server init --owner <Slack member ID> --email <address>"}
		}
		if _, err := orgCheckPerson(owner, true); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if previousErr == nil {
		// Run again: the address changes, and what an admin set stays.
		if _, err := updateServerConfig(dir, func(c *serverConfig) error { c.Listen = *listen; return nil }); err != nil {
			return err
		}
	} else {
		data, _ := json.MarshalIndent(serverConfig{Listen: *listen}, "", "  ")
		if err := os.WriteFile(filepath.Join(dir, "config.json"), append(data, '\n'), 0o600); err != nil {
			return err
		}
	}
	_, err = os.Stat(filepath.Join(dir, "state.json"))
	fresh := errors.Is(err, os.ErrNotExist)
	if fresh {
		server, err := openServer(dir, io.Discard)
		if err != nil {
			return err
		}
		if err := server.saveLocked(); err != nil {
			return err
		}
	}
	if !hasOwner {
		result, err := orgChangePeople(dir, owner)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, result.Text)
	}
	if len(apps) > 0 {
		if err := orgInitBesideApps(dir, ownURL, fresh, apps, stdout); err != nil {
			return err
		}
	}
	executable, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	fmt.Fprintf(stdout, "The server's state is in %s, readable only by you.\n", dir)
	joinWith := *listen
	if peerKey != nil {
		status, err := serverNetJoin(dir, serverNetJoinOptions{Key: peerKey, ManagementURL: *peerManagement, Name: *peerName}, currentUserName(), stdout)
		if err != nil {
			return fmt.Errorf("the server's NetBird peer: %w; hi server net join tries again", err)
		}
		joinWith = serverJoinAddress(status)
		fmt.Fprintf(stdout, "The server is on NetBird as %s, a peer of its own: it moves to another network without the machine (hi server net join).\n", joinWith)
	} else if hasPeer {
		if view, err := serverNetViewOf(dir); err == nil && view.Join != "" {
			joinWith = view.Join
		}
	}
	fmt.Fprintf(stdout, "Devices join with: hi server join %s\n\n", joinWith)
	started := false
	switch system := systemOrgUnit(); {
	case system != "":
		fmt.Fprintf(stdout, "%s runs it, as a system service; hi update moves it to a user service.\n", system)
		started = true
	case *noStart || *dirFlag != "":
		fmt.Fprintf(stdout, "Its user service, for %s:\n\n%s\n", orgUserUnitPath(), orgUserUnitText(executable, dir))
	default:
		if err := os.MkdirAll(filepath.Dir(orgUserUnitPath()), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(orgUserUnitPath(), []byte(orgUserUnitText(executable, dir)), 0o644); err != nil {
			return err
		}
		for _, step := range [][]string{{"daemon-reload"}, {"enable", orgUnit}, {"restart", orgUnit}} {
			if out, err := appSystemctl(step...); err != nil {
				return fmt.Errorf("systemctl --user %s: %s", strings.Join(step, " "), qFirstLine(out, err.Error()))
			}
		}
		fmt.Fprintf(stdout, "The server runs, as the user service %s (journalctl --user -u %s says how it goes).\n", orgUnit, orgUnit)
		started = true
		if !appLingers() {
			fmt.Fprintf(stdout, "It stops when you log out, and doesn't start at boot, until you run:\n  sudo loginctl enable-linger %s\n", currentUserName())
		}
	}
	// The admin page is the server's (hi_server_apps.md, release 3): it
	// starts with it, and its owner is the page's first admin.
	pageStarted := false
	if started {
		var pageArgs []string
		if *pageLocal {
			pageArgs = append(pageArgs, "--local")
		}
		if *pageNetbird != "" {
			pageArgs = append(pageArgs, "--netbird", *pageNetbird)
		}
		fmt.Fprintln(stdout)
		if err := adminStart(pageArgs, stdin, stdout); err != nil {
			fmt.Fprintf(stdout, "The admin page didn't start: %v\nhi server init --local starts it on this machine only; hi server init --netbird <setup key file> on a NetBird peer of its own.\n", err)
		} else {
			pageStarted = true
		}
	}
	fmt.Fprintln(stdout, "\nNext:")
	fmt.Fprintln(stdout, "  hi server provider add runpod    (or shadeform)")
	if !started {
		fmt.Fprintln(stdout, "  hi server run")
	}
	fmt.Fprintln(stdout, "  hi server slack setup            approvals in Slack")
	if pageStarted {
		fmt.Fprintln(stdout, "  hi server link                   a new sign-in link to the admin page")
	}
	if _, set := loadMachineHeartbeat(); !set {
		fmt.Fprintln(stdout, "  hi heartbeat <url>            so someone hears if this machine stops: a check at a service such as healthchecks.io")
	}
	return nil
}

// orgMachineApps are the apps on this machine; tests replace it.
var orgMachineApps = func() []string {
	var names []string
	for _, app := range adminApps() {
		names = append(names, app.Name)
	}
	return names
}

// orgInitBesideApps is hi server init on a machine with apps: the machine
// joins its own org, under the owner's name, so its apps' compute goes
// through it; the admin page keeps the machine's admins, and the owner
// is one of them; and it says what sharing the machine means.
func orgInitBesideApps(dir, url string, fresh bool, apps []string, stdout io.Writer) error {
	owner := loadOrgPeople(dir).Owner
	if owner == nil {
		return nil
	}
	if connection, _ := loadServerConnection(); connection == nil && fresh {
		key, err := loadDeviceKey(true)
		if err != nil {
			return err
		}
		public := devicePublicKey(key)
		decoded, err := decodeDeviceKey(public)
		if err != nil {
			return err
		}
		server, err := openServer(dir, io.Discard)
		if err != nil {
			return err
		}
		hostname, _ := os.Hostname()
		fingerprint := keyFingerprint(decoded)
		server.mu.Lock()
		if server.state.Users[owner.Name] == nil {
			server.state.Users[owner.Name] = &serverUser{Name: owner.Name, Group: orgInitGroup, Added: computeNow()}
		}
		server.state.Devices[fingerprint] = &serverDevice{Fingerprint: fingerprint, PublicKey: public, User: owner.Name, Hostname: hostname, Added: computeNow()}
		err = server.saveLocked()
		server.mu.Unlock()
		if err != nil {
			return err
		}
		server.audit(currentUserName(), "added user", owner.Name, orgInitGroup+", with "+hostname+", at hi server init beside the machine's apps")
		if err := saveServerConnection(serverConnection{URL: url, User: owner.Name, Group: orgInitGroup}); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "This machine joined the server as %s (%s), so its apps get their compute through it.\n", owner.Name, orgInitGroup)
	} else if connection == nil {
		fmt.Fprintf(stdout, "So this machine's apps get their compute through the server: hi server join %s\n", url)
	}
	// One list of admins (hi_server_apps.md, release 3): the page's
	// admins with a Slack member ID become the server's.
	if data, err := os.ReadFile(adminConfigPath()); err == nil {
		var raw map[string]json.RawMessage
		if json.Unmarshal(data, &raw) == nil {
			raw["org_apart"] = json.RawMessage("true")
			if out, err := json.MarshalIndent(raw, "", "  "); err == nil {
				writeFileAtomic(adminConfigPath(), append(out, '\n'), 0o600)
			}
			for _, line := range adminMergeLists() {
				fmt.Fprintln(stdout, line)
			}
		}
	}
	fmt.Fprintf(stdout, "\nThis machine runs %d app%s too. The server's owner and admins run them, on the admin page, and approve; the server and the apps run as the same account, and hi update restarts them together.\n\n",
		len(apps), map[bool]string{true: "", false: "s"}[len(apps) == 1])
	return nil
}

// orgInitGroup is the group the machine joins its own org in.
const orgInitGroup = "staff"

func orgRunCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("run", stderr)
	if _, err := flags.parse(args); err != nil {
		return err
	}
	dir, err := orgDirectory(*dirFlag)
	if err != nil {
		return err
	}
	if *dirFlag == "" {
		if err := moveOrgDirectory(dir, stdout); err != nil {
			return err
		}
		// The machine's vault: this server holds its key (vault_server.go),
		// opened now if a slot or systemd's keeping opens it; made the
		// first time, and every secret file moved into it. A file it can't
		// take stays as it is.
		vaultServing = newVaultHold()
		vaultServing.start(stdout)
		vaultUpgradeServerUnit(stdout)
		if err := ensureVault(stdout); err != nil {
			fmt.Fprintf(stdout, "hi: %v\n", err)
		}
		go vaultFinishMove(stdout)
		// The daily backup queue, from the hi that runs now: installed
		// here, so an update's restart brings it (hi_server_backups.md).
		if orgUserUnitHere() {
			go func() {
				if err := serverBackupsEnsureTimer(stdout); err != nil {
					fmt.Fprintf(stdout, "hi: the backup queue's timer: %v; the apps keep their own\n", err)
				}
			}()
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return fmt.Errorf("no server in %s; run `hi server init` first", dir)
	}
	var config serverConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return err
	}
	server, err := openServer(dir, stdout)
	if err != nil {
		return err
	}
	if config.FallbackPriceFactor != 0 {
		server.fallback.factor = config.FallbackPriceFactor
	}
	if config.FallbackPriceExtra != nil {
		server.fallback.extra = *config.FallbackPriceExtra
	}
	if len(server.providers) == 0 {
		fmt.Fprintln(stderr, "hi: warning: no provider keys yet; add one with `hi server provider add runpod` or `shadeform`")
	}
	server.net.load(dir, config)
	server.exposure.listen = exposeListenAddress(config)
	if config.Peer != nil && config.ExposeListen != "off" {
		// Cloud runs reach the server through its peer, on its network.
		server.exposure.peer, server.exposure.listen = serverPeerContainer(config.Peer.ID), "unix:"+serverInstanceSocket(dir)
	}
	// The server's way out: through its peer to what's on the peer's
	// network (served models, team stores), direct to everything else.
	if transport, ok := http.DefaultTransport.(*http.Transport); ok {
		transport.DialContext = server.net.dialContext
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.serve(ctx, config.Listen)
}

// adminClient talks to the running server over its admin socket.
func adminClient(dir string) (*http.Client, error) {
	socket := filepath.Join(dir, "admin.sock")
	if _, err := os.Stat(socket); err != nil {
		return nil, fmt.Errorf("the server is not running in %s; start it with `hi server run`.\n"+
			"This runs on the server box. On a device, see `hi server status`; ask your IT team for the rest", dir)
	}
	return &http.Client{
		Timeout: 2 * time.Minute,
		// One client a call: a kept-alive connection would stay open
		// for good in a process that runs for days, such as the page.
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", socket)
		}},
	}, nil
}

func adminCall(dirFlag, method, path string, body, result any) error {
	dir, err := orgDirectory(dirFlag)
	if err != nil {
		return err
	}
	client, err := adminClient(dir)
	if err != nil {
		return err
	}
	return doJSON(client, method, "http://hi-server"+path, body, result, nil)
}

// doJSON sends a JSON request, optionally signed, and decodes the reply or
// the server's error message.
func doJSON(client *http.Client, method, url string, body, result any, key ed25519.PrivateKey) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	request, err := http.NewRequest(method, url, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "hi/"+version)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if key != nil {
		signRequest(request, key, payload)
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return err
	}
	if response.StatusCode >= 300 {
		var problem apiError
		if json.Unmarshal(data, &problem) == nil && problem.Error != "" {
			return &serverReplyError{status: response.StatusCode, message: problem.Error, enroll: problem.Enroll}
		}
		return &serverReplyError{status: response.StatusCode, message: strings.TrimSpace(string(data))}
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(data, result)
}

type serverReplyError struct {
	status  int
	message string
	enroll  string
}

func (e *serverReplyError) Error() string { return e.message }

func currentUserName() string {
	for _, name := range []string{os.Getenv("USER"), os.Getenv("LOGNAME")} {
		if name != "" {
			return name
		}
	}
	return "admin"
}

func orgProviderCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("provider", stderr)
	as := flags.String("as", currentUserName(), "who is acting")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	usage := usageError{"usage: hi server provider add|remove <provider> | list"}
	switch {
	case len(positional) == 1 && positional[0] == "list":
		var names []string
		if err := adminCall(*dirFlag, http.MethodGet, "/admin/providers", nil, &names); err != nil {
			return err
		}
		if len(names) == 0 {
			fmt.Fprintln(stdout, "No provider keys yet; add one with `hi server provider add runpod` or `shadeform`.")
		}
		for _, name := range names {
			fmt.Fprintln(stdout, name)
		}
		return nil
	case len(positional) == 2 && positional[0] == "add":
		name := positional[1]
		if _, ok := serverProviderFactories[name]; !ok {
			return usageError{fmt.Sprintf("%q can't be managed yet; managed providers: %s",
				name, strings.Join(managedProviderNames(), ", "))}
		}
		dir, err := orgDirectory(*dirFlag)
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
			return fmt.Errorf("no server in %s; run `hi server init` first", dir)
		}
		key, err := readProviderKey(name, stdin, stdout)
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(dir, "admin.sock")); err == nil {
			body := map[string]string{"as": *as, "name": name, "key": key}
			if err := adminCall(*dirFlag, http.MethodPost, "/admin/providers", body, nil); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Connected devices can now use %s through this server.\n", name)
			return nil
		}
		// The server isn't running: check the key and store it for its next start.
		if check := serverKeyCheck[name]; check != nil {
			if err := check(key); err != nil {
				return err
			}
		}
		server, err := openServer(dir, io.Discard)
		if err != nil {
			return err
		}
		server.keys[name] = key
		if err := server.saveKeysLocked(); err != nil {
			return err
		}
		server.audit(*as, "set provider key", name, "")
		fmt.Fprintf(stdout, "Saved the %s key. Start the server with `hi server run`.\n", name)
		return nil
	case len(positional) == 2 && positional[0] == "remove":
		path := "/admin/providers/" + positional[1] + "?as=" + *as
		if err := adminCall(*dirFlag, http.MethodDelete, path, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Removed the %s key. Running instances keep running; stop them first if needed.\n", positional[1])
		return nil
	}
	return usage
}

// readProviderKey asks for a key without echo, or reads it from stdin in
// scripts. It never appears in arguments or output.
func readProviderKey(provider string, stdin io.Reader, stdout io.Writer) (string, error) {
	if file, ok := stdin.(*os.File); ok && isTerminal(stdin) {
		fmt.Fprintf(stdout, "%s API key (paste it; it shows as *): ", provider)
		key, err := readSecret(file, stdout)
		fmt.Fprintln(stdout)
		if err != nil {
			return "", err
		}
		if len(strings.TrimSpace(string(key))) == 0 {
			return "", errors.New("no key was entered")
		}
		fmt.Fprintf(stdout, "Got %d characters; checking the key with %s...\n", len(strings.TrimSpace(string(key))), provider)
		return strings.TrimSpace(string(key)), nil
	}
	line, err := readLine(stdin)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if strings.TrimSpace(line) == "" {
		return "", errors.New("no key given; run this in a terminal, or pipe the key on stdin")
	}
	return strings.TrimSpace(line), nil
}

func orgUserCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("user", stderr)
	as := flags.String("as", currentUserName(), "who is acting")
	group := flags.String("group", "", "group")
	key := flags.String("key", "", "device key from `hi server key`")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	switch {
	case len(positional) == 1 && positional[0] == "list":
		var rows []struct {
			Name    string         `json:"name"`
			Group   string         `json:"group"`
			Devices []serverDevice `json:"devices"`
		}
		if err := adminCall(*dirFlag, http.MethodGet, "/admin/users", nil, &rows); err != nil {
			return err
		}
		if len(rows) == 0 {
			fmt.Fprintln(stdout, "No users yet.")
			return nil
		}
		table := newTable(stdout)
		fmt.Fprintln(table, "USER\tGROUP\tDEVICE\tLAST SEEN")
		for _, row := range rows {
			if len(row.Devices) == 0 {
				fmt.Fprintf(table, "%s\t%s\t-\t-\n", row.Name, row.Group)
			}
			for _, device := range row.Devices {
				seen := "never"
				if !device.LastSeen.IsZero() {
					seen = formatDuration(computeNow().Sub(device.LastSeen)) + " ago"
				}
				fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", row.Name, row.Group, device.Hostname, seen)
			}
		}
		return table.Flush()
	case len(positional) == 2 && positional[0] == "add":
		if *group == "" {
			return usageError{"usage: hi server user add <user> --group <group> [--key <device key>]"}
		}
		body := map[string]string{"as": *as, "name": positional[1], "group": *group, "key": *key}
		if err := adminCall(*dirFlag, http.MethodPost, "/admin/users", body, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Added %s to %s.\n", positional[1], *group)
		if *key != "" {
			fmt.Fprintln(stdout, "That device can connect without waiting for approval.")
		}
		return nil
	case len(positional) == 2 && positional[0] == "remove":
		if err := adminCall(*dirFlag, http.MethodDelete, "/admin/users/"+positional[1]+"?as="+*as, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Removed %s and their devices. Stop their instances with `hi server stop --user %s`.\n",
			positional[1], positional[1])
		return nil
	}
	return usageError{"usage: hi server user add <u> --group G [--key K] | remove <u> | list"}
}

func orgRequestsCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("requests", stderr)
	all := flags.Bool("all", false, "every request")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	if len(positional) != 0 {
		return usageError{"usage: hi server requests [--all]"}
	}
	path := "/admin/requests"
	if *all {
		path += "?all=1"
	}
	var requests []serverRequest
	if err := adminCall(*dirFlag, http.MethodGet, path, nil, &requests); err != nil {
		return err
	}
	if len(requests) == 0 {
		fmt.Fprintln(stdout, "Nothing is waiting for a decision.")
		return nil
	}
	table := newTable(stdout)
	fmt.Fprintln(table, "ID\tSTATE\tUSER\tWAITING\tWHAT")
	for _, request := range requests {
		what := fmt.Sprintf("join from %s", request.Hostname)
		switch request.Kind {
		case "compute":
			what = describeServerRequest(&request)
		case "serve":
			what = fmt.Sprintf("serve %s (%s) from %s to hi server ai: %s", orgModelID(request.Name), request.Model, request.Hostname, request.Reason)
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", request.ID, request.State, request.User,
			formatDuration(computeNow().Sub(request.Created)), what)
	}
	return table.Flush()
}

func orgDecideCommand(decision string, args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags(decision, stderr)
	as := flags.String("as", currentUserName(), "who is deciding")
	group := flags.String("group", "", "group for a new user")
	reason := flags.String("reason", "", "why it is denied")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		return usageError{fmt.Sprintf("usage: hi server %s <request id>", decision)}
	}
	body := map[string]string{"as": *as, "group": *group, "reason": *reason}
	var request serverRequest
	if err := adminCall(*dirFlag, http.MethodPost, "/admin/requests/"+positional[0]+"/"+decision, body, &request); err != nil {
		return err
	}
	switch {
	case decision == "deny":
		fmt.Fprintf(stdout, "Denied %s for %s.\n", request.ID, request.User)
	case request.Kind == "enroll":
		fmt.Fprintf(stdout, "Approved %s's device %s (%s).\n", request.User, request.Hostname, request.Group)
	case request.Kind == "serve":
		fmt.Fprintf(stdout, "Approved %s; devices reach %s's model through hi server ai as %s.\n", request.ID, request.User, orgModelID(request.Name))
	default:
		fmt.Fprintf(stdout, "Approved %s; starting %s/%s for %s.\n", request.ID, request.Provider, request.Name, request.User)
	}
	return nil
}

func orgListCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("ls", stderr)
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	if len(positional) != 0 {
		return usageError{"usage: hi server ls"}
	}
	var leases []serverLease
	if err := adminCall(*dirFlag, http.MethodGet, "/admin/instances", nil, &leases); err != nil {
		return err
	}
	if len(leases) == 0 {
		fmt.Fprintln(stdout, "Nothing is running.")
		return nil
	}
	now := computeNow()
	table := newTable(stdout)
	fmt.Fprintln(table, "NAME\tUSER\tPROVIDER\tHARDWARE\tRATE\tUP\tSTOPS IN")
	for _, lease := range leases {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", lease.Name, lease.User, lease.Provider, lease.Hardware,
			lease.Rate, formatDuration(now.Sub(lease.Started)), formatDuration(lease.Deadline.Sub(now)))
	}
	return table.Flush()
}

func orgStopCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("stop", stderr)
	as := flags.String("as", currentUserName(), "who is acting")
	user := flags.String("user", "", "stop everything this user runs")
	all := flags.Bool("all", false, "stop everything")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	chosen := 0
	for _, set := range []bool{len(positional) == 1, *user != "", *all} {
		if set {
			chosen++
		}
	}
	if chosen != 1 || len(positional) > 1 {
		return usageError{"usage: hi server stop <name> | --user <user> | --all"}
	}
	body := map[string]any{"as": *as, "user": *user, "all": *all}
	if len(positional) == 1 {
		body["name"] = positional[0]
	}
	var result map[string][]string
	if err := adminCall(*dirFlag, http.MethodPost, "/admin/stop", body, &result); err != nil {
		return err
	}
	for _, name := range result["stopped"] {
		fmt.Fprintf(stdout, "Stopped %s.\n", name)
	}
	if failed := result["failed"]; len(failed) > 0 {
		return errors.New(strings.Join(failed, "; "))
	}
	return nil
}

func orgAuditCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("audit", stderr)
	since := flags.String("since", "7d", "how far back")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	if len(positional) != 0 {
		return usageError{"usage: hi server audit [--since 7d]"}
	}
	window, err := parseLifetime(*since)
	if err != nil || window == noLimit {
		return usageError{fmt.Sprintf("invalid --since %q; use e.g. 24h or 7d", *since)}
	}
	dir, err := orgDirectory(*dirFlag)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(stdout, "Nothing has happened yet.")
		return nil
	}
	if err != nil {
		return err
	}
	cutoff := computeNow().Add(-window)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var entry auditEntry
		if json.Unmarshal([]byte(line), &entry) != nil || entry.Time.Before(cutoff) {
			continue
		}
		text := fmt.Sprintf("%s  %s %s %s", entry.Time.Local().Format("2006-01-02 15:04"), entry.Actor, entry.Action, entry.Subject)
		if entry.Detail != "" {
			text += ": " + entry.Detail
		}
		fmt.Fprintln(stdout, text)
	}
	return nil
}

// tellSharedKeys posts what checkSharedKeys found in the server's Slack
// channel; the audit log and the Vault tab have it too.
func (s *orgServer) tellSharedKeys() {
	for _, text := range checkSharedKeys(time.Now()) {
		fmt.Fprintln(s.log, "hi server: "+text)
		s.notifyChannel(":warning: " + text)
	}
}
