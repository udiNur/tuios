package app

import (
	"slices"
	"testing"
)

// A client was moved to another session by switch-session while a state of
// the session it left was still on its way to it (2026-11-05). It applied
// that state as the new session's and pushed it back. The daemon no longer
// hands a client such a state and refuses such a push (see
// session/foreign_push.go); the client's own side of it is here.

// TestBuildSessionStateNamesTheAttachedSession: a push says which session it
// was built for, so the daemon can refuse one built for another.
//
// Negative control: without the stamp in BuildSessionState the push carries
// no session id and the check fails.
func TestBuildSessionStateNamesTheAttachedSession(t *testing.T) {
	r := newRig(t, 1)
	want := r.client.SessionID()
	if want == "" {
		t.Fatal("the client holds no session id after attaching")
	}
	if got := r.m.BuildSessionState().SessionID; got != want {
		t.Fatalf("a push built for session %s is stamped %q, want %q", r.session, got, want)
	}
}

// TestAStateOfTheSessionLeftIsNotApplied: a state of the session this
// client left, read before the switch and applied after it (or handed over
// late by a daemon that predates the fix), is dropped. Applied, it gave this
// client the left session's name and windows, which then went back to the
// daemon as the new session's push.
//
// Negative control: without the check in the StateSyncMsg case the client
// shows the left session's name and the first assertion fails.
func TestAStateOfTheSessionLeftIsNotApplied(t *testing.T) {
	r := newRig(t, 2)
	// The left session's state, as the daemon broadcast it.
	stale := r.m.BuildSessionState()
	stale.SessionID = r.client.SessionID()
	stale.Version = r.m.DaemonStateVersion + 1

	other := r.otherSession()
	if err := r.m.SwitchToSession(other); err != nil {
		t.Fatalf("switch to %s: %v", other, err)
	}
	before := syncTestWindowIDs(r.m)

	r.m.Update(StateSyncMsg{State: stale, TriggerType: "update", SourceID: "peer"})

	if r.m.SessionName != other {
		t.Fatalf("after a stale state of %s arrived the client shows session %q, want %q", r.session, r.m.SessionName, other)
	}
	if got := syncTestWindowIDs(r.m); !slices.Equal(got, before) {
		t.Fatalf("the stale state changed the windows: %v, want %v", got, before)
	}
}

// syncTestWindowIDs is the ids of the client's windows, in order.
func syncTestWindowIDs(m *OS) []string {
	ids := make([]string, 0, len(m.Windows))
	for _, w := range m.Windows {
		ids = append(ids, w.ID)
	}
	return ids
}
