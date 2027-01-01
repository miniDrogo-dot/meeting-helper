package main

import "github.com/gen2brain/malgo"

func audioBackends() []malgo.Backend { return []malgo.Backend{malgo.BackendWasapi} }

// loopStandIn lets test builds name an input to use where loopback is missing (Wine).
var loopStandIn string

func captureConfig(name, devName string) (malgo.DeviceConfig, error) {
	if name == "pc" && loopStandIn != "" {
		name, devName = "mic", loopStandIn
	}
	if name == "pc" { // WASAPI loopback: what the speakers or headset are playing
		cfg := malgo.DefaultDeviceConfig(malgo.Loopback)
		if id := findDevice(malgo.Playback, devName); id != nil {
			cfg.Capture.DeviceID = id.Pointer()
		}
		return cfg, nil
	}
	cfg := malgo.DefaultDeviceConfig(malgo.Capture)
	if id := findDevice(malgo.Capture, devName); id != nil {
		cfg.Capture.DeviceID = id.Pointer()
	}
	return cfg, nil
}
