package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"OpenIDEA-Discord-Rcp/pkg/config"
	"OpenIDEA-Discord-Rcp/pkg/ide"
	"wit_component/openidea_plugin_events"

	witTypes "go.bytecodealliance.org/pkg/wit/types"
)

func TestProjectSessionStartKey(t *testing.T) {
	globalKey := projectSessionStartKey("")
	if globalKey != StorageKeySessionStart {
		t.Fatalf("expected global key %q, got %q", StorageKeySessionStart, globalKey)
	}

	kA := projectSessionStartKey("/work/project-a")
	kB := projectSessionStartKey("/work/project-b")
	if kA == globalKey || kB == globalKey || kA == kB {
		t.Errorf("expected distinct project session keys, got global=%q A=%q B=%q", globalKey, kA, kB)
	}
	if len(kA) > 128 || len(kB) > 128 {
		t.Errorf("session key exceeded OpenIDEA 128-byte limit: lenA=%d lenB=%d", len(kA), len(kB))
	}
	if projectSessionStartKey("/work/project-a") != kA {
		t.Errorf("projectSessionStartKey must be deterministic")
	}
}

func TestProjectSessionStartIsolationAndLegacyPurge(t *testing.T) {
	s := NewStorageManager()
	t0 := time.Unix(1_700_000_000, 0)

	// Simulate an old v0.5.0 global session-start key from 4 hours ago
	fourHoursAgo := t0.Add(-4 * time.Hour)
	_ = s.SetString(StorageKeySessionStart, strconv.FormatInt(fourHoursAgo.Unix(), 10))
	s.RecordActivityAt(t0)

	// Opening Project B must NOT inherit the 4-hour-old global timestamp, even with huge gap
	hugeGap := int64((99_999_999 * time.Minute).Seconds())
	startB := s.GetProjectSessionStartWithGap("/work/project-b", hugeGap, t0)
	if startB != t0.Unix() {
		t.Fatalf("expected new project B to start at %d (00:00), got %d (inherited stale global timestamp)", t0.Unix(), startB)
	}
	// Legacy global key must have been purged
	if raw := s.GetString(StorageKeySessionStart); raw != "" {
		t.Errorf("expected legacy global StorageKeySessionStart purged, still got %q", raw)
	}

	// Corrupt, non-positive, and future-dated persisted values are rejected and replaced with now
	keyC := projectSessionStartKey("/work/project-c")
	for _, bad := range []string{"not-a-number", "0", "-500", strconv.FormatInt(t0.Add(5*time.Minute).Unix(), 10)} {
		_ = s.SetString(keyC, bad)
		got := s.GetProjectSessionStartWithGap("/work/project-c", hugeGap, t0)
		if got != t0.Unix() {
			t.Errorf("corrupt/invalid value %q should reset to %d, got %d", bad, t0.Unix(), got)
		}
	}
}

// Regression: Reproduces the exact user report — working on Project A for 4h,
// closing the project/IDE (project-closed), and reopening it seconds later with
// a huge sessionTimeoutMins (99999999) must start a fresh timer from 00:00.
func TestProjectClosedResetsSessionStartEvenWithHugeSessionTimeout(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	projA := "/work/project-a"
	cfg := config.DefaultSettings()
	cfg.DetectIdle = false
	cfg.TimeMode = "project"
	cfg.SessionTimeoutMins = 99_999_999

	h := newTestHarness(t0, cfg, projA)
	// Simulate project A having started at t0 and worked on for 4 hours
	h.app.storage.ResetProjectSessionStartAt(projA, t0)
	h.app.tracker.SetProjectStart(t0.Unix())
	h.advance(4 * time.Hour)
	h.dispatch(projA, openidea_plugin_events.MakeEventFileOpened("/work/project-a/main.go"))
	if got := h.app.tracker.TimestampStart(); got != t0.Unix() {
		t.Fatalf("before close: expected start=%d, got %d", t0.Unix(), got)
	}

	// Close the project / IDE
	h.dispatch(projA, makeProjectClosedEvent(projA))
	if raw := h.app.storage.GetString(projectSessionStartKey(projA)); raw != "" {
		t.Fatalf("expected project A session-start deleted on project-closed, got %q", raw)
	}

	// Reopen project A 5 seconds later
	h.advance(5 * time.Second)
	reopenTime := h.now.Unix()
	h.dispatch(projA, openidea_plugin_events.MakeEventEditorFocused(witTypes.Some("/work/project-a/main.go")))

	if got := h.app.tracker.TimestampStart(); got != reopenTime {
		t.Errorf("after close + reopen: expected fresh start=%d (00:00), got %d (stale 4h timer)", reopenTime, got)
	}
}

