package cli

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// The admin page's links and sign-ins.

// adminKeys is keys.json: the links that sign in, and the sign-ins they
// made, each kept as its key's hash. A link is shown or sent once and
// never needed again, so hi keeps no key it could give away.
type adminKeys struct {
	Links    []adminKey `json:"links"`
	Sessions []adminKey `json:"sessions"`
	// Walls are the wall links (admin_org.go), which end when ended.
	Walls []adminWall `json:"walls,omitempty"`
}

type adminKey struct {
	Hash  string    `json:"hash"`
	Admin string    `json:"admin"`
	Made  time.Time `json:"made"`
	Used  time.Time `json:"used,omitzero"`
	Ends  time.Time `json:"ends"`
}

// adminMu keeps this process's changes to keys.json and admin.json in
// turn; adminLock keeps the commands' and the page's.
var adminMu sync.Mutex

// adminLock holds the admin page's lock until the returned function is
// called: hi server on the command line and the page change the same files.
func adminLock() func() {
	adminMu.Lock()
	os.MkdirAll(adminDir(), 0o700)
	unlock, err := lockFile(filepath.Join(adminDir(), ".lock"))
	if err != nil {
		return adminMu.Unlock
	}
	return func() {
		unlock()
		adminMu.Unlock()
	}
}

func loadAdminKeys() adminKeys {
	var keys adminKeys
	if data, err := os.ReadFile(adminKeysPath()); err == nil {
		if err := json.Unmarshal(data, &keys); err != nil && len(bytes.TrimSpace(data)) > 0 {
			// A file hi can't read: the next save would write over it,
			// and every link and session with it. A copy stays.
			broken := adminKeysPath() + ".broken"
			if !fileExists(broken) {
				os.WriteFile(broken, data, 0o600)
			}
			fmt.Fprintf(os.Stderr, "hi: %s can't be read (%v): everyone signs in again; a copy is at %s\n", adminKeysPath(), err, broken)
			return adminKeys{}
		}
	}
	return keys
}

// serverIdleTimeout is how long hi's servers keep a connection that asks
// for nothing: they kept each for ever.
const serverIdleTimeout = 2 * time.Minute

func saveAdminKeys(keys adminKeys) error {
	now := time.Now()
	// What has ended goes.
	keys.Links = slices.DeleteFunc(keys.Links, func(k adminKey) bool { return now.After(k.Ends) })
	keys.Sessions = slices.DeleteFunc(keys.Sessions, func(k adminKey) bool { return now.After(k.Ends) })
	return writeJSONFile(adminKeysPath(), keys, 0o600)
}

func adminNewKey() (string, error) {
	return randomToken(32), nil
}

func adminHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// adminFind is the key whose hash is key's, among keys that haven't
// ended.
func adminFind(list []adminKey, key string) int {
	if key == "" {
		return -1
	}
	hash := adminHash(key)
	now := time.Now()
	for i, candidate := range list {
		if subtle.ConstantTimeCompare([]byte(candidate.Hash), []byte(hash)) == 1 && now.Before(candidate.Ends) {
			return i
		}
	}
	return -1
}

// adminMakeLink makes a new link for an admin; with endOld, the links they
// had end (hi server link: the old one ends). It returns the link's key.
func adminMakeLink(admin string, endOld bool) (string, error) {
	key, err := adminNewKey()
	if err != nil {
		return "", err
	}
	unlock := adminLock()
	defer unlock()
	keys := loadAdminKeys()
	if endOld {
		keys.Links = slices.DeleteFunc(keys.Links, func(k adminKey) bool { return k.Admin == admin })
	}
	now := time.Now().UTC()
	keys.Links = append(keys.Links, adminKey{Hash: adminHash(key), Admin: admin, Made: now, Ends: now.Add(adminLinkLasts)})
	return key, saveAdminKeys(keys)
}

