package cli

// Letting hi chat in a terminal sign in: the terminal shows a code, its
// person types it on the page, where they are signed in with their PIN.
// The code goes from the terminal to the page and never the other way, so
// a link that someone sends can't let that someone in.

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	chatDeviceWaits = 10 * time.Minute
	chatDeviceTries = 10 // codes one person can type in that time
	chatDeviceCode  = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
)

type chatDevice struct {
	code, secret, name string
	person             string // who let it in
	ends               time.Time
}

type chatDevices struct {
	mu      sync.Mutex
	waiting []*chatDevice
	tries   map[string][]time.Time
}

func (d *chatDevices) tidy(now time.Time) {
	d.waiting = slices.DeleteFunc(d.waiting, func(one *chatDevice) bool { return now.After(one.ends) })
	for person, times := range d.tries {
		if times = slices.DeleteFunc(times, func(at time.Time) bool { return now.Sub(at) > chatDeviceWaits }); len(times) == 0 {
			delete(d.tries, person)
		} else {
			d.tries[person] = times
		}
	}
}

func chatNewDeviceCode() string {
	var b strings.Builder
	for i, r := range randomBytes(8) {
		if i == 4 {
			b.WriteByte('-')
		}
		b.WriteByte(chatDeviceCode[int(r)%len(chatDeviceCode)])
	}
	return b.String()
}

func (s *chatServer) deviceRoutes(mux *http.ServeMux) {
	d := &s.devices
	mux.HandleFunc("POST /api/device", func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			Name string `json:"name"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		now := time.Now()
		d.tidy(now)
		if len(d.waiting) >= 200 {
			replyError(w, http.StatusTooManyRequests, errors.New("too many terminals are waiting; try again in a few minutes"))
			return
		}
		one := &chatDevice{code: chatNewDeviceCode(), secret: randomToken(32), name: firstNonEmpty(clipRunes(strings.TrimSpace(ask.Name), 60), "a terminal"), ends: now.Add(chatDeviceWaits)}
		d.waiting = append(d.waiting, one)
		replyJSON(w, http.StatusOK, map[string]any{"code": one.code, "secret": one.secret, "until": one.ends})
	})
	mux.HandleFunc("POST /api/device/allow", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		var ask struct {
			Code string `json:"code"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		plain := func(code string) string {
			return strings.NewReplacer("-", "", " ", "").Replace(strings.ToUpper(code))
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		now := time.Now()
		d.tidy(now)
		if d.tries == nil {
			d.tries = map[string][]time.Time{}
		}
		if len(d.tries[who.person.ID]) >= chatDeviceTries {
			replyError(w, http.StatusTooManyRequests, errors.New("too many codes; try again in ten minutes"))
			return
		}
		d.tries[who.person.ID] = append(d.tries[who.person.ID], now)
		for _, one := range d.waiting {
			if one.person == "" && plain(one.code) == plain(ask.Code) {
				one.person = who.person.ID
				replyJSON(w, http.StatusOK, map[string]string{"name": one.name})
				return
			}
		}
		replyError(w, http.StatusNotFound, errors.New("no terminal shows this code now"))
	}))
	mux.HandleFunc("POST /api/device/take", func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			Secret string `json:"secret"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		d.tidy(time.Now())
		i := slices.IndexFunc(d.waiting, func(one *chatDevice) bool { return ask.Secret != "" && one.secret == ask.Secret })
		switch {
		case i < 0:
			replyError(w, http.StatusGone, errors.New("the code has ended; start again"))
		case d.waiting[i].person == "":
			replyJSON(w, http.StatusAccepted, map[string]bool{"waiting": true})
		default:
			one := d.waiting[i]
			d.waiting = slices.Delete(d.waiting, i, i+1)
			token, err := chatNewSession(one.person, one.name)
			if err != nil {
				chatDone(w, err)
				return
			}
			replyJSON(w, http.StatusOK, map[string]string{"token": token})
		}
	})
}
