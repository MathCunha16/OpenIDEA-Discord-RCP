package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"OpenIDEA-Discord-Rcp/pkg/config"
	"OpenIDEA-Discord-Rcp/pkg/ide"
	"wit_component/openidea_plugin_events"
	"wit_component/openidea_plugin_types"

	witTypes "go.bytecodealliance.org/pkg/wit/types"
)

type timerCall struct {
	id      string
	afterMs uint32
}

type testHarness struct {
	app           *App
	now           time.Time
	connected     bool
	scheduled     []timerCall
	cancelled     []string
	updateFiles   []string
	updateIdle    []bool
	clearCount    int
	reloadCount   int
	reloadChanged []bool
}

func newTestHarness(base time.Time, cfg config.Settings, projectRoot string) *testHarness {
	a := newApp()
	a.settings = cfg
	if cfg.IdleDetectionEnabled() {
		a.tracker.SetIdleTimeout(cfg.ParsedIdleTimeout())
	} else {
		a.tracker.SetIdleTimeout(0)
	}
	a.tracker.SetSessionTimeout(cfg.ParsedSessionTimeout())
	a.tracker.SetTimeMode(cfg.ParsedTimeMode())
	applyTemplateSettings(a.engine, cfg)
	a.verifiedProjectRoot = projectRoot
	a.activeProjectRoot = projectRoot
	a.needsHostReload = false

	h := &testHarness{
		app:       a,
		now:       base,
		connected: true,
	}
	a.nowFn = func() time.Time { return h.now }
	a.scheduleFn = func(id string, afterMs uint32) error {
		h.scheduled = append(h.scheduled, timerCall{id: id, afterMs: afterMs})
		return nil
	}
	a.cancelScheduleFn = func(id string) {
		h.cancelled = append(h.cancelled, id)
	}
	a.storage.RecordActivityAt(base)
	a.tracker.OnActivityAt("", base)
	return h
}

func (h *testHarness) advance(d time.Duration) {
	h.now = h.now.Add(d)
}

func (h *testHarness) dispatch(projectRoot string, events ...openidea_plugin_events.Event) {
	h.app.handleEventBatch(
		events,
		projectRoot,
		func(hasSettingsChanged bool) {
			h.reloadCount++
			h.reloadChanged = append(h.reloadChanged, hasSettingsChanged)
			h.app.verifiedProjectRoot = projectRoot
		},
		func(eventFile string) error {
			if projectRoot != "" {
				h.app.activeProjectRoot = projectRoot
			}
			isIdle := h.app.settings.IdleDetectionEnabled() && h.app.tracker.IsIdle()
			h.updateFiles = append(h.updateFiles, eventFile)
			h.updateIdle = append(h.updateIdle, isIdle)
			if !h.app.settings.Enabled || (isIdle && h.app.settings.WhileIdle == "hide_presence") {
				h.app.cancelPresenceTimer()
				h.clearCount++
				h.app.presenceCleared = true
				return nil
			}
			h.app.presenceCleared = false
			return nil
		},
		func() error {
			h.clearCount++
			h.app.presenceCleared = true
			return nil
		},
		func() bool {
			return h.connected
		},
	)
}

func (h *testHarness) lastScheduled() (timerCall, bool) {
	if len(h.scheduled) == 0 {
		return timerCall{}, false
	}
	return h.scheduled[len(h.scheduled)-1], true
}

func makeTimerEvent(id string) openidea_plugin_events.Event {
	return openidea_plugin_events.MakeEventOther(openidea_plugin_types.Extension{
		Kind: "timer",
		Data: strconv.Quote(id),
	})
}

func makeCaretEvent(path string, line, col uint32, settled bool) openidea_plugin_events.Event {
	settledStr := "false"
	if settled {
		settledStr = "true"
	}
	return openidea_plugin_events.MakeEventOther(openidea_plugin_types.Extension{
		Kind: "caret-moved",
		Data: `{"path":` + strconv.Quote(path) + `,"line":` + strconv.FormatUint(uint64(line), 10) + `,"col":` + strconv.FormatUint(uint64(col), 10) + `,"settled":` + settledStr + `}`,
	})
}

func makeProjectClosedEvent(root string) openidea_plugin_events.Event {
	return openidea_plugin_events.MakeEventOther(openidea_plugin_types.Extension{
		Kind: "project-closed",
		Data: strconv.Quote(root),
	})
}

