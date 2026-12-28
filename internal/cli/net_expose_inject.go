package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
)

// An exposure can add a script to the pages it relays and serve a path
// prefix from a socket instead of the service: --inject, --route, and
// --inject-if. hi app uses them to put its helper, a chat with the lead,
// into every page of a team's app whatever it is written in, without the
// app holding any of it (docs/specs/approved/hi_app_helper.md).

// netExposeInjectScan is how much of a page the relay reads looking for
// where the script goes; a page with no <head>, <body>, or <html> that far
// is passed on as it is.
const netExposeInjectScan = 64 << 10

// A person's own key to the routes: a link with hi_user=<key> leaves it in
// a cookie only the routes' paths get, and the relay hands it to the
// socket as X-Hi-User. The service never sees it, and the page's scripts
// can't read it (docs/specs/approved/hi_app_helper_signin.md).
const (
	netExposeUserParam  = "hi_user"
	netExposeUserCookie = "hi_user"
	netExposeUserHeader = "X-Hi-User"
	netExposeUserLasts  = 14 * 24 * time.Hour
)

// A visitor's key, for people who aren't signed in: the routes set it in a
// cookie of their own, and the relay hands it to the socket as
// X-Hi-Visitor, as it does a person's key. hi app uses it to show
// feedback's answers to whoever sent it.
const (
	netExposeVisitorCookie = "hi_visitor"
	netExposeVisitorHeader = "X-Hi-Visitor"
)

// netExposePlainHeader tells the routes a request came over plain HTTP,
// through a team's internal relay, so their cookies can't be Secure ones
// (hi_app_internal.md). Only the relay sets it.
const netExposePlainHeader = "X-Hi-Plain"

var netExposeUserKey = regexp.MustCompile(`^[A-Za-z0-9_-]{20,100}$`)

// netExposeRoute serves the paths under Prefix, or Prefix alone when it
// doesn't end in /, from a socket: while
// --inject-if's file exists, or Always.
type netExposeRoute struct {
	Prefix string `json:"prefix"`
	Socket string `json:"socket"`
	Always bool   `json:"always,omitempty"`
}

// netExposeHelper is what an exposure adds to the service; nil adds
// nothing.
type netExposeHelper struct {
	Routes   []netExposeRoute
	Inject   string // the script's URL
	First    string // one that runs before the page's own, in frames; or ""
	InjectIf string // inject and route only while this file exists; "" always
	// Plain is a relay on plain HTTP, a team's internal one: its cookies
	// aren't Secure, or the browser wouldn't keep them.
	Plain bool
	// Users says the app's sign-in is on, and Who is the person a key
	// lets in, for the app (hi app users; signIn).
	Users func() bool
	Who   func(key string) (netExposeIdentity, bool)
	// Usage counts the requests to the service, when set (app_usage.go).
	Usage *usageCounter
	log   func(format string, args ...any)
}

func newNetExposeHelper(options netExposeOptions, log func(string, ...any)) *netExposeHelper {
	if len(options.Routes) == 0 && options.Inject == "" && options.Usage == "" {
		return nil
	}
	helper := &netExposeHelper{Routes: options.Routes, Inject: options.Inject, InjectIf: options.InjectIf, log: log}
	if options.Usage != "" {
		helper.Usage = newUsageCounter(options.Usage)
	}
	return helper
}

// parseNetExposeRoute reads --route <prefix>=unix:<socket>.
func parseNetExposeRoute(text string) (netExposeRoute, error) {
	prefix, target, ok := strings.Cut(text, "=")
	socket, isUnix := strings.CutPrefix(target, "unix:")
	// A path of its own is a file, such as /llms.txt: /__hi is a /__hi/
	// that lost its slash.
	file := !strings.HasSuffix(prefix, "/") && strings.Contains(path.Base(prefix), ".")
	if !ok || !isUnix || socket == "" || !strings.HasPrefix(prefix, "/") || !strings.HasSuffix(prefix, "/") && !file {
		return netExposeRoute{}, fmt.Errorf("--route takes /prefix/=unix:<socket>, or /file=unix:<socket> for one path, not %q", text)
	}
	return netExposeRoute{Prefix: prefix, Socket: socket}, nil
}

