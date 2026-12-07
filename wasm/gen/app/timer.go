package app

import (
	"encoding/json"
	"strings"
	"time"

	"OpenIDEA-Discord-Rcp/pkg/config"
)

const (
	// TimerIDPresenceTick is the single self-scheduled one-shot timer (API 1.21)
	// that drives accurate AFK transitions and keeps the plugin instance alive
	// across OpenIDEA's 5-minute (300s) idle reclaim window when presence should stay up.
	TimerIDPresenceTick = "presence-tick"

	// KeepaliveIntervalMs is 4 minutes — 60 seconds below OpenIDEA's 300s
	// idle_timeout — preventing host reclaim while active presence is shown.
	KeepaliveIntervalMs uint32 = 240_000

	// MinTimerDelayMs guards against tight loops and stays well above OpenIDEA's
	// 250 ms minimum for events.schedule.
	MinTimerDelayMs uint32 = 1_000

	// CaretActivityThrottle bounds how often settled caret movement refreshes the
	// persisted last-activity clock during continuous typing/navigation.
	CaretActivityThrottle = 15 * time.Second
)

// caretMovedPayload mirrors OpenIDEA's `caret-moved` event JSON payload (API 1.15).
// Contains only path and cursor coordinates — never any file contents.
type caretMovedPayload struct {
	Path    string `json:"path"`
	Line    uint32 `json:"line"`
	Col     uint32 `json:"col"`
	Settled bool   `json:"settled"`
}

func parseCaretMoved(data string) (caretMovedPayload, bool) {
	var p caretMovedPayload
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		return caretMovedPayload{}, false
	}
	return p, true
}

func parseJSONStringPayload(data string) (string, bool) {
	var s string
	if err := json.Unmarshal([]byte(data), &s); err != nil {
		return "", false
	}
	return strings.TrimSpace(s), true
}

// computeNextTimerDelay decides whether the plugin should arm a one-shot
// `events.schedule` timer and after how many milliseconds it should fire.
//
// Design goals:
//  1. Never wake an idle plugin when presence is disabled, paused, or hidden due to AFK
//     (`whileIdle == "hide_presence"` after timeout), allowing OpenIDEA to reclaim memory.
//  2. When AFK detection is disabled (`!cfg.IdleDetectionEnabled()`) or `whileIdle == "keep_showing"`,
//     fire a keepalive every 4 minutes so OpenIDEA's 5-minute reclaim does not drop Discord presence.
//  3. When AFK detection is enabled (`show_idling` or `hide_presence`), fire at the exact remaining
//     duration until `idleTimeout` — capped at 4 minutes per step so long timeouts (e.g. 15m)
//     do not suffer an intermediate 5-minute reclaim before the user actually goes idle.
//  4. Once in `show_idling` state, continue firing every 4 minutes so the "Idle" status stays visible.
func computeNextTimerDelay(
	cfg config.Settings,
	paused bool,
	isIdle bool,
	lastActivity time.Time,
	now time.Time,
) (uint32, bool) {
	if !cfg.Enabled || paused {
		return 0, false
	}

	if !cfg.IdleDetectionEnabled() || cfg.WhileIdle == "keep_showing" {
		return KeepaliveIntervalMs, true
	}

	if isIdle {
		if cfg.WhileIdle == "hide_presence" {
			return 0, false
		}
		// show_idling: keep the idle presence alive on Discord.
		return KeepaliveIntervalMs, true
	}

	timeout := cfg.ParsedIdleTimeout()
	if timeout <= 0 {
		return KeepaliveIntervalMs, true
	}

	elapsed := now.Sub(lastActivity)
	if elapsed < 0 {
		elapsed = 0
	}
	remaining := timeout - elapsed
	if remaining <= 0 {
		return MinTimerDelayMs, true
	}

	delayMs := uint64(remaining.Milliseconds())
	if delayMs < uint64(MinTimerDelayMs) {
		delayMs = uint64(MinTimerDelayMs)
	}
	if delayMs > uint64(KeepaliveIntervalMs) {
		delayMs = uint64(KeepaliveIntervalMs)
	}
	return uint32(delayMs), true
}
