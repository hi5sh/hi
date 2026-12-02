package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A box's only way out is this proxy, which hi runs in a second container
// on the box's internal network and on a normal one. It allows CONNECT
// tunnels (and plain HTTP) to the hosts in an allowlist file, which it
// rereads when it changes, and logs every decision. A second listener
// passes Claude Code's requests to api.anthropic.com and puts the real
// token in place of the box's placeholder, so the token never enters the
// box. A team lead's Slack tokens are swapped in the same way, inside the
// CONNECTs to Slack's API (box_slack.go).

const (
	boxProxyPort       = 3128
	boxInjectPort      = 3129
	boxDataPort        = 3130
	boxClaudePlacehold = "hi-box-placeholder"
	// boxNoProxy is what a box reaches without the proxy: its own
	// addresses. 0.0.0.0 is there because servers that listen on every
	// address (Bun.serve, for one) give it as their URL, and a test that
	// fetches that URL must not go to the proxy, which refuses it.
	boxNoProxy = "localhost,127.0.0.1,::1,0.0.0.0"
)

// boxAllowlist is the set of hosts a box may reach. "*" allows everything.
type boxAllowlist struct {
	path    string
	mu      sync.Mutex
	modTime time.Time
	hosts   []string
	// log, when set, hears of each host added after the first read (hi
	// watch: a box's reach grew).
	log *boxNetworkLog
}

func (a *boxAllowlist) reload() {
	info, err := os.Stat(a.path)
	if err != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if info.ModTime().Equal(a.modTime) && a.hosts != nil {
		return
	}
	data, err := os.ReadFile(a.path)
	if err != nil {
		return
	}
	hosts := parseBoxAllowlist(string(data))
	if a.hosts != nil && a.log != nil {
		byHi := boxAllowlistByHi(string(data))
		for _, host := range hosts {
			if !slices.Contains(a.hosts, host) {
				// hi's own lines (the organisation's domains, every app's
				// sites) aren't news for the watcher, which knows only
				// allowlist-added.
				if slices.Contains(byHi, host) {
					a.log.record("allowlist-added-by-hi", host)
				} else {
					a.log.record("allowlist-added", host)
				}
			}
		}
	}
	a.hosts = hosts
	a.modTime = info.ModTime()
}

func parseBoxAllowlist(text string) []string {
	hosts := []string{}
	for _, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		if line = strings.ToLower(strings.TrimSpace(line)); line != "" {
			hosts = append(hosts, strings.TrimPrefix(strings.TrimPrefix(line, "*."), "."))
		}
	}
	return hosts
}

// boxAllowlistMark ends a line hi put on a list itself.
const boxAllowlistMark = "# hi"

// boxAllowlistByHi are the hosts on lines hi marked as its own.
func boxAllowlistByHi(text string) []string {
	var hosts []string
	for _, line := range strings.Split(text, "\n") {
		if host, comment, ok := strings.Cut(line, "#"); ok && strings.TrimSpace(comment) == strings.TrimSpace(strings.TrimPrefix(boxAllowlistMark, "#")) {
			hosts = append(hosts, parseBoxAllowlist(host)...)
		}
	}
	return hosts
}

// allows matches a host and its subdomains against the list.
func (a *boxAllowlist) allows(host string) bool {
	a.reload()
	a.mu.Lock()
	defer a.mu.Unlock()
	return boxHostAllowed(a.hosts, host)
}

// A line "!name" refuses that name itself, which a wider line allows: a
// dev box's list has the organisation's domains but not the app's own
// production under them. The name on a line of its own still allows it.
func boxHostAllowed(hosts []string, host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	matched := false
	for _, allowed := range hosts {
		if host == allowed {
			return true
		}
		if allowed == "*" || strings.HasSuffix(host, "."+allowed) {
			matched = true
		}
	}
	return matched && !slices.Contains(hosts, "!"+host)
}

// boxNetworkLog appends one line per decision.
type boxNetworkLog struct {
	mu   sync.Mutex
	file io.Writer
}

