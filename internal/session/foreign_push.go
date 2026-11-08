package session

// A client's push is its view of the session it is attached to. Two things
// say the view is of another session, and such a push is not merged:
// handleUpdateState answers it with the session's own state instead, so the
// client converges on the session rather than pushing the same view again.
//
//   - The push names a session, and not this one. The client stamps the id of
//     the session it built the state for (see OS.BuildSessionState), so a
//     state built for one session that a client applied as another's, and
//     pushed back, is refused by name. A client too old to stamp its pushes
//     passes this check.
//   - The push brings a window whose pane another session holds. A client
//     never makes a window in a push: it asks the daemon for the pane, and the
//     window arrives in the state the daemon publishes. So a window this
//     session has not seen, with a pane that sits in another session's table,
//     is that session's window, whatever the push says about itself. This
//     holds against a client of any version. A pane no session holds is left
//     to the merge, as before: a push is measured against the daemon's
//     sessions, not against what a pane id looks like.
//
// Both happened on 2026-11-05: switch-session moved a client from one session
// to another while a state of the first was still on its way to it. The
// client applied that state as the second session's and pushed it back, and
// the second session took on the first one's twelve windows and lost its own
// three. queueBroadcastFor keeps the daemon from handing the client that
// state, and the client drops one that arrives anyway (see the StateSyncMsg
// case in app.Update); the checks here are what holds when neither did.

// foreignPushReason says why state cannot be s's, "" when it can.
func (d *Daemon) foreignPushReason(s *Session, state *SessionState) string {
	if state == nil {
		return ""
	}
	if state.SessionID != "" && state.SessionID != s.ID {
		return "it names session " + shortID(state.SessionID) + ", not " + shortID(s.ID)
	}
	known := make(map[string]bool)
	s.stateMu.RLock()
	if s.state != nil {
		for i := range s.state.Windows {
			known[s.state.Windows[i].ID] = true
		}
	}
	s.stateMu.RUnlock()
	for i := range state.Windows {
		w := &state.Windows[i]
		if known[w.ID] || w.PTYID == "" || s.hasLivePTY(w.PTYID) {
			continue
		}
		if holder := d.sessionHoldingPTY(w.PTYID); holder != nil && holder != s {
			return "it brings window " + shortID(w.ID) + " with pane " + shortID(w.PTYID) + ", which session " + holder.Name() + " holds"
		}
	}
	return ""
}

// answerPushWithSessionState hands the session's own state to a client whose
// push was refused whole. It goes the way a reconcile reply goes: through the
// client's broadcast queue, under the session's push lock, so it can neither
// overtake a state already queued to the client nor fall behind one. See
// Session.deliverPush.
func (d *Daemon) answerPushWithSessionState(cs *connState, session *Session) {
	snap := session.GetState()
	session.deliverPush(snap, snap.changeSeq, func(state *SessionState, _ bool) pushSends {
		var sends pushSends
		if msg, err := NewMessage(MsgStateSync, &StateSyncPayload{
			State:       state,
			TriggerType: "reconcile",
		}); err == nil {
			sends.toSender = func() { d.queueBroadcastFor(cs, msg, "foreign push reply", session.ID) }
		}
		return sends
	})
}