func makeSettingsChangedEvent() openidea_plugin_events.Event {
	return openidea_plugin_events.MakeEventOther(openidea_plugin_types.Extension{
		Kind: "settings-changed",
		Data: `["detectIdle"]`,
	})
}

func TestComputeNextTimerDelayMatrix(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)

	tests := []struct {
		name         string
		mutate       func(*config.Settings)
		paused       bool
		isIdle       bool
		elapsed      time.Duration
		wantSchedule bool
		wantDelayMs  uint32
	}{
		{
			name:         "disabled cancels timer",
			mutate:       func(c *config.Settings) { c.Enabled = false },
			wantSchedule: false,
		},
		{
			name:         "paused cancels timer",
			paused:       true,
			wantSchedule: false,
		},
		{
			name:         "detectIdle false schedules 4m keepalive",
			mutate:       func(c *config.Settings) { c.DetectIdle = false },
			wantSchedule: true,
			wantDelayMs:  KeepaliveIntervalMs,
		},
		{
			name:         "idleTimeoutMins 0 (never) schedules 4m keepalive",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 0 },
			wantSchedule: true,
			wantDelayMs:  KeepaliveIntervalMs,
		},
		{
			name:         "whileIdle keep_showing while active schedules 4m keepalive",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 5; c.WhileIdle = "keep_showing" },
			wantSchedule: true,
			wantDelayMs:  KeepaliveIntervalMs,
		},
		{
			name:         "whileIdle keep_showing while idle continues 4m keepalive",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 5; c.WhileIdle = "keep_showing" },
			isIdle:       true,
			elapsed:      10 * time.Minute,
			wantSchedule: true,
			wantDelayMs:  KeepaliveIntervalMs,
		},
		{
			name:         "show_idling 2m timeout fresh activity schedules exact 2m",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 2; c.WhileIdle = "show_idling" },
			elapsed:      0,
			wantSchedule: true,
			wantDelayMs:  120_000,
		},
		{
			name:         "show_idling 2m timeout after 90s schedules remaining 30s",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 2; c.WhileIdle = "show_idling" },
			elapsed:      90 * time.Second,
			wantSchedule: true,
			wantDelayMs:  30_000,
		},
		{
			name:         "show_idling 10m timeout caps first step at 4m to prevent 5m reclaim",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 10; c.WhileIdle = "show_idling" },
			elapsed:      0,
			wantSchedule: true,
			wantDelayMs:  KeepaliveIntervalMs,
		},
		{
			name:         "show_idling 10m timeout after 8m schedules exact remaining 2m",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 10; c.WhileIdle = "show_idling" },
			elapsed:      8 * time.Minute,
			wantSchedule: true,
			wantDelayMs:  120_000,
		},
		{
			name:         "show_idling already idle keeps 4m keepalive so idle status stays visible",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 5; c.WhileIdle = "show_idling" },
			isIdle:       true,
			elapsed:      12 * time.Minute,
			wantSchedule: true,
			wantDelayMs:  KeepaliveIntervalMs,
		},
		{
			name:         "hide_presence 2m timeout active schedules exact 2m",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 2; c.WhileIdle = "hide_presence" },
			elapsed:      0,
			wantSchedule: true,
			wantDelayMs:  120_000,
		},
		{
			name:         "hide_presence 10m timeout caps first step at 4m",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 10; c.WhileIdle = "hide_presence" },
			elapsed:      0,
			wantSchedule: true,
			wantDelayMs:  KeepaliveIntervalMs,
		},
		{
			name:         "hide_presence already idle cancels timer to allow host reclaim",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 5; c.WhileIdle = "hide_presence" },
			isIdle:       true,
			elapsed:      5 * time.Minute,
			wantSchedule: false,
		},
		{
			name:         "sub-second remaining clamps to MinTimerDelayMs",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 1; c.WhileIdle = "show_idling" },
			elapsed:      59*time.Second + 800*time.Millisecond,
			wantSchedule: true,
			wantDelayMs:  MinTimerDelayMs,
		},
		{
			name:         "negative elapsed (clock skew) clamps cleanly to keepalive/timeout",
			mutate:       func(c *config.Settings) { c.DetectIdle = true; c.IdleTimeoutMins = 2; c.WhileIdle = "show_idling" },
			elapsed:      -30 * time.Second,
			wantSchedule: true,
			wantDelayMs:  120_000,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.DefaultSettings()
			if tt.mutate != nil {
				tt.mutate(&cfg)
			}
			now := base.Add(tt.elapsed)
			gotDelay, gotSched := computeNextTimerDelay(cfg, tt.paused, tt.isIdle, base, now)
			if gotSched != tt.wantSchedule {
				t.Fatalf("shouldSchedule = %v, want %v (delay=%d)", gotSched, tt.wantSchedule, gotDelay)
			}
			if gotDelay != tt.wantDelayMs {
				t.Errorf("delayMs = %d, want %d", gotDelay, tt.wantDelayMs)
			}
		})
	}
}

