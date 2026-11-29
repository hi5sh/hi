package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Before the app's peer has joined any network, its addresses are only
// the name hi would ask for: the DM says so, and names the way to a
// network, rather than links that lead nowhere.
func TestLinkTextWaitsForANetwork(t *testing.T) {
	b, _ := appTestDevPage(t)
	os.Remove(filepath.Join(appDevDir("payments"), "netbird-fqdn"))
	os.MkdirAll(filepath.Dir(appSlotPath("payments", appSlotProduction)), 0o700)
	guessed := appInternalURL("payments", appSlotProduction)
	if err := saveTeamSlot("payments", appPreview{Slot: appSlotProduction, URL: guessed, Expose: appInternalExpose + appSlotProduction}); err != nil {
		t.Fatal(err)
	}
	key := appPersonKey{User: "U07OWNER1", Name: "Olga", Key: "k1", Ends: time.Now().Add(time.Hour)}
	text := b.appLinkText(key)
	if strings.Contains(text, guessed) || !strings.Contains(text, "isn't on a network yet") || !strings.Contains(text, "hi app dev payments netbird") {
		t.Fatalf("before a network:\n%s", text)
	}
	// Asked for links (/hi <app>, or the lead's hi app web link): no key
	// and no DM; the answer says why, and that the lead still answers.
	b.channel = &fakeTeamChannel{}
	before := len(loadTeamPeople("payments").Keys)
	answer, err := b.webLink("U07OWNER1", true)
	if err != nil || !strings.Contains(answer, "isn't on a network yet") || !strings.Contains(answer, "talk with the lead") || len(loadTeamPeople("payments").Keys) != before {
		t.Fatalf("links before a network: %v %q %+v", err, answer, loadTeamPeople("payments").Keys)
	}
	// On its network, under the name NetBird gave: the links.
	os.MkdirAll(appDevDir("payments"), 0o700)
	os.WriteFile(filepath.Join(appDevDir("payments"), "netbird-fqdn"), []byte("payments.corp.example\n"), 0o600)
	saveTeamSlot("payments", appPreview{Slot: appSlotProduction, URL: appInternalURL("payments", appSlotProduction), Expose: appInternalExpose + appSlotProduction})
	if text := b.appLinkText(key); !strings.Contains(text, "http://payments.corp.example/?") || strings.Contains(text, "isn't on a network") {
		t.Fatalf("on a network:\n%s", text)
	}
}
