package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

type updater struct {
	app, data string
	recovery  error
}

func deviceUpdater() *updater {
	exe, e := os.Executable()
	data, e2 := filepath.EvalSymlinks(os.Getenv("COMPAS_APP_DATA"))
	if e != nil || e2 != nil || filepath.Base(exe) != "songfrog" {
		return nil
	}
	app := filepath.Dir(exe)
	root := filepath.Dir(filepath.Dir(app))
	if app != filepath.Join(root, ".apps/songfrog") || data != filepath.Join(root, ".apps-data/songfrog") {
		return nil
	}
	return &updater{app: app, data: data}
}
func (u *updater) pending() string { return filepath.Join(u.data, ".update-v1") }
func (u *updater) recover() error  { return recoverUpdate(u.app, u.pending(), installedFiles()) }
func wifiReady() bool {
	state, e := os.ReadFile("/sys/class/net/wlan0/operstate")
	return e == nil && (strings.TrimSpace(string(state)) == "up" || strings.TrimSpace(string(state)) == "unknown")
}

var (
	checkingUpdate = screen{kind: updating, title: "Checking GitHub…", first: "SongFrog " + appVersion(appManifest) + " is installed.", action: "Cancel", style: "secondary", command: endUpdate}
	fetchingUpdate = screen{kind: updating, title: "Downloading update…", first: "Keep Wi-Fi on and leave", second: "the card in your HiBy.", action: "Cancel", style: "secondary", command: endUpdate}
	applyingUpdate = screen{kind: applying, title: "Installing update…", first: "Keep your HiBy on and leave", second: "the card in place."}
	updateDone     = screen{kind: updated, title: "Update installed", first: "Open SongFrog again from", second: "External apps and tap Run.", action: "Return to CompásOS", command: endUpdate}
)

func availableUpdate(current string, r releaseInfo) screen {
	installed, latest := versionNumber(current), versionNumber(r.Version)
	if installed < 0 || latest < 0 {
		return updateIssue(errInvalidUpdate)
	}
	if latest < installed {
		return screen{kind: updated, title: "Your version is newer", first: "Installed " + current, second: "Latest on GitHub " + r.Version, action: "Back", style: "secondary", command: endUpdate}
	}
	if latest == installed {
		return screen{kind: updated, title: "You’re up to date", first: "SongFrog " + current + " is installed.", action: "Back", style: "secondary", command: endUpdate}
	}
	return screen{kind: updateOffer, title: "SongFrog " + r.Version, first: "Installed " + current, second: fmt.Sprintf("Download size %.1f MB", float64(r.Bytes)/1e6), third: "Your music stays on the card.", action: "Install update", command: installUpdate}
}

func updateIssue(err error) screen {
	s := screen{kind: updateOffer, problem: true, action: "Try again", command: installUpdate}
	var pe *os.PathError
	switch {
	case errors.Is(err, errOffline):
		s.title, s.first, s.second = "Wi-Fi not connected", "Connect to Wi-Fi in CompásOS.", "Reopen SongFrog. Tap Updates."
		s.showReturn, s.style = true, "secondary"
	case errors.Is(err, errUpdateBattery):
		s.title, s.first, s.second = "Battery too low", "Connect your HiBy to power", "before installing the update."
	case errors.Is(err, errUpdateSpace) || errors.Is(err, syscall.ENOSPC):
		s.title, s.first, s.second = "Not enough space", "Free up space on the card", "and try again."
	case errors.Is(err, errMissingUpdate):
		s.title, s.first, s.second = "Update unavailable", "SongFrog can’t get the update", "from GitHub. Try again later."
	case errors.Is(err, errInvalidUpdate):
		s.title, s.first, s.second = "Update not verified", "The download didn’t pass", "verification. Try again later."
	case errors.Is(err, errUpdateStorage) || errors.As(err, &pe):
		s.title, s.first, s.second = "Check the card", "Check the app files on the card.", "Use the installer if needed."
	case errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, context.DeadlineExceeded):
		s.title, s.first = "Connection interrupted", "Check Wi-Fi and try again."
	default:
		s.title, s.first, s.second = "Can’t reach GitHub", "Check Wi-Fi and the date", "and time in CompásOS."
	}
	return s
}
func downloadProgress(received, total int64) screen {
	s := fetchingUpdate
	if received >= total {
		s.title, s.first, s.second = "Checking download…", "Keep your HiBy on and leave", "the card in place."
	} else if received > 0 {
		s.first, s.second, s.third = fmt.Sprintf("%.1f of %.1f MB", float64(received)/1e6, float64(total)/1e6), s.first, s.second
	}
	return s
}

