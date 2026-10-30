package session

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// listedInput waits until list-clients reports input for the client with
// this id, and returns it. Zero when it never does.
func listedInput(t *testing.T, d *Daemon, clientID string, after int64) int64 {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, c := range d.listClients() {
			if c.ClientID == clientID && c.LastInputAt > after {
				return c.LastInputAt
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return 0
}

func listedClientIDs(d *Daemon) map[string]bool {
	ids := map[string]bool{}
	for _, c := range d.listClients() {
		ids[c.ClientID] = true
	}
	return ids
}

// attachedClientID is the one client id in d's listing that before did not have.
func attachedClientID(t *testing.T, d *Daemon, before map[string]bool, session string) string {
	t.Helper()
	for _, c := range d.listClients() {
		if !before[c.ClientID] && c.Session == session {
			return c.ClientID
		}
	}
	t.Fatalf("no new client on %s in %+v", session, d.listClients())
	return ""
}

// TestListClientsSaysWhichClientHadInputLast: with two clients on one
// session, list-clients tells which of them the person used last, so a
// script can move the client the person is at (the phone's or the Mac's)
// rather than guess. A client with no input has no last_input_at.
//
// NEGATIVE CONTROL: with LastInputAt left unset in listClients, the first
// client's input is never listed.
func TestListClientsSaysWhichClientHadInputLast(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")

	before := listedClientIDs(d)
	mac := dialTUI(t, sp)
	if _, err := mac.AttachSession("work", false, 80, 24); err != nil {
		t.Fatal(err)
	}
	macID := attachedClientID(t, d, before, "work")
	before = listedClientIDs(d)
	phone := dialTUI(t, sp)
	if _, err := phone.AttachSession("work", false, 40, 20); err != nil {
		t.Fatal(err)
	}
	phoneID := attachedClientID(t, d, before, "work")

	for _, c := range d.listClients() {
		if c.ClientID == phoneID && c.LastInputAt != 0 {
			t.Fatalf("a client with no input lists last_input_at %d", c.LastInputAt)
		}
	}
	mac.ReportUsed(time.Now())
	macAt := listedInput(t, d, macID, 0)
	if macAt == 0 {
		t.Fatal("ASSERTION: the Mac client's input is not in list-clients")
	}
	if now := time.Now().UnixMilli(); macAt > now || now-macAt > 5000 {
		t.Fatalf("last_input_at %d is not a Unix time in milliseconds near %d", macAt, now)
	}

	time.Sleep(20 * time.Millisecond)
	phone.ReportUsed(time.Now())
	phoneAt := listedInput(t, d, phoneID, 0)
	if phoneAt <= macAt {
		t.Fatalf("ASSERTION: the phone typed after the Mac, but lists %d against the Mac's %d", phoneAt, macAt)
	}

	// On the wire: the field is last_input_at, and absent when there is none.
	raw, err := json.Marshal(d.listClients())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"last_input_at":`) {
		t.Fatalf("no last_input_at in %s", raw)
	}
	if b, _ := json.Marshal(ClientInfo{ClientID: "c"}); strings.Contains(string(b), "last_input_at") {
		t.Fatalf("a client with no input marshals %s", b)
	}
}

// TestListClientsKeepsInputAcrossASessionSwitch: the window_size policy
// forgets a client's input when it switches to another session (see
// handleAttach). list-clients does not: the person was at that client a moment
// ago, whichever session it shows now, and that is what a jump to the
// person's client needs.
func TestListClientsKeepsInputAcrossASessionSwitch(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "one")
	makeSessionWithWindow(t, d, "two")

	before := listedClientIDs(d)
	c := dialTUI(t, sp)
	if _, err := c.AttachSession("one", false, 80, 24); err != nil {
		t.Fatal(err)
	}
	id := attachedClientID(t, d, before, "one")
	c.ReportUsed(time.Now())
	at := listedInput(t, d, id, 0)
	if at == 0 {
		t.Fatal("the client's input is not in list-clients")
	}
	c.StartReadLoop()
	if _, err := c.SwitchSession("two", 80, 24); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		for _, l := range d.listClients() {
			if l.ClientID == id && l.Session == "two" {
				if l.LastInputAt < at {
					t.Fatalf("ASSERTION: after the switch the client lists %d, before it %d", l.LastInputAt, at)
				}
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the client never showed session two: %+v", d.listClients())
		}
		time.Sleep(10 * time.Millisecond)
	}
}