// adminSignIn turns a link's key into a sign-in of its own, which lasts
// while it's used. The link keeps working until it ends, for another
// device.
func adminSignIn(linkKey string) (session string, admin adminPerson, err error) {
	config, ok := loadAdminConfig()
	if !ok {
		return "", admin, errors.New("the admin page isn't set up")
	}
	unlock := adminLock()
	defer unlock()
	keys := loadAdminKeys()
	i := adminFind(keys.Links, linkKey)
	if i < 0 {
		return "", admin, errors.New("that link has ended")
	}
	admin, ok = config.admin(keys.Links[i].Admin)
	if !ok {
		return "", admin, errors.New("that link's admin isn't an admin any more")
	}
	session, err = adminNewKey()
	if err != nil {
		return "", admin, err
	}
	now := time.Now().UTC()
	keys.Links[i].Used = now
	keys.Sessions = append(keys.Sessions, adminKey{Hash: adminHash(session), Admin: admin.Name, Made: now, Used: now, Ends: now.Add(adminSessionLasts)})
	return session, admin, saveAdminKeys(keys)
}

// adminNewSession signs an admin in, by name, without a link: a sign-in
// by email (mail_signin.go).
func adminNewSession(name string) (string, adminPerson, error) {
	config, ok := loadAdminConfig()
	if !ok {
		return "", adminPerson{}, errors.New("the admin page isn't set up")
	}
	admin, ok := config.admin(name)
	if !ok {
		return "", admin, errors.New("you aren't an admin of this machine any more")
	}
	session, err := adminNewKey()
	if err != nil {
		return "", admin, err
	}
	unlock := adminLock()
	defer unlock()
	keys := loadAdminKeys()
	now := time.Now().UTC()
	keys.Sessions = append(keys.Sessions, adminKey{Hash: adminHash(session), Admin: admin.Name, Made: now, Used: now, Ends: now.Add(adminSessionLasts)})
	return session, admin, saveAdminKeys(keys)
}

// adminSessionAdmin is the admin a sign-in belongs to. A sign-in used
// keeps going: its end moves on, once a day at most.
func adminSessionAdmin(session string) (adminPerson, bool) {
	config, ok := loadAdminConfig()
	if !ok || session == "" {
		return adminPerson{}, false
	}
	keys := loadAdminKeys()
	i := adminFind(keys.Sessions, session)
	if i < 0 {
		return adminPerson{}, false
	}
	admin, ok := config.admin(keys.Sessions[i].Admin)
	if !ok {
		return adminPerson{}, false
	}
	if now := time.Now(); now.Sub(keys.Sessions[i].Used) > 24*time.Hour {
		unlock := adminLock()
		keys = loadAdminKeys()
		if i = adminFind(keys.Sessions, session); i >= 0 {
			keys.Sessions[i].Used, keys.Sessions[i].Ends = now.UTC(), now.UTC().Add(adminSessionLasts)
			saveAdminKeys(keys)
		}
		unlock()
	}
	return admin, true
}

// adminEndSession signs one browser out.
func adminEndSession(session string) error {
	unlock := adminLock()
	defer unlock()
	keys := loadAdminKeys()
	if i := adminFind(keys.Sessions, session); i >= 0 {
		keys.Sessions = slices.Delete(keys.Sessions, i, i+1)
	}
	return saveAdminKeys(keys)
}

// adminEndAll ends an admin's links and sign-ins.
func adminEndAll(admin string) error {
	unlock := adminLock()
	defer unlock()
	keys := loadAdminKeys()
	gone := func(k adminKey) bool { return strings.EqualFold(k.Admin, admin) }
	keys.Links = slices.DeleteFunc(keys.Links, gone)
	keys.Sessions = slices.DeleteFunc(keys.Sessions, gone)
	return saveAdminKeys(keys)
}

// adminLinkURL is the link that signs an admin in.
func adminLinkURL(config adminConfig, key string) string {
	return adminURL(config) + "?" + adminKeyParam + "=" + key
}

// adminLinkText is the DM with an admin's link.
func adminLinkText(config adminConfig, admin adminPerson, key string) string {
	ends := time.Now().Add(adminLinkLasts)
	return fmt.Sprintf(":key: Your link to the admin page of *%s*, %s: <%s|open the admin page>\n"+
		"It works until <!date^%d^{date_short_pretty}|%s>. Keep it to yourself: whoever opens it can do what an admin of the machine does.",
		adminMachineName(), appSlackEscape(admin.Name), adminLinkURL(config, key), ends.Unix(), ends.Format("2 Jan"))
}

// adminMachineName is the machine's short name, as the page shows it.
func adminMachineName() string {
	name, _ := os.Hostname()
	name, _, _ = strings.Cut(strings.ToLower(name), ".")
	return firstNonEmpty(name, "this machine")
}
