package tracker

import (
	"sync"
	"time"
)

// Default timeouts.
const (
	DefaultIdleTimeout    = 5 * time.Minute
	DefaultSessionTimeout = 30 * time.Minute
)

// TimeMode defines timestamp behavior for Discord Rich Presence.
type TimeMode int

const (
	// TimeModeProject counts elapsed time since the current project was opened.
	TimeModeProject TimeMode = iota
	// TimeModeFile resets the elapsed timer every time a new file is activated.
	TimeModeFile
	// TimeModeNone disables timestamps completely.
	TimeModeNone
)

// SessionTracker coordinates session start times and idle / AFK states.
type SessionTracker struct {
	mu             sync.Mutex
	idleTimeout    time.Duration
	sessionTimeout time.Duration
	timeMode       TimeMode
	projectStart   int64
	fileStart      int64
	lastActivity   time.Time
	currentFile    string
	isIdle         bool
}

// NewSessionTracker initializes a tracker with specified idle timeout and time mode.
// A negative idleTimeout falls back to DefaultIdleTimeout; 0 disables idle transitions.
func NewSessionTracker(idleTimeout time.Duration, mode TimeMode) *SessionTracker {
	if idleTimeout < 0 {
		idleTimeout = DefaultIdleTimeout
	}

	now := time.Now()
	nowSec := now.Unix()

	return &SessionTracker{
		idleTimeout:    idleTimeout,
		sessionTimeout: DefaultSessionTimeout,
		timeMode:       mode,
		projectStart:   nowSec,
		fileStart:      nowSec,
		lastActivity:   now,
		isIdle:         false,
	}
}

// OnActivity records an incoming editor event, updating file and activity timestamps.
// Returns true if the tracker transitioned from idle to active.
func (t *SessionTracker) OnActivity(filePath string) bool {
	return t.OnActivityAt(filePath, time.Now())
}

// OnActivityAt records an incoming editor event at the given timestamp.
// Returns true if the tracker transitioned from idle to active.
func (t *SessionTracker) OnActivityAt(filePath string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	wasIdle := t.isIdle

	t.lastActivity = now
	t.isIdle = false

	if filePath != "" && filePath != t.currentFile {
		t.currentFile = filePath
		t.fileStart = now.Unix()
	}

	return wasIdle
}

// CheckIdle evaluates whether elapsed inactivity meets or exceeds the idle timeout.
// Returns true if the state transitioned from active to idle.
// If idleTimeout <= 0 or elapsed time is below the threshold (e.g. after the user
// increased idleTimeoutMins), isIdle is cleared back to false.
func (t *SessionTracker) CheckIdle(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.idleTimeout <= 0 {
		t.isIdle = false
		return false
	}

	if now.Sub(t.lastActivity) >= t.idleTimeout {
		if t.isIdle {
			return false
		}
		t.isIdle = true
		return true
	}

	t.isIdle = false
	return false
}

// CheckSessionExpiry resets the session start timer if elapsed inactivity exceeds the threshold.
// If resetOnReturn is true, the threshold is idleTimeout; otherwise it is sessionTimeout.
// Returns true if the session expired and a new start timestamp was recorded.
func (t *SessionTracker) CheckSessionExpiry(now time.Time, resetOnReturn bool) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	gap := t.sessionTimeout
	if resetOnReturn && t.idleTimeout > 0 {
		gap = t.idleTimeout
	}
	if gap <= 0 {
		gap = DefaultSessionTimeout
	}

	if now.Sub(t.lastActivity) >= gap {
		nowSec := now.Unix()
		t.projectStart = nowSec
		t.fileStart = nowSec
		return true
	}
	return false
}

// IsIdle returns the current idle state.
func (t *SessionTracker) IsIdle() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.isIdle
}

// SetIdle forces the tracker into idle state.
func (t *SessionTracker) SetIdle(idle bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.isIdle = idle
}

// TimestampStart returns the appropriate epoch start timestamp according to the configured TimeMode.
// Returns 0 if TimeModeNone or when idle.
func (t *SessionTracker) TimestampStart() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()

	switch t.timeMode {
	case TimeModeProject:
		return t.projectStart
	case TimeModeFile:
		return t.fileStart
	default:
		return 0
	}
}

// SetTimeMode updates the timestamp tracking strategy.
func (t *SessionTracker) SetTimeMode(mode TimeMode) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.timeMode = mode
}

// SetIdleTimeout updates the inactivity duration threshold.
// Passing <= 0 disables idle transitions and clears any active idle state.
func (t *SessionTracker) SetIdleTimeout(timeout time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if timeout <= 0 {
		t.idleTimeout = 0
		t.isIdle = false
		return
	}
	t.idleTimeout = timeout
}

// IdleTimeout returns the configured inactivity threshold (0 when disabled).
func (t *SessionTracker) IdleTimeout() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.idleTimeout
}

// LastActivity returns the recorded timestamp of the last editor activity.
func (t *SessionTracker) LastActivity() time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastActivity
}

// SetSessionTimeout updates the session gap threshold.
func (t *SessionTracker) SetSessionTimeout(timeout time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if timeout > 0 {
		t.sessionTimeout = timeout
	}
}

// ResetProject resets the project timer (e.g. when switching projects/workspaces).
func (t *SessionTracker) ResetProject() {
	t.ResetProjectAt(time.Now())
}

// ResetProjectAt resets the project timer using the provided timestamp.
func (t *SessionTracker) ResetProjectAt(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()

	nowSec := now.Unix()
	t.projectStart = nowSec
	t.fileStart = nowSec
}

// SetProjectStart overrides the project start epoch timestamp (e.g. from persisted storage).
func (t *SessionTracker) SetProjectStart(start int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if start > 0 {
		t.projectStart = start
	}
}

// SetLastActivity overrides the last activity time (e.g. from persisted storage).
func (t *SessionTracker) SetLastActivity(lastSec int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if lastSec > 0 {
		t.lastActivity = time.Unix(lastSec, 0)
	}
}
