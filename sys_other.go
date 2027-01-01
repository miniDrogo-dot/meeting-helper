//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

const exeSuffix = ""

func initSystem() {}

func prepareChild(c *exec.Cmd, low bool) {
	c.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
func adoptChild(*exec.Cmd) {}

func defaultDataDir() string {
	d, err := os.UserCacheDir()
	if err != nil {
		d = exeDir
	}
	return filepath.Join(d, "MeetingHelper")
}

func browserCandidates() []string {
	var out []string
	for _, n := range []string{"microsoft-edge", "google-chrome", "chromium"} {
		if p, err := exec.LookPath(n); err == nil {
			out = append(out, p)
		}
	}
	return out
}

func openDefault(target string) error { return exec.Command("xdg-open", target).Start() }
func messageBox(text string)          { fmt.Println(text) }

func totalRAM() uint64 {
	var i syscall.Sysinfo_t
	if syscall.Sysinfo(&i) != nil {
		return 0
	}
	return uint64(i.Totalram) * uint64(i.Unit)
}