func (l *boxNetworkLog) record(decision, host string) {
	// One line each: what the box sent (a path, a host) can't hold a line
	// break, or it could write a line of its own, such as a spend the
	// watch adds up.
	line := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, decision+" "+host)
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.file, "%s %s\n", time.Now().UTC().Format(time.RFC3339), line)
}

// runBoxProxy is `hi box __proxy`, run inside the proxy container.
func runBoxProxy(args []string, stderr io.Writer) int {
	if len(args) != 3 && len(args) != 5 {
		fmt.Fprintln(stderr, "usage: hi box __proxy <allowlist> <log> <claude credentials, openrouter:<.env>, gemini:<key>, or -> [<data token> <server's /hf URL>]")
		return 2
	}
	logFile, err := os.OpenFile(args[1], os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintf(stderr, "hi: %v\n", err)
		return 1
	}
	log := &boxNetworkLog{file: logFile}
	allow := &boxAllowlist{path: args[0], log: log}
	egress := &boxEgressProxy{allow: allow, log: log, ask: os.Getenv(boxAskEnv)}
	if os.Getenv(boxPublicOnlyEnv) == "1" {
		// A team's dev box: an allowed name never leads inside the network.
		egress.dial = boxPublicDialer(log)
	}
	if keys := os.Getenv(boxSlackKeysEnv); keys != "" {
		// A team's lead: its Slack tokens are swapped in here, if hi put
		// them in its keys.
		if egress.slack, err = loadBoxSlackSwap(keys, egress.dialer(), log); err != nil {
			fmt.Fprintf(stderr, "hi: the lead's Slack tokens can't be swapped in: %v\n", err)
			log.record("slack-problem", err.Error())
		}
	}
	errs := make(chan error, 2)
	go func() {
		errs <- http.ListenAndServe(fmt.Sprintf(":%d", boxProxyPort), egress)
	}()
	// A team's dev box: its DNS and the databases' TLS (box_proxy_tls.go).
	startBoxDatabases(egress)
	if keyFile, ok := strings.CutPrefix(args[2], "gemini:"); ok {
		// An Antigravity box's gemini-api (box_gemini.go).
		go func() {
			errs <- http.ListenAndServe(fmt.Sprintf(":%d", boxInjectPort), newBoxGeminiInjector(keyFile, geminiAPIUpstream, log))
		}()
	} else if env, ok := strings.CutPrefix(args[2], "openrouter:"); ok {
		var inject http.Handler = boxBudgetGate(newBoxOpenRouterInjector(env, "https://openrouter.ai", log), boxBudgetPath(env), log)
		if token := os.Getenv(boxChatGPTEnv); token != "" {
			// A team's roles on ChatGPT call its Codex endpoint here; the
			// rest is OpenRouter. The lead's calls name Hermes; a member's
			// name its own agent.
			var chatgpt http.Handler = newBoxChatGPTInjector(token, chatGPTBackend, os.Getenv(boxOriginatorEnv), log)
			if keys := os.Getenv(boxFallbackEnv); keys != "" {
				// A member (Codex): OpenRouter takes over when ChatGPT refuses.
				chatgpt = newBoxFailover(chatgpt, &boxFallback{kind: appProviderChatGPT, keys: keys, model: os.Getenv(boxFallbackModelEnv),
					role: os.Getenv(boxRoleEnv), events: os.Getenv(boxEventsEnv), upstream: "https://openrouter.ai", log: log})
			}
			if file := boxDevModelsFile(); file != "" {
				// A dev box: the Codex models the admins allow, ahead of the
				// fallback, so a refused model doesn't go to OpenRouter.
				chatgpt = newBoxDevModelsGate(file, chatgpt, log)
			}
			inject = boxRouteChatGPT(chatgpt, inject)
		}
		go func() {
			errs <- http.ListenAndServe(fmt.Sprintf(":%d", boxInjectPort), inject)
		}()
	} else if args[2] != "-" {
		var inject http.Handler = newBoxClaudeInjector(args[2], "https://api.anthropic.com", log)
		if keys := os.Getenv(boxFallbackEnv); keys != "" {
			// A team's member: OpenRouter takes over when Claude refuses.
			inject = newBoxFailover(inject, &boxFallback{kind: "claude", keys: keys, model: os.Getenv(boxFallbackModelEnv), role: os.Getenv(boxRoleEnv),
				events: os.Getenv(boxEventsEnv), upstream: "https://openrouter.ai", log: log})
		}
		if token := os.Getenv(boxChatGPTEnv); token != "" {
			// A team's dev box has Codex beside Claude Code: its calls to
			// ChatGPT's Codex endpoint go there (app_dev.go).
			var chatgpt http.Handler = newBoxChatGPTInjector(token, chatGPTBackend, os.Getenv(boxOriginatorEnv), log)
			if keys := os.Getenv(boxFallbackEnv); keys != "" {
				chatgpt = newBoxFailover(chatgpt, &boxFallback{kind: appProviderChatGPT, keys: keys, model: os.Getenv(boxFallbackModelEnv),
					role: os.Getenv(boxRoleEnv), events: os.Getenv(boxEventsEnv), upstream: "https://openrouter.ai", log: log})
			}
			if file := boxDevModelsFile(); file != "" {
				// A dev box: the Codex models the admins allow, ahead of the
				// fallback, so a refused model doesn't go to OpenRouter.
				chatgpt = newBoxDevModelsGate(file, chatgpt, log)
			}
			inject = boxRouteChatGPT(chatgpt, inject)
		}
		go func() {
			errs <- http.ListenAndServe(fmt.Sprintf(":%d", boxInjectPort), inject)
		}()
	}
	if len(args) == 5 {
		go func() {
			errs <- http.ListenAndServe(fmt.Sprintf(":%d", boxDataPort), newBoxDataInjector(args[3], args[4], log))
		}()
	}
	fmt.Fprintf(stderr, "hi box proxy listening on :%d\n", boxProxyPort)
	err = <-errs
	fmt.Fprintf(stderr, "hi: %v\n", err)
	return 1
}