// Regression: With detectIdle=false (or idleTimeoutMins=0), OpenIDEA's 5-minute
// idle reclaim previously dropped Discord presence. The 4-minute API 1.21 timer
// must fire continuously, keeping the instance alive and never entering AFK.
func TestKeepalivePreventsFiveMinuteReclaimWhenDetectIdleFalse(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	project := "/work/demo"
	cfg := config.DefaultSettings()
	cfg.DetectIdle = false

	h := newTestHarness(base, cfg, project)

	// User opens a file at t=0
	h.dispatch(project, openidea_plugin_events.MakeEventFileOpened("/work/demo/main.go"))
	call, ok := h.lastScheduled()
	if !ok || call.id != TimerIDPresenceTick || call.afterMs != KeepaliveIntervalMs {
		t.Fatalf("expected 4m keepalive scheduled at t=0, got %+v (ok=%v)", call, ok)
	}

	// Simulate 16 minutes (4 keepalive cycles) with zero editor events
	for cycle := 1; cycle <= 4; cycle++ {
		h.advance(4 * time.Minute)
		h.dispatch(project, makeTimerEvent(TimerIDPresenceTick))

		if h.app.tracker.IsIdle() {
			t.Fatalf("cycle %d: tracker became idle even though DetectIdle=false", cycle)
		}
		if h.clearCount != 0 {
			t.Fatalf("cycle %d: presence was unexpectedly cleared", cycle)
		}
		if len(h.cancelled) != 0 {
			t.Fatalf("cycle %d: timer was unexpectedly cancelled", cycle)
		}
		c, ok := h.lastScheduled()
		if !ok || c.afterMs != KeepaliveIntervalMs {
			t.Fatalf("cycle %d: expected keepalive re-armed for %dms, got %+v", cycle, KeepaliveIntervalMs, c)
		}
	}

	if len(h.scheduled) != 5 {
		t.Errorf("expected 5 schedule calls (initial + 4 keepalives), got %d", len(h.scheduled))
	}
}

// Regression: Long idle timeout (e.g. 10m) must step in <=4m increments so the
// plugin is never reclaimed at 5m, and must transition to idle at the exact 10m mark.
func TestLongIdleTimeoutMultiStepExactTransition(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	project := "/work/demo"
	cfg := config.DefaultSettings()
	cfg.DetectIdle = true
	cfg.IdleTimeoutMins = 10
	cfg.WhileIdle = "show_idling"

	h := newTestHarness(base, cfg, project)

	// t=0m: editor focused -> schedules 4m step (clamped from 10m)
	h.dispatch(project, openidea_plugin_events.MakeEventEditorFocused(witTypes.Some("/work/demo/main.go")))
	c, _ := h.lastScheduled()
	if c.afterMs != KeepaliveIntervalMs {
		t.Fatalf("t=0m: want 240000ms, got %d", c.afterMs)
	}

	// t=4m: keepalive step -> still active, schedules another 4m step
	h.advance(4 * time.Minute)
	h.dispatch(project, makeTimerEvent(TimerIDPresenceTick))
	if h.app.tracker.IsIdle() {
		t.Fatalf("t=4m: must still be active (timeout is 10m)")
	}
	c, _ = h.lastScheduled()
	if c.afterMs != KeepaliveIntervalMs {
		t.Fatalf("t=4m: want 240000ms, got %d", c.afterMs)
	}

	// t=8m: keepalive step -> still active, schedules exact remaining 2m (120000ms)
	h.advance(4 * time.Minute)
	h.dispatch(project, makeTimerEvent(TimerIDPresenceTick))
	if h.app.tracker.IsIdle() {
		t.Fatalf("t=8m: must still be active (timeout is 10m)")
	}
	c, _ = h.lastScheduled()
	if c.afterMs != 120_000 {
		t.Fatalf("t=8m: want exact remaining 120000ms, got %d", c.afterMs)
	}

	// t=10m: exact timeout reached -> transitions to idle and switches to 4m keepalive
	h.advance(2 * time.Minute)
	h.dispatch(project, makeTimerEvent(TimerIDPresenceTick))
	if !h.app.tracker.IsIdle() {
		t.Fatalf("t=10m: expected tracker to be idle")
	}
	if !h.updateIdle[len(h.updateIdle)-1] {
		t.Errorf("t=10m: expected UpdatePresence to see isIdle=true")
	}
	c, _ = h.lastScheduled()
	if c.afterMs != KeepaliveIntervalMs {
		t.Fatalf("t=10m: expected 4m keepalive to keep show_idling alive, got %d", c.afterMs)
	}

	// t=14m: stays idle and keeps 4m keepalive without resetting lastActivity
	h.advance(4 * time.Minute)
	h.dispatch(project, makeTimerEvent(TimerIDPresenceTick))
	if !h.app.tracker.IsIdle() {
		t.Fatalf("t=14m: timer tick must never clear idle state")
	}
	if h.app.storage.GetLastActivity() != base.Unix() {
		t.Errorf("timer ticks must never advance lastActivity: got %d, want %d", h.app.storage.GetLastActivity(), base.Unix())
	}
}

