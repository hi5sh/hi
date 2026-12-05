package cli

import (
	"crypto/subtle"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// The relay in front of an exposed service: the key, the link, the password.

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Unwrap lets http.ResponseController reach the hijacker for WebSockets.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// netExposePlainCookies takes Secure off the cookies a handler sets, for
// an address that is plain http.
func netExposePlainCookies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&plainCookieWriter{ResponseWriter: w}, r)
	})
}

type plainCookieWriter struct {
	http.ResponseWriter
	done bool
}

func (w *plainCookieWriter) plain() {
	if w.done {
		return
	}
	w.done = true
	cookies := w.Header()["Set-Cookie"]
	for i, cookie := range cookies {
		parts := strings.Split(cookie, ";")
		kept := parts[:0]
		for _, part := range parts {
			if !strings.EqualFold(strings.TrimSpace(part), "Secure") {
				kept = append(kept, part)
			}
		}
		cookies[i] = strings.Join(kept, ";")
	}
}

func (w *plainCookieWriter) WriteHeader(status int) {
	w.plain()
	w.ResponseWriter.WriteHeader(status)
}

func (w *plainCookieWriter) Write(data []byte) (int, error) {
	w.plain()
	return w.ResponseWriter.Write(data)
}

func (w *plainCookieWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Unwrap lets http.ResponseController reach the hijacker for WebSockets.
func (w *plainCookieWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

const (
	netExposeKeyParam  = "hi_key"
	netExposeKeyCookie = "hi_expose_key"
)

// newNetExposeRelayTo passes requests to the local service, which may
// move, keeping the Host header the browser sent, and logs one line per
// request. With a key, as for --link, a request gets through with the key
// from the link, a cookie, or a Bearer header: the link's key becomes a
// cookie that lasts until the exposure ends, and the browser is sent on to
// the address without it. helper adds hi's paths and script, when there is
// one, and sso a sign-in beside the key.
func newNetExposeRelayTo(target func() string, key string, expires time.Time, log io.Writer, helper *netExposeHelper, sso *netExposeSSO) http.Handler {
	var mu sync.Mutex
	matches := func(given string) bool {
		return given != "" && subtle.ConstantTimeCompare([]byte(given), []byte(key)) == 1
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		if key != "" && sso.callback(w, r) {
			return
		}
		if key != "" {
			query := r.URL.Query()
			fromLink := query.Get(netExposeKeyParam)
			cookie, _ := r.Cookie(netExposeKeyCookie)
			bearer, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			switch {
			case matches(fromLink):
				http.SetCookie(w, &http.Cookie{Name: netExposeKeyCookie, Value: key, Path: "/", Expires: expires,
					Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
				query.Del(netExposeKeyParam)
				clean := *r.URL
				clean.RawQuery = query.Encode()
				if r.Method == http.MethodGet || r.Method == http.MethodHead {
					w.Header().Set("Referrer-Policy", "no-referrer")
					http.Redirect(w, r, netExposeLocalTarget(clean), http.StatusSeeOther)
					return
				}
				r.URL = &clean
			case cookie != nil && matches(cookie.Value), matches(bearer):
			case sso.signedIn(r):
			default:
				if sso.start(w, r) {
					return
				}
				if !netExposeIsProbe(r) {
					mu.Lock()
					fmt.Fprintf(log, "%-6s %-40s %d  no key\n", r.Method, clipPath(r.URL.Path), http.StatusUnauthorized)
					mu.Unlock()
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusUnauthorized)
				io.WriteString(w, netExposeNoKeyPage)
				return
			}
			// The service sees neither the key nor its cookie; the app's own
			// Authorization, a bearer token or Basic, goes on.
			if matches(bearer) {
				r.Header.Del("Authorization")
			}
			netExposeDropCookie(r, netExposeKeyCookie)
			sso.drop(r)
		}
		if helper.signIn(recorder, r) {
			return
		}
		if netExposeIsProbe(r) {
			r = netExposeNoWait(r)
		}
		var handler http.Handler
		inject, framed := false, false
		if helper != nil {
			on := helper.on()
			if route := helper.route(r.URL.Path, on); route != nil {
				handler = route
			} else if helper.Inject != "" && (on && netExposePageLoad(r) || netExposeFrameLoad(r) && helper.framed()) {
				// A page in a frame gets the script whenever its route is
				// always served, the helper on or not: the dev page's
				// Preview points at its parts through it (hi_app_helper.md).
				inject, framed = true, netExposeFrameLoad(r)
				helper.prepare(r)
			}
		}
		upstream, _ := url.Parse(target())
		proxy := &httputil.ReverseProxy{
			Rewrite: func(out *httputil.ProxyRequest) {
				out.SetURL(upstream)
				out.Out.Host = out.In.Host
				out.SetXForwarded()
			},
			Transport: netExposeTransport,
			ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
				netExposeDown(w, r, upstream.Host+" on the exposing machine")
			},
			FlushInterval: -1,
		}
		// The app's use, with --usage: its requests, not hi's own paths.
		var use *usageEvent
		if handler == nil {
			handler = proxy
			if inject {
				proxy.ModifyResponse = func(response *http.Response) error { return helper.modify(response, framed) }
			}
			if helper != nil && helper.Usage != nil && !netExposeIsProbe(r) {
				seen := usageSee(recorder, r, helper.Plain)
				use = &seen
			}
		}
		handler.ServeHTTP(recorder, r)
		if use != nil {
			use.Status = recorder.status
			helper.Usage.add(*use)
		}
		if netExposeIsProbe(r) {
			return // hi's own check that the address works
		}
		mu.Lock()
		fmt.Fprintf(log, "%-6s %-40s %d  %d ms\n", r.Method, clipPath(r.URL.Path), recorder.status, time.Since(started).Milliseconds())
		mu.Unlock()
	})
}

const netExposeNoKeyPage = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>Link needed</title><body style="font-family:system-ui,sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem">
<h1>This page needs its link</h1><p>Open it with the whole link you were sent; the key is part of it.</p></body>`

// netExposeFollow is the target in a --follow file: the port written in
// it, read again whenever the file changes, or port until it has one.
func netExposeFollow(file, host string, port int) func() string {
	var mu sync.Mutex
	var seen os.FileInfo
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		if info, err := os.Stat(file); err == nil && (seen == nil || !info.ModTime().Equal(seen.ModTime()) || !os.SameFile(info, seen)) {
			if data, err := os.ReadFile(file); err == nil {
				if read, err := parsePort(strings.TrimSpace(string(data))); err == nil {
					port, seen = read, info
				}
			}
		}
		return "http://" + net.JoinHostPort(host, fmt.Sprint(port))
	}
}

// netExposeLocalTarget is where a redirect to the same page goes: its path
// and query on this address. A path of //evil.example/ is a redirect to
// evil.example for a browser, so the path starts with one slash.
func netExposeLocalTarget(u url.URL) string {
	target := "/" + strings.TrimLeft(u.EscapedPath(), "/\\")
	if u.RawQuery != "" {
		target += "?" + u.RawQuery
	}
	return target
}

// netExposeDropCookie removes one cookie from a request's Cookie header.
//
// The header is cut by hand, the rest kept byte for byte: Go's parser
// drops a cookie it doesn't read, such as prefs={"theme":"dark"}, and the
// app would never get it.
func netExposeDropCookie(r *http.Request, name string) {
	var kept []string
	for _, header := range r.Header.Values("Cookie") {
		for _, part := range strings.Split(header, ";") {
			key, _, _ := strings.Cut(strings.TrimSpace(part), "=")
			if strings.TrimSpace(part) != "" && strings.TrimSpace(key) != name {
				kept = append(kept, strings.TrimSpace(part))
			}
		}
	}
	r.Header.Del("Cookie")
	if len(kept) > 0 {
		r.Header.Set("Cookie", strings.Join(kept, "; "))
	}
}

func clipPath(path string) string {
	return clipRunes(path, 40)
}
