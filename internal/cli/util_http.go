package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// Sockets hi's own processes talk on: a file in a folder only the
// machine's user opens.

// unixPathMost is how long the name of a socket may be.
const unixPathMost = 103

// listenUnix opens a socket at path, in place of one a process that is
// gone left there, for the machine's user alone.
func listenUnix(path string) (net.Listener, error) {
	os.Remove(path)
	address := path
	if len(path) > unixPathMost {
		// Linux takes no longer name. Its folder, once open, has a short one.
		dir, err := os.Open(filepath.Dir(path))
		if err != nil {
			return nil, err
		}
		defer dir.Close()
		address = fmt.Sprintf("/proc/self/fd/%d/%s", dir.Fd(), filepath.Base(path))
	}
	listener, err := net.Listen("unix", address)
	if err != nil {
		return nil, err
	}
	if address != path {
		listener.(*net.UnixListener).SetUnlinkOnClose(false) // that name is gone by then
	}
	if err := os.Chmod(path, 0o600); err != nil {
		listener.Close()
		return nil, err
	}
	return listener, nil
}

// unixTransport sends each request to the socket, whatever host its
// address names.
func unixTransport(socket string) *http.Transport {
	return &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
}

// unixHTTPClient calls a service on its socket. A timeout of 0 is none:
// the request's context ends the call.
func unixHTTPClient(socket string, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: unixTransport(socket)}
}

// unixHTTPCallClient is a client for one call: a kept-alive connection
// would stay open for good in a process that runs for days, such as the
// admin page.
func unixHTTPCallClient(socket string, timeout time.Duration) *http.Client {
	transport := unixTransport(socket)
	transport.DisableKeepAlives = true
	return &http.Client{Timeout: timeout, Transport: transport}
}

// newInjector is a proxy to target that changes each request on its way
// out, to put a key in it: the box's caller never has the key.
//
// change runs after the proxy has taken out the headers a caller names
// in Connection, so a caller can't have a header change sets taken out
// again. The service doesn't get X-Forwarded-For: the caller's address
// is a box's, and nothing of the service's.
func newInjector(target *url.URL, change func(r *http.Request)) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{FlushInterval: -1, Rewrite: func(request *httputil.ProxyRequest) {
		request.SetURL(target)
		request.Out.Host = target.Host
		change(request.Out)
	}}
}

// decodeBody reads a request's JSON body into a value, and no more of
// it than limit bytes: a larger body is an error of its JSON, cut off.
func decodeBody(r *http.Request, limit int64, into any) error {
	return json.NewDecoder(io.LimitReader(r.Body, limit)).Decode(into)
}

// replyJSON answers a page's request with a value as JSON, which no
// browser or proxy keeps.
func replyJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}

// replyError answers with an error's text, as {"error": …}.
func replyError(w http.ResponseWriter, status int, err error) {
	replyJSON(w, status, map[string]string{"error": err.Error()})
}