// boxDevModelsFile is where a dev box's proxy reads the Codex models the
// admins turned off: named by hi, else, for a dev box whose proxy was
// made before hi named it and has only had a new hi since, the app's keys
// folder (app_devcodexmodels.go).
func boxDevModelsFile() string {
	if file := os.Getenv(boxDevModelsEnv); file != "" {
		return file
	}
	if os.Getenv(boxPublicOnlyEnv) == "1" && os.Getenv(boxRoleEnv) == "dev" {
		return "/secrets/team/" + appDevModelsFile
	}
	return ""
}

// boxEgressProxy is the CONNECT and plain-HTTP proxy.
type boxEgressProxy struct {
	allow *boxAllowlist
	log   *boxNetworkLog
	// dial is replaced in tests.
	dial func(ctx context.Context, network, address string) (net.Conn, error)
	// slack, for a team's lead, swaps its Slack tokens in (box_slack.go).
	slack *boxSlackSwap
	// ask, for a team's dev box, says how its agents ask for a site.
	ask string
	// plain is the transport for http:// requests, one for the proxy: one
	// a request kept an idle connection open each, until the remote
	// closed it, and the box's proxy has 256 MB.
	plainOnce sync.Once
	plain     *http.Transport
}

const (
	// boxPublicOnlyEnv makes a proxy reach public addresses only.
	boxPublicOnlyEnv = "HI_BOX_PUBLIC_ONLY"
	// boxAskEnv names the box whose agents ask for sites with hi dev allow.
	boxAskEnv = "HI_BOX_ASK"
)

// boxPrivateIP is an address inside a network rather than on the
// internet: the machine, its LAN, a cloud's metadata, NetBird's peers
// (100.64.0.0/10).
func boxPrivateIP(ip net.IP) bool {
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
		if ip4[0] == 100 && ip4[1]&0xc0 == 64 || ip4[0] == 0 {
			return true
		}
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

// boxPublicDialer connects to a name's public addresses only, the ones it
// checked, so a name allowed by an owner can't be pointed at the network
// the machine is on.
func boxPublicDialer(log *boxNetworkLog) func(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := boxLookupIP(ctx, host)
		if err != nil {
			return nil, err
		}
		var last error
		for _, ip := range ips {
			if boxPrivateIP(ip) {
				log.record("private", host)
				last = fmt.Errorf("hi box: %s is inside the network (%s), which the box never reaches", host, ip)
				continue
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			last = err
		}
		if last == nil {
			last = fmt.Errorf("hi box: %s has no address", host)
		}
		return nil, last
	}
}

// boxLookupIP is the name's addresses; tests replace it.
var boxLookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	ips := make([]net.IP, len(addrs))
	for i, addr := range addrs {
		ips[i] = addr.IP
	}
	return ips, err
}

