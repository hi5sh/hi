package cli

// The sites that an app of the chat may reach while it runs: none, until
// its person allows one on a card. The app's box has no network. Its first
// process leads a port in the box to a socket, and there is hi's own proxy
// for boxes, in the chat's service, with this app's list.

import (
	"context"
	"fmt"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

const (
	// chatAppOutDir is the box's folder with the socket that leads out.
	chatAppOutDir = "/run/hi-out"
	// chatReachMost is how many sites an app may reach.
	chatReachMost = 20
	// chatOutMost is how many connections an app has out at once.
	chatOutMost = 64
)

// chatAppWant is a site that somebody asks for on the app's behalf.
type chatAppWant struct {
	Site string `json:"site"`
	Why  string `json:"why,omitempty"`
	By   string `json:"by,omitempty"` // coder, or "" for the chat's model
	// About is what hi knows of the site, and Warn why it wouldn't allow
	// it by itself.
	About string    `json:"about,omitempty"`
	Warn  string    `json:"warn,omitempty"`
	At    time.Time `json:"at,omitzero"`
	// No is the person's answer: it isn't asked for again.
	No bool `json:"no,omitempty"`
}

// chatAppOut is an app's way out while it is up.
type chatAppOut struct {
	allow  *boxAllowlist
	server *http.Server
	sites  *boxEgressProxy

	mu    sync.Mutex
	tried []string // sites it couldn't reach, the last one last
	open  map[*chatOutConn]bool

	following sync.Mutex
	reach     []string
}

// chatOutListener takes an app's connections, up to chatOutMost: the
// service has others to serve. It knows them, also those that are tunnels
// now, to end them.
type chatOutListener struct {
	net.Listener
	out *chatAppOut
}

type chatOutConn struct {
	net.Conn
	out *chatAppOut
}

func (l chatOutListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		one := &chatOutConn{conn, l.out}
		l.out.mu.Lock()
		full := len(l.out.open) >= chatOutMost
		if !full {
			l.out.open[one] = true
		}
		l.out.mu.Unlock()
		if !full {
			return one, nil
		}
		conn.Close()
	}
}

func (c *chatOutConn) Close() error {
	c.out.mu.Lock()
	delete(c.out.open, c)
	c.out.mu.Unlock()
	return c.Conn.Close()
}

// hangUp ends all connections, also in the middle.
func (o *chatAppOut) hangUp() {
	o.mu.Lock()
	open := slices.Collect(maps.Keys(o.open))
	o.mu.Unlock()
	for _, conn := range open {
		conn.Close()
	}
}

// openChatAppOut listens for an app's box. What is asked of this port itself
// is for the AI models (chat_apps_ai.go). Its caller holds the app.
func openChatAppOut(app chatApp, ai http.Handler) (*chatAppOut, error) {
	dir := filepath.Join(chatAppRunDir(app.ID), "o")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	listener, err := listenUnix(filepath.Join(dir, "out.sock"))
	if err != nil {
		return nil, err
	}
	// The next one's socket has the same name, and may be there before
	// this one is closed.
	listener.(*net.UnixListener).SetUnlinkOnClose(false)
	out := &chatAppOut{allow: &boxAllowlist{}, open: map[*chatOutConn]bool{}, reach: app.Reach}
	out.allow.set(app.Reach)
	out.sites = &boxEgressProxy{allow: out.allow, dial: boxPublicDialer(nil), refused: out.refused}
	out.server = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect && (r.URL.Host == "" || strings.HasPrefix(chatAIBase, "http://"+r.URL.Host+"/")) && strings.HasPrefix(r.URL.Path, "/api/v1/") {
			ai.ServeHTTP(w, r)
			return
		}
		out.sites.ServeHTTP(w, r)
	}), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: serverIdleTimeout}
	go out.server.Serve(chatOutListener{listener, out})
	return out, nil
}

func (o *chatAppOut) refused(host string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if boxDomainPattern.MatchString(host) {
		o.tried = append(slices.DeleteFunc(o.tried, func(one string) bool { return one == host }), host)
		o.tried = o.tried[max(0, len(o.tried)-chatReachMost):]
	}
	return "hi: this app may not reach " + host + ": its person can allow it in Chat, under Allowed sites"
}

// missed are the sites the app tried to reach, and still can't.
func (o *chatAppOut) missed() []string {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(o.tried), o.allow.allows)
}

// follow takes the list as it is now. What was open to a site that isn't
// in it any more ends.
func (o *chatAppOut) follow(app chatApp) {
	o.following.Lock()
	defer o.following.Unlock()
	now, ok := loadChatApp(app.Person, app.ID)
	if !ok {
		return
	}
	o.allow.set(now.Reach)
	if slices.ContainsFunc(o.reach, func(site string) bool { return !slices.Contains(now.Reach, site) }) {
		o.hangUp()
	}
	o.reach = now.Reach
}

func (o *chatAppOut) close() {
	if o != nil {
		o.server.Close()
		o.hangUp()
	}
}

// chatAppOutEnv are the variables that lead an app's requests to the port.
func chatAppOutEnv() string {
	at := "http://127.0.0.1:" + strconv.Itoa(boxProxyPort)
	var b strings.Builder
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY"} {
		b.WriteString(name + "=" + at + "\n" + strings.ToLower(name) + "=" + at + "\n")
	}
	return b.String() + "NO_PROXY=" + boxNoProxy + "\nno_proxy=" + boxNoProxy + "\n"
}