// on says whether the helper is on now: --inject-if's file is read on
// every request, so turning it off takes effect on the next page.
func (h *netExposeHelper) on() bool {
	if h == nil {
		return false
	}
	if h.InjectIf == "" {
		return true
	}
	_, err := os.Stat(h.InjectIf)
	return err == nil
}

// signIn handles a link's hi_user: the key goes into a cookie for each
// route, and one for the whole address, and the browser on to the address
// without it. While the app's sign-in is on (Users), a request for the
// app needs a key that still lets its person in: the app gets who they
// are, and anyone else the sign-in page. It says whether it answered the
// request.
func (h *netExposeHelper) signIn(w http.ResponseWriter, r *http.Request) bool {
	// Only the relay says who someone is: to the routes, the key, and to
	// the app, the person.
	r.Header.Del(netExposeUserHeader)
	r.Header.Del(netExposeVisitorHeader)
	r.Header.Del(netExposePlainHeader)
	for _, header := range netExposeIdentityHeaders {
		r.Header.Del(header)
	}
	if h == nil || len(h.Routes) == 0 {
		return false
	}
	// Only to a route that will answer: a path that only starts like one
	// (/llms.txt/x), or a route that is off, goes to the app, which must
	// never see a person's key.
	served := h.route(r.URL.Path, h.on()) != nil
	for cookieName, header := range map[string]string{netExposeUserCookie: netExposeUserHeader, netExposeVisitorCookie: netExposeVisitorHeader} {
		if cookie, err := r.Cookie(cookieName); err == nil && netExposeUserKey.MatchString(cookie.Value) && served {
			r.Header.Set(header, cookie.Value)
		}
		netExposeDropCookie(r, cookieName)
	}
	appKey := ""
	if cookie, err := r.Cookie(netExposeAppCookie); err == nil && netExposeUserKey.MatchString(cookie.Value) {
		appKey = cookie.Value
		if served && h.Users != nil && r.Header.Get(netExposeUserHeader) == "" {
			// The same person's key: hi's routes know them by it too.
			r.Header.Set(netExposeUserHeader, appKey)
		}
	}
	netExposeDropCookie(r, netExposeAppCookie)
	query := r.URL.Query()
	if query.Has(netExposeUserParam) {
		if key := query.Get(netExposeUserParam); netExposeUserKey.MatchString(key) {
			for _, route := range h.Routes {
				http.SetCookie(w, &http.Cookie{Name: netExposeUserCookie, Value: key, Path: route.Prefix, MaxAge: int(netExposeUserLasts / time.Second),
					Secure: !h.Plain, HttpOnly: true, SameSite: http.SameSiteStrictMode})
			}
			if h.Users != nil {
				// The app's, on a relay that signs in to it: Lax, so a link
				// to a page from Slack or an email opens signed in.
				http.SetCookie(w, &http.Cookie{Name: netExposeAppCookie, Value: key, Path: "/", MaxAge: int(netExposeUserLasts / time.Second),
					Secure: !h.Plain, HttpOnly: true, SameSite: http.SameSiteLaxMode})
				appKey = key
			}
		}
		query.Del(netExposeUserParam)
		clean := *r.URL
		clean.RawQuery = query.Encode()
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, netExposeLocalTarget(clean), http.StatusSeeOther)
			return true
		}
		r.URL = &clean
	}
	// With the sign-in on, hi's own paths (the helper, /docs/) are behind
	// it too, all but the sign-in's.
	if h.Users == nil || !h.Users() || netExposeSignInRoute(r.URL.Path) {
		return false
	}
	return h.gate(w, r, appKey)
}

// netExposeSignInRoute says a path is the sign-in's own, which answers
// people not signed in: its page, signing out, and the link by Slack or
// email it asks for.
func netExposeSignInRoute(path string) bool {
	switch {
	case path == netExposeSignInPath, path == netExposeSignOutPath, path == appHelperPrefix+"api/email", path == appHelperPrefix+"email":
		return true
	}
	return strings.HasPrefix(path, appHelperPrefix+"api/email/")
}