func (p *boxEgressProxy) dialer() func(ctx context.Context, network, address string) (net.Conn, error) {
	if p.dial != nil {
		return p.dial
	}
	return (&net.Dialer{Timeout: 15 * time.Second}).DialContext
}

func (p *boxEgressProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Hostname()
	if r.Method == http.MethodConnect {
		host, _, _ = net.SplitHostPort(r.Host)
	}
	if host == "" || !p.allow.allows(host) {
		p.log.record("blocked", host)
		if p.ask != "" {
			http.Error(w, fmt.Sprintf("hi box: %s is not allowed; ask the app's owners for it: hi dev allow %s --why \"<what for>\"", host, host), http.StatusForbidden)
			return
		}
		http.Error(w, fmt.Sprintf("hi box: %s is not allowed; on the host run: hi box allow <name> %s", host, host), http.StatusForbidden)
		return
	}
	p.log.record("allowed", host)
	if r.Method == http.MethodConnect && p.slack.intercepts(r.Host) {
		if client := p.hijack(w); client != nil {
			p.slack.serve(client, host)
		}
		return
	}
	if r.Method == http.MethodConnect {
		p.tunnel(w, r)
		return
	}
	// Plain HTTP: forward the request as it is.
	if r.URL.Scheme != "http" {
		http.Error(w, "hi box: only http:// requests and CONNECT tunnels", http.StatusBadRequest)
		return
	}
	p.plainOnce.Do(func() {
		p.plain = &http.Transport{DialContext: p.dialer(), Proxy: nil, MaxIdleConnsPerHost: 4, IdleConnTimeout: 60 * time.Second}
	})
	transport := p.plain
	r.RequestURI = ""
	started := time.Now()
	sent := &boxCounter{Reader: r.Body}
	if r.Body != nil {
		r.Body = io.NopCloser(sent)
	}
	response, err := transport.RoundTrip(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	for name, values := range response.Header {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	received, _ := io.Copy(w, response.Body)
	p.log.closed(host, sent.n, received, time.Since(started))
}

// boxCounter counts what passes through.
type boxCounter struct {
	io.Reader
	n int64
}

func (c *boxCounter) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.n += int64(n)
	return n, err
}

// closed logs what a connection sent and received, after its decision
// line, for hi watch's rules on how much leaves a box.
func (l *boxNetworkLog) closed(host string, up, down int64, took time.Duration) {
	l.record("closed", fmt.Sprintf("%s %d %d %.1f", host, up, down, took.Seconds()))
}

func (p *boxEgressProxy) tunnel(w http.ResponseWriter, r *http.Request) {
	upstream, err := p.dialer()(r.Context(), "tcp", r.Host)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	client := p.hijack(w)
	if client == nil {
		upstream.Close()
		return
	}
	started := time.Now()
	host, _, _ := net.SplitHostPort(r.Host)
	up := make(chan int64, 1)
	go func() {
		n, _ := io.Copy(upstream, client)
		upstream.Close()
		up <- n
	}()
	down, _ := io.Copy(client, upstream)
	client.Close()
	p.log.closed(host, <-up, down, time.Since(started))
}

// hijack takes the CONNECT's connection and says it's established; nil
// when it can't.
func (p *boxEgressProxy) hijack(w http.ResponseWriter) net.Conn {
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking not supported", http.StatusInternalServerError)
		return nil
	}
	client, buffered, err := hijacker.Hijack()
	if err != nil {
		return nil
	}
	client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
	// Bytes the client sent after the CONNECT line are already buffered.
	if buffered.Reader.Buffered() > 0 {
		return &boxBufferedConn{Conn: client, reader: buffered.Reader}
	}
	return client
}

