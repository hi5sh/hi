package cli

// An app's names in the machine's DNS views (net_dns.go): the app's
// service writes them in the views hi writes, every minute, as it wrote
// them in the machine's domain before views. A name moves away from the
// app's NetBird peer in one view only once every other view that still
// leads it to the peer has its record, so nobody loses the app between
// the two: until then it stays at the peer, and the app waits.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// records are the names hi set and where each leads; a file from before
// views has one address for all of them.
func (r appHTTPSRecord) records() map[string]string {
	if r.Records != nil {
		return r.Records
	}
	records := map[string]string{}
	for _, name := range r.Names {
		records[name] = r.IP
	}
	return records
}

// appDNSRecordFile is what hi last set in a view; the machine domain's is
// the file it always was.
func appDNSRecordFile(team string, view netDNSView) string {
	if view.Keep == netDNSKeepDomain {
		return appHTTPSRecordFile(team)
	}
	return filepath.Join(appDevDir(team), "dns-"+view.Name+".json")
}

func appDNSTakenFile(team string, view netDNSView) string {
	if view.Keep == netDNSKeepDomain {
		return appHTTPSTakenFile(team)
	}
	return filepath.Join(appDevDir(team), "dns-"+view.Name+"-taken")
}

// appDNSWaitFile names the views the app's names wait for, one a line.
func appDNSWaitFile(team string) string { return filepath.Join(appDevDir(team), "dns-wait") }

// appDNSWaiting are the views an app waits for.
func appDNSWaiting(team string) []string {
	data, err := os.ReadFile(appDNSWaitFile(team))
	if err != nil {
		return nil
	}
	return strings.Fields(string(data))
}

// applyDNSViews writes the app's names in the views hi writes: the other
// providers' first, then the machine domain's, in the order that keeps the
// app reachable. domainErr keeps the addresses off https, as before views;
// an error in another view doesn't.
func (b *appBroker) applyDNSViews(ctx context.Context, domain hiDomain, dns hiDNSProvider, peer netip.Addr) (domainErr, otherErr error) {
	config, err := loadApp(b.team)
	if err != nil {
		return err, nil
	}
	settings := loadAppsSettings()
	views := netDNSViewsOf(settings, true)
	var others []error
	// What each view wants, and whether it has it.
	targets := map[string][]netDNSRecord{}
	written := map[string]bool{}
	var main netDNSView
	for _, view := range views {
		records, err := netDNSTargets(view, config, domain, peer, settings.Entrances)
		if err != nil {
			others = append(others, fmt.Errorf("view %s: %w", view.Name, err))
			continue
		}
		targets[view.Name] = records
		switch view.Keep {
		case netDNSKeepDomain:
			main = view
		case netDNSKeepProvider:
			kept, provider, err := netDNSViewProvider(view, domain)
			if err == nil {
				err = keepDNSRecords(ctx, provider, kept, appDNSRecordFile(b.team, view), appDNSTakenFile(b.team, view), records)
			}
			if err != nil {
				others = append(others, fmt.Errorf("view %s: %w", view.Name, err))
				continue
			}
			written[view.Name] = true
		}
	}
	records, ok := targets[main.Name]
	if !ok {
		// The view's entrance is gone, or has no one address: the peer.
		if records, err = netDNSTargets(netDNSView{Keep: netDNSKeepDomain}, config, domain, peer, nil); err != nil {
			return err, errors.Join(others...)
		}
	}
	var current appHTTPSRecord
	readJSONFile(appHTTPSRecordFile(b.team), &current)
	now := current.records()
	checker := newNetDNSChecker(ctx)
	var waits []string
	for i, record := range records {
		if record.IP == peer || now[record.Name] == record.IP.String() {
			continue // at the peer, or moved already
		}
		// It moves away from the peer: first every other view that leads
		// it to the peer must have it; until then it stays.
		for _, view := range views {
			if view.Name == main.Name || !slices.ContainsFunc(targets[view.Name], func(r netDNSRecord) bool { return r.Name == record.Name && r.IP == peer }) {
				continue
			}
			has := written[view.Name]
			if view.Keep == netDNSKeepHand {
				has = checker.has(view, netDNSRecord{Name: record.Name, IP: peer})
			}
			if !has {
				records[i].IP = peer
				if !slices.Contains(waits, view.Name) {
					waits = append(waits, view.Name)
				}
			}
		}
	}
	if len(waits) == 0 {
		os.Remove(appDNSWaitFile(b.team))
	} else {
		writeFileAtomic(appDNSWaitFile(b.team), []byte(strings.Join(waits, "\n")+"\n"), 0o600)
	}
	if err := keepDNSRecords(ctx, dns, domain, appHTTPSRecordFile(b.team), appHTTPSTakenFile(b.team), records); err != nil {
		return err, errors.Join(others...)
	}
	return nil, errors.Join(others...)
}