// The app's sign-in (docs/specs/approved/hi_app_users.md): the cookie
// with the person's key for the whole address, and the headers that tell
// the app who they are. The relay removes these headers from every
// request it gets, so only it sets them.
const (
	netExposeAppCookie    = "hi_app"
	netExposeEmailHeader  = "X-Hi-Email"
	netExposeNameHeader   = "X-Hi-Name" // URL-encoded UTF-8
	netExposeGroupsHeader = "X-Hi-Groups"
	netExposeLevelHeader  = "X-Hi-Level"
	netExposeSignInPath   = appHelperPrefix + "sign-in"
	netExposeSignOutPath  = appHelperPrefix + "sign-out"
)

var netExposeIdentityHeaders = []string{netExposeEmailHeader, netExposeNameHeader, netExposeGroupsHeader, netExposeLevelHeader}

// netExposeIdentity is who a key's person is, for the app.
type netExposeIdentity struct {
	Email  string
	Name   string
	Groups []string // their Slack user groups' handles
	Level  string   // owner, developer, contributor, or user
}

// gate lets a request through to the app with its person's identity, or
// answers it: a page load goes to the sign-in page, anything else gets
// 401.
func (h *netExposeHelper) gate(w http.ResponseWriter, r *http.Request, key string) bool {
	if key != "" && h.Who != nil {
		if who, ok := h.Who(key); ok {
			r.Header.Set(netExposeEmailHeader, who.Email)
			r.Header.Set(netExposeNameHeader, url.PathEscape(who.Name))
			r.Header.Set(netExposeGroupsHeader, strings.Join(who.Groups, ","))
			r.Header.Set(netExposeLevelHeader, who.Level)
			return false
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	if netExposePageLoad(r) || netExposeFrameLoad(r) {
		http.Redirect(w, r, netExposeSignInPath+"?"+url.Values{"next": {netExposeLocalTarget(*r.URL)}}.Encode(), http.StatusSeeOther)
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Hi-Sign-In", netExposeSignInPath)
	w.WriteHeader(http.StatusUnauthorized)
	io.WriteString(w, `{"error":"sign in first: open the app's address in a browser"}`+"\n")
	return true
}

// route is the handler for a path under one of the routes, or nil; on
// says whether the helper is.
func (h *netExposeHelper) route(path string, on bool) http.Handler {
	for _, route := range h.Routes {
		if !on && !route.Always {
			continue
		}
		if path+"/" == route.Prefix {
			// /docs is /docs/: people type an address without its slash.
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				target := *r.URL
				target.Path = route.Prefix
				http.Redirect(w, r, target.RequestURI(), http.StatusMovedPermanently)
			})
		}
		// A prefix that ends in / takes the paths under it; one that doesn't,
		// such as /llms.txt, only itself.
		if strings.HasSuffix(route.Prefix, "/") && strings.HasPrefix(path, route.Prefix) || path == route.Prefix {
			socket := route.Socket
			upstream, _ := url.Parse("http://helper")
			return &httputil.ReverseProxy{
				Rewrite: func(out *httputil.ProxyRequest) {
					out.SetURL(upstream)
					out.SetXForwarded()
					// The app's cookies are the app's. The person's key, when
					// there is one, came out of them as X-Hi-User, and the
					// visitor's as X-Hi-Visitor (signIn).
					out.Out.Header.Del("Cookie")
					if h.Plain {
						out.Out.Header.Set(netExposePlainHeader, "1")
					}
				},
				Transport: netExposeSocketTransport(socket),
				ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
					netExposeDown(w, r, socket)
				},
				FlushInterval: -1,
			}
		}
	}
	return nil
}

// netExposePageLoad says whether a request is the browser loading a page,
// at the top: not a fragment the page fetches (htmx, Turbo, fetch), and not
// a page in an iframe.
//
// Browsers send Sec-Fetch-Dest only to HTTPS addresses. On plain HTTP, a
// team's internal address, a page load is what asks for HTML first, as a
// browser's navigation does and fetch doesn't, without a fragment
// library's header; a page in an iframe looks the same there.
func netExposePageLoad(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" {
		return dest == "document"
	}
	for _, fragment := range []string{"HX-Request", "Turbo-Frame", "X-Requested-With"} {
		if r.Header.Get(fragment) != "" {
			return false
		}
	}
	return strings.HasPrefix(r.Header.Get("Accept"), "text/html")
}

