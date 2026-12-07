//go:build !wasm

package app

import "wit_component/openidea_plugin_ui"

func hostSubscribeEvent(_ string) {}

func hostScheduleTimer(_ string, _ uint32) error {
	return nil
}

func hostCancelScheduleTimer(_ string) {}

func hostSetStatusItem(_ string, _ openidea_plugin_ui.StatusItem) {}