// Regression: Short idle timeout (<5m) with hide_presence must hide exactly on
// time, cancel the timer (so OpenIDEA can reclaim the plugin), and recover
// immediately when the user resumes typing/moving the caret.
func TestShortIdleTimeoutHidePresenceCancelsTimerAndRecoversOnCaret(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	project := "/work/demo"
	cfg := config.DefaultSettings()
	cfg.DetectIdle = true
	cfg.IdleTimeoutMins = 2
	cfg.WhileIdle = "hide_presence"

	h := newTestHarness(base, cfg, project)

	// t=0m: open file -> exact 2m timer
	h.dispatch(project, openidea_plugin_events.MakeEventFileOpened("/work/demo/main.go"))
	c, _ := h.lastScheduled()
	if c.afterMs != 120_000 {
		t.Fatalf("t=0m: expected 120000ms, got %d", c.afterMs)
	}

	// t=2m: timer fires -> becomes idle, hides presence, cancels timer (no further wakeups)
	h.advance(2 * time.Minute)
	schedBefore := len(h.scheduled)
	h.dispatch(project, makeTimerEvent(TimerIDPresenceTick))

	if !h.app.tracker.IsIdle() {
		t.Fatalf("t=2m: expected tracker to be idle")
	}
	if h.clearCount == 0 {
		t.Fatalf("t=2m: expected presence to be cleared on hide_presence")
	}
	if len(h.scheduled) != schedBefore {
		t.Fatalf("t=2m: hide_presence must NOT re-schedule a timer once idle")
	}
	if len(h.cancelled) == 0 || h.app.timerArmed {
		t.Fatalf("t=2m: expected timer cancelled and timerArmed=false")
	}

	// t=7m: user returns and types/moves caret in the same file (settled: true)
	h.advance(5 * time.Minute)
	h.dispatch(project, makeCaretEvent("/work/demo/main.go", 12, 4, true))

	if h.app.tracker.IsIdle() {
		t.Fatalf("t=7m: settled caret move must immediately recover from idle")
	}
	if h.app.presenceCleared {
		t.Fatalf("t=7m: presence must be restored on return")
	}
	c, _ = h.lastScheduled()
	if c.afterMs != 120_000 || !h.app.timerArmed {
		t.Fatalf("t=7m: expected timer re-armed for 120000ms, got %+v (armed=%v)", c, h.app.timerArmed)
	}
}

