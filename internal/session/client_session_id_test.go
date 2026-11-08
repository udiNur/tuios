package session

import "testing"

// TestClientKnowsTheSessionItIsAttachedTo: the client keeps the id of the
// session it is attached to, from the attach reply, and a switch to another
// session replaces it. The id is what the client stamps on its pushes, so
// the daemon can tell a state built for another session (see
// foreign_push.go).
func TestClientKnowsTheSessionItIsAttachedTo(t *testing.T) {
	d, _ := startTestDaemon(t)
	control := makeSessionWithWindow(t, d, "control")
	phone := makeSessionWithWindow(t, d, "phone")

	c := attachTestClient(t, "control")
	if got := c.SessionID(); got != control.ID {
		t.Fatalf("after attaching to control the client holds session id %q, want %q", got, control.ID)
	}
	if _, err := c.SwitchSession("phone", 80, 24); err != nil {
		t.Fatalf("switch to phone: %v", err)
	}
	if got := c.SessionID(); got != phone.ID {
		t.Fatalf("after switching to phone the client holds session id %q, want %q", got, phone.ID)
	}
}
