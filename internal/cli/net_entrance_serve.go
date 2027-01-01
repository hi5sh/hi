package cli

// hi net entrance __serve, the entrances' service (hi-entrance.service):
// a listener for each of the machine's entrances, which finds the app by
// the name a request asks for and passes it to the app's entrance socket
// (app_entrance.go). It reads which apps are on which entrance every few
// seconds; a change of the entrances themselves restarts it
// (netEntranceApplyUnit).

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// netEntranceRefresh is how often the service reads the apps again.
const netEntranceRefresh = 10 * time.Second

// netEntranceRoute is where a name leads through an entrance.
type netEntranceRoute struct {
	App, Address string
}

// netEntranceTable is each entrance's names: entrance → name → route.
type netEntranceTable map[string]map[string]netEntranceRoute

// netEntranceRoutes reads the machine's apps: the names each entrance
// finds them by. Two apps with one name: the first, by name, keeps it.
func netEntranceRoutes() netEntranceTable {
	table := netEntranceTable{}
	for _, app := range machineAppNames() {
		config, err := loadApp(app)
		if err != nil {
			continue
		}
		for entrance, use := range config.Entrances {
			if table[entrance] == nil {
				table[entrance] = map[string]netEntranceRoute{}
			}
			for _, address := range appEntranceAddresses(use) {
				for _, name := range appEntranceNames(config, address) {
					name = strings.ToLower(strings.TrimSuffix(name, "."))
					if _, taken := table[entrance][name]; !taken {
						table[entrance][name] = netEntranceRoute{App: app, Address: address}
					}
				}
			}
		}
	}
	return table
}

// netEntranceServer is the service's state: the routes, and the domain's
// certificate.
type netEntranceServer struct {
	routes atomic.Pointer[netEntranceTable]
	certs  appHTTPSCerts
	// certificate answers TLS handshakes: the domain's, from certs, when
	// nil; tests give their own.
	certificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	log         io.Writer
	logMu       sync.Mutex
}

func (s *netEntranceServer) refresh() {
	table := netEntranceRoutes()
	s.routes.Store(&table)
}

func (s *netEntranceServer) route(entrance, host string) (netEntranceRoute, bool) {
	table := s.routes.Load()
	if table == nil {
		return netEntranceRoute{}, false
	}
	route, ok := (*table)[entrance][host]
	return route, ok
}