func TestCaretMovedThrottlingAndPrivacyGuards(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	project := "/work/demo"
	cfg := config.DefaultSettings()
	cfg.DetectIdle = true
	cfg.IdleTimeoutMins = 5
	cfg.WhileIdle = "show_idling"

	h := newTestHarness(base, cfg, project)

	// Initial focus arms the timer at t=0
	h.dispatch(project, openidea_plugin_events.MakeEventEditorFocused(witTypes.Some("/work/demo/main.go")))
	updatesAfterFocus := len(h.updateFiles)
	schedAfterFocus := len(h.scheduled)

	// 1. Unsettled caret move is completely ignored
	h.advance(30 * time.Second)
	h.dispatch(project, makeCaretEvent("/work/demo/main.go", 1, 5, false))
	if len(h.updateFiles) != updatesAfterFocus || len(h.scheduled) != schedAfterFocus {
		t.Errorf("unsettled caret-moved must be ignored")
	}
	if h.app.storage.GetLastActivity() != base.Unix() {
		t.Errorf("unsettled caret-moved must not advance lastActivity")
	}

	// 2. Settled caret move on ignored files (.openidea, virtual {diff}) is ignored
	h.dispatch(project, makeCaretEvent("/work/demo/.openidea/settings.toml", 2, 0, true))
	h.dispatch(project, makeCaretEvent("{diff}", 2, 0, true))
	h.dispatch(project, makeCaretEvent("", 0, 0, true))
	if len(h.updateFiles) != updatesAfterFocus || h.app.storage.GetLastActivity() != base.Unix() {
		t.Errorf("ignored or empty paths in caret-moved must not trigger updates or advance AFK clock")
	}

	// 3. Settled caret move after >= 15s (we are at t=30s) records activity and re-arms timer
	h.dispatch(project, makeCaretEvent("/work/demo/main.go", 10, 2, true))
	if len(h.updateFiles) != updatesAfterFocus+1 {
		t.Fatalf("expected settled caret after 30s to refresh presence")
	}
	t30 := h.now.Unix()
	if h.app.storage.GetLastActivity() != t30 {
		t.Errorf("expected lastActivity=%d, got %d", t30, h.app.storage.GetLastActivity())
	}

	// 4. Another settled caret move 5s later (< CaretActivityThrottle) is throttled
	updatesBeforeThrottle := len(h.updateFiles)
	schedBeforeThrottle := len(h.scheduled)
	h.advance(5 * time.Second)
	h.dispatch(project, makeCaretEvent("/work/demo/main.go", 11, 3, true))
	if len(h.updateFiles) != updatesBeforeThrottle || len(h.scheduled) != schedBeforeThrottle {
		t.Errorf("settled caret within throttle window should be skipped")
	}
	if h.app.storage.GetLastActivity() != t30 {
		t.Errorf("throttled caret move should not rewrite lastActivity")
	}

	// 5. Continuous typing over 10 minutes (settled caret every 2m) never goes AFK
	for i := 0; i < 5; i++ {
		h.advance(2 * time.Minute)
		h.dispatch(project, makeCaretEvent("/work/demo/main.go", uint32(20+i), 0, true))
		if h.app.tracker.IsIdle() {
			t.Fatalf("step %d: user actively typing must not become idle", i)
		}
	}

	// 6. Ignored FileSaved combined with valid caret-moved in same batch still records caret activity
	h.advance(30 * time.Second)
	expectedAct := h.now.Unix()
	h.dispatch(
		project,
		openidea_plugin_events.MakeEventFileSaved("/work/demo/.openidea/settings.toml"),
		makeCaretEvent("/work/demo/main.go", 40, 0, true),
	)
	if h.app.storage.GetLastActivity() != expectedAct {
		t.Errorf("expected caret-moved to record activity even when batch also had ignored FileSaved")
	}
}