// newBoxClaudeInjector passes Claude Code's API requests on with the real
// token. secret is a file with a token from `claude setup-token`, or Claude
// Code's .credentials.json, read again for each request so a refresh on
// the host is picked up.
func newBoxClaudeInjector(secret, upstream string, log *boxNetworkLog) http.Handler {
	target, _ := url.Parse(upstream)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1
	director := proxy.Director
	proxy.Director = func(r *http.Request) {
		director(r)
		r.Host = target.Host
		// secret may name several files, the first that has a token winning:
		// a team's own token, then this machine's sign-in.
		var token string
		var err error
		for _, file := range strings.Split(secret, ",") {
			if token, err = readBoxClaudeToken(file); err == nil && token != "" {
				break
			}
		}
		if err != nil {
			// The request goes on with the placeholder and fails; the log
			// says why.
			log.record("claude-sign-in-problem", err.Error())
		}
		if auth := r.Header.Get("Authorization"); strings.Contains(auth, boxClaudePlacehold) && token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Del("X-Api-Key")
		appPlainAnswers(r.Header)
		log.record("claude", r.URL.Path)
	}
	// What each call used, in tokens: a sign-in's plan pays it.
	proxy.ModifyResponse = func(response *http.Response) error {
		if !strings.HasSuffix(response.Request.URL.Path, "/messages") {
			return nil
		}
		key := "plan"
		if token := strings.TrimPrefix(response.Request.Header.Get("Authorization"), "Bearer "); strings.HasPrefix(token, "sk-ant-api") {
			key = "anthropic"
		}
		response.Body = &appCostReader{body: response.Body, call: func(call modelCall) { boxRecordCall(log, os.Getenv(boxEventsEnv), call) },
			seed: modelCall{Who: boxCallWho(), Via: "anthropic", Key: key}}
		return nil
	}
	return proxy
}

// newBoxOpenRouterInjector passes Hermes' requests on to OpenRouter with
// the real API key in place of the placeholder. env is Hermes' .env file,
// or several, comma-separated, the first with a key winning (a team's own,
// then Hermes'), mounted read-only into the proxy and read again for each
// request; only OPENROUTER_API_KEY is taken from them.
func newBoxOpenRouterInjector(env, upstream string, log *boxNetworkLog) http.Handler {
	target, _ := url.Parse(upstream)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1
	director := proxy.Director
	proxy.Director = func(r *http.Request) {
		director(r)
		r.Host = target.Host
		var key string
		var err error
		for _, file := range strings.Split(env, ",") {
			if key, err = readDotEnvValue(file, "OPENROUTER_API_KEY"); err == nil {
				break
			}
		}
		if err != nil {
			log.record("openrouter-key-problem", err.Error())
		}
		openRouterAskCost(r)
		if strings.Contains(r.Header.Get("Authorization"), boxClaudePlacehold) {
			if key != "" {
				r.Header.Set("Authorization", "Bearer "+key)
			}
		} else {
			// The caller sent a key of its own, which goes on as it is:
			// OpenRouter refusing it is then not hi's key.
			log.record("openrouter-own-key", r.URL.Path)
		}
		appPlainAnswers(r.Header)
		log.record("openrouter", r.URL.Path)
	}
	// What each call used and cost, as a line of its own, so a team's
	// watcher and its sums count what the key spent through hi
	// (model_calls.go).
	proxy.ModifyResponse = func(response *http.Response) error {
		key := strings.TrimPrefix(response.Request.Header.Get("Authorization"), "Bearer ")
		response.Body = &appCostReader{body: response.Body, call: func(call modelCall) { boxRecordCall(log, os.Getenv(boxEventsEnv), call) },
			seed: modelCall{Who: boxCallWhoFrom(response.Request.RemoteAddr), Via: "openrouter", Key: boxKeyLabel(env, key), KFP: callKeyFingerprint(key)}}
		return nil
	}
	return proxy
}

// boxCallWhoFrom is who made a call by where it came from: the app's
// memory box (Hindsight, at .200 on the app's network) is "memory", so its
// spend shows apart from the lead's; else the box's own who.
func boxCallWhoFrom(remote string) string {
	host, _, err := net.SplitHostPort(remote)
	if err == nil && strings.HasSuffix(host, "."+strconv.Itoa(appHindsightHostIP)) {
		return "memory"
	}
	return boxCallWho()
}