// netExposeFrameLoad says whether a request is a page loading in an
// iframe. Browsers say so only to HTTPS addresses (Sec-Fetch-Dest).
func netExposeFrameLoad(r *http.Request) bool {
	return r.Method == http.MethodGet && r.Header.Get("Sec-Fetch-Dest") == "iframe"
}

// framed says whether the script goes into pages in frames too: when its
// own path is served whatever --inject-if says (--route-always), which is
// how hi app's relays mark a script that knows to stay quiet there.
func (h *netExposeHelper) framed() bool {
	if h == nil || h.Inject == "" {
		return false
	}
	script, _, _ := strings.Cut(h.Inject, "?")
	return h.route(script, false) != nil
}

// prepare readies a page load for the script: the service answers it
// uncompressed, so the relay can find where the script goes. ("identity"
// rather than no header, which Go's transport would fill with gzip.) And
// whole: a browser's copy may be from before the script went in (a page
// in a frame got none before v2.6.234), and a 304 would keep it.
func (h *netExposeHelper) prepare(r *http.Request) {
	r.Header.Set("Accept-Encoding", "identity")
	for _, name := range []string{"If-None-Match", "If-Modified-Since", "If-Range", "If-Match", "If-Unmodified-Since"} {
		r.Header.Del(name)
	}
}

// modify adds the script to a page: right after <head>, else before
// <body>, else after <html> or the doctype. In a page in a frame the tag
// says so, data-hi-frame: there the script only answers the dev page's
// Preview, with no button, the helper on or off.
func (h *netExposeHelper) modify(response *http.Response, framed bool) error {
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(strings.ToLower(response.Header.Get("Content-Type")), "text/html") {
		return nil
	}
	if encoding := response.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		return nil // compressed anyway; left as it is
	}
	nonce := ""
	if policy := response.Header.Get("Content-Security-Policy"); policy != "" {
		var changed string
		changed, nonce = netExposeCSP(policy)
		response.Header.Set("Content-Security-Policy", changed)
	}
	end := `></script>`
	if nonce != "" {
		end = ` nonce="` + htmlAttribute(nonce) + `"` + end
	}
	tag := `<script src="` + htmlAttribute(h.Inject) + `" defer`
	if framed {
		tag += ` data-hi-frame`
	}
	tag += end
	if framed && h.First != "" {
		tag = `<script src="` + htmlAttribute(h.First) + `"` + end + tag
	}
	path := response.Request.URL.Path
	response.Body = &netExposeInjector{source: response.Body, tag: []byte(tag), missed: func() {
		if h.log != nil {
			h.log("hi: no <head>, <body>, or <html> in the first %d KB of %s; it has no helper", netExposeInjectScan>>10, clipPath(path))
		}
	}}
	response.ContentLength = -1
	response.Header.Del("Content-Length")
	// The page isn't the service's any more: its validators would let the
	// browser keep a copy with the script, or without it, when the helper
	// changes and the service's page doesn't.
	response.Header.Del("ETag")
	response.Header.Del("Last-Modified")
	return nil
}

func htmlAttribute(text string) string {
	return strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;").Replace(text)
}

// netExposeInjector streams a page with the script added. It holds the
// page back only until it knows where the script goes.
type netExposeInjector struct {
	source  io.ReadCloser
	tag     []byte
	missed  func()
	pending []byte // what is read but not yet passed on
	done    bool   // the script is in, or won't be: pass the rest through
	eof     bool
}