// Closing an unrelated background project B clears B's session start without
// disrupting active project A's elapsed timer, presence, or keepalive timer.
func TestProjectClosedUnrelatedProjectClearsItsOwnSessionOnly(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	projA := "/work/project-a"
	projB := "/work/project-b"
	cfg := config.DefaultSettings()
	cfg.DetectIdle = false
	cfg.SessionTimeoutMins = 99_999_999

	h := newTestHarness(t0, cfg, projA)
	h.app.storage.ResetProjectSessionStartAt(projA, t0)
	h.app.tracker.SetProjectStart(t0.Unix())
	h.dispatch(projA, openidea_plugin_events.MakeEventFileOpened("/work/project-a/a.go"))

	// Project B also had an open session started 1h later
	tB := t0.Add(1 * time.Hour)
	h.app.storage.ResetProjectSessionStartAt(projB, tB)

	// Close project B while project A remains active
	h.advance(2 * time.Hour)
	h.dispatch(projB, makeProjectClosedEvent(projB))

	if raw := h.app.storage.GetString(projectSessionStartKey(projB)); raw != "" {
		t.Errorf("expected closed project B's session-start cleared, got %q", raw)
	}
	if raw := h.app.storage.GetString(projectSessionStartKey(projA)); raw != strconv.FormatInt(t0.Unix(), 10) {
		t.Errorf("closing B must preserve active project A's session-start %d, got %q", t0.Unix(), raw)
	}
	if h.app.tracker.TimestampStart() != t0.Unix() {
		t.Errorf("closing B must not reset active project A's tracker timestamp")
	}

	// Reopening B at t0+3h starts fresh at t0+3h
	h.advance(1 * time.Hour)
	reopenB := h.now.Unix()
	h.dispatch(projB, openidea_plugin_events.MakeEventFileOpened("/work/project-b/b.go"))
	if got := h.app.tracker.TimestampStart(); got != reopenB {
		t.Errorf("reopened project B must start at %d, got %d", reopenB, got)
	}

	// Switching back to A (still open) restores A's original start t0
	h.advance(5 * time.Minute)
	h.dispatch(projA, openidea_plugin_events.MakeEventEditorFocused(witTypes.Some("/work/project-a/a.go")))
	if got := h.app.tracker.TimestampStart(); got != t0.Unix() {
		t.Errorf("switching back to open project A must restore %d, got %d", t0.Unix(), got)
	}
}

// Switching between two concurrently open projects keeps each project's own
// elapsed start timestamp isolated.
func TestSwitchingOpenProjectsPreservesEachProjectsTimer(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	projA := "/work/alpha"
	projB := "/work/beta"
	cfg := config.DefaultSettings()
	cfg.DetectIdle = false
	cfg.SessionTimeoutMins = 180 // 3h

	h := newTestHarness(t0, cfg, "")
	h.app.activeProjectRoot = ""

	// Open A at t0
	h.dispatch(projA, openidea_plugin_events.MakeEventFileOpened("/work/alpha/main.go"))
	if got := h.app.tracker.TimestampStart(); got != t0.Unix() {
		t.Fatalf("A initial start: got %d, want %d", got, t0.Unix())
	}

	// Open B at t0 + 1h -> B must NOT inherit A's t0
	h.advance(1 * time.Hour)
	tB := h.now.Unix()
	h.dispatch(projB, openidea_plugin_events.MakeEventFileOpened("/work/beta/main.go"))
	if got := h.app.tracker.TimestampStart(); got != tB {
		t.Fatalf("B initial start: got %d, want %d (must not inherit A)", got, tB)
	}

	// Switch back to A at t0 + 1h30m -> restores A's t0
	h.advance(30 * time.Minute)
	h.dispatch(projA, openidea_plugin_events.MakeEventEditorFocused(witTypes.Some("/work/alpha/main.go")))
	if got := h.app.tracker.TimestampStart(); got != t0.Unix() {
		t.Errorf("return to A: got %d, want %d", got, t0.Unix())
	}

	// Switch back to B at t0 + 1h40m -> restores B's tB
	h.advance(10 * time.Minute)
	h.dispatch(projB, openidea_plugin_events.MakeEventEditorFocused(witTypes.Some("/work/beta/main.go")))
	if got := h.app.tracker.TimestampStart(); got != tB {
		t.Errorf("return to B: got %d, want %d", got, tB)
	}
}

