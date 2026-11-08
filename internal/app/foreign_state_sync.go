package app

import "github.com/Gaurav-Gosain/tuios/internal/session"

// A client moved to another session by switch-session can meet a state of
// the session it left: one read before the switch and applied after it, or
// one a daemon that predates the fix handed over late. Applied, it gave the
// client the left session's name and windows, and the client's next push
// made them the new session's (2026-11-05: session phone took on control's
// twelve windows and lost its own three). The daemon refuses such a push
// (see session/foreign_push.go); the two helpers here are the client's side
// of it: say which session a push is for, and drop a state that is not for
// the attached one.

// attachedSessionID is the id of the session this client is attached to, ""
// outside daemon mode or before the first attach. A push carries it as
// SessionState.SessionID.
func (m *OS) attachedSessionID() string {
	if m.DaemonClient == nil {
		return ""
	}
	return m.DaemonClient.SessionID()
}

// syncIsForAnotherSession reports whether a state the daemon sent is not the
// attached session's. Both ids are the daemon's. A state from a daemon too
// old to stamp one, or a client not yet attached, is taken as before.
func (m *OS) syncIsForAnotherSession(state *session.SessionState) bool {
	if state == nil || state.SessionID == "" {
		return false
	}
	mine := m.attachedSessionID()
	return mine != "" && state.SessionID != mine
}