// boxRouteChatGPT sends calls under chatGPTPath to chatgpt, and the rest
// to other.
func boxRouteChatGPT(chatgpt, other http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, chatGPTPath) {
			chatgpt.ServeHTTP(w, r)
			return
		}
		other.ServeHTTP(w, r)
	})
}

// boxOriginatorEnv names the harness on ChatGPT calls that don't name
// it themselves: Hermes, for a team's lead.
const boxOriginatorEnv = "HI_BOX_ORIGINATOR"

// newBoxChatGPTInjector passes calls on to ChatGPT's Codex endpoint with
// the team's access token in place of the placeholder, and the account
// headers ChatGPT wants with it. tokenFile is written by the team's
// server, which alone refreshes the sign-in, and read again for each call;
// without it the placeholder goes on and ChatGPT refuses the call, so the
// role falls back. A refusal that sends a role to its fallback is logged
// as chatgpt-refused <status>:signin or :limit, which the server tells
// the channel about (app_subscriptions.go).
func newBoxChatGPTInjector(tokenFile, upstream, originator string, log *boxNetworkLog) http.Handler {
	latest := &boxChatGPTLatest{}
	target, _ := url.Parse(upstream)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1
	director := proxy.Director
	proxy.Director = func(r *http.Request) {
		director(r)
		r.Host = target.Host
		var key struct {
			AccessToken string `json:"access_token"`
			AccountID   string `json:"account_id"`
		}
		if data, err := os.ReadFile(tokenFile); err != nil || json.Unmarshal(data, &key) != nil || key.AccessToken == "" {
			log.record("chatgpt-sign-in-problem", "no-token")
		} else if strings.Contains(r.Header.Get("Authorization"), boxClaudePlacehold) {
			for name, value := range chatGPTHeaders(key.AccessToken, key.AccountID) {
				r.Header.Set(name, value)
			}
			latest.rewrite(r, appChatGPTGrant{AccessToken: key.AccessToken, AccountID: key.AccountID}, log)
		}
		// The harness names itself to OpenAI: the lead as Hermes does on
		// its own; Codex already does.
		if originator != "" {
			r.Header.Set("originator", originator)
			r.Header.Set("User-Agent", "HermesAgent (hi "+version_()+")")
		}
		appPlainAnswers(r.Header)
		log.record("chatgpt", r.URL.Path)
	}
	proxy.ModifyResponse = func(response *http.Response) error {
		// Only model calls count: Hermes also looks for paths ChatGPT
		// hasn't, such as a model list, which say nothing of the sign-in.
		if !strings.HasSuffix(response.Request.URL.Path, "/responses") {
			return nil
		}
		if kind := boxChatGPTRefusal(response); kind != "" {
			log.record("chatgpt-refused", fmt.Sprintf("%d:%s", response.StatusCode, kind))
		}
		response.Body = &appCostReader{body: response.Body, call: func(call modelCall) { boxRecordCall(log, os.Getenv(boxEventsEnv), call) },
			seed: modelCall{Who: boxCallWho(), Via: "chatgpt", Key: "plan"}}
		return nil
	}
	return proxy
}

// boxChatGPTLatest runs a call that names an alias, such as
// gpt-sol-latest, on the plan's newest model of its family: ChatGPT's plan
// refuses the alias itself (2026-11-30). The plan's models are read again
// each hour, so a new model is taken the hour it comes.
type boxChatGPTLatest struct {
	mu     sync.Mutex
	models []string
	read   time.Time
}

const boxChatGPTModelsEvery = time.Hour

