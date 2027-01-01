//go:build !windows

package main

import (
	"errors"
	"strings"

	"github.com/gen2brain/malgo"
)

func audioBackends() []malgo.Backend { return nil }

// On Linux the PulseAudio "Monitor of ..." source plays the part of loopback.
func captureConfig(name, devName string) (malgo.DeviceConfig, error) {
	cfg := malgo.DefaultDeviceConfig(malgo.Capture)
	if name == "pc" && devName == "" {
		for _, d := range listDevices(malgo.Capture) {
			if strings.HasPrefix(d, "Monitor of") {
				devName = d
				break
			}
		}
		if devName == "" {
			return cfg, errors.New("no monitor source")
		}
	}
	if id := findDevice(malgo.Capture, devName); id != nil {
		cfg.Capture.DeviceID = id.Pointer()
	}
	return cfg, nil
}