// Idle reclaim on the same open project keeps the session start within the
// sessionTimeoutMins gap, while a crash/sleep exceeding the gap resets it.
func TestIdleReclaimPreservesProjectSessionStartWithinGap(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	projA := "/work/alpha"
	cfg := config.DefaultSettings()
	cfg.SessionTimeoutMins = 30

	s := NewStorageManager()
	s.RecordActivityAt(t0)
	start := s.GetProjectSessionStartWithGap(projA, 30*60, t0)
	if start != t0.Unix() {
		t.Fatalf("expected initial start=%d, got %d", t0.Unix(), start)
	}

	// 10m later (reclaim without project-closed, < 30m gap) -> preserved
	t10m := t0.Add(10 * time.Minute)
	if got := s.GetProjectSessionStartWithGap(projA, 30*60, t10m); got != t0.Unix() {
		t.Errorf("expected session preserved within 30m gap: got %d, want %d", got, t0.Unix())
	}

	// 2h later (PC sleep/crash without project-closed, >= 30m gap) -> resets to t2h
	t2h := t0.Add(2 * time.Hour)
	if got := s.GetProjectSessionStartWithGap(projA, 30*60, t2h); got != t2h.Unix() {
		t.Errorf("expected session reset after 2h hiatus: got %d, want %d", got, t2h.Unix())
	}
}

func TestApplyTemplateSettingsPropagatesIDELogo(t *testing.T) {
	app := newApp()
	projectRoot := "/work/demo"
	app.verifiedProjectRoot = projectRoot
	app.needsHostReload = false

	ev := &ide.EditorEvent{
		File:     "/work/demo/main.go",
		Language: "go",
		Project:  projectRoot,
		Branch:   "main",
	}

	// Default ("new") -> openidea_new.png (cache-busted URL for Discord media proxy)
	cfgNew := config.DefaultSettings()
	cfgNew.IDELogo = "new"
	app.settings = cfgNew
	applyTemplateSettings(app.engine, cfgNew)
	actNew := app.buildActivity(ev, "", false)
	if !strings.HasSuffix(actNew.Assets.SmallImage, "/applications/openidea_new.png") {
		t.Errorf("expected new logo URL ending in /applications/openidea_new.png, got %q", actNew.Assets.SmallImage)
	}

	// Legacy ("legacy") -> openidea_legacy.png
	cfgLegacy := config.DefaultSettings()
	cfgLegacy.IDELogo = "legacy"
	app.settings = cfgLegacy
	applyTemplateSettings(app.engine, cfgLegacy)
	actLegacy := app.buildActivity(ev, "", false)
	if !strings.HasSuffix(actLegacy.Assets.SmallImage, "/applications/openidea_legacy.png") {
		t.Errorf("expected legacy logo URL ending in /applications/openidea_legacy.png, got %q", actLegacy.Assets.SmallImage)
	}

	// Idle with legacy logo -> both LargeImage and SmallImage use openidea_legacy.png
	actIdleLegacy := app.buildActivity(ev, "", true)
	if !strings.HasSuffix(actIdleLegacy.Assets.LargeImage, "/applications/openidea_legacy.png") {
		t.Errorf("expected idle large image to use openidea_legacy.png, got %q", actIdleLegacy.Assets.LargeImage)
	}
	if !strings.HasSuffix(actIdleLegacy.Assets.SmallImage, "/applications/openidea_legacy.png") {
		t.Errorf("expected idle small image to use openidea_legacy.png, got %q", actIdleLegacy.Assets.SmallImage)
	}
}