// keepCertificate has the domain's certificate, as the apps' services do,
// every minute.
func (s *netEntranceServer) keepCertificate(ctx context.Context, stderr io.Writer) {
	for {
		if domain, ok := loadHiDomain(); !ok {
			s.certs.forget()
		} else if dns, err := domain.provider(); err != nil {
			fmt.Fprintf(stderr, "hi: the domain's DNS provider: %v\n", err)
		} else if _, err := s.certs.ensure(ctx, domain, dns); err != nil {
			fmt.Fprintf(stderr, "hi: %v\n", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

func netEntranceServe(stdout, stderr io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	entrances := loadAppsSettings().Entrances
	server := &netEntranceServer{log: stdout}
	server.refresh()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(netEntranceRefresh):
				server.refresh()
			}
		}
	}()
	needCert := false
	for _, entrance := range entrances {
		needCert = needCert || entrance.tls() == netEntranceTLSDomain
	}
	if needCert {
		go server.keepCertificate(ctx, stderr)
		go server.certs.keepChatApps(ctx, func(format string, args ...any) { fmt.Fprintf(stderr, "hi: "+format+"\n", args...) })
	}
	var servers []*http.Server
	errs := make(chan error, 2*len(entrances)+1)
	for _, entrance := range entrances {
		listeners, err := server.listen(entrance, stderr)
		if err != nil {
			for _, open := range servers {
				open.Close()
			}
			return fmt.Errorf("entrance %s: %w", entrance.Name, err)
		}
		for _, l := range listeners {
			srv := &http.Server{Handler: l.handler, ReadHeaderTimeout: 20 * time.Second, IdleTimeout: 2 * time.Minute}
			servers = append(servers, srv)
			go func(listener net.Listener) {
				if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
					errs <- fmt.Errorf("entrance %s: %w", entrance.Name, err)
				}
			}(l.listener)
		}
		fmt.Fprintf(stdout, "Entrance %s answers at %s.\n", entrance.Name, netEntranceWhere(entrance))
	}
	if len(entrances) == 0 {
		fmt.Fprintln(stdout, "The machine has no entrances (hi net entrance add); waiting.")
	}
	var err error
	select {
	case <-ctx.Done():
	case err = <-errs:
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, srv := range servers {
		srv.Shutdown(shutdown)
	}
	return err
}

// netEntranceListener is one listener of an entrance and what answers it.
type netEntranceListener struct {
	listener net.Listener
	handler  http.Handler
}

// listen opens an entrance: its port, with TLS or not, and with the
// domain's certificate, port 80 on the same address too, sending people
// on to https, when the machine lets hi take it.
func (s *netEntranceServer) listen(entrance netEntrance, stderr io.Writer) ([]netEntranceListener, error) {
	address, err := netEntranceAddress(entrance.Listen)
	if err != nil {
		return nil, err
	}
	raw, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	allowed := netExposePrefixes(entrance.Allow)
	var main net.Listener = netEntranceAllowListener{Listener: raw, allowed: allowed}
	if entrance.tls() == netEntranceTLSDomain {
		certificate := s.certificate
		if certificate == nil {
			certificate = s.certs.getCertificate
		}
		main = tls.NewListener(main, &tls.Config{GetCertificate: certificate, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}})
	}
	listeners := []netEntranceListener{{listener: main, handler: s.handler(entrance)}}
	if entrance.tls() == netEntranceTLSDomain && entrance.port() == 443 && netEntranceUnprivilegedStart() <= 80 {
		host, _, _ := net.SplitHostPort(address)
		if plain, err := net.Listen("tcp", net.JoinHostPort(host, "80")); err != nil {
			fmt.Fprintf(stderr, "hi: entrance %s: port 80, which sends people on to https: %v\n", entrance.Name, err)
		} else {
			listeners = append(listeners, netEntranceListener{listener: netEntranceAllowListener{Listener: plain, allowed: allowed}, handler: http.HandlerFunc(netEntranceToHTTPS)})
		}
	}
	return listeners, nil
}

// netEntranceToHTTPS sends a plain http request on to https.
func netEntranceToHTTPS(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusMovedPermanently)
}

// netEntranceAllowListener closes connections from outside the allowed
// networks at once; none allowed is any.
type netEntranceAllowListener struct {
	net.Listener
	allowed []netip.Prefix
}

func (l netEntranceAllowListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil || len(l.allowed) == 0 || netEntranceAllowed(conn.RemoteAddr(), l.allowed) {
			return conn, err
		}
		conn.Close()
	}
}

func netEntranceAllowed(addr net.Addr, allowed []netip.Prefix) bool {
	ip := netEntranceIP(addr.String())
	for _, prefix := range allowed {
		if ip.IsValid() && prefix.Contains(ip) {
			return true
		}
	}
	return false
}

// netEntranceIP is the address in host:port, or in an address alone.
func netEntranceIP(hostPort string) netip.Addr {
	host, _, err := net.SplitHostPort(hostPort)
	if err != nil {
		host = hostPort
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return netip.Addr{}
	}
	return ip.Unmap()
}

// netEntranceClient is the visitor's address and whether they came over
// https: the connection's, or, from a proxy the entrance trusts, what the
// proxy says. X-Forwarded-For is read from its end: the first address
// that isn't a trusted proxy is the visitor.
func netEntranceClient(r *http.Request, trusted []netip.Prefix) (netip.Addr, bool) {
	ip := netEntranceIP(r.RemoteAddr)
	https := r.TLS != nil
	isTrusted := func(ip netip.Addr) bool {
		for _, prefix := range trusted {
			if ip.IsValid() && prefix.Contains(ip) {
				return true
			}
		}
		return false
	}
	if !isTrusted(ip) {
		return ip, https
	}
	https = https || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop := netEntranceIP(hops[i])
		if !hop.IsValid() {
			break
		}
		ip = hop
		if !isTrusted(hop) {
			break
		}
	}
	return ip, https
}

