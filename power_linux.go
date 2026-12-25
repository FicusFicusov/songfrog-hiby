//go:build linux

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"time"

	"golang.org/x/sys/unix"
)

func playerPowerSettings() powerSettings {
	f, err := os.Open("/usr/data/.compas/settings.txt")
	if err != nil {
		return powerSettings{}
	}
	defer f.Close()
	return readTimeouts(f)
}

// The R3 II 2025 target uses BusyBox init. Only request its orderly
// shutdown, exactly once. Never fall back to a reset, a signal to the
// Compás player or a forced reboot syscall.
func requestSystemOff(ctx context.Context) error {
	if runtime.GOARCH != "mipsle" || os.Getenv("COMPAS_BOARD") != "r3ii_2025" || os.Getenv("COMPAS_APP_ID") != "songfrog" || os.Getenv("COMPAS_APP_PROTOCOL") != "1" {
		return errors.New("not an R3 II external session")
	}
	const command = "/sbin/poweroff"
	box, e := os.Stat("/bin/busybox")
	if e != nil {
		return e
	}
	for _, path := range []string{command, "/proc/1/exe"} {
		info, e := os.Stat(path)
		if e != nil || !os.SameFile(info, box) {
			return errors.New("unsupported system shutdown")
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	unix.Sync()
	if err := ctx.Err(); err != nil {
		return err
	}
	job, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(job, command).Run()
}