// keepDNSRecords has a zone hold the records, with this machine's mark
// beside each, and none of the names hi set there before and no longer
// wants; it asks the zone only when they changed.
func keepDNSRecords(ctx context.Context, dns hiDNSProvider, domain hiDomain, file, takenFile string, records []netDNSRecord) error {
	var record appHTTPSRecord
	readJSONFile(file, &record)
	have := record.records()
	want := map[string]string{}
	var names []string
	var order []netip.Addr
	groups := map[netip.Addr][]string{}
	for _, r := range records {
		want[r.Name] = r.IP.String()
		names = append(names, r.Name)
		if groups[r.IP] == nil {
			order = append(order, r.IP)
		}
		groups[r.IP] = append(groups[r.IP], r.Name)
	}
	// A record that came with the app from another machine: its names
	// are this machine's to take.
	var from string
	if record.Mark != "" && record.Mark != hiMachineID() {
		from = record.Mark
	}
	if maps.Equal(have, want) && record.Marked && from == "" {
		return nil
	}
	// Another machine on the domain, or the IT team, may have a name
	// already (net_domain_owner.go).
	if why := hiDomainTakenNow(takenFile); why != "" {
		return errors.New(why)
	}
	var mine []string
	if !record.Marked {
		mine = record.Names
	}
	for _, ip := range order {
		err := hiDomainKeep(ctx, dns, domain, groups[ip], ip, mine, from, appHTTPSTTL)
		hiDomainNoteTaken(takenFile, err)
		if err != nil {
			return err
		}
	}
	for _, name := range sortedKeys(have) {
		if _, kept := want[name]; kept {
			continue
		}
		old, _ := netip.ParseAddr(have[name])
		if err := hiDomainDrop(ctx, dns, domain, []string{name}, old, appHTTPSTTL); err != nil {
			return fmt.Errorf("removing %s from %s: %w", name, domain.Zone, err)
		}
	}
	record = appHTTPSRecord{Names: names, Records: want, Marked: true, Mark: hiMachineID(), Set: time.Now().UTC()}
	if len(order) == 1 {
		record.IP = order[0].String()
	}
	return writeJSONFile(file, record, 0o600)
}

// appMoveStampMarks says, in each record of the app's names this machine
// kept, that the marks beside them are this machine's, before the app
// moves: the next machine takes them over (net_domain_owner.go). A record
// from an hi before v2.6.440 didn't say.
func appMoveStampMarks(app string) {
	files, _ := filepath.Glob(filepath.Join(appDevDir(app), "dns-*.json"))
	hiStampMarks(append([]string{appHTTPSRecordFile(app)}, files...)...)
}

// hiStampMarks says, in records of names this machine kept that don't say
// whose marks are beside them, that they are this machine's.
func hiStampMarks(files ...string) {
	for _, file := range files {
		var record appHTTPSRecord
		if !readJSONFile(file, &record) || !record.Marked || record.Mark != "" {
			continue
		}
		record.Mark = hiMachineID()
		writeJSONFile(file, record, 0o600)
	}
}