func (n *netExposeInjector) Read(p []byte) (int, error) {
	for !n.done {
		if at, ok := netExposeInjectAt(n.pending, n.eof || len(n.pending) >= netExposeInjectScan); ok {
			n.pending = append(n.pending[:at:at], append(append([]byte{}, n.tag...), n.pending[at:]...)...)
			n.done = true
			break
		}
		if n.eof || len(n.pending) >= netExposeInjectScan {
			if n.missed != nil {
				n.missed()
			}
			n.done = true
			break
		}
		buffer := make([]byte, 16<<10)
		read, err := n.source.Read(buffer)
		n.pending = append(n.pending, buffer[:read]...)
		if errors.Is(err, io.EOF) {
			n.eof = true
		} else if err != nil {
			return 0, err
		}
	}
	if len(n.pending) > 0 {
		copied := copy(p, n.pending)
		n.pending = n.pending[copied:]
		return copied, nil
	}
	if n.eof {
		return 0, io.EOF
	}
	return n.source.Read(p)
}

func (n *netExposeInjector) Close() error { return n.source.Close() }

var (
	netExposeHeadTag    = regexp.MustCompile(`(?i)<head(\s[^>]*)?>`)
	netExposeBodyTag    = regexp.MustCompile(`(?i)<body[\s>]`)
	netExposeHTMLTag    = regexp.MustCompile(`(?i)<html(\s[^>]*)?>`)
	netExposeDoctypeTag = regexp.MustCompile(`(?i)<!doctype[^>]*>`)
)

// netExposeInjectAt is where the script goes in the start of a page. Until
// final, only <head> and <body> count: <head> may still come after <html>.
func netExposeInjectAt(page []byte, final bool) (int, bool) {
	if match := netExposeHeadTag.FindIndex(page); match != nil {
		return match[1], true
	}
	if match := netExposeBodyTag.FindIndex(page); match != nil {
		return match[0], true
	}
	if !final {
		return 0, false
	}
	for _, tag := range []*regexp.Regexp{netExposeHTMLTag, netExposeDoctypeTag} {
		if match := tag.FindIndex(page); match != nil {
			return match[1], true
		}
	}
	return 0, false
}

// netExposeCSP lets a page's Content-Security-Policy load the script from
// the page's own address and reach its API there, and returns the policy's
// nonce for the script tag when it uses one.
func netExposeCSP(policy string) (string, string) {
	directives := strings.Split(policy, ";")
	names := map[string]int{}
	for i, directive := range directives {
		fields := strings.Fields(directive)
		if len(fields) > 0 {
			names[strings.ToLower(fields[0])] = i
		}
	}
	nonce := ""
	for _, name := range []string{"script-src-elem", "script-src", "default-src"} {
		if i, ok := names[name]; ok && nonce == "" {
			for _, source := range strings.Fields(directives[i]) {
				if value, ok := strings.CutPrefix(source, "'nonce-"); ok {
					nonce = strings.TrimSuffix(value, "'")
					break
				}
			}
		}
	}
	allow := func(i int) {
		fields := strings.Fields(directives[i])
		kept := fields[:1]
		for _, source := range fields[1:] {
			if source == "'self'" {
				return
			}
			if source != "'none'" {
				kept = append(kept, source)
			}
		}
		directives[i] = " " + strings.Join(append(kept, "'self'"), " ")
	}
	for _, name := range []string{"script-src", "script-src-elem", "connect-src"} {
		if i, ok := names[name]; ok {
			allow(i)
		}
	}
	// Without script-src or connect-src, default-src rules them.
	_, script := names["script-src"]
	_, connect := names["connect-src"]
	if i, ok := names["default-src"]; ok && (!script || !connect) {
		allow(i)
	}
	return strings.TrimSpace(strings.Join(directives, ";")), nonce
}

// netExposeSocketTransports are the routes' transports, one a socket: a
// new one each request kept each one's idle connection, and its
// goroutines on both ends, until the process ended.
var netExposeSocketTransports = struct {
	sync.Mutex
	bySocket map[string]*http.Transport
}{bySocket: map[string]*http.Transport{}}

func netExposeSocketTransport(socket string) *http.Transport {
	netExposeSocketTransports.Lock()
	defer netExposeSocketTransports.Unlock()
	if transport := netExposeSocketTransports.bySocket[socket]; transport != nil {
		return transport
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return netExposeDial(ctx, "unix", socket)
		},
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     90 * time.Second,
	}
	netExposeSocketTransports.bySocket[socket] = transport
	return transport
}