func (l *boxChatGPTLatest) rewrite(r *http.Request, grant appChatGPTGrant, log *boxNetworkLog) {
	if r.Method != http.MethodPost || r.Body == nil || !strings.HasSuffix(r.URL.Path, "/responses") {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 256<<20))
	r.Body.Close()
	defer func() {
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	}()
	if err != nil || !bytes.Contains(body, []byte("-latest")) {
		return
	}
	var fields map[string]json.RawMessage
	var model string
	if json.Unmarshal(body, &fields) != nil || json.Unmarshal(fields["model"], &model) != nil || !openAILatest.MatchString(model) {
		return
	}
	run, ok := chatGPTRunModel(model, l.plan(grant))
	if !ok {
		log.record("chatgpt-model", model+":none")
		return // ChatGPT refuses it, and the role falls back
	}
	fields["model"], _ = json.Marshal(run)
	if changed, err := json.Marshal(fields); err == nil {
		body = changed
	}
}

// plan is the plan's models, read at most once an hour; a failed read
// keeps the last.
func (l *boxChatGPTLatest) plan(grant appChatGPTGrant) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Since(l.read) > boxChatGPTModelsEvery {
		if models, err := chatGPTModels(grant); err == nil {
			l.models = models
		}
		l.read = time.Now()
	}
	return l.models
}

// boxChatGPTRefusal says what a refused call means for the role: "signin"
// when the sign-in doesn't work, "limit" when the plan's usage limit is
// reached, "other" for anything else that failed, and "" for success. A
// 429 is read for the plan's limit; a short rate limit is retried, not a
// reason to fall back.
func boxChatGPTRefusal(response *http.Response) string {
	switch {
	case response.StatusCode < 400:
		return ""
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return "signin"
	case response.StatusCode == http.StatusTooManyRequests:
		body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
		response.Body.Close()
		response.Body = io.NopCloser(bytes.NewReader(body))
		if bytes.Contains(body, []byte("usage_limit")) || bytes.Contains(body, []byte("usage_not_included")) {
			return "limit"
		}
		return "other"
	}
	return "other"
}

// openRouterAskCost asks OpenRouter to say what a model call cost, in its
// answer's usage, when the caller didn't: hi adds the cost up from the
// answers (appCostReader), and Hindsight, for one, never asks, so its
// calls counted as free.
func openRouterAskCost(r *http.Request) {
	if r.Method != http.MethodPost || r.Body == nil || !strings.HasSuffix(r.URL.Path, "/chat/completions") && !strings.HasSuffix(r.URL.Path, "/responses") {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	r.Body.Close()
	var fields map[string]json.RawMessage
	if err == nil && json.Unmarshal(body, &fields) == nil {
		if _, asked := fields["usage"]; !asked {
			fields["usage"] = json.RawMessage(`{"include":true}`)
			if changed, err := json.Marshal(fields); err == nil {
				body = changed
			}
		}
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	r.Header.Set("Content-Length", strconv.Itoa(len(body)))
}

// readDotEnvValue reads one KEY=value from a .env file.
func readDotEnvValue(path, key string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%s can't be read: %w", path, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		name, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(name) != key {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		if value != "" {
			return value, nil
		}
	}
	return "", fmt.Errorf("no %s in %s", key, path)
}

func readBoxClaudeToken(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("the Claude sign-in can't be read: %w", err)
	}
	text := strings.TrimSpace(string(data))
	if !strings.HasPrefix(text, "{") {
		if text == "" {
			return "", errors.New("the Claude token file is empty")
		}
		return text, nil
	}
	var credentials struct {
		ClaudeAiOauth struct {
			AccessToken string `json:"accessToken"`
			ExpiresAt   int64  `json:"expiresAt"`
		} `json:"claudeAiOauth"`
	}
	if err := json.Unmarshal(data, &credentials); err != nil || credentials.ClaudeAiOauth.AccessToken == "" {
		return "", errors.New("no Claude sign-in in the credentials file; run claude on the host and sign in")
	}
	if expires := credentials.ClaudeAiOauth.ExpiresAt; expires > 0 && time.Now().UnixMilli() > expires {
		return credentials.ClaudeAiOauth.AccessToken, errors.New("the host's Claude sign-in has expired; run claude once on the host, or store a long-lived token with hi agent token claude")
	}
	return credentials.ClaudeAiOauth.AccessToken, nil
}

// boxReadLines reads a small text file as lines, for logs.
func boxReadLines(path string, last int) []string {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	var lines []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if len(lines) > last {
		lines = lines[len(lines)-last:]
	}
	return lines
}