// chatSiteLook is what hi knows of a site, in words for its person, and why
// it can't be allowed at all; tests replace it. Whoever has the domain hears
// of each name under it that is looked up, and a model may have been talked
// into writing something there. So until the person allows it, hi looks up
// the domain only.
var chatSiteLook = func(site string) (about, warn string, err error) {
	if err := boxSiteNameRefusal(site, "an app"); err != nil {
		return "", "", err
	}
	now := time.Now()
	domain, err := publicsuffix.EffectiveTLDPlusOne(site)
	if err != nil {
		return "", "", fmt.Errorf("%s isn't a site", site)
	}
	facts := appSiteCheckFacts(domain, now)
	facts.Claimable, facts.Open = appSiteKind(site)
	about = facts.words(now)
	if ok, why := facts.pass(now); !ok {
		warn = why
	}
	return about, warn, nil
}

// chatWants reads the sites that a model asks for: each with what hi knows
// of it, and without those that can't be.
func chatWants(asked []chatAppWant, by string) (wants []chatAppWant, refused []string) {
	var good []chatAppWant
	for _, one := range asked {
		one = chatAppWant{Site: appDevSiteHost(one.Site), Why: clipRunes(strings.Join(strings.Fields(one.Why), " "), 200), By: by, At: time.Now().UTC()}
		if one.Site != "" && len(good) < 5 && !slices.ContainsFunc(good, func(other chatAppWant) bool { return other.Site == one.Site }) {
			good = append(good, one)
		}
	}
	errs := make([]error, len(good))
	var wait sync.WaitGroup
	for i := range good {
		wait.Go(func() { good[i].About, good[i].Warn, errs[i] = chatSiteLook(good[i].Site) })
	}
	wait.Wait()
	for i, one := range good {
		if errs[i] != nil {
			refused = append(refused, strings.TrimSuffix(errs[i].Error(), "."))
			continue
		}
		wants = append(wants, one)
	}
	return wants, refused
}

// want puts sites on the app's card, but for those its person answered.
func (app *chatApp) want(wants []chatAppWant) (added []string) {
	for _, one := range wants {
		if len(app.asks()) >= chatReachMost || boxHostAllowed(app.Reach, one.Site) || slices.ContainsFunc(app.Wants, func(other chatAppWant) bool { return other.Site == one.Site }) {
			continue
		}
		app.Wants, added = append(app.Wants, one), append(added, one.Site)
	}
	// A no is kept for long: it isn't asked for again.
	app.Wants = app.Wants[max(0, len(app.Wants)-200):]
	return added
}

// asks are the sites that wait for the person's answer.
func (app *chatApp) asks() []chatAppWant {
	wants := []chatAppWant{}
	for _, one := range app.Wants {
		if !one.No {
			wants = append(wants, one)
		}
	}
	return wants
}

// allowSite is the person's answer about a site: the app may reach it from
// now on, or not.
func (a *chatApps) allowSite(app chatApp, site string, allow bool) error {
	site = appDevSiteHost(site)
	if allow {
		if err := boxSiteRefusal(site, "an app"); err != nil {
			return err
		}
	}
	app, err := changeChatApp(app.Person, app.ID, func(app *chatApp) error {
		if err := app.left(); err != nil {
			return err
		}
		at := slices.IndexFunc(app.Wants, func(one chatAppWant) bool { return one.Site == site })
		app.Reach = slices.DeleteFunc(app.Reach, func(one string) bool { return one == site })
		switch {
		case !allow && at >= 0:
			app.Wants[at].No = true
		case !allow:
		case len(app.Reach) >= chatReachMost:
			return fmt.Errorf("an app reaches at most %d sites: remove one first", chatReachMost)
		default:
			app.Reach = append(app.Reach, site)
			if at >= 0 {
				app.Wants = slices.Delete(app.Wants, at, at+1)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if up := a.isUp(app.ID); up != nil && up.out != nil {
		up.out.follow(app)
	}
	if build := app.build(); allow && build != nil && build.State == chatBuildWorks && build.Box != "" {
		// Its coder works now, and can try it.
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := chatHi(ctx, chatDir(), "box", "allow", build.Box, site); err != nil {
			a.s.logf("allowing a site for a coder: %v", err)
		}
	}
	return nil
}

// chatReachWords are the sites of an app, for the lead and the coder.
func chatReachWords(app chatApp) string {
	var b strings.Builder
	if len(app.Reach) > 0 {
		b.WriteString("It may reach " + strings.Join(app.Reach, ", ") + ". ")
	}
	var no, wait []string
	for _, one := range app.Wants {
		if one.No {
			no = append(no, one.Site)
		} else {
			wait = append(wait, one.Site)
		}
	}
	if len(wait) > 0 {
		b.WriteString("The person was asked to allow " + strings.Join(wait, ", ") + ", and didn't answer yet. ")
	}
	if len(no) > 0 {
		b.WriteString("The person said no to " + strings.Join(no, ", ") + ". ")
	}
	return strings.TrimSpace(b.String())
}

// chatSitePolicy are the sites as a page's policy names them.
func chatSitePolicy(sites []string) (pages, sockets string) {
	for _, site := range sites {
		if boxDomainPattern.MatchString(site) {
			pages += " https://" + site + " https://*." + site
			sockets += " wss://" + site + " wss://*." + site
		}
	}
	return pages, sockets
}

// chatWantWords tells the lead what became of the sites it named.
func chatWantWords(added, refused []string) (text string) {
	if len(added) > 0 {
		text = " The person is asked whether the app may reach " + strings.Join(added, ", ") + "."
	}
	if len(refused) > 0 {
		text += " The app can't reach all you named: " + strings.Join(refused, "; ") + "."
	}
	return text
}
