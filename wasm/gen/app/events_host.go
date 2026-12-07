//go:build wasm

package app

import (
	"fmt"

	"wit_component/openidea_plugin_events"
	"wit_component/openidea_plugin_ui"
)

func hostSubscribeEvent(kind string) {
	_ = openidea_plugin_events.Subscribe(kind)
}

func hostScheduleTimer(id string, afterMs uint32) error {
	res := openidea_plugin_events.Schedule(id, afterMs)
	if res.IsErr() {
		return fmt.Errorf("events.schedule(%s, %d): %s", id, afterMs, formatError(res.Err()))
	}
	return nil
}

func hostCancelScheduleTimer(id string) {
	openidea_plugin_events.CancelSchedule(id)
}

func hostSetStatusItem(id string, item openidea_plugin_ui.StatusItem) {
	openidea_plugin_ui.SetStatusItem(id, item)
}