// Cancellation is allowed while downloading. Once a commit starts, the
// session waits for the short rename sequence even on a signal.
func (p panel) workUpdate(ctx context.Context, s screen, limit time.Duration, job func(context.Context) error) error {
	return p.runUpdate(ctx, s, limit, job, nil)
}
func (p panel) runUpdate(ctx context.Context, s screen, limit time.Duration, job func(context.Context) error, progress func() screen) error {
	if e := p.display(s); e != nil {
		return e
	}
	task, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- job(task) }()
	var tick <-chan time.Time
	if progress != nil {
		t := time.NewTicker(400 * time.Millisecond)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-tick:
			if next := progress(); next != s {
				if err := p.display(next); err != nil {
					cancel()
					<-done
					return err
				}
				s = next
			}
		case <-task.Done():
			<-done
			return task.Err()
		case k := <-p.input:
			if k == endUpdate || k == quit {
				cancel()
				<-done
				return context.Canceled
			}
		case e := <-done:
			return e
		}
	}
}
func (p panel) updates(ctx context.Context) (bool, error) {
	c := updateClient()
	defer c.CloseIdleConnections()
	current := appVersion(appManifest)
	for ctx.Err() == nil {
		var r releaseInfo
		e := p.workUpdate(ctx, checkingUpdate, 50*time.Second, func(ctx context.Context) error {
			if p.update.recovery != nil {
				p.update.recovery = p.update.recover()
				if p.update.recovery != nil {
					return errUpdateStorage
				}
			}
			if !wifiReady() {
				return errOffline
			}
			var err error
			r, err = checkRelease(ctx, c)
			return err
		})
		if errors.Is(e, context.Canceled) {
			return false, nil
		}
		s := availableUpdate(current, r)
		if e != nil {
			s = updateIssue(e)
		}
		k, err := p.wait(ctx, s)
		if err != nil || k != installUpdate || s.kind != updateOffer {
			return false, err
		}
		if e != nil {
			continue
		}
		installed, err := p.download(ctx, c, r)
		if installed {
			_, e = p.wait(ctx, updateDone)
			return true, e
		}
		if err == nil || errors.Is(err, context.Canceled) {
			return false, nil
		}
		k, e = p.wait(ctx, updateIssue(err))
		if e != nil || k != installUpdate {
			return false, e
		}
	}
	return true, nil
}
func (p panel) updatePowerOK() bool {
	if p.battery == nil {
		return true
	}
	b := p.battery()
	return !b.critical || !b.onBattery || b.plugged
}

func (p panel) download(ctx context.Context, c *http.Client, r releaseInfo) (bool, error) {
	if !p.updatePowerOK() {
		return false, errUpdateBattery
	}
	u := p.update
	dir, e := os.MkdirTemp(u.data, ".songfrog-stage-")
	if e != nil {
		return false, cardErrorForUpdate(e)
	}
	defer os.RemoveAll(dir)
	var count atomic.Int64
	e = p.runUpdate(ctx, fetchingUpdate, 4*time.Minute, func(ctx context.Context) error { return stageDownload(ctx, c, r, dir, &count) }, func() screen { return downloadProgress(count.Load(), r.Bytes) })
	if e != nil {
		return false, e
	}
	if !p.updatePowerOK() {
		return false, errUpdateBattery
	}
	// The archive is no longer needed. Release its space before backing up helpers.
	if e = os.Remove(filepath.Join(dir, "download.zip")); e != nil {
		return false, cardErrorForUpdate(e)
	}
	if e = p.display(applyingUpdate); e != nil {
		return false, e
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if e = commitRelease(u.app, dir, u.pending(), installedFiles(), os.Rename); e != nil {
		u.recovery = e
		return false, cardErrorForUpdate(e)
	}
	return true, nil
}