// handler finds the app a request asks for and passes the request to its
// service, with the entrance's name and gate, the visitor's address, and
// whether they came over https.
func (s *netEntranceServer) handler(entrance netEntrance) http.Handler {
	trusted := netExposePrefixes(entrance.TrustProxy)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		client, https := netEntranceClient(r, trusted)
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			s.logMu.Lock()
			fmt.Fprintf(s.log, "%s %s %-6s %s%s %d %d ms\n", entrance.Name, client, r.Method, host, clipPath(r.URL.Path), recorder.status, time.Since(started).Milliseconds())
			s.logMu.Unlock()
		}()
		if r.TLS != nil && r.TLS.ServerName != "" && !strings.EqualFold(r.TLS.ServerName, host) {
			// A connection made for one name is for that name only.
			http.Error(recorder, "hi: this connection is for "+r.TLS.ServerName, http.StatusMisdirectedRequest)
			return
		}
		if agencies := agencyEntranceName(entrance.Name, host); agencies || chatEntranceName(entrance.Name, host) {
			// The org's chat (chat_reach.go), over https as browsers want.
			if !https && !(entrance.HTTPS && entrance.tls() == netEntranceTLSNone) {
				http.Error(recorder, "This page needs https.", http.StatusForbidden)
				return
			}
			if agencies {
				pageProxy(agencyPageSocket(), "Agencies aren't up at this moment.", client.String(), "https").ServeHTTP(recorder, r)
				return
			}
			chatProxy(client.String(), "https").ServeHTTP(recorder, r)
			return
		}
		route, ok := s.route(entrance.Name, host)
		if !ok {
			recorder.Header().Set("Content-Type", "text/html; charset=utf-8")
			recorder.WriteHeader(http.StatusMisdirectedRequest)
			io.WriteString(recorder, netEntranceNothingPage)
			return
		}
		// --https: the proxy in front ends TLS.
		proto := "http"
		if https || entrance.HTTPS && entrance.tls() == netEntranceTLSNone {
			proto = "https"
		}
		socket := appEntranceSocket(route.App)
		proxy := &httputil.ReverseProxy{
			Rewrite: func(out *httputil.ProxyRequest) {
				out.SetURL(&url.URL{Scheme: "http", Host: "entrance"})
				out.Out.Host = out.In.Host
				for _, header := range append(appEntranceHeaders, "X-Forwarded-For", "X-Forwarded-Proto", "X-Forwarded-Host", "Forwarded", "X-Real-Ip") {
					out.Out.Header.Del(header)
				}
				out.Out.Header.Set(appEntranceHeader, entrance.Name)
				out.Out.Header.Set(appEntranceAddressHeader, route.Address)
				out.Out.Header.Set(appEntranceGateHeader, entrance.gate())
				out.Out.Header.Set(appEntranceProtoHeader, proto)
				if client.IsValid() {
					out.Out.Header.Set(appEntranceClientHeader, client.String())
				}
			},
			Transport: netExposeSocketTransport(socket),
			ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusBadGateway)
				fmt.Fprintf(w, netEntranceDownPage, route.App)
			},
			FlushInterval: -1,
		}
		proxy.ServeHTTP(recorder, r)
	})
}

const netEntranceNothingPage = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>Nothing here</title><body style="font-family:system-ui,sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem">
<h1>Nothing here</h1><p>No app on this machine has this name on this entrance. Check the address, or ask the app's owners.</p></body>`

const netEntranceDownPage = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>Starting</title><body style="font-family:system-ui,sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem">
<h1>The app doesn't answer</h1><p>App %s isn't running, or is starting. Try again in a minute.</p></body>`
