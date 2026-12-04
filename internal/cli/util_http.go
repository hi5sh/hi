package cli

import (
	"context"
	"net"
	"net/http"
	"os"
	"time"
)

// Sockets hi's own processes talk on: a file in a folder only the
// machine's user opens.

// listenUnix opens a socket at path, in place of one a process that is
// gone left there, for the machine's user alone.
func listenUnix(path string) (net.Listener, error) {
	os.Remove(path)
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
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
