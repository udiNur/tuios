package session

import (
	"sync"
	"testing"
	"time"
)

// A client was moved from one session to another by switch-session while a
// state of the first was still on its way to it. The client applied that
// state as the second session's and pushed it back, and the daemon merged
// the push: the second session ended up holding the first one's windows and
// lost its own panes (2026-11-05, sessions control and phone). The tests here
// pin the daemon's side of the guards against it.

// cleanPush makes st the push a client that has seen every change would
// send: built on the current version, with the push's own stamps unset.
func cleanPush(st *SessionState) *SessionState {
	st.BaseVersion = st.Version
	st.PushOrigin, st.PushSeq, st.PushSeen, st.SnapshotSeq = "", 0, nil, 0
	return st
}

// otherWorkspace is a workspace that is not ws.
func otherWorkspace(ws int) int {
	if ws == 3 {
		return 4
	}
	return 3
}

// TestPushNamingAnotherSessionIsRefused: a push stamped with another
// session's id is not merged, and the client is answered with the session's
// own state so it converges. The client says which session it built the
// state for, and a state built for control cannot become phone's.
//
// Negative control: without the check in handleUpdateState the workspace
// lands and the first assertion fails.
func TestPushNamingAnotherSessionIsRefused(t *testing.T) {
	d, sp := startTestDaemon(t)
	control := makeSessionWithWindow(t, d, "control")
	c, _ := dialTreeOpsClient(t, sp, "phone", true)
	phone := d.manager.GetSession("phone")
	if phone == nil {
		t.Fatal("session phone is not there")
	}

	st := phone.GetState()
	before := st.CurrentWorkspace
	st.CurrentWorkspace = otherWorkspace(before)
	st.SessionID = control.ID
	c.send(t, MsgUpdateState, cleanPush(st))
	seen := pingClient(t, c)

	if got := phone.GetState().CurrentWorkspace; got != before {
		t.Fatalf("a push stamped for session control moved phone to workspace %d (was %d)", got, before)
	}
	// The answer is queued behind the client's broadcasts, and the pong is
	// not, so the answer is read up to a marker published after it.
	publishMarker(t, phone)
	if seen = statesUntilMarker(t, c, seen); len(seen) < 2 {
		t.Fatal("the refused push was not answered with the session's state, so the client keeps the view it pushed")
	}
}

// TestPushWithoutASessionIDIsTakenAsBefore: a client too old to stamp its
// pushes is not refused. Its push is merged the way it always was.
func TestPushWithoutASessionIDIsTakenAsBefore(t *testing.T) {
	d, sp := startTestDaemon(t)
	c, _ := dialTreeOpsClient(t, sp, "phone", true)
	phone := d.manager.GetSession("phone")
	if phone == nil {
		t.Fatal("session phone is not there")
	}

	st := phone.GetState()
	want := otherWorkspace(st.CurrentWorkspace)
	st.CurrentWorkspace = want
	st.SessionID = ""
	c.send(t, MsgUpdateState, cleanPush(st))
	pingClient(t, c)

	if got := phone.GetState().CurrentWorkspace; got != want {
		t.Fatalf("an unstamped push did not land: workspace %d, want %d", got, want)
	}
}

// TestPushBringingAnotherSessionsPaneIsRefused: a window whose pane another
// session holds cannot arrive by push. A client never makes a window in a
// push (it asks the daemon and waits), so such a window is that session's,
// whatever the push says about itself. This holds for a client too old to
// stamp its pushes.
//
// Negative control: without the check the foreign window is merged into
// phone and the first assertion fails.
func TestPushBringingAnotherSessionsPaneIsRefused(t *testing.T) {
	d, sp := startTestDaemon(t)
	control := makeSessionWithWindow(t, d, "control")
	c, _ := dialTreeOpsClient(t, sp, "phone", true)
	phone := d.manager.GetSession("phone")
	if phone == nil {
		t.Fatal("session phone is not there")
	}
	if _, err := phone.AddDaemonWindow("own", nil); err != nil {
		t.Fatalf("AddDaemonWindow: %v", err)
	}
	pingClient(t, c)

	foreign := control.GetState().Windows[0]
	st := phone.GetState()
	st.Windows = append(st.Windows, foreign)
	c.send(t, MsgUpdateState, cleanPush(st))
	seen := pingClient(t, c)

	after := phone.GetState()
	for _, w := range after.Windows {
		if w.ID == foreign.ID {
			t.Fatalf("control's window %s was merged into phone by a push", shortID(w.ID))
		}
	}
	if len(after.Windows) != 1 {
		t.Fatalf("phone holds %d windows after the refused push, want its own 1", len(after.Windows))
	}
	publishMarker(t, phone)
	if seen = statesUntilMarker(t, c, seen); len(seen) < 2 {
		t.Fatal("the refused push was not answered with the session's state, so the client keeps the view it pushed")
	}
}

// TestAStateQueuedBeforeTheClientLeftIsNotDelivered: a state broadcast is
// queued to a client behind the client's earlier broadcasts. When the client
// leaves the session before its turn comes, the state is not written: the
// client is on another session now, and a state of the one it left is the
// state that was applied as the new session's.
//
// Negative control: with queueBroadcast writing whatever was queued, X reads
// control's state after it attached to phone and the test fails.
func TestAStateQueuedBeforeTheClientLeftIsNotDelivered(t *testing.T) {
	d, sp := startTestDaemon(t)
	x, _ := dialTreeOpsClient(t, sp, "control", true)
	y, _ := dialTreeOpsClient(t, sp, "control", true)
	pingClient(t, x)
	pingClient(t, y)
	control := d.manager.GetSession("control")
	if control == nil {
		t.Fatal("session control is not there")
	}
	phone := makeSessionWithWindow(t, d, "phone")

	// Every queued broadcast waits here until released. A reply to the
	// message a client sent is written straight to the socket, so it is
	// not held.
	release := make(chan struct{})
	var once sync.Once
	releaseQueue := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseQueue)
	hold := func() {
		select {
		case <-release:
		case <-time.After(10 * time.Second * testDeadlineScale):
		}
	}
	broadcastSendHeld.Store(&hold)
	t.Cleanup(func() { broadcastSendHeld.Store(nil) })

	// Y pushes. Its forward to X is queued, and held.
	pushWorkspace(t, y, control, otherWorkspace(control.GetState().CurrentWorkspace))
	pingClient(t, y)

	// X leaves control for phone while the forward waits.
	x.send(t, MsgDetach, nil)
	x.await(t, MsgDetached)
	x.send(t, MsgAttach, &AttachPayload{SessionName: "phone", Width: 120, Height: 40})
	x.await(t, MsgAttached)

	broadcastSendHeld.Store(nil)
	releaseQueue()
	publishMarker(t, phone)

	for {
		var sync StateSyncPayload
		if err := x.await(t, MsgStateSync).ParsePayload(&sync); err != nil || sync.State == nil {
			t.Fatalf("parse state sync: %v", err)
		}
		if sync.State.SessionID == control.ID || sync.State.Name == "control" {
			t.Fatalf("X, attached to phone, was handed a state of control (name %q)", sync.State.Name)
		}
		if sync.State.Options["order-marker"] == "1" {
			return
		}
	}
}