func TestProjectClosedClearsPresenceAndCancelsTimer(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	projA := "/work/project-a"
	projB := "/work/project-b"
	cfg := config.DefaultSettings()

	h := newTestHarness(base, cfg, projA)
	h.dispatch(projA, openidea_plugin_events.MakeEventFileOpened("/work/project-a/main.go"))

	// Closing unrelated project B must NOT clear project A's presence or cancel its timer
	h.dispatch(projB, makeProjectClosedEvent(projB))
	if h.clearCount != 0 {
		t.Errorf("closing unrelated project B must not clear active project A presence")
	}
	if len(h.cancelled) != 0 || !h.app.timerArmed {
		t.Errorf("closing unrelated project B must not cancel project A timer")
	}
	if h.app.activeProjectRoot != projA {
		t.Errorf("activeProjectRoot should remain %q, got %q", projA, h.app.activeProjectRoot)
	}

	// Closing active project A clears presence, cancels timer, and drops verifiedProjectRoot
	schedBeforeClose := len(h.scheduled)
	h.dispatch(projA, makeProjectClosedEvent(projA), makeTimerEvent(TimerIDPresenceTick))
	if h.clearCount != 1 {
		t.Errorf("expected ClearPresence called once when active project closes, got %d", h.clearCount)
	}
	if len(h.cancelled) == 0 || h.app.timerArmed {
		t.Errorf("expected presence timer cancelled when active project closes")
	}
	if len(h.scheduled) != schedBeforeClose {
		t.Errorf("closing active project alongside a timer tick must not re-schedule timer")
	}
	if h.app.activeProjectRoot != "" || h.app.verifiedProjectRoot != "" {
		t.Errorf("expected activeProjectRoot and verifiedProjectRoot cleared, got active=%q verified=%q",
			h.app.activeProjectRoot, h.app.verifiedProjectRoot)
	}
}

func TestWindowlessEventsNeverScheduleTimerOrRelaxPrivacy(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	cfg := config.DefaultSettings()
	cfg.PrivacyMode = false
	cfg.ShowGitButton = true

	h := newTestHarness(base, cfg, "")
	h.app.needsHostReload = true
	h.app.verifiedProjectRoot = ""

	// 1. Bare Event_Scheduled with empty projectRoot must do nothing and never schedule
	h.dispatch("", openidea_plugin_events.MakeEventScheduled())
	if len(h.scheduled) != 0 || len(h.updateFiles) != 0 || h.reloadCount != 0 {
		t.Errorf("bare Scheduled must not reload, update, or schedule: sched=%d updates=%d reloads=%d",
			len(h.scheduled), len(h.updateFiles), h.reloadCount)
	}

	// 2. Windowless timer event must NOT reload settings or schedule a windowless timer
	h.dispatch("", makeTimerEvent(TimerIDPresenceTick))
	if len(h.scheduled) != 0 {
		t.Errorf("windowless timer must never schedule another windowless timer")
	}
	if h.reloadCount != 0 {
		t.Errorf("windowless timer must never call ReloadSettings")
	}
	eff := h.app.EffectivePresenceSettings("/work/demo")
	if !eff.PrivacyMode || eff.ShowGitButton {
		t.Errorf("windowless events must never relax Safe Mode privacy")
	}
}

func TestSettingsChangedReprogramsOrCancelsTimer(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	project := "/work/demo"
	cfg := config.DefaultSettings()
	cfg.DetectIdle = true
	cfg.IdleTimeoutMins = 5
	cfg.WhileIdle = "show_idling"

	h := newTestHarness(base, cfg, project)
	h.dispatch(project, openidea_plugin_events.MakeEventFileOpened("/work/demo/main.go"))

	// Advance 6m so tracker is idle
	h.advance(6 * time.Minute)
	h.dispatch(project, makeTimerEvent(TimerIDPresenceTick))
	if !h.app.tracker.IsIdle() {
		t.Fatalf("expected idle at 6m")
	}

	// 1. User increases idleTimeoutMins to 15m -> leaves idle and schedules 4m step
	h.app.settings.IdleTimeoutMins = 15
	h.app.tracker.SetIdleTimeout(15 * time.Minute)
	h.dispatch(project, makeSettingsChangedEvent())
	if h.app.tracker.IsIdle() {
		t.Errorf("increasing idleTimeoutMins to 15m at 6m elapsed must clear idle")
	}
	c, _ := h.lastScheduled()
	if c.afterMs != KeepaliveIntervalMs {
		t.Errorf("expected 4m step for 9m remaining, got %d", c.afterMs)
	}

	// 2. User sets idleTimeoutMins to 0 ("0: never") -> stays active with 4m keepalive
	h.app.settings.IdleTimeoutMins = 0
	h.app.tracker.SetIdleTimeout(0)
	h.advance(20 * time.Minute)
	h.dispatch(project, makeSettingsChangedEvent())
	if h.app.tracker.IsIdle() {
		t.Errorf("idleTimeoutMins=0 must never mark idle")
	}
	c, _ = h.lastScheduled()
	if c.afterMs != KeepaliveIntervalMs {
		t.Errorf("expected 4m keepalive for idleTimeoutMins=0, got %d", c.afterMs)
	}

	// 3. User switches back to 5m + hide_presence while already 26m inactive -> cancels timer
	h.app.settings.IdleTimeoutMins = 5
	h.app.settings.WhileIdle = "hide_presence"
	h.app.tracker.SetIdleTimeout(5 * time.Minute)
	cancelsBefore := len(h.cancelled)
	h.dispatch(project, makeSettingsChangedEvent())
	if !h.app.tracker.IsIdle() {
		t.Errorf("expected idle when lowering timeout below elapsed")
	}
	if len(h.cancelled) <= cancelsBefore || h.app.timerArmed {
		t.Errorf("switching to hide_presence while idle must cancel timer")
	}

	// 4. User disables plugin (enabled=false) -> cancels timer
	h.app.settings.Enabled = false
	cancelsBefore = len(h.cancelled)
	h.dispatch(project, makeSettingsChangedEvent())
	if len(h.cancelled) <= cancelsBefore || h.app.timerArmed {
		t.Errorf("disabling plugin must cancel timer")
	}
}

