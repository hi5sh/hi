package cli

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
	// slack is the connection to Slack, nil with none: read with
	// bridge(), set with setBridge. It is set while the server serves
	// (the vault opening late, a setup from the admin page).
	slack atomic.Pointer[slackBridge]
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
	auditAppend(s.dir, entry)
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
	return prefix + "-" + randomHex(3)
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
	adminListener, err := listenUnix(socket)
	if err != nil {
		s.shutdownClients(context.Background())
		return fmt.Errorf("open the admin socket: %w", err)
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

// bridge is the server's connection to Slack, or nil.
func (s *orgServer) bridge() *slackBridge { return s.slack.Load() }

func (s *orgServer) setBridge(bridge *slackBridge) { s.slack.Store(bridge) }
