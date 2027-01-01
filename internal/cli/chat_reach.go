package cli

// How people reach the chat (hi_chat.md, Where it runs): chat.<domain>
// leads to the peer that carries the admin page, whose listener passes
// the name on to the chat's service. The entrances do the same for their
// networks. The admin page's sign-in is on that peer too, at its own
// name; the chat's people reach it, and can't get in.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func chatRecordFile() string { return filepath.Join(chatDir(), "https-record.json") }
func chatTakenFile() string  { return filepath.Join(chatDir(), "https-taken") }

// chatProxy passes requests to the chat's service. client and proto are
// what the listener in front knows of the browser.
func chatProxy(client, proto string) http.Handler {
	return pageProxy(chatPageSocket(), "Chat isn't up at this moment.", client, proto)
}

// pageProxy passes requests to a page's service on its socket.
func pageProxy(socket, down, client, proto string) http.Handler {
	return &httputil.ReverseProxy{
		FlushInterval: -1, // an answer is shown as it is written
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(&url.URL{Scheme: "http", Host: "chat"})
			request.Out.Host = request.In.Host
			request.Out.Header.Set("X-Forwarded-For", client)
			request.Out.Header.Set("X-Forwarded-Proto", proto)
		},
		Transport: chatTransport(socket),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, _ error) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprintln(w, down+" Try again in a minute; if it stays so, tell the IT team.")
		},
	}
}

// chatTransport is for one listener's proxy: many answers at once, each
// for minutes.
func chatTransport(socket string) *http.Transport {
	transport := unixTransport(socket)
	transport.DisableKeepAlives = true
	return transport
}

// chatFront answers the chat's name on the admin page's listeners, and
// leaves the rest to the page.
func chatFront(page http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		config, ok := loadChatConfig()
		if !ok || !config.On || config.Local {
			page.ServeHTTP(w, r)
			return
		}
		host := hostOnly(r.Host)
		if name := chatHost(config); (name == "" || !strings.EqualFold(host, name)) && !chatAppsServed(config, host) {
			page.ServeHTTP(w, r)
			return
		}
		proto := "http"
		if r.TLS != nil || config.Host != "" && r.Header.Get("X-Forwarded-Proto") == "https" {
			proto = "https"
		}
		if proto == "http" {
			// Nothing of a chat goes over the network in the clear.
			http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusMovedPermanently)
			return
		}
		client := r.RemoteAddr
		if h, _, err := net.SplitHostPort(client); err == nil {
			client = h
		}
		if config.Host != "" {
			client = mailFrom(r) // the IT team's proxy says it
		}
		chatProxy(client, proto).ServeHTTP(w, r)
	})
}

// chatEntranceName says a name asked at an entrance is the chat's, or one of
// its apps': at the entrance it was put on.
func chatEntranceName(entrance, host string) bool {
	config, ok := loadChatConfig()
	return ok && config.On && !config.Local && config.Entrance == entrance && (strings.EqualFold(host, chatHost(config)) || chatAppsServed(config, host))
}

// chatTarget is the address the chat's name leads to: its entrance's, or
// the peer's that carries the admin page.
func chatTarget(config chatConfig, admin adminConfig) (netip.Addr, error) {
	if config.Entrance == "" {
		if !adminHasDomain(admin) {
			return netip.Addr{}, errors.New("the admin page has no address under the domain, which the chat's goes with: hi server address")
		}
		return adminDomainTarget(admin)
	}
	for _, entrance := range loadAppsSettings().Entrances {
		if entrance.Name != config.Entrance {
			continue
		}
		address, err := netEntranceAddress(entrance.Listen)
		if err != nil {
			return netip.Addr{}, err
		}
		if ip := netEntranceIP(address); ip.IsValid() && !ip.IsUnspecified() {
			return ip, nil
		}
		return netip.Addr{}, fmt.Errorf("the entrance %s listens on every address, so the chat's name needs a record of the IT team's", entrance.Name)
	}
	return netip.Addr{}, fmt.Errorf("the machine has no entrance %q", config.Entrance)
}

// chatKeepName keeps the chat's name in the domain's zone, as the admin
// page's is kept: this machine's mark is beside it, so the first server
// to turn its chat on has the name. The admin page's loop asks.
func chatKeepName(logf func(string, ...any)) error {
	config, ok := loadChatConfig()
	names := []string{chatHost(config)}
	if config.Apps.On {
		names = append(names, "*."+chatAppsDomain(config)) // each app is a name under it
	}
	return keepPageName(chatRecordFile(), chatTakenFile(), config, ok && config.On && !config.Local && config.Host == "", names, logf)
}

// keepPageName keeps a page's names, which lead to where place says.
func keepPageName(recordFile, takenFile string, place chatConfig, wanted bool, names []string, logf func(string, ...any)) error {
	domain, hasDomain := loadHiDomain()
	var record appHTTPSRecord
	readJSONFile(recordFile, &record)
	wanted = wanted && hasDomain
	if !hasDomain || !wanted && len(record.Names) == 0 {
		return nil
	}
	dns, err := domain.provider()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	old, _ := netip.ParseAddr(record.IP)
	drop := func(keep ...string) {
		for _, was := range record.Names {
			if !slices.Contains(keep, was) && strings.HasSuffix(was, "."+domain.Domain) {
				if err := hiDomainDrop(ctx, dns, domain, []string{was}, old, appHTTPSTTL); err != nil {
					logf("removing %s from %s: %v", was, domain.Zone, err)
				}
			}
		}
	}
	if !wanted {
		drop()
		return os.Remove(recordFile)
	}
	admin, _ := loadAdminConfig()
	ip, err := chatTarget(place, admin)
	if err != nil {
		return err
	}
	from := ""
	if record.Mark != "" && record.Mark != hiMachineID() {
		from = record.Mark // restored here from another machine
	}
	if slices.Equal(record.Names, names) && record.IP == ip.String() && from == "" {
		return nil
	}
	if why := hiDomainTakenNow(takenFile); why != "" {
		return errors.New(why)
	}
	err = hiDomainKeep(ctx, dns, domain, names, ip, nil, from, appHTTPSTTL)
	hiDomainNoteTaken(takenFile, err)
	if err != nil {
		return err
	}
	drop(names...)
	return writeJSONFile(recordFile, appHTTPSRecord{Names: names, IP: ip.String(), Marked: true, Mark: hiMachineID(), Set: time.Now().UTC()}, 0o600)
}

// ---------------------------------------------------------------------------
// the Home tab's button

// chatHomeDoor is the server's own memory of who may use the chat.
var chatHomeDoor chatDoor

// chatHomeURL is the Chat button's link for someone in Slack: with a
// ticket, new each time the Home tab opens, that says who they are. "" for
// someone who may not, or while the chat is off.
func chatHomeURL(slackUser, email string) string {
	config, ok := loadChatConfig()
	if !ok || !config.On || chatHost(config) == "" || !chatHomeDoor.may(config, chatKnown{Email: email, Slack: slackUser}) {
		return ""
	}
	ticket, err := chatNewTicket(slackUser)
	if err != nil {
		return chatURL(config)
	}
	return chatURL(config) + "#ticket=" + ticket
}