func TestPausedCancelsTimerAndIgnoresTimerTick(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	project := "/work/demo"
	h := newTestHarness(base, config.DefaultSettings(), project)
	h.app.storage.SetPaused(true)

	h.dispatch(project, makeTimerEvent(TimerIDPresenceTick))
	if len(h.scheduled) != 0 {
		t.Errorf("paused plugin must never schedule timers")
	}
	if len(h.cancelled) == 0 {
		t.Errorf("paused plugin must cancel any stray timer")
	}
	if len(h.updateFiles) != 0 {
		t.Errorf("paused plugin must not call UpdatePresence")
	}
}

// Regression: WhileIdle="keep_showing" must keep the active presence intact
// (including elapsed timestamps, icon role overrides, and repo button) even
// when isIdle is true.
func TestBuildActivityKeepShowingPreservesTimestampsAndIcons(t *testing.T) {
	app := newApp()
	projectRoot := "/work/demo"
	app.settings = config.DefaultSettings()
	app.settings.DetectIdle = true
	app.settings.WhileIdle = "keep_showing"
	app.settings.ShowGitButton = true
	app.settings.FileLargeIconRole = "application"
	app.settings.FileSmallIconRole = "none"
	app.verifiedProjectRoot = projectRoot
	app.needsHostReload = false
	applyTemplateSettings(app.engine, app.settings)

	ev := &ide.EditorEvent{
		File:        "/work/demo/main.go",
		Language:    "go",
		Project:     projectRoot,
		Branch:      "main",
		PrivacyMode: false,
	}

	act := app.buildActivity(ev, "https://github.com/org/demo", true)
	if act.Timestamps == nil || act.Timestamps.Start == 0 {
		t.Errorf("expected keep_showing to preserve elapsed timestamps while idle")
	}
	if !strings.Contains(act.Details, "main.go") {
		t.Errorf("expected keep_showing to keep file details, got %q", act.Details)
	}
	if act.Assets.SmallImage != "" {
		t.Errorf("expected FileSmallIconRole='none' honored under keep_showing, got %q", act.Assets.SmallImage)
	}
	hasRepo := false
	for _, b := range act.Buttons {
		if b.Label == "View on GitHub" {
			hasRepo = true
		}
	}
	if !hasRepo {
		t.Errorf("expected keep_showing to preserve repository button, got %+v", act.Buttons)
	}
}

func TestPayloadParsers(t *testing.T) {
	p, ok := parseCaretMoved(`{"path":"/work/a.go","line":10,"col":4,"settled":true}`)
	if !ok || p.Path != "/work/a.go" || p.Line != 10 || p.Col != 4 || !p.Settled {
		t.Errorf("unexpected parseCaretMoved result: %+v (ok=%v)", p, ok)
	}
	if _, ok := parseCaretMoved(`not-json`); ok {
		t.Errorf("expected invalid JSON to fail parseCaretMoved")
	}

	s, ok := parseJSONStringPayload(`"presence-tick"`)
	if !ok || s != "presence-tick" {
		t.Errorf("unexpected parseJSONStringPayload result: %q (ok=%v)", s, ok)
	}
	if _, ok := parseJSONStringPayload(`123`); ok {
		t.Errorf("expected non-string JSON to fail parseJSONStringPayload")
	}
}
